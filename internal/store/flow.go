package store

import (
	"context"
	"fmt"
	"sync"

	"gogozune/internal/model"
	"gogozune/internal/planning"
)

// FlowStepKind identifies the active modal step in AddFlow.
type FlowStepKind int

const (
	FlowNone FlowStepKind = iota
	FlowDuplicates
	FlowPlanPreview
	FlowConfirmDeleteFirst
	FlowError
)

// WriteConfirmation captures the user's explicit pre-write confirmations.
type WriteConfirmation struct {
	TargetConfirmed     bool
	Firmware33Confirmed bool
	BackupConfirmed     bool
	PowerConfirmed      bool
}

// AllConfirmed reports whether every required safety confirmation is checked.
func (c WriteConfirmation) AllConfirmed() bool {
	return c.TargetConfirmed && c.Firmware33Confirmed && c.BackupConfirmed && c.PowerConfirmed
}

// FlowState describes the current AddFlow dialog state.
type FlowState struct {
	Kind        FlowStepKind
	IsPreparing bool
	Preparation AddPreparation
	Plan        planning.AddPlan
	Preview     planning.PlanPreview
	Message     string
}

// AddFlow orchestrates file scanning, duplicate decisions, mandatory pre-write
// plan preview bound to the current connection/library/file fingerprints, and
// one-shot confirmation consumption before delegating to Store.
type AddFlow struct {
	mu       sync.Mutex
	store    *Store
	state    FlowState
	onChange func()
}

func NewAddFlow(s *Store) *AddFlow {
	return &AddFlow{store: s}
}

func (f *AddFlow) SetOnChange(fn func()) {
	f.mu.Lock()
	f.onChange = fn
	f.mu.Unlock()
}

func (f *AddFlow) notify() {
	f.mu.Lock()
	fn := f.onChange
	f.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (f *AddFlow) State() FlowState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

// Start scans the selected paths and opens the mandatory Plan Preview dialog.
// In Add-Only and Read-Only modes, duplicates are automatically skipped.
func (f *AddFlow) Start(paths []string) {
	st := f.store.State()
	f.mu.Lock()
	if st.Activity != nil || f.state.IsPreparing {
		f.mu.Unlock()
		return
	}
	f.state = FlowState{IsPreparing: true}
	f.mu.Unlock()
	f.notify()

	prep := f.store.PrepareAdd(paths)

	f.mu.Lock()
	f.state.IsPreparing = false
	f.mu.Unlock()

	if len(prep.Duplicates) > 0 && st.SafetyMode.CanOverwrite() {
		f.mu.Lock()
		f.state = FlowState{Kind: FlowDuplicates, Preparation: prep}
		f.mu.Unlock()
		f.notify()
		return
	}
	// In ReadOnly and AddOnly modes, duplicates are automatically marked Skip and
	// shown in the Plan Preview dialog.
	f.showPreview(prep, map[string]planning.DuplicateChoice{})
}

// ResolveDuplicates applies the user's Skip/Overwrite choices and advances to Plan Preview.
func (f *AddFlow) ResolveDuplicates(prep AddPreparation, choices map[string]planning.DuplicateChoice) {
	f.showPreview(prep, choices)
}

func (f *AddFlow) showPreview(prep AddPreparation, choices map[string]planning.DuplicateChoice) {
	plan, err := f.store.PlanAdd(prep, choices)
	if err != nil {
		f.mu.Lock()
		f.state = FlowState{Kind: FlowError, Message: err.Error()}
		f.mu.Unlock()
		f.notify()
		return
	}
	preview := f.store.PreviewAdd(plan, prep)
	prep.Binding.TargetAlbums = append([]string(nil), preview.NewAlbums...)
	prep.Binding.TargetAlbums = append(prep.Binding.TargetAlbums, preview.AppendAlbums...)
	prep.Binding.ExpectedBytes = preview.IncomingBytes
	f.mu.Lock()
	f.state = FlowState{
		Kind:        FlowPlanPreview,
		Preparation: prep,
		Plan:        plan,
		Preview:     preview,
	}
	f.mu.Unlock()
	f.notify()
}

// ConfirmPlan rejects execution when called without explicit WriteConfirmation.
// Use ConfirmPlanWithAck from confirmed user actions.
func (f *AddFlow) ConfirmPlan(ctx context.Context) {
	f.ConfirmPlanWithAck(ctx, WriteConfirmation{})
}

// ConfirmPlanWithAck consumes the previewed plan atomically (one-shot, preventing
// double clicks), verifies explicit confirmation and connection binding, and
// delegates execution to Store.AddBound.
func (f *AddFlow) ConfirmPlanWithAck(ctx context.Context, ack WriteConfirmation) {
	f.mu.Lock()
	if f.state.Kind != FlowPlanPreview {
		f.mu.Unlock()
		return
	}
	prep := f.state.Preparation
	plan := f.state.Plan
	preview := f.state.Preview
	// One-shot consume: clear immediately so duplicate confirmations cannot execute twice.
	f.state = FlowState{}
	f.mu.Unlock()

	if !ack.AllConfirmed() {
		f.mu.Lock()
		f.state = FlowState{
			Kind:    FlowError,
			Message: "Please confirm target model, firmware 3.3, power, and backup before copying.",
		}
		f.mu.Unlock()
		f.notify()
		return
	}

	st := f.store.State()
	if !st.SafetyMode.CanAddTrack() {
		f.mu.Lock()
		f.state = FlowState{
			Kind:    FlowError,
			Message: "Read-Only mode is active. Switch to Add-Only after verifying the device to copy songs.",
		}
		f.mu.Unlock()
		f.notify()
		return
	}
	if st.Phase != PhaseReady || st.RescanRequired {
		f.mu.Lock()
		f.state = FlowState{
			Kind:    FlowError,
			Message: "Device session is not ready or requires a rescan. Reconnect and regenerate the preview.",
		}
		f.mu.Unlock()
		f.notify()
		return
	}
	if err := f.store.ValidatePlanBinding(prep.Binding); err != nil {
		f.mu.Lock()
		f.state = FlowState{
			Kind:    FlowError,
			Message: err.Error(),
		}
		f.mu.Unlock()
		f.notify()
		return
	}

	replacing := 0
	for _, step := range plan.Steps {
		if step.Replacing != nil {
			replacing++
		}
	}
	if plan.OverwriteMode == planning.DeleteThenUpload && replacing > 0 {
		if st.SafetyMode != model.SafetyFullManage || !st.FullManageEnable {
			f.mu.Lock()
			f.state = FlowState{
				Kind:    FlowError,
				Message: "Overwrite and delete-first operations are disabled in this release.",
			}
			f.mu.Unlock()
			f.notify()
			return
		}
		f.mu.Lock()
		f.state = FlowState{
			Kind:        FlowConfirmDeleteFirst,
			Preparation: prep,
			Plan:        plan,
			Preview:     preview,
			Message:     deleteFirstMessage(replacing),
		}
		f.mu.Unlock()
		f.notify()
		return
	}

	f.notify()
	f.store.AddBound(ctx, plan, prep, prep.Binding, ack)
}

// ConfirmDeleteFirst acknowledges the delete-first warning and executes the plan
// (only reachable when Full Manage is explicitly enabled in isolated tests).
func (f *AddFlow) ConfirmDeleteFirst(ctx context.Context) {
	f.mu.Lock()
	if f.state.Kind != FlowConfirmDeleteFirst {
		f.mu.Unlock()
		return
	}
	prep := f.state.Preparation
	plan := f.state.Plan
	f.state = FlowState{}
	f.mu.Unlock()
	f.notify()

	f.store.AddBound(ctx, plan, prep, prep.Binding, WriteConfirmation{
		TargetConfirmed:     true,
		Firmware33Confirmed: true,
		BackupConfirmed:     true,
		PowerConfirmed:      true,
	})
}

// Cancel dismisses the active AddFlow dialog without modifying the device.
func (f *AddFlow) Cancel() {
	f.mu.Lock()
	f.state = FlowState{}
	f.mu.Unlock()
	f.notify()
}

func deleteFirstMessage(count int) string {
	word := "songs"
	if count == 1 {
		word = "song"
	}
	return fmt.Sprintf("There isn't enough free space to copy the new versions first. Gogozune will delete the existing copies of %d %s before copying the new ones. If a copy fails, those songs will be missing from your Zune.", count, word)
}
