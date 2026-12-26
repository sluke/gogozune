package store

import (
	"context"
	"fmt"
	"sync"
	"time"

	"gogozune/internal/device"
	"gogozune/internal/library"
	"gogozune/internal/model"
	"gogozune/internal/planning"
)

// Phase represents the top-level device connection state.
type Phase int

const (
	PhaseWaitingForDevice Phase = iota
	PhaseConnecting
	PhaseReady
	PhaseStuck
	PhaseFailed
)

func (p Phase) String() string {
	switch p {
	case PhaseWaitingForDevice:
		return "waitingForDevice"
	case PhaseConnecting:
		return "connecting"
	case PhaseReady:
		return "ready"
	case PhaseStuck:
		return "stuck"
	case PhaseFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// ConnectStatus drives the weighted connecting progress bar.
type ConnectStatus struct {
	Fraction float64
	Label    string
}

const unpluggedMessage = "The Zune was unplugged before this could be confirmed. Reconnect and rescan before retrying."

// ViewState is an immutable snapshot of Store state for UI rendering.
type ViewState struct {
	Phase            Phase
	FailureMessage   string
	ConnectStatus    *ConnectStatus
	Snapshot         *model.DeviceSnapshot
	Index            *library.Index
	SafetyMode       model.SafetyMode
	RescanRequired   bool
	FullManageEnable bool
	SelectedArtist   string
	HasArtist        bool
	SelectedAlbum    model.AlbumKey
	HasAlbum         bool
	SelectedItemIDs  []uint32
	SearchText       string
	Activity         *Activity
	LastSummary      *OperationSummary
	Version          uint64
}

// Store owns the device session, library snapshot, selection, safety mode, and
// serialized operations. Read, add-track, and full-manage client references are
// kept separate: Add-Only writes only ever touch adder.
type Store struct {
	mu sync.Mutex

	makeClient func() device.ReadOnlyClient
	reader     device.ReadOnlyClient
	adder      device.AddTrackClient
	writer     device.WritableClient

	// Production default is false (only Read-Only and Add-Only are exposed).
	// Isolated tests of legacy full-manage code paths enable this explicitly.
	allowFullManage bool

	phase           Phase
	failureMessage  string
	connectStatus   *ConnectStatus
	snapshot        *model.DeviceSnapshot
	snapshotView    *model.DeviceSnapshot // immutable cached clone for O(1) State()
	snapshotDirty   bool
	index           *library.Index
	safetyMode      model.SafetyMode
	rescanRequired  bool
	libraryVersion  uint64
	generation      uint64
	nextOpID        uint64
	activeOpID      uint64
	version         uint64
	releasedClients map[device.ReadOnlyClient]struct{}

	pendingReconcile []PendingWrite
	staleRecords     []StaleOutcome

	selectedArtist  string
	hasArtist       bool
	selectedAlbum   model.AlbumKey
	hasAlbum        bool
	selectedItemIDs map[uint32]struct{}
	searchText      string

	activity         *Activity
	lastSummary      *OperationSummary
	lastProgressAt   time.Time
	lastProgressFrac float64

	artCache   map[uint32][]byte
	artMissing map[uint32]bool

	onChange func()
}

// New creates a Store starting in PhaseWaitingForDevice and SafetyReadOnly.
// The factory returns a ReadOnlyClient; Store separates AddTrackClient and
// WritableClient references and restricts first-release production writes to
// confirmed Add-Only audio track plans.
func New(makeClient func() device.ReadOnlyClient) *Store {
	return &Store{
		makeClient:      makeClient,
		phase:           PhaseWaitingForDevice,
		safetyMode:      model.SafetyReadOnly,
		releasedClients: make(map[device.ReadOnlyClient]struct{}),
		selectedItemIDs: make(map[uint32]struct{}),
		artCache:        make(map[uint32][]byte),
		artMissing:      make(map[uint32]bool),
	}
}

// SetOnChange registers a callback invoked after state mutations (never under lock).
func (s *Store) SetOnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Store) notify() {
	s.mu.Lock()
	s.version++
	fn := s.onChange
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// State returns a point-in-time immutable snapshot for UI rendering or assertions.
func (s *Store) State() ViewState {
	s.mu.Lock()
	defer s.mu.Unlock()
	vs := ViewState{
		Phase:            s.phase,
		FailureMessage:   s.failureMessage,
		Index:            s.index,
		SafetyMode:       s.safetyMode,
		RescanRequired:   s.rescanRequired,
		FullManageEnable: s.allowFullManage,
		SelectedArtist:   s.selectedArtist,
		HasArtist:        s.hasArtist,
		SelectedAlbum:    s.selectedAlbum,
		HasAlbum:         s.hasAlbum,
		SearchText:       s.searchText,
		Version:          s.version,
	}
	if s.connectStatus != nil {
		cs := *s.connectStatus
		vs.ConnectStatus = &cs
	}
	if s.snapshot != nil {
		if s.snapshotDirty || s.snapshotView == nil {
			cp := s.snapshot.Clone()
			s.snapshotView = &cp
			s.snapshotDirty = false
		}
		vs.Snapshot = s.snapshotView
	}
	if s.activity != nil {
		act := *s.activity
		vs.Activity = &act
	}
	if s.lastSummary != nil {
		sum := *s.lastSummary
		sum.Succeeded = append([]string(nil), s.lastSummary.Succeeded...)
		sum.Skipped = append([]string(nil), s.lastSummary.Skipped...)
		sum.Failed = append([]Failure(nil), s.lastSummary.Failed...)
		sum.Uncertain = append([]Failure(nil), s.lastSummary.Uncertain...)
		sum.NotDone = append([]string(nil), s.lastSummary.NotDone...)
		vs.LastSummary = &sum
	}
	if len(s.selectedItemIDs) > 0 {
		vs.SelectedItemIDs = make([]uint32, 0, len(s.selectedItemIDs))
		for id := range s.selectedItemIDs {
			vs.SelectedItemIDs = append(vs.SelectedItemIDs, id)
		}
	}
	return vs
}

// validateWritePreconditionsLocked verifies every device-level prerequisite
// required before elevating or executing a write operation.
func (s *Store) validateWritePreconditionsLocked(requireFullManage bool) error {
	if s.phase != PhaseReady || s.snapshot == nil {
		return device.ErrNoDevice
	}
	if s.rescanRequired {
		return device.ErrRescanRequired
	}
	if !s.snapshot.Identity.MTPZVerified {
		return device.ErrMTPZAuthFailed
	}
	if !s.snapshot.Identity.IsSupportedModel() {
		return device.ErrWrongDevice
	}
	if !s.snapshot.Identity.IsFirmware33() {
		return device.ErrUnsupportedFirmware
	}
	if !s.snapshot.LibraryComplete {
		return device.ErrPartialLibrary
	}
	if requireFullManage {
		if !s.allowFullManage {
			return device.ErrWriteBlocked
		}
		if s.writer == nil {
			return fmt.Errorf("current device connection is read-only")
		}
	} else {
		if s.adder == nil {
			return fmt.Errorf("current device connection is read-only")
		}
	}
	return nil
}

// UnlockFullManage explicitly enables Full Manage mode for the current
// connected session after the user confirms the warning dialog.
// Disconnecting or reconnecting resets it back to false.
func (s *Store) UnlockFullManage(ack WriteConfirmation) error {
	if !ack.AllConfirmed() {
		return fmt.Errorf("explicit confirmation of target model, firmware 3.3, power, and backup is required to enable Full Manage")
	}
	s.mu.Lock()
	// Check preconditions as if Full Manage were requested (except allowFullManage itself).
	prev := s.allowFullManage
	s.allowFullManage = true
	if err := s.validateWritePreconditionsLocked(true); err != nil {
		s.allowFullManage = prev
		s.mu.Unlock()
		return err
	}
	s.safetyMode = model.SafetyFullManage
	s.mu.Unlock()
	s.notify()
	return nil
}

// SetSafetyMode switches the active safety tier.
// Refuses to elevate beyond ReadOnly when preconditions fail (unverified MTPZ,
// unsupported model/firmware, incomplete library, pending rescan, or disabled Full Manage).
func (s *Store) SetSafetyMode(mode model.SafetyMode) error {
	s.mu.Lock()
	if mode != model.SafetyReadOnly {
		if mode == model.SafetyFullManage && !s.allowFullManage {
			s.mu.Unlock()
			return device.ErrWriteBlocked
		}
		if err := s.validateWritePreconditionsLocked(mode == model.SafetyFullManage); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	s.safetyMode = mode
	s.mu.Unlock()
	s.notify()
	return nil
}

// Selection setters
func (s *Store) SetSelectedArtist(artist string, ok bool) {
	s.mu.Lock()
	s.selectedArtist = artist
	s.hasArtist = ok
	s.hasAlbum = false
	s.selectedAlbum = model.AlbumKey{}
	s.selectedItemIDs = make(map[uint32]struct{})
	s.mu.Unlock()
	s.notify()
}

func (s *Store) SetSelectedAlbum(key model.AlbumKey, ok bool) {
	s.mu.Lock()
	s.selectedAlbum = key
	s.hasAlbum = ok
	s.selectedItemIDs = make(map[uint32]struct{})
	s.mu.Unlock()
	s.notify()
}

func (s *Store) SetSelectedItems(ids []uint32) {
	s.mu.Lock()
	m := make(map[uint32]struct{}, len(ids))
	for _, id := range ids {
		m[id] = struct{}{}
	}
	s.selectedItemIDs = m
	s.mu.Unlock()
	s.notify()
}

func (s *Store) SetSearchText(q string) {
	s.mu.Lock()
	s.searchText = q
	s.mu.Unlock()
	s.notify()
}

func (s *Store) DismissSummary() {
	s.mu.Lock()
	s.lastSummary = nil
	s.mu.Unlock()
	s.notify()
}

func (s *Store) CancelAfterCurrentFile() {
	s.mu.Lock()
	if s.activity != nil {
		s.activity.CancelRequested = true
	}
	s.mu.Unlock()
	s.notify()
}

// AlbumArt returns cached or freshly fetched cover art for albumObjectID.
func (s *Store) AlbumArt(ctx context.Context, albumObjectID uint32) []byte {
	s.mu.Lock()
	if data, ok := s.artCache[albumObjectID]; ok {
		s.mu.Unlock()
		return data
	}
	if s.artMissing[albumObjectID] || s.phase != PhaseReady || s.reader == nil {
		s.mu.Unlock()
		return nil
	}
	gen := s.generation
	reader := s.reader
	s.mu.Unlock()

	data, err := reader.AlbumArt(ctx, albumObjectID)
	s.mu.Lock()
	if gen != s.generation {
		s.mu.Unlock()
		return nil
	}
	if err != nil {
		if device.IsStuck(err) {
			s.phase = PhaseStuck
			s.mu.Unlock()
			s.notify()
			return nil
		}
		s.artMissing[albumObjectID] = true
		s.mu.Unlock()
		return nil
	}
	if len(data) == 0 {
		s.artMissing[albumObjectID] = true
		s.mu.Unlock()
		return nil
	}
	cp := append([]byte(nil), data...)
	s.artCache[albumObjectID] = cp
	s.mu.Unlock()
	return cp
}

// DeletePlan computes a delete plan (requires SafetyFullManage).
func (s *Store) DeletePlan(sel model.Selection) (planning.DeletePlan, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index == nil || s.snapshot == nil || !s.safetyMode.CanDelete() || !s.allowFullManage || s.rescanRequired {
		return planning.DeletePlan{}, false
	}
	plan := planning.PlanDelete(sel, s.index, s.snapshot.Albums)
	if len(plan.ItemIDs) == 0 {
		return planning.DeletePlan{}, false
	}
	return plan, true
}

// Delete executes a confirmed DeletePlan (requires SafetyFullManage).
func (s *Store) Delete(ctx context.Context, plan planning.DeletePlan) {
	s.mu.Lock()
	idx := s.index
	writer := s.writer
	allowed := s.allowFullManage && s.safetyMode.CanDelete() && s.validateWritePreconditionsLocked(true) == nil
	s.mu.Unlock()
	if !allowed || idx == nil || writer == nil {
		s.publishErrorSummary("Delete from Zune", "Delete requires Full Manage mode, verified MTPZ, firmware 3.3, and a complete library.")
		return
	}

	items := make([]model.MediaItem, 0, len(plan.ItemIDs))
	for _, id := range plan.ItemIDs {
		if it, ok := idx.Item(id); ok {
			items = append(items, it)
		}
	}

	run := performOp(s, "Delete from Zune", true, items, func(it model.MediaItem) string { return it.Title }, func(tok opToken, item model.MediaItem) stepResult {
		if err := writer.DeleteObject(ctx, item.ID); err != nil {
			if device.IsStuck(err) {
				return stepResult{kind: resUncertain, stuck: true, reason: device.FriendlyMessage(err)}
			}
			return stepResult{kind: resUncertain, reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying."}
		}
		exists, err := writer.ObjectExists(ctx, item.ID)
		if err != nil {
			if device.IsStuck(err) {
				return stepResult{kind: resUncertain, stuck: true, reason: device.FriendlyMessage(err)}
			}
			return stepResult{kind: resUncertain, reason: "Could not verify deletion. Reconnect and rescan."}
		}
		if exists {
			return stepResult{kind: resFailed, reason: "Still on the Zune after deleting."}
		}
		s.removeItemOwned(tok, item.ID)
		return stepResult{kind: resSucceeded}
	})
	if run == nil {
		return
	}

	summary := run.summary
	// Clean up emptied albums only when the batch did not hit an uncertain outcome.
	s.mu.Lock()
	stillReady := s.ownsOpLocked(run.token) && s.phase == PhaseReady && !s.rescanRequired
	s.mu.Unlock()
	if stillReady {
		for _, albumID := range plan.AlbumObjectsToDelete {
			s.mu.Lock()
			if !s.ownsOpLocked(run.token) || s.phase != PhaseReady || s.rescanRequired || s.snapshot == nil {
				s.mu.Unlock()
				break
			}
			var target *model.AlbumObject
			for i := range s.snapshot.Albums {
				if s.snapshot.Albums[i].ID == albumID {
					cp := s.snapshot.Albums[i]
					target = &cp
					break
				}
			}
			if target == nil || !s.albumIsEmptyLocked(target.ItemIDs) {
				s.mu.Unlock()
				continue
			}
			s.mu.Unlock()

			if err := writer.DeleteObject(ctx, albumID); err != nil {
				if device.IsStuck(err) {
					s.setStuckOwned(run.token)
					s.abortForUncertain(run.token, target.Name+" (album)", device.FriendlyMessage(err))
					break
				}
				summary.Uncertain = append(summary.Uncertain, Failure{
					Name:   target.Name + " (album)",
					Reason: device.FriendlyMessage(err),
				})
				s.abortForUncertain(run.token, target.Name+" (album)", device.FriendlyMessage(err))
				break
			}
			exists, err := writer.ObjectExists(ctx, albumID)
			if err != nil {
				if device.IsStuck(err) {
					s.setStuckOwned(run.token)
					s.abortForUncertain(run.token, target.Name+" (album)", device.FriendlyMessage(err))
					break
				}
				summary.Uncertain = append(summary.Uncertain, Failure{
					Name:   target.Name + " (album)",
					Reason: "Could not confirm album removal. Reconnect and rescan.",
				})
				s.abortForUncertain(run.token, target.Name+" (album)", "Could not confirm album removal. Reconnect and rescan.")
				break
			}
			if exists {
				summary.Failed = append(summary.Failed, Failure{
					Name:   target.Name + " (album)",
					Reason: "Still on the Zune after deleting.",
				})
			} else {
				s.removeAlbumOwned(run.token, albumID)
			}
		}
	}

	s.finish(ctx, summary, run.token, true, true)
}

func (s *Store) albumIsEmptyLocked(itemIDs []uint32) bool {
	if s.snapshot == nil {
		return false
	}
	present := make(map[uint32]struct{}, len(s.snapshot.Items))
	for _, it := range s.snapshot.Items {
		present[it.ID] = struct{}{}
	}
	for _, id := range itemIDs {
		if _, ok := present[id]; ok {
			return false
		}
	}
	return true
}

// ConnectFraction weights progress across the 3 connect stages:
// objects 0..47%, songs 47..85%, albums 85..100%.
func ConnectFraction(p model.ConnectProgress) float64 {
	var start, width float64
	switch p.Stage {
	case model.StageReadingObjects:
		start, width = 0, 0.47
	case model.StageReadingSongs:
		start, width = 0.47, 0.38
	case model.StageReadingAlbums:
		start, width = 0.85, 0.15
	}
	if p.Total <= 0 {
		return start
	}
	frac := float64(p.Done) / float64(p.Total)
	if frac > 1 {
		frac = 1
	}
	return start + width*frac
}

// ConnectLabel returns the status text for a connect stage.
func ConnectLabel(p model.ConnectProgress) string {
	switch p.Stage {
	case model.StageReadingObjects:
		if p.Total > 0 {
			return fmt.Sprintf("Reading your Zune… (%d of %d items)", p.Done, p.Total)
		}
		return "Reading your Zune…"
	case model.StageReadingSongs:
		return "Reading song details…"
	case model.StageReadingAlbums:
		return "Reading albums…"
	default:
		return "Connecting…"
	}
}
