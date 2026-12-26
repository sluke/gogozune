package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"

	"gogozune/internal/device"
	"gogozune/internal/local"
	"gogozune/internal/model"
	"gogozune/internal/planning"
	"gogozune/internal/testutil"
	"gogozune/internal/testutil/fakedevice"
)

func fullAck() WriteConfirmation {
	return WriteConfirmation{
		TargetConfirmed:     true,
		Firmware33Confirmed: true,
		BackupConfirmed:     true,
		PowerConfirmed:      true,
	}
}

func TestSafetyEdgeCases_A(t *testing.T) {
	ctx := context.Background()

	t.Run("unknown_model_blocks_elevation", func(t *testing.T) {
		snap := baseSnapshot()
		snap.Identity.Model = "Unknown Player"
		fake := fakedevice.NewFakeZuneDevice(snap)
		s := New(func() device.ReadOnlyClient { return fake })
		s.DeviceAttached(ctx)
		if err := s.SetSafetyMode(model.SafetyAddOnly); !errors.Is(err, device.ErrWrongDevice) {
			t.Fatalf("expected ErrWrongDevice, got %v", err)
		}
	})

	t.Run("incomplete_library_blocks_elevation", func(t *testing.T) {
		snap := baseSnapshot()
		snap.LibraryComplete = false
		fake := fakedevice.NewFakeZuneDevice(snap)
		s := New(func() device.ReadOnlyClient { return fake })
		s.DeviceAttached(ctx)
		if err := s.SetSafetyMode(model.SafetyAddOnly); !errors.Is(err, device.ErrPartialLibrary) {
			t.Fatalf("expected ErrPartialLibrary, got %v", err)
		}
	})

	t.Run("full_manage_blocked_in_production_default", func(t *testing.T) {
		fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
		s := New(func() device.ReadOnlyClient { return fake })
		s.DeviceAttached(ctx)
		if err := s.SetSafetyMode(model.SafetyFullManage); !errors.Is(err, device.ErrWriteBlocked) {
			t.Fatalf("expected ErrWriteBlocked for FullManage in production default, got %v", err)
		}
	})

	t.Run("insufficient_space_rejected_with_zero_writes", func(t *testing.T) {
		snap := baseSnapshot()
		snap.Storage.FreeBytes = planning.SpaceMarginBytes // exactly 10 MiB margin -> no room for new file
		fake := fakedevice.NewFakeZuneDevice(snap)
		s := New(func() device.ReadOnlyClient { return fake })
		s.DeviceAttached(ctx)
		if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		mp3 := filepath.Join(dir, "space.mp3")
		if err := testutil.WriteMP3(mp3, testutil.MP3Options{Title: "Too Big", Artist: "A", Album: "B", Seconds: 1}); err != nil {
			t.Fatal(err)
		}
		flow := NewAddFlow(s)
		flow.Start([]string{mp3})
		if flow.State().Kind != FlowError {
			t.Fatalf("expected FlowError on insufficient space, got %v", flow.State().Kind)
		}
		if got := totalWriteCalls(fake); got != 0 {
			t.Fatalf("expected 0 writes on insufficient space, got %d", got)
		}
	})

	t.Run("unconfirmed_and_double_click_confirm", func(t *testing.T) {
		fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
		s := New(func() device.ReadOnlyClient { return fake })
		s.DeviceAttached(ctx)
		if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		mp3 := filepath.Join(dir, "once.mp3")
		if err := testutil.WriteMP3(mp3, testutil.MP3Options{Title: "Once", Artist: "A", Album: "B", Seconds: 1}); err != nil {
			t.Fatal(err)
		}
		flow := NewAddFlow(s)
		flow.Start([]string{mp3})

		// Unconfirmed call must write nothing.
		flow.ConfirmPlan(ctx)
		if len(fake.SentSongs) != 0 {
			t.Fatalf("expected 0 songs for unconfirmed plan, got %d", len(fake.SentSongs))
		}

		// Re-preview and confirm twice (simulating double-click) -> only 1 send!
		flow.Start([]string{mp3})
		flow.ConfirmPlanWithAck(ctx, fullAck())
		flow.ConfirmPlanWithAck(ctx, fullAck())
		if len(fake.SentSongs) != 1 {
			t.Fatalf("expected exactly 1 song sent on double-click confirm, got %d", len(fake.SentSongs))
		}
	})

	t.Run("source_file_modified_after_preview_rejected", func(t *testing.T) {
		fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
		s := New(func() device.ReadOnlyClient { return fake })
		s.DeviceAttached(ctx)
		if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		mp3 := filepath.Join(dir, "mut.mp3")
		if err := testutil.WriteMP3(mp3, testutil.MP3Options{Title: "Mut", Artist: "A", Album: "B", Seconds: 1}); err != nil {
			t.Fatal(err)
		}
		flow := NewAddFlow(s)
		flow.Start([]string{mp3})
		// Modify file on disk after preview.
		if err := testutil.WriteMP3(mp3, testutil.MP3Options{Title: "Mut Changed", Artist: "A", Album: "B", Seconds: 2}); err != nil {
			t.Fatal(err)
		}
		flow.ConfirmPlanWithAck(ctx, fullAck())
		if len(fake.SentSongs) != 0 {
			t.Fatalf("expected 0 songs sent when source changed after preview, got %d", len(fake.SentSongs))
		}
		sum := s.State().LastSummary
		if sum == nil || len(sum.Failed) != 1 {
			t.Fatalf("expected 1 failed item for modified file, got %+v", sum)
		}
	})
}

func TestStaleCallbacksDoNotPolluteNewSession_B(t *testing.T) {
	ctx := context.Background()
	fakeA := fakedevice.NewFakeZuneDevice(baseSnapshot())
	snapB := baseSnapshot()
	snapB.DeviceName = "Device B"
	fakeB := fakedevice.NewFakeZuneDevice(snapB)

	useB := false
	s := New(func() device.ReadOnlyClient {
		if useB {
			return fakeB
		}
		return fakeA
	})
	s.DeviceAttached(ctx)
	if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
		t.Fatal(err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	fakeA.SendSongHook = func(song local.Song, _ func(model.TransferProgress)) (model.MediaItem, error) {
		close(entered)
		<-release
		return model.MediaItem{ID: 999, Title: song.Title, Artist: song.Artist, Album: song.Album, Format: model.FormatMP3}, nil
	}

	dir := t.TempDir()
	mp3 := filepath.Join(dir, "slow.mp3")
	if err := testutil.WriteMP3(mp3, testutil.MP3Options{Title: "Slow", Artist: "A", Album: "B", Seconds: 1}); err != nil {
		t.Fatal(err)
	}
	prep := s.PrepareAdd([]string{mp3})
	plan, err := s.PlanAdd(prep, nil)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Add(ctx, plan, prep)
	}()

	<-entered
	s.DeviceDetached()
	useB = true
	s.DeviceAttached(ctx)
	bItemsBefore := len(s.State().Snapshot.Items)
	close(release)
	<-done

	if got := len(s.State().Snapshot.Items); got != bItemsBefore {
		t.Fatalf("stale callback polluted Device B snapshot: got %d items, want %d", got, bItemsBefore)
	}
	if s.State().LastSummary != nil {
		t.Fatalf("stale callback polluted Device B summary: %+v", s.State().LastSummary)
	}
	if len(s.StaleOutcomes()) == 0 {
		t.Fatalf("expected stale outcome recorded separately")
	}
}

func TestAudioUploadedAlbumFailedDoesNotResendAndReconciles_B(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	sendCalls := 0
	fake.SendSongHook = func(song local.Song, _ func(model.TransferProgress)) (model.MediaItem, error) {
		sendCalls++
		it := model.MediaItem{ID: 777, Title: song.Title, Artist: song.Artist, Album: song.Album, Format: model.FormatMP3}
		fake.Snapshot.Items = append(fake.Snapshot.Items, it)
		return it, nil
	}
	fake.CreateAlbumHook = func(_, _ string, _ []uint32) (model.AlbumObject, error) {
		return model.AlbumObject{}, device.NewError(device.KindLibMTP, "create album", "album rejected")
	}

	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)
	if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	mp3 := filepath.Join(dir, "partial.mp3")
	if err := testutil.WriteMP3(mp3, testutil.MP3Options{Title: "Audio OK", Artist: "Art", Album: "NewAlb", Seconds: 1}); err != nil {
		t.Fatal(err)
	}
	prep := s.PrepareAdd([]string{mp3})
	plan, _ := s.PlanAdd(prep, nil)
	s.Add(ctx, plan, prep)

	if sendCalls != 1 {
		t.Fatalf("expected audio sent only once, got %d", sendCalls)
	}
	if !s.State().RescanRequired || s.State().SafetyMode != model.SafetyReadOnly {
		t.Fatalf("expected rescan required & ReadOnly after album attach failure")
	}

	// Reconnect & reconcile without auto-resending.
	s.Reconnect(ctx)
	recs := s.ReconcilePending()
	if len(recs) != 1 || recs[0].Status != ReconcilePresent || recs[0].FoundItemID != 777 || recs[0].AlbumLinked {
		t.Fatalf("unexpected reconcile result: %+v", recs)
	}
	if sendCalls != 1 {
		t.Fatalf("reconcile must never resend audio, sendCalls=%d", sendCalls)
	}
}

func TestBackupEdgeCases_C(t *testing.T) {
	ctx := context.Background()

	t.Run("non_empty_dir_and_unicode_conflict_and_existing_manifest", func(t *testing.T) {
		nonEmpty := t.TempDir()
		_ = os.WriteFile(filepath.Join(nonEmpty, "existing.txt"), []byte("x"), 0o644)
		fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
		res := ExportItems(ctx, fake, "Z", fake.Snapshot.Items, nonEmpty, ExportOptions{WriteManifest: true, FullBackup: true}, nil)
		if !res.Incomplete || res.ManifestWrote {
			t.Fatalf("expected incomplete backup on non-empty dir: %+v", res)
		}

		// Unicode NFC vs NFD collision
		items := []model.MediaItem{
			{ID: 1, Artist: norm.NFC.String("Café"), Album: "A", Title: "Song", Format: model.FormatMP3, FileName: "1.mp3"},
			{ID: 2, Artist: norm.NFD.String("Café"), Album: "A", Title: "Song", Format: model.FormatMP3, FileName: "2.mp3"},
		}
		if conflicts := planning.DetectExportConflicts(items); len(conflicts) != 1 {
			t.Fatalf("expected NFC/NFD collision detected, got %+v", conflicts)
		}

		// Existing manifest protection
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("old"), 0o644)
		if err := planning.WriteBackupManifest(dir, "Z", nil); !errors.Is(err, planning.ErrManifestExists) {
			t.Fatalf("expected ErrManifestExists, got %v", err)
		}
	})

	t.Run("short_write_and_tampered_file_detection", func(t *testing.T) {
		snap := baseSnapshot()
		snap.Items[0].FileSize = 10
		fake := fakedevice.NewFakeZuneDevice(snap)
		fake.DownloadHook = func(_ uint32, destPath string, _ func(model.TransferProgress)) error {
			return os.WriteFile(destPath, []byte("short"), 0o644)
		}
		dir := t.TempDir()
		res := ExportItems(ctx, fake, "Z", snap.Items, dir, ExportOptions{WriteManifest: true, FullBackup: true}, nil)
		if !res.Incomplete || res.ManifestWrote {
			t.Fatalf("expected short write to fail backup without manifest: %+v", res)
		}
		var files []string
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				files = append(files, p)
			}
			return nil
		})
		if len(files) != 0 {
			t.Fatalf("expected zero leftover files/temps on short write, got %v", files)
		}

		// Successful backup -> verify modified file is caught.
		fake.DownloadHook = nil
		fake.FileContents[1] = []byte("0123456789")
		okDir := t.TempDir()
		okRes := ExportItems(ctx, fake, "Z", snap.Items, okDir, ExportOptions{WriteManifest: true, FullBackup: true}, nil)
		if okRes.Incomplete || !okRes.ManifestWrote {
			t.Fatalf("expected clean backup success: %+v", okRes)
		}
		raw, err := os.ReadFile(filepath.Join(okDir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var m planning.BackupManifest
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		if err := planning.VerifyBackupFiles(okDir, m); err != nil {
			t.Fatalf("expected clean manifest verify, got %v", err)
		}
		target := filepath.Join(okDir, m.Entries[0].RelativePath)
		_ = os.WriteFile(target, []byte("012345678X"), 0o644)
		if err := planning.VerifyBackupFiles(okDir, m); err == nil {
			t.Fatalf("expected VerifyBackupFiles to detect tampered file")
		}
	})
}

func TestHundredFailedConnectsReleaseAllClientsAndSerialize_D(t *testing.T) {
	ctx := context.Background()
	var created, released, active, peak atomic.Int64

	s := New(func() device.ReadOnlyClient {
		created.Add(1)
		f := fakedevice.NewFakeZuneDevice(baseSnapshot())
		f.ConnectHook = func(_ func(model.ConnectProgress)) error {
			cur := active.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			time.Sleep(100 * time.Microsecond)
			active.Add(-1)
			return device.NewError(device.KindLibMTP, "connect", "fail")
		}
		return &countingClient{FakeZuneDevice: f, onDisconnect: func() { released.Add(1) }}
	})

	for i := 0; i < 100; i++ {
		s.DeviceAttached(ctx)
	}
	if created.Load() != 100 || released.Load() != 100 {
		t.Fatalf("expected 100 creates and 100 releases, got created=%d released=%d", created.Load(), released.Load())
	}
	if peak.Load() != 1 {
		t.Fatalf("expected peak concurrent connects == 1, got %d", peak.Load())
	}
}

type countingClient struct {
	*fakedevice.FakeZuneDevice
	onDisconnect func()
}

func (c *countingClient) Disconnect(ctx context.Context) error {
	c.onDisconnect()
	return c.FakeZuneDevice.Disconnect(ctx)
}
