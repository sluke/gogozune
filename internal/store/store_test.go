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
	"gogozune/internal/planning"
	"gogozune/internal/testutil"
	"gogozune/internal/testutil/fakedevice"
)

func baseSnapshot() model.DeviceSnapshot {
	return model.DeviceSnapshot{
		DeviceName: "Mock Zune",
		Identity: model.DeviceIdentity{
			VendorID:        model.ZuneVendorID,
			ProductID:       model.ZuneProductID,
			Manufacturer:    "Microsoft",
			Model:           "Zune",
			FirmwareVersion: "03.30.00039.00-00435",
			MTPZDataPresent: true,
			MTPZVerified:    true,
		},
		Items: []model.MediaItem{
			{ID: 1, Kind: model.MediaKindAudio, Title: "Existing", Artist: "Artist", Album: "Album", TrackNumber: 1, FileSize: 1000, FileName: "01.mp3", Format: model.FormatMP3},
		},
		Albums: []model.AlbumObject{
			{ID: 10, Name: "Album", Artist: "Artist", ItemIDs: []uint32{1}},
		},
		Storage:         model.StorageInfo{CapacityBytes: 30_000_000_000, FreeBytes: 20_000_000_000},
		LibraryComplete: true,
	}
}

func TestStoreStartsReadOnlyAndBlocksWrites(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	st := s.State()
	if st.Phase != PhaseReady || st.SafetyMode != model.SafetyReadOnly {
		t.Fatalf("unexpected initial connected state: phase=%v mode=%v", st.Phase, st.SafetyMode)
	}

	// Write denied in ReadOnly
	if _, ok := s.DeletePlan(model.SelectItems(1)); ok {
		t.Errorf("DeletePlan must be denied in ReadOnly mode")
	}

	dir := t.TempDir()
	mp3 := filepath.Join(dir, "new.mp3")
	if err := testutil.WriteMP3(mp3, testutil.MP3Options{Title: "New", Artist: "A", Album: "B", Seconds: 1}); err != nil {
		t.Fatal(err)
	}

	flow := NewAddFlow(s)
	flow.Start([]string{mp3})
	if flow.State().Kind != FlowPlanPreview {
		t.Fatalf("expected FlowPlanPreview even in ReadOnly, got %v", flow.State().Kind)
	}
	flow.ConfirmPlan(ctx)
	if flow.State().Kind != FlowError {
		t.Fatalf("expected FlowError confirming write in ReadOnly, got %v", flow.State().Kind)
	}
	if len(fake.SentSongs) != 0 {
		t.Fatalf("device should not have received any writes in ReadOnly mode")
	}
}

func TestUnverifiedMTPZBlocksElevation(t *testing.T) {
	ctx := context.Background()
	snap := baseSnapshot()
	snap.Identity.MTPZVerified = false
	fake := fakedevice.NewFakeZuneDevice(snap)
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	if err := s.SetSafetyMode(model.SafetyAddOnly); !errors.Is(err, device.ErrMTPZAuthFailed) {
		t.Fatalf("expected ErrMTPZAuthFailed when elevating unverified session, got %v", err)
	}
}

func TestAddOnlyAddsNewSkipsDuplicatesAndSetsArt(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)
	if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	dupPath := filepath.Join(dir, "dup.mp3")
	newPath := filepath.Join(dir, "new.mp3")
	art := testutil.JPEGBytes(300, 300)
	_ = testutil.WriteMP3(dupPath, testutil.MP3Options{Title: "Existing", Artist: "Artist", Album: "Album", Seconds: 1})
	_ = testutil.WriteMP3(newPath, testutil.MP3Options{Title: "Brand New", Artist: "New Artist", Album: "New Album", ArtworkJPEG: art, Seconds: 1})

	flow := NewAddFlow(s)
	flow.Start([]string{dir})
	fs := flow.State()
	if fs.Kind != FlowPlanPreview {
		t.Fatalf("expected FlowPlanPreview in AddOnly, got %v", fs.Kind)
	}
	if fs.Preview.NewSongs != 1 || fs.Preview.SkippedDuplicates != 1 {
		t.Errorf("unexpected preview: %+v", fs.Preview)
	}

	flow.ConfirmPlanWithAck(ctx, WriteConfirmation{
		TargetConfirmed:     true,
		Firmware33Confirmed: true,
		BackupConfirmed:     true,
		PowerConfirmed:      true,
	})
	sum := s.State().LastSummary
	if sum == nil || len(sum.Succeeded) != 1 || len(sum.Skipped) != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if len(fake.CreatedAlbums) != 1 || len(fake.SetArtCalls) != 1 {
		t.Errorf("expected new album with art, got albums=%d art=%d", len(fake.CreatedAlbums), len(fake.SetArtCalls))
	}
}

func TestUncertainWriteOutcomeRequiresRescan(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	fake.SendSongHook = func(_ local.Song, _ func(model.TransferProgress)) (model.MediaItem, error) {
		return model.MediaItem{}, device.NewError(device.KindLibMTP, "send", "connection reset")
	}

	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)
	if err := s.UnlockFullManage(fullAck()); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	mp3 := filepath.Join(dir, "new.mp3")
	_ = testutil.WriteMP3(mp3, testutil.MP3Options{Title: "Flaky", Artist: "A", Album: "B", Seconds: 1})
	prep := s.PrepareAdd([]string{mp3})
	plan, _ := s.PlanAdd(prep, nil)
	s.Add(ctx, plan, prep)

	sum := s.State().LastSummary
	if sum == nil || len(sum.Uncertain) != 1 || !sum.NeedsAttention() {
		t.Fatalf("expected Uncertain summary needing attention, got %+v", sum)
	}
	if got := s.State().SafetyMode; got != model.SafetyReadOnly {
		t.Fatalf("expected mode dropped to ReadOnly after uncertain outcome, got %v", got)
	}
	if _, ok := s.DeletePlan(model.SelectAlbum(model.AlbumKey{Name: "Album", AlbumArtist: "Artist"})); ok {
		t.Fatalf("DeletePlan must be refused after uncertain write outcome until rescan")
	}
}

func TestDeleteFlowEmptiesAlbumIsolated(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)
	if err := s.UnlockFullManage(fullAck()); err != nil {
		t.Fatal(err)
	}

	// Delete empties album 10 and removes it too (isolated full-manage test)
	dp, ok := s.DeletePlan(model.SelectAlbum(model.AlbumKey{Name: "Album", AlbumArtist: "Artist"}))
	if !ok {
		t.Fatal("expected DeletePlan in isolated FullManage")
	}
	s.Delete(ctx, dp)
	if len(s.State().Snapshot.Items) != 0 || len(s.State().Snapshot.Albums) != 0 {
		t.Errorf("expected items & emptied album removed, got %+v", s.State().Snapshot)
	}
}

func TestExportWithManifestAndArtCache(t *testing.T) {
	ctx := context.Background()
	snap := baseSnapshot()
	fake := fakedevice.NewFakeZuneDevice(snap)
	fake.FileContents[1] = []byte("0123456789")
	fake.Snapshot.Items[0].FileSize = 10
	fake.ArtByAlbum[10] = testutil.JPEGBytes(40, 40)

	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	dest := t.TempDir()
	s.Export(ctx, model.SelectItems(1), dest, ExportOptions{WriteManifest: true})
	if _, err := os.Stat(filepath.Join(dest, "manifest.json")); err != nil {
		t.Fatalf("manifest.json missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, planning.ExportRelativePath(fake.Snapshot.Items[0]))); err != nil {
		t.Fatalf("exported file missing: %v", err)
	}

	// Album art is cached after first read
	art1 := s.AlbumArt(ctx, 10)
	art2 := s.AlbumArt(ctx, 10)
	if len(art1) == 0 || len(art2) == 0 {
		t.Errorf("expected cached album art")
	}
}

func TestStuckDeviceTransitionsPhase(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	fake.ConnectErr = device.NewError(device.KindNotResponding, "connect", "timed out")
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)
	if s.State().Phase != PhaseStuck {
		t.Fatalf("expected PhaseStuck, got %v", s.State().Phase)
	}
}

func TestPlaylistLifecycleAndSafetyGates(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	// ReadOnly blocks creating playlists
	if _, ok := s.CreatePlaylist(ctx, "Road Trip", []uint32{1}); ok {
		t.Fatalf("CreatePlaylist must be blocked in ReadOnly mode")
	}

	// AddOnly blocks creating, editing, and deleting playlists
	if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.CreatePlaylist(ctx, "Road Trip", []uint32{1}); ok {
		t.Fatalf("CreatePlaylist must be blocked in AddOnly mode")
	}

	// FullManage allows create, rename/update, and delete (songs stay untouched!)
	if err := s.UnlockFullManage(fullAck()); err != nil {
		t.Fatal(err)
	}
	pl, ok := s.CreatePlaylist(ctx, "Road Trip", []uint32{1})
	if !ok || pl.ID == 0 {
		t.Fatalf("expected CreatePlaylist success in isolated FullManage mode")
	}
	updated, ok := s.UpdatePlaylist(ctx, model.PlaylistObject{ID: pl.ID, Name: "Night Mix", ItemIDs: []uint32{1}})
	if !ok || updated.Name != "Night Mix" {
		t.Fatalf("expected UpdatePlaylist success, got %+v ok=%v", updated, ok)
	}
	if !s.DeletePlaylist(ctx, updated.ID) {
		t.Fatalf("expected DeletePlaylist success")
	}
	if len(s.State().Snapshot.Playlists) != 0 {
		t.Errorf("expected playlists empty after delete")
	}
	if len(s.State().Snapshot.Items) != 1 {
		t.Errorf("deleting playlist must never remove songs, got %d items", len(s.State().Snapshot.Items))
	}
}

func TestMediaPicturesAndVideosLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	dir := t.TempDir()
	picPath := filepath.Join(dir, "sample.jpg")
	if err := os.WriteFile(picPath, testutil.JPEGBytes(800, 600), 0o644); err != nil {
		t.Fatal(err)
	}
	vidPath := filepath.Join(dir, "clip.wmv")
	vidData := []byte("synthetic-wmv-bytes")
	if err := os.WriteFile(vidPath, vidData, 0o644); err != nil {
		t.Fatal(err)
	}
	txtPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txtPath, []byte("ignore"), 0o644); err != nil {
		t.Fatal(err)
	}

	// ReadOnly blocks adding pictures and videos
	s.AddPictures(ctx, []string{picPath})
	if len(s.State().Snapshot.Pictures) != 0 {
		t.Fatalf("AddPictures must be blocked in ReadOnly mode")
	}
	s.AddVideos(ctx, []string{vidPath})
	if len(s.State().Snapshot.Videos) != 0 {
		t.Fatalf("AddVideos must be blocked in ReadOnly mode")
	}

	// AddOnly also blocks adding pictures and videos (audio tracks only in first release)
	if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
		t.Fatal(err)
	}
	s.AddPictures(ctx, []string{picPath})
	if len(s.State().Snapshot.Pictures) != 0 {
		t.Fatalf("AddPictures must be blocked in AddOnly mode")
	}
	s.AddVideos(ctx, []string{vidPath})
	if len(s.State().Snapshot.Videos) != 0 {
		t.Fatalf("AddVideos must be blocked in AddOnly mode")
	}

	// FullManage allows adding pictures and videos, skipping unsupported formats
	if err := s.UnlockFullManage(fullAck()); err != nil {
		t.Fatal(err)
	}
	s.AddPictures(ctx, []string{picPath, txtPath})
	if len(s.State().Snapshot.Pictures) != 1 {
		t.Fatalf("expected 1 picture after AddPictures, got %d", len(s.State().Snapshot.Pictures))
	}
	sum := s.State().LastSummary
	if sum == nil || len(sum.Succeeded) != 1 || len(sum.Skipped) != 1 {
		t.Fatalf("unexpected AddPictures summary: %+v", sum)
	}
	pic := s.State().Snapshot.Pictures[0]

	s.AddVideos(ctx, []string{vidPath, txtPath})
	if len(s.State().Snapshot.Videos) != 1 {
		t.Fatalf("expected 1 video after AddVideos, got %d", len(s.State().Snapshot.Videos))
	}
	vid := s.State().Snapshot.Videos[0]

	// Re-adding the same video (same filename and size) is skipped without duplicating
	s.AddVideos(ctx, []string{vidPath})
	if len(s.State().Snapshot.Videos) != 1 {
		t.Fatalf("expected duplicate video to be skipped, got %d videos", len(s.State().Snapshot.Videos))
	}
	if sum := s.State().LastSummary; sum == nil || len(sum.Skipped) != 1 || len(sum.Succeeded) != 0 {
		t.Fatalf("expected duplicate video in Skipped, got %+v", sum)
	}

	// Video larger than remaining free space fails cleanly before upload
	bigVidPath := filepath.Join(dir, "huge.wmv")
	if err := os.WriteFile(bigVidPath, make([]byte, 128), 0o644); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.snapshot.Storage.FreeBytes = 32
	s.mu.Unlock()
	s.AddVideos(ctx, []string{bigVidPath})
	if len(s.State().Snapshot.Videos) != 1 {
		t.Fatalf("expected oversized video rejected before upload, got %d videos", len(s.State().Snapshot.Videos))
	}
	if sum := s.State().LastSummary; sum == nil || len(sum.Failed) != 1 {
		t.Fatalf("expected oversized video in Failed, got %+v", sum)
	}
	s.mu.Lock()
	s.snapshot.Storage.FreeBytes = 20_000_000_000
	s.mu.Unlock()

	// Read-only thumbnail bytes and export
	if raw := s.ReadPictureBytes(ctx, pic.ID); len(raw) == 0 {
		t.Errorf("expected non-empty picture bytes from ReadPictureBytes")
	}
	exportDir := t.TempDir()
	s.ExportMediaFile(ctx, vid, exportDir)
	exported, err := os.ReadFile(filepath.Join(exportDir, vid.FileName))
	if err != nil || string(exported) != string(vidData) {
		t.Errorf("exported video mismatch: err=%v len=%d", err, len(exported))
	}

	// Deleting pictures and videos in isolated FullManage does not touch audio
	if !s.DeleteMediaFile(ctx, pic) {
		t.Fatalf("expected DeleteMediaFile success for picture")
	}
	if !s.DeleteMediaFile(ctx, vid) {
		t.Fatalf("expected DeleteMediaFile success for video")
	}
	if len(s.State().Snapshot.Pictures) != 0 || len(s.State().Snapshot.Videos) != 0 {
		t.Errorf("expected pictures and videos empty after delete")
	}
	if len(s.State().Snapshot.Items) != 1 {
		t.Errorf("deleting media files must not affect audio items, got %d", len(s.State().Snapshot.Items))
	}
}

func TestSnapshotCachingAndProgressThrottle(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	// Consecutive State() reads return the same immutable cached Snapshot pointer.
	st1 := s.State()
	st2 := s.State()
	if st1.Snapshot != st2.Snapshot {
		t.Errorf("expected cached immutable Snapshot pointer across unchanged reads")
	}

	// 1000 rapid progress updates are throttled down cleanly instead of flooding notify().
	notifies := 0
	s.SetOnChange(func() { notifies++ })
	s.mu.Lock()
	tok, _ := s.beginOpLocked("Test", 1)
	s.lastProgressFrac = -1
	s.mu.Unlock()
	for i := 0; i <= 1000; i++ {
		s.reportProgressOwned(tok, model.TransferProgress{Sent: uint64(i), Total: 1000})
	}
	if notifies > 120 {
		t.Errorf("expected throttled progress notifications (<=120), got %d", notifies)
	}
	if got := s.State().Activity.Fraction; got != 1 {
		t.Errorf("expected final fraction 1.0, got %v", got)
	}
}
