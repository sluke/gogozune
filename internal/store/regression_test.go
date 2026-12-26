package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gogozune/internal/device"
	"gogozune/internal/local"
	"gogozune/internal/model"
	"gogozune/internal/testutil"
	"gogozune/internal/testutil/fakedevice"
)

func totalWriteCalls(fake *fakedevice.FakeZuneDevice) int {
	return len(fake.SentSongs) +
		len(fake.CreatedAlbums) +
		len(fake.UpdatedAlbums) +
		len(fake.CreatedPlaylists) +
		len(fake.UpdatedPlaylists) +
		len(fake.SetArtCalls) +
		len(fake.DeletedIDs)
}

// A1: In Add-Only mode, CreatePlaylist must be rejected with zero device writes.
func TestRegressionA1_AddOnlyRejectsCreatePlaylist(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
		t.Fatalf("SetSafetyMode(AddOnly) failed: %v", err)
	}
	if _, ok := s.CreatePlaylist(ctx, "Unauthorized Playlist", []uint32{1}); ok {
		t.Fatalf("expected CreatePlaylist to be rejected in Add-Only mode")
	}
	if got := totalWriteCalls(fake); got != 0 {
		t.Fatalf("expected 0 device write calls, got %d (ops=%v)", got, fake.Operations)
	}
}

// A2: Non-3.3 firmware must block elevation to Add-Only even when MTPZ is verified.
func TestRegressionA2_Non33FirmwareBlocksElevation(t *testing.T) {
	ctx := context.Background()
	snap := baseSnapshot()
	snap.Identity.FirmwareVersion = "02.00.00000.00-00000"
	fake := fakedevice.NewFakeZuneDevice(snap)
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	err := s.SetSafetyMode(model.SafetyAddOnly)
	if !errors.Is(err, device.ErrUnsupportedFirmware) {
		t.Fatalf("expected ErrUnsupportedFirmware, got %v", err)
	}
	if got := s.State().SafetyMode; got != model.SafetyReadOnly {
		t.Fatalf("expected mode to remain ReadOnly, got %v", got)
	}
}

// A3: A preview generated on device A must be invalidated after detach and attach of device B.
func TestRegressionA3_OldPreviewInvalidatedAcrossReconnect(t *testing.T) {
	ctx := context.Background()
	fakeA := fakedevice.NewFakeZuneDevice(baseSnapshot())
	snapB := baseSnapshot()
	snapB.DeviceName = "Mock Zune B"
	fakeB := fakedevice.NewFakeZuneDevice(snapB)

	useB := false
	s := New(func() device.ReadOnlyClient {
		if useB {
			return fakeB
		}
		return fakeA
	})
	s.DeviceAttached(ctx)

	dir := t.TempDir()
	mp3 := filepath.Join(dir, "new.mp3")
	if err := testutil.WriteMP3(mp3, testutil.MP3Options{Title: "Cross Conn", Artist: "A", Album: "B", Seconds: 1}); err != nil {
		t.Fatal(err)
	}

	flow := NewAddFlow(s)
	flow.Start([]string{mp3})
	if flow.State().Kind != FlowPlanPreview {
		t.Fatalf("expected FlowPlanPreview on device A, got %v", flow.State().Kind)
	}

	// Unplug A and attach B.
	s.DeviceDetached()
	useB = true
	s.DeviceAttached(ctx)
	if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
		t.Fatalf("SetSafetyMode(AddOnly) on B failed: %v", err)
	}

	flow.ConfirmPlanWithAck(ctx, WriteConfirmation{
		TargetConfirmed:     true,
		Firmware33Confirmed: true,
		BackupConfirmed:     true,
		PowerConfirmed:      true,
	})
	if got := len(fakeB.SentSongs); got != 0 {
		t.Fatalf("device B must receive 0 songs from stale preview, got %d", got)
	}
	if got := flow.State().Kind; got != FlowError {
		t.Fatalf("expected stale confirmation to return FlowError, got %v", got)
	}
}

// B1: An uncertain write result must immediately stop the batch and revoke write permission.
func TestRegressionB1_UncertainWriteAbortsBatchAndRevokesWrite(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	sendCalls := 0
	fake.SendSongHook = func(_ local.Song, _ func(model.TransferProgress)) (model.MediaItem, error) {
		sendCalls++
		return model.MediaItem{}, device.NewError(device.KindLibMTP, "send", "connection reset")
	}

	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)
	if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	mp31 := filepath.Join(dir, "01.mp3")
	mp32 := filepath.Join(dir, "02.mp3")
	if err := testutil.WriteMP3(mp31, testutil.MP3Options{Title: "Track One", Artist: "A", Album: "B", Track: "1", Seconds: 1}); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteMP3(mp32, testutil.MP3Options{Title: "Track Two", Artist: "A", Album: "B", Track: "2", Seconds: 1}); err != nil {
		t.Fatal(err)
	}

	prep := s.PrepareAdd([]string{mp31, mp32})
	plan, err := s.PlanAdd(prep, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Add(ctx, plan, prep)

	if sendCalls != 1 {
		t.Fatalf("expected exactly 1 SendSong call before abort, got %d", sendCalls)
	}
	sum := s.State().LastSummary
	if sum == nil || len(sum.Uncertain) != 1 || len(sum.NotDone) != 1 {
		t.Fatalf("expected 1 uncertain and 1 not done, got %+v", sum)
	}
	if got := s.State().SafetyMode; got != model.SafetyReadOnly {
		t.Fatalf("expected write mode revoked to ReadOnly after uncertain outcome, got %v", got)
	}
	if err := s.SetSafetyMode(model.SafetyAddOnly); err == nil {
		t.Fatalf("expected re-enabling AddOnly to be blocked until rescan")
	}
}

// C1: Partial backup failure must not write a formal manifest.json.
func TestRegressionC1_PartialExportOmitsFormalManifest(t *testing.T) {
	ctx := context.Background()
	snap := baseSnapshot()
	snap.Items = append(snap.Items, model.MediaItem{
		ID: 2, Kind: model.MediaKindAudio, Title: "Second", Artist: "Artist", Album: "Album",
		TrackNumber: 2, FileSize: 10, FileName: "02.mp3", Format: model.FormatMP3,
	})
	snap.Items[0].FileSize = 10
	snap.Albums[0].ItemIDs = []uint32{1, 2}

	fake := fakedevice.NewFakeZuneDevice(snap)
	fake.FileContents[1] = []byte("0123456789")
	fake.DownloadHook = func(id uint32, destPath string, _ func(model.TransferProgress)) error {
		if id == 2 {
			return device.NewError(device.KindLibMTP, "download", "read failed")
		}
		return os.WriteFile(destPath, []byte("0123456789"), 0o644)
	}

	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	dest := t.TempDir()
	s.Export(ctx, model.SelectItems(1, 2), dest, ExportOptions{WriteManifest: true})

	sum := s.State().LastSummary
	if sum == nil || len(sum.Succeeded) != 1 || len(sum.Failed) != 1 {
		t.Fatalf("expected 1 succeeded and 1 failed, got %+v", sum)
	}
	if _, err := os.Stat(filepath.Join(dest, "manifest.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("formal manifest.json must not exist after incomplete export, stat err=%v", err)
	}
}

// D1: Failed connect must release the client exactly once, and PrepareToQuit must not double-release.
func TestRegressionD1_FailedConnectReleasesClientOnce(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	fake.ConnectErr = device.NewError(device.KindLibMTP, "connect", "scan failed")

	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	if fake.DisconnectCalls != 1 {
		t.Fatalf("expected failed client released once after connect error, got %d", fake.DisconnectCalls)
	}
	s.PrepareToQuit(ctx)
	if fake.DisconnectCalls != 1 {
		t.Fatalf("expected PrepareToQuit not to double-release failed client, got %d", fake.DisconnectCalls)
	}
}
