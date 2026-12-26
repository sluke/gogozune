//go:build !darwin || !cgo

package usb

// Watcher stub compiled when CGO or macOS is disabled.
type Watcher struct{}

func Start(_, _ func()) *Watcher { return &Watcher{} }
func (w *Watcher) Stop()         {}
