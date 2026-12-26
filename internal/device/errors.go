package device

import (
	"errors"
	"fmt"
	"strings"
)

// Kind classifies device errors for UI presentation and safety decisions.
type Kind int

const (
	KindUnknown Kind = iota
	KindNoDevice
	KindMultipleDevices
	KindNotResponding
	KindMTPZMissing
	KindMTPZAuthFailed
	KindWrongDevice
	KindAlbumListFailed
	KindLibMTP
	KindVerificationFailed
	KindUSBClaimed
	KindOutOfSpace
	KindUnsupportedFirmware
	KindQueueTimeout
	KindPartialLibrary
	KindWriteBlocked
	KindRescanRequired
)

// Error is a structured device error preserving both a classified Kind and
// the raw underlying message for diagnostics.
type Error struct {
	Kind      Kind
	Operation string
	Raw       string
}

func (e *Error) Error() string {
	msg := FriendlyMessage(e)
	if e.Operation != "" {
		return fmt.Sprintf("%s (%s)", msg, e.Operation)
	}
	return msg
}

// Is allows errors.Is matching against sentinel errors.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok {
		return false
	}
	return e.Kind == t.Kind
}

var (
	ErrNoDevice            = &Error{Kind: KindNoDevice}
	ErrMultipleDevices     = &Error{Kind: KindMultipleDevices}
	ErrNotResponding       = &Error{Kind: KindNotResponding}
	ErrMTPZMissing         = &Error{Kind: KindMTPZMissing}
	ErrMTPZAuthFailed      = &Error{Kind: KindMTPZAuthFailed}
	ErrWrongDevice         = &Error{Kind: KindWrongDevice}
	ErrAlbumListFailed     = &Error{Kind: KindAlbumListFailed}
	ErrVerificationFailed  = &Error{Kind: KindVerificationFailed}
	ErrUnsupportedFirmware = &Error{Kind: KindUnsupportedFirmware}
	ErrQueueTimeout        = &Error{Kind: KindQueueTimeout}
	ErrPartialLibrary      = &Error{Kind: KindPartialLibrary}
	ErrWriteBlocked        = &Error{Kind: KindWriteBlocked}
	ErrRescanRequired      = &Error{Kind: KindRescanRequired}
)

// NewError builds a structured Error, classifying raw libmtp messages when Kind is KindLibMTP.
func NewError(kind Kind, op, raw string) *Error {
	if kind == KindLibMTP {
		kind = classifyLibMTP(raw)
	}
	return &Error{Kind: kind, Operation: op, Raw: raw}
}

func classifyLibMTP(raw string) Kind {
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(low, "mtpz") && (strings.Contains(low, "data") || strings.Contains(low, "missing") || strings.Contains(low, "open")):
		return KindMTPZMissing
	case strings.Contains(low, "mtpz") || strings.Contains(low, "handshake") || strings.Contains(low, "authenticat"):
		return KindMTPZAuthFailed
	case strings.Contains(low, "could not claim") || strings.Contains(low, "busy") || strings.Contains(low, "usb_claim_interface"):
		return KindUSBClaimed
	case strings.Contains(low, "storage full") || strings.Contains(low, "no space") || strings.Contains(low, "insufficient"):
		return KindOutOfSpace
	default:
		return KindLibMTP
	}
}

// IsStuck reports whether err indicates the device stopped responding and requires
// quitting the app and soft-resetting the Zune.
func IsStuck(err error) bool {
	var de *Error
	return errors.As(err, &de) && de.Kind == KindNotResponding
}

// IsAuthError reports whether err indicates an MTPZ authentication or missing-key problem.
func IsAuthError(err error) bool {
	var de *Error
	return errors.As(err, &de) && (de.Kind == KindMTPZMissing || de.Kind == KindMTPZAuthFailed)
}

// FriendlyMessage translates structured device errors into clear guidance.
func FriendlyMessage(err error) string {
	if err == nil {
		return ""
	}
	var de *Error
	if !errors.As(err, &de) {
		return err.Error()
	}
	switch de.Kind {
	case KindNoDevice:
		return "No Zune is connected."
	case KindMultipleDevices:
		return "Multiple Zune/MTP candidate devices detected. Unplug other devices and keep only the target Zune 30 connected."
	case KindNotResponding:
		return StuckMessage
	case KindMTPZMissing:
		return "MTPZ authentication file (~/.mtpz-data) is missing or unreadable. Writing is disabled until valid auth data is installed."
	case KindMTPZAuthFailed:
		return "MTPZ authentication failed. Stopping to protect your Zune library."
	case KindWrongDevice:
		return "Connected device does not match Microsoft Zune (045E:0710). Stopping."
	case KindAlbumListFailed:
		return "Failed to read the Zune album list. Stopping writes to avoid creating duplicate album objects."
	case KindUSBClaimed:
		return "USB interface is busy or claimed by another app (e.g. a Chromium-based browser or Zune Manager). Close it and retry."
	case KindOutOfSpace:
		return "The Zune reported insufficient storage space."
	case KindVerificationFailed:
		return "The Zune didn't confirm the change."
	case KindUnsupportedFirmware:
		return "Only stock Zune 3.3 firmware is supported for writing. Staying Read-Only."
	case KindQueueTimeout:
		return "Timed out waiting for the previous device operation to finish."
	case KindPartialLibrary:
		return "Library listing is incomplete. Writing is disabled until a complete rescan succeeds."
	case KindWriteBlocked:
		return "This write operation is disabled in the current release."
	case KindRescanRequired:
		return "A previous write outcome was uncertain. Reconnect and rescan before enabling writes."
	case KindLibMTP:
		if de.Raw != "" {
			return de.Raw
		}
		return "The Zune reported an error."
	default:
		if de.Raw != "" {
			return de.Raw
		}
		return "Unexpected device error."
	}
}

// StuckMessage guides recovery when libmtp stops responding.
const StuckMessage = "Your Zune stopped responding. Quit Gogozune, soft-reset the Zune (hold Back + Up until it restarts), then reopen the app. If a Chromium-based browser is open, close it first — it can interfere with the Zune."
