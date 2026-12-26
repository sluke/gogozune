package store

import (
	"context"
	"fmt"
	"time"

	"gogozune/internal/device"
	"gogozune/internal/library"
	"gogozune/internal/model"
)

// releaseClientOnce disconnects c exactly once and is safe to call repeatedly.
func (s *Store) releaseClientOnce(ctx context.Context, c device.ReadOnlyClient) {
	if c == nil {
		return
	}
	s.mu.Lock()
	if _, already := s.releasedClients[c]; already {
		s.mu.Unlock()
		return
	}
	s.releasedClients[c] = struct{}{}
	s.mu.Unlock()
	_ = c.Disconnect(ctx)
}

func (s *Store) DeviceAttached(ctx context.Context) {
	s.mu.Lock()
	ph := s.phase
	s.mu.Unlock()
	if ph != PhaseWaitingForDevice && ph != PhaseFailed {
		return
	}
	s.connect(ctx)
}

func (s *Store) Reconnect(ctx context.Context) {
	s.mu.Lock()
	if s.phase == PhaseStuck || s.activity != nil {
		s.mu.Unlock()
		return
	}
	s.generation++
	s.activeOpID = 0
	old := s.reader
	s.reader = nil
	s.adder = nil
	s.writer = nil
	s.safetyMode = model.SafetyReadOnly
	s.mu.Unlock()

	s.releaseClientOnce(ctx, old)
	s.connect(ctx)
}

func (s *Store) DeviceDetached() {
	s.mu.Lock()
	s.generation++
	s.activeOpID = 0
	old := s.reader
	s.reader = nil
	s.adder = nil
	s.writer = nil
	s.snapshot = nil
	s.snapshotView = nil
	s.snapshotDirty = false
	s.index = nil
	s.artCache = make(map[uint32][]byte)
	s.artMissing = make(map[uint32]bool)
	s.hasArtist = false
	s.selectedArtist = ""
	s.hasAlbum = false
	s.selectedAlbum = model.AlbumKey{}
	s.selectedItemIDs = make(map[uint32]struct{})
	s.activity = nil
	s.connectStatus = nil
	s.safetyMode = model.SafetyReadOnly // always drop back to read-only on detach
	s.allowFullManage = false
	if s.phase != PhaseStuck {
		s.phase = PhaseWaitingForDevice
	}
	s.mu.Unlock()
	s.notify()

	if old != nil {
		go func() { s.releaseClientOnce(context.Background(), old) }()
	}
}

// PrepareToQuit waits for any active file transfer or connect to finish cleanly
// (requesting cancel at the next file boundary) and closes the MTP session.
// Returns ctx.Err() explicitly if waiting times out.
func (s *Store) PrepareToQuit(ctx context.Context) error {
	s.CancelAfterCurrentFile()
	for {
		s.mu.Lock()
		ph := s.phase
		busy := s.activity != nil || ph == PhaseConnecting
		s.mu.Unlock()
		if ph == PhaseStuck || !busy {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("quit wait timed out while device operation was still active: %w", ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	s.mu.Lock()
	if s.phase == PhaseStuck {
		s.mu.Unlock()
		return nil
	}
	s.generation++
	s.activeOpID = 0
	old := s.reader
	s.reader = nil
	s.adder = nil
	s.writer = nil
	s.safetyMode = model.SafetyReadOnly
	s.mu.Unlock()
	s.releaseClientOnce(ctx, old)
	return nil
}

func (s *Store) connect(ctx context.Context) {
	s.mu.Lock()
	s.generation++
	gen := s.generation
	s.activeOpID = 0
	s.phase = PhaseConnecting
	s.failureMessage = ""
	s.safetyMode = model.SafetyReadOnly
	s.connectStatus = &ConnectStatus{Fraction: 0, Label: "Reading your Zune…"}
	c := s.makeClient()
	s.reader = c
	if a, ok := c.(device.AddTrackClient); ok {
		s.adder = a
	} else {
		s.adder = nil
	}
	if w, ok := c.(device.WritableClient); ok {
		s.writer = w
	} else {
		s.writer = nil
	}
	s.mu.Unlock()
	s.notify()

	snap, err := c.Connect(ctx, func(p model.ConnectProgress) {
		s.mu.Lock()
		if gen != s.generation || s.phase != PhaseConnecting {
			s.mu.Unlock()
			return
		}
		s.connectStatus = &ConnectStatus{
			Fraction: ConnectFraction(p),
			Label:    ConnectLabel(p),
		}
		s.mu.Unlock()
		s.notify()
	})

	s.mu.Lock()
	if gen != s.generation {
		s.mu.Unlock()
		// Detached or superseded while connecting; caller owns cleanup unless stuck.
		if !device.IsStuck(err) {
			s.releaseClientOnce(ctx, c)
		}
		return
	}
	s.connectStatus = nil
	if err != nil {
		s.reader = nil
		s.adder = nil
		s.writer = nil
		isStuck := device.IsStuck(err)
		if isStuck {
			s.phase = PhaseStuck
		} else {
			s.phase = PhaseFailed
			s.failureMessage = device.FriendlyMessage(err)
		}
		s.mu.Unlock()
		if !isStuck {
			// Ordinary connect failure: release the failed client exactly once.
			s.releaseClientOnce(ctx, c)
		}
		s.notify()
		return
	}

	cp := snap.Clone()
	s.snapshot = &cp
	s.snapshotView = nil
	s.snapshotDirty = true
	s.libraryVersion++
	s.artCache = make(map[uint32][]byte)
	s.artMissing = make(map[uint32]bool)
	s.index = library.NewIndex(cp)
	s.safetyMode = model.SafetyReadOnly // always start connections in read-only mode
	s.allowFullManage = false
	s.rescanRequired = false
	s.phase = PhaseReady
	s.mu.Unlock()
	s.notify()
}

// ReconcilePending checks previously uncertain writes against the current
// freshly scanned snapshot without sending or modifying anything on the device.
func (s *Store) ReconcilePending() []ReconcileResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshot == nil || len(s.pendingReconcile) == 0 {
		return nil
	}
	results := make([]ReconcileResult, 0, len(s.pendingReconcile))
	for _, p := range s.pendingReconcile {
		res := ReconcileResult{
			Pending: p,
			Status:  ReconcileMissing,
		}
		if s.phase != PhaseReady || !s.snapshot.LibraryComplete {
			res.Status = ReconcileUnknown
			results = append(results, res)
			continue
		}
		for _, it := range s.snapshot.Items {
			if library.NormalizeKey(it.Title) == library.NormalizeKey(p.Title) &&
				library.NormalizeKey(it.Artist) == library.NormalizeKey(p.Artist) &&
				library.NormalizeKey(it.Album) == library.NormalizeKey(p.Album) {
				res.Status = ReconcilePresent
				res.FoundItemID = it.ID
				// Check whether the item is linked from an album object.
				for _, a := range s.snapshot.Albums {
					for _, tid := range a.ItemIDs {
						if tid == it.ID {
							res.AlbumLinked = true
							res.FoundAlbumID = a.ID
							break
						}
					}
					if res.AlbumLinked {
						break
					}
				}
				break
			}
		}
		results = append(results, res)
	}
	return results
}

// ClearPendingReconcile clears the reconciliation list after the user reviews it.
func (s *Store) ClearPendingReconcile() {
	s.mu.Lock()
	s.pendingReconcile = nil
	s.mu.Unlock()
}

// StaleOutcomes returns outcomes from operations whose session was detached or
// replaced before completion. These never mutate the active session.
func (s *Store) StaleOutcomes() []StaleOutcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]StaleOutcome, len(s.staleRecords))
	copy(out, s.staleRecords)
	return out
}
