package mtp

import "testing"

func TestParseMTPZStatusFailureOnEmptyErrorStack(t *testing.T) {
	// Reproduces real-hardware libmtp log where LIBMTP_Get_Errorstack() is empty
	// while LIBMTP_INFO printed the failure to stdout.
	stdout := `Device 0 (VID=045e and PID=0710) is a Microsoft Zune.
MTPZ device detected. Authenticating...
(MTPZ) Setting session initiator info.
(MTPZ) Resetting handshake.
(MTPZ) Sending application certificate message.
(MTPZ) Failure - could not authenticate with device.
`
	verified, failed, reason := ParseMTPZStatus(stdout, "", true, nil)
	if verified {
		t.Fatalf("expected verified=false on MTPZ failure log")
	}
	if !failed {
		t.Fatalf("expected authFailed=true on MTPZ failure log")
	}
	if reason == "" {
		t.Errorf("expected non-empty failure reason")
	}
}

func TestParseMTPZStatusSuccess(t *testing.T) {
	stdout := `MTPZ device detected. Authenticating...
(MTPZ) Successfully authenticated with device.
`
	verified, failed, reason := ParseMTPZStatus(stdout, "", true, nil)
	if !verified || failed || reason != "" {
		t.Fatalf("got verified=%v failed=%v reason=%q, want true/false/\"\"", verified, failed, reason)
	}
}

func TestParseMTPZStatusMissingFile(t *testing.T) {
	stdout := "MTPZ device detected. Authenticating...\n"
	verified, failed, _ := ParseMTPZStatus(stdout, "", false, nil)
	if verified || !failed {
		t.Fatalf("expected verified=false failed=true when ~/.mtpz-data missing")
	}
}

func TestParseMTPZStatusErrorStackFailure(t *testing.T) {
	stdout := "(MTPZ) Successfully authenticated with device.\n"
	verified, failed, _ := ParseMTPZStatus(stdout, "", true, []string{"MTPZ handshake timeout"})
	if verified || !failed {
		t.Fatalf("expected errorstack MTPZ failure to override stdout")
	}
}
