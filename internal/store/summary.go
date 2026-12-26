package store

import (
	"fmt"
	"strings"
)

// Failure records an operation item that definitively failed.
type Failure struct {
	Name   string
	Reason string
}

// OperationSummary describes the outcome of an add, delete, or save run.
type OperationSummary struct {
	Title     string
	Succeeded []string
	Skipped   []string  // e.g. "notes.txt (not an MP3)"
	Failed    []Failure // failed items in order
	Uncertain []Failure // disconnect/timeout/verification mismatch — must rescan, do not blindly retry
	NotDone   []string  // not attempted due to cancel, unplug, or stuck
}

// Headline summarizes non-zero counts, e.g. "3 done, 1 skipped, 1 uncertain".
func (s OperationSummary) Headline() string {
	parts := []string{fmt.Sprintf("%d done", len(s.Succeeded))}
	if len(s.Skipped) > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", len(s.Skipped)))
	}
	if len(s.Failed) > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", len(s.Failed)))
	}
	if len(s.Uncertain) > 0 {
		parts = append(parts, fmt.Sprintf("%d uncertain", len(s.Uncertain)))
	}
	if len(s.NotDone) > 0 {
		parts = append(parts, fmt.Sprintf("%d not done", len(s.NotDone)))
	}
	return strings.Join(parts, ", ")
}

// Reason returns the first failure or uncertain reason matching name.
func (s OperationSummary) Reason(name string) string {
	for _, f := range s.Failed {
		if f.Name == name {
			return f.Reason
		}
	}
	for _, u := range s.Uncertain {
		if u.Name == name {
			return u.Reason
		}
	}
	return ""
}

// NeedsAttention reports whether the summary should stay visible until dismissed.
func (s OperationSummary) NeedsAttention() bool {
	return len(s.Failed) > 0 || len(s.Uncertain) > 0 || len(s.NotDone) > 0
}

// Activity tracks the single running operation for the progress bar.
type Activity struct {
	Title           string
	FileIndex       int // 1-based
	FileCount       int
	Fraction        float64 // 0..1
	CancelRequested bool
}
