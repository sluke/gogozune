package store

import (
	"context"
	"time"

	"gogozune/internal/device"
	"gogozune/internal/library"
	"gogozune/internal/model"
)

// opToken binds an in-flight operation to the exact session generation and
// monotonic operation ID under which it started.
type opToken struct {
	gen  uint64
	opID uint64
}

// PendingWrite records an item whose write outcome was uncertain so a subsequent
// read-only rescan can reconcile whether audio and album references exist.
type PendingWrite struct {
	Title    string
	Artist   string
	Album    string
	ItemID   uint32 // non-zero if audio upload returned an ID before failing later
	Reason   string
	At       time.Time
	WasStale bool
}

// ReconcileStatus reports what a fresh read-only scan found for a PendingWrite.
type ReconcileStatus int

const (
	ReconcileUnknown ReconcileStatus = iota
	ReconcileMissing
	ReconcilePresent
)

// ReconcileResult describes the read-only reconciliation result for a PendingWrite.
type ReconcileResult struct {
	Pending      PendingWrite
	Status       ReconcileStatus
	FoundItemID  uint32
	FoundAlbumID uint32
	AlbumLinked  bool
}

// StaleOutcome stores results emitted by an operation after its session was
// detached or replaced, ensuring it never pollutes the new session's state.
type StaleOutcome struct {
	Generation uint64
	OpID       uint64
	Title      string
	ItemName   string
	Reason     string
	At         time.Time
}

type stepKind int

const (
	resSucceeded stepKind = iota
	resSkipped
	resFailed
	resUncertain
	resStuck
)

type stepResult struct {
	kind    stepKind
	reason  string
	err     error
	stuck   bool
	pending *PendingWrite
}

type runResult struct {
	summary   OperationSummary
	completed bool
	aborted   bool
	detached  bool
	token     opToken
}

func (s *Store) ownsOpLocked(tok opToken) bool {
	return tok.gen == s.generation && tok.opID != 0 && tok.opID == s.activeOpID
}

func (s *Store) recordStaleLocked(tok opToken, title, itemName, reason string) {
	s.staleRecords = append(s.staleRecords, StaleOutcome{
		Generation: tok.gen,
		OpID:       tok.opID,
		Title:      title,
		ItemName:   itemName,
		Reason:     reason,
		At:         time.Now().UTC(),
	})
}

func (s *Store) abortForUncertainLocked(tok opToken, itemName, reason string) {
	if s.ownsOpLocked(tok) {
		s.rescanRequired = true
		s.safetyMode = model.SafetyReadOnly
	}
	s.pendingReconcile = append(s.pendingReconcile, PendingWrite{
		Title:    itemName,
		Reason:   reason,
		At:       time.Now().UTC(),
		WasStale: !s.ownsOpLocked(tok),
	})
}

func (s *Store) abortForUncertain(tok opToken, itemName, reason string) {
	s.mu.Lock()
	s.abortForUncertainLocked(tok, itemName, reason)
	s.mu.Unlock()
	s.notify()
}

func (s *Store) beginOpLocked(title string, count int) (opToken, bool) {
	if s.activity != nil || s.phase != PhaseReady {
		return opToken{}, false
	}
	s.nextOpID++
	tok := opToken{gen: s.generation, opID: s.nextOpID}
	s.activeOpID = tok.opID
	s.activity = &Activity{
		Title:     title,
		FileIndex: 0,
		FileCount: count,
	}
	return tok, true
}

func performOp[T any](s *Store, title string, isWrite bool, elements []T, name func(T) string, step func(opToken, T) stepResult) *runResult {
	s.mu.Lock()
	tok, ok := s.beginOpLocked(title, len(elements))
	s.mu.Unlock()
	if !ok {
		return nil
	}
	s.notify()

	return runOpLoop(s, tok, title, isWrite, elements, name, step)
}

func runOpLoop[T any](s *Store, tok opToken, title string, isWrite bool, elements []T, name func(T) string, step func(opToken, T) stepResult) *runResult {
	summary := OperationSummary{Title: title}
	names := make([]string, len(elements))
	for i, el := range elements {
		names[i] = name(el)
	}

	for i, el := range elements {
		s.mu.Lock()
		owned := s.ownsOpLocked(tok)
		stop := !owned || s.phase != PhaseReady || (s.activity != nil && s.activity.CancelRequested)
		if isWrite && s.rescanRequired {
			stop = true
		}
		if !stop && s.activity != nil {
			s.activity.FileIndex = i + 1
			s.activity.Fraction = 0
		}
		s.mu.Unlock()
		if stop {
			summary.NotDone = append(summary.NotDone, names[i:]...)
			return &runResult{summary: summary, completed: false, aborted: true, detached: !owned, token: tok}
		}
		s.notify()

		res := step(tok, el)

		s.mu.Lock()
		stillOwned := s.ownsOpLocked(tok)
		if !stillOwned {
			reason := res.reason
			if reason == "" {
				reason = unpluggedMessage
			}
			s.recordStaleLocked(tok, title, names[i], reason)
			if isWrite && (res.kind == resUncertain || res.kind == resStuck || res.kind == resSucceeded) {
				if res.pending != nil {
					p := *res.pending
					p.WasStale = true
					s.pendingReconcile = append(s.pendingReconcile, p)
				} else {
					s.pendingReconcile = append(s.pendingReconcile, PendingWrite{
						Title:    names[i],
						Reason:   unpluggedMessage,
						At:       time.Now().UTC(),
						WasStale: true,
					})
				}
			}
			s.mu.Unlock()
			summary.Uncertain = append(summary.Uncertain, Failure{Name: names[i], Reason: unpluggedMessage})
			summary.NotDone = append(summary.NotDone, names[i+1:]...)
			return &runResult{summary: summary, completed: false, aborted: true, detached: true, token: tok}
		}

		switch res.kind {
		case resSucceeded:
			summary.Succeeded = append(summary.Succeeded, names[i])
			s.mu.Unlock()
		case resSkipped:
			summary.Skipped = append(summary.Skipped, res.reason)
			s.mu.Unlock()
		case resFailed:
			summary.Failed = append(summary.Failed, Failure{Name: names[i], Reason: res.reason})
			s.mu.Unlock()
		case resUncertain:
			reason := res.reason
			if reason == "" {
				reason = "Outcome uncertain. Reconnect and rescan before retrying."
			}
			summary.Uncertain = append(summary.Uncertain, Failure{Name: names[i], Reason: reason})
			summary.NotDone = append(summary.NotDone, names[i+1:]...)
			if isWrite {
				s.rescanRequired = true
				s.safetyMode = model.SafetyReadOnly
				if res.pending != nil {
					s.pendingReconcile = append(s.pendingReconcile, *res.pending)
				} else {
					s.pendingReconcile = append(s.pendingReconcile, PendingWrite{
						Title:  names[i],
						Reason: reason,
						At:     time.Now().UTC(),
					})
				}
			}
			if res.stuck {
				s.phase = PhaseStuck
			}
			s.mu.Unlock()
			s.notify()
			return &runResult{summary: summary, completed: false, aborted: true, token: tok}
		case resStuck:
			s.phase = PhaseStuck
			if isWrite {
				s.rescanRequired = true
				s.safetyMode = model.SafetyReadOnly
			}
			s.mu.Unlock()
			summary.NotDone = append(summary.NotDone, names[i:]...)
			s.notify()
			return &runResult{summary: summary, completed: false, aborted: true, token: tok}
		}
	}
	return &runResult{summary: summary, completed: true, token: tok}
}

func (s *Store) finish(ctx context.Context, summary OperationSummary, tok opToken, refreshStorage bool, libraryChanged bool) {
	s.mu.Lock()
	if !s.ownsOpLocked(tok) {
		s.mu.Unlock()
		return
	}
	shouldRefresh := refreshStorage && s.phase == PhaseReady && s.reader != nil
	reader := s.reader
	s.mu.Unlock()

	if shouldRefresh {
		storage, err := reader.RefreshStorage(ctx)
		s.mu.Lock()
		if s.ownsOpLocked(tok) {
			if err != nil {
				if device.IsStuck(err) {
					s.phase = PhaseStuck
				}
			} else if s.snapshot != nil {
				s.snapshot.Storage = storage
				s.snapshotDirty = true
			}
		}
		s.mu.Unlock()
	}

	s.mu.Lock()
	if !s.ownsOpLocked(tok) {
		s.mu.Unlock()
		return
	}
	if libraryChanged && s.snapshot != nil {
		s.index = library.NewIndex(*s.snapshot)
		s.libraryVersion++
	}
	sumCopy := summary
	s.lastSummary = &sumCopy
	s.activity = nil
	s.activeOpID = 0
	s.mu.Unlock()
	s.notify()
}

func (s *Store) reportProgressOwned(tok opToken, p model.TransferProgress) {
	var frac float64
	if p.Total > 0 {
		frac = float64(p.Sent) / float64(p.Total)
		if frac > 1 {
			frac = 1
		}
	}
	now := time.Now()
	s.mu.Lock()
	if !s.ownsOpLocked(tok) || s.activity == nil {
		s.mu.Unlock()
		return
	}
	s.activity.Fraction = frac
	done := p.Total > 0 && p.Sent >= p.Total
	delta := frac - s.lastProgressFrac
	if delta < 0 {
		delta = -delta
	}
	shouldNotify := done || delta >= 0.01 || now.Sub(s.lastProgressAt) >= 50*time.Millisecond
	if shouldNotify {
		s.lastProgressAt = now
		s.lastProgressFrac = frac
	}
	s.mu.Unlock()
	if shouldNotify {
		s.notify()
	}
}

func (s *Store) setStuckOwned(tok opToken) {
	s.mu.Lock()
	if s.ownsOpLocked(tok) {
		s.phase = PhaseStuck
		s.safetyMode = model.SafetyReadOnly
		s.rescanRequired = true
	}
	s.mu.Unlock()
	s.notify()
}

func (s *Store) addItemOwned(tok opToken, item model.MediaItem) {
	s.mu.Lock()
	if s.ownsOpLocked(tok) && s.snapshot != nil {
		s.snapshot.Items = append(s.snapshot.Items, item)
		s.snapshotDirty = true
		s.libraryVersion++
	}
	s.mu.Unlock()
}

func (s *Store) removeItemOwned(tok opToken, id uint32) {
	s.mu.Lock()
	if s.ownsOpLocked(tok) && s.snapshot != nil {
		items := s.snapshot.Items
		for i, it := range items {
			if it.ID == id {
				s.snapshot.Items = append(items[:i], items[i+1:]...)
				break
			}
		}
		for i := range s.snapshot.Albums {
			ids := s.snapshot.Albums[i].ItemIDs
			var filtered []uint32
			for j, x := range ids {
				if x == id {
					if filtered == nil {
						filtered = append([]uint32(nil), ids[:j]...)
					}
					continue
				}
				if filtered != nil {
					filtered = append(filtered, x)
				}
			}
			if filtered != nil {
				s.snapshot.Albums[i].ItemIDs = filtered
			}
		}
		s.snapshotDirty = true
		s.libraryVersion++
	}
	s.mu.Unlock()
}

func (s *Store) storeAlbumOwned(tok opToken, album model.AlbumObject) {
	s.mu.Lock()
	if s.ownsOpLocked(tok) && s.snapshot != nil {
		found := false
		for i := range s.snapshot.Albums {
			if s.snapshot.Albums[i].ID == album.ID {
				s.snapshot.Albums[i] = album
				found = true
				break
			}
		}
		if !found {
			s.snapshot.Albums = append(s.snapshot.Albums, album)
		}
		s.snapshotDirty = true
		s.libraryVersion++
	}
	s.mu.Unlock()
}

func (s *Store) removeAlbumOwned(tok opToken, id uint32) {
	s.mu.Lock()
	if s.ownsOpLocked(tok) && s.snapshot != nil {
		albums := s.snapshot.Albums
		for i, a := range albums {
			if a.ID == id {
				s.snapshot.Albums = append(albums[:i], albums[i+1:]...)
				break
			}
		}
		s.snapshotDirty = true
		s.libraryVersion++
	}
	s.mu.Unlock()
}
