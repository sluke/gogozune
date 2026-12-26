package mtp

import "strings"

const (
	mtpzSuccessMarker = "(MTPZ) Successfully authenticated with device."
	mtpzFailureMarker = "(MTPZ) Failure"
	mtpzDetectedMark  = "MTPZ device detected."
)

// ParseMTPZStatus determines whether libmtp actually completed MTPZ
// authentication. libmtp reports handshake outcomes via LIBMTP_INFO (stdout)
// rather than LIBMTP_Get_Errorstack, and may still return a non-nil device
// handle on failure.
//
// Returns:
//   - verified: true only when libmtp explicitly confirmed success AND ~/.mtpz-data is present
//   - authFailed: true when MTPZ was detected and either failed or did not report success
//   - reason: human-readable failure detail
func ParseMTPZStatus(stdout, stderr string, hasMTPZFile bool, errStack []string) (verified, authFailed bool, reason string) {
	combined := stdout + "\n" + stderr

	for _, msg := range errStack {
		low := strings.ToLower(msg)
		if strings.Contains(low, "mtpz") || strings.Contains(low, "handshake") || strings.Contains(low, "auth") {
			return false, true, strings.TrimSpace(msg)
		}
	}

	if strings.Contains(combined, mtpzFailureMarker) {
		for _, line := range strings.Split(combined, "\n") {
			if strings.Contains(line, mtpzFailureMarker) {
				return false, true, strings.TrimSpace(line)
			}
		}
		return false, true, mtpzFailureMarker
	}

	if strings.Contains(combined, mtpzSuccessMarker) {
		if !hasMTPZFile {
			return false, true, "MTPZ reported success without ~/.mtpz-data"
		}
		return true, false, ""
	}

	if strings.Contains(combined, mtpzDetectedMark) {
		if !hasMTPZFile {
			return false, true, "MTPZ device detected, but ~/.mtpz-data is missing"
		}
		return false, true, "MTPZ device detected, but handshake did not confirm authentication"
	}

	// Non-MTPZ or unknown state: never claim MTPZ verified without explicit proof.
	return false, false, ""
}
