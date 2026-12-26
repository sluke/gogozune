package ui

import (
	"context"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gogozune/internal/device"
	"gogozune/internal/model"
	"gogozune/internal/store"
	"gogozune/internal/testutil"
	"gogozune/internal/testutil/fakedevice"
)

func sampleUISnapshot() model.DeviceSnapshot {
	return model.DeviceSnapshot{
		DeviceName: "Lab Zune",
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
			{ID: 1, Kind: model.MediaKindAudio, Title: "Starlight", Artist: "Muse", Album: "Black Holes", Genre: "Alt Rock", TrackNumber: 1, DurationMs: 240000, FileSize: 4_200_000, Format: model.FormatMP3},
			{ID: 2, Kind: model.MediaKindAudio, Title: "Supermassive Black Hole", Artist: "Muse", Album: "Black Holes", Genre: "Alt Rock", TrackNumber: 3, DurationMs: 209000, FileSize: 3_800_000, Format: model.FormatMP3},
			{ID: 3, Kind: model.MediaKindAudio, Title: "Daylight", Artist: "Coldplay", Album: "Rush of Blood", Genre: "Britpop", TrackNumber: 2, DurationMs: 300000, FileSize: 5_100_000, Format: model.FormatM4A},
			{ID: 4, Kind: model.MediaKindAudio, Title: "Clocks", Artist: "Coldplay", Album: "Rush of Blood", Genre: "Britpop", TrackNumber: 5, DurationMs: 307000, FileSize: 5_300_000, Format: model.FormatMP3},
		},
		Albums: []model.AlbumObject{
			{ID: 10, Name: "Black Holes", Artist: "Muse", ItemIDs: []uint32{1, 2}},
			{ID: 11, Name: "Rush of Blood", Artist: "Coldplay", ItemIDs: []uint32{3, 4}},
		},
		Playlists: []model.PlaylistObject{
			{ID: 200, Name: "Night Drive", ItemIDs: []uint32{4, 1}},
		},
		Pictures: []model.MediaFile{
			{ID: 300, Kind: model.MediaKindPicture, FileName: "sunset.jpg", Format: model.FormatJPEG, FileSize: 184_320},
			{ID: 301, Kind: model.MediaKindPicture, FileName: "cityline.jpg", Format: model.FormatJPEG, FileSize: 142_800},
		},
		Videos: []model.MediaFile{
			{ID: 400, Kind: model.MediaKindVideo, FileName: "demo_clip.wmv", Format: model.FormatWMV, FileSize: 4_850_000},
		},
		Storage:         model.StorageInfo{CapacityBytes: 30_000_000_000, FreeBytes: 22_500_000_000},
		LibraryComplete: true,
	}
}

func newTestUI(t *testing.T, dark bool) (*fakedevice.FakeZuneDevice, *store.Store, *store.AddFlow, *Controller, *ui.Tester) {
	t.Helper()
	fake := fakedevice.NewFakeZuneDevice(sampleUISnapshot())
	fake.ArtByAlbum[10] = testutil.JPEGColorBytes(240, 240, color.RGBA{R: 18, G: 130, B: 185, A: 255})
	fake.ArtByAlbum[11] = testutil.JPEGColorBytes(240, 240, color.RGBA{R: 195, G: 55, B: 115, A: 255})
	fake.FileContents[300] = testutil.JPEGColorBytes(320, 240, color.RGBA{R: 230, G: 115, B: 60, A: 255})
	fake.FileContents[301] = testutil.JPEGColorBytes(320, 240, color.RGBA{R: 40, G: 155, B: 175, A: 255})

	s := store.New(func() device.ReadOnlyClient { return fake })
	f := store.NewAddFlow(s)
	ctrl := NewController(context.Background(), s, f)
	tt := ui.NewTesterWith(RootView(ctrl), 1060, 680, ui.TesterOptions{Dark: dark})
	t.Cleanup(tt.Close)
	return fake, s, f, ctrl, tt
}

func dumpShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	shotsDir := os.Getenv("GOGOZUNE_UI_SHOTS")
	if shotsDir == "" {
		return
	}
	_ = os.MkdirAll(shotsDir, 0o755)
	file, err := os.Create(filepath.Join(shotsDir, name))
	if err != nil {
		t.Logf("shot create failed: %v", err)
		return
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Logf("shot encode failed: %v", err)
	}
}

func TestUIConnectionAndSafetyModePopover(t *testing.T) {
	fake, s, _, _, tt := newTestUI(t, false)

	if !tt.HasText("Connect your Zune") {
		t.Fatalf("expected waiting screen, texts=%q", tt.Texts())
	}
	tt.Advance(200 * time.Millisecond)
	dumpShot(t, tt, "v2-01-waiting-light.png")

	s.DeviceAttached(context.Background())
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("Lab Zune") || !tt.HasText("Read-Only") || !tt.HasText("Starlight") || !tt.HasText("4 songs") {
		t.Fatalf("expected ready browser content, texts=%q", tt.Texts())
	}
	dumpShot(t, tt, "v2-03-artists-light.png")

	// Safety mode popover offers Read-Only, Add-Only, and confirmation-gated Full Manage.
	if err := tt.Click("Safety Mode"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(150 * time.Millisecond)
	if !tt.HasText("Add-Only") || !tt.HasText("Full Manage") {
		t.Fatalf("expected Add-Only and Full Manage options in Safety Mode popover, texts=%q", tt.Texts())
	}
	if err := tt.Click("Full Manage"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(150 * time.Millisecond)
	if !tt.HasText("Enable Full Manage Mode") {
		t.Fatalf("clicking Full Manage must open confirmation dialog, texts=%q", tt.Texts())
	}
	if s.State().SafetyMode != model.SafetyReadOnly || s.State().FullManageEnable {
		t.Fatalf("Full Manage must not activate before confirming dialog")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(150 * time.Millisecond)
	if len(fake.SentSongs) != 0 || len(fake.CreatedPlaylists) != 0 || len(fake.DeletedIDs) != 0 {
		t.Fatalf("unexpected device writes while browsing")
	}
}

func TestUIFullManageUnlockAndEditors(t *testing.T) {
	fake, s, _, ctrl, tt := newTestUI(t, false)
	s.DeviceAttached(context.Background())
	tt.Frame()
	tt.Advance(200 * time.Millisecond)

	// Unlock Full Manage through the confirmation dialog.
	if err := tt.Click("Safety Mode"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(120 * time.Millisecond)
	if err := tt.Click("Full Manage"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(120 * time.Millisecond)
	ctrl.fullManageAck.Set(true)
	tt.Advance(80 * time.Millisecond)
	if err := tt.Click("Enable Full Manage"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(150 * time.Millisecond)
	if s.State().SafetyMode != model.SafetyFullManage || !s.State().FullManageEnable {
		t.Fatalf("expected Full Manage active after confirmation, got mode=%v enabled=%v", s.State().SafetyMode, s.State().FullManageEnable)
	}

	// Playlists edit controls are now visible.
	if err := tt.Click("Playlists"); err != nil {
		t.Fatal(err)
	}
	ctrl.playlistSel.Set(200)
	tt.Advance(3500 * time.Millisecond)
	if !tt.HasText("Add Tracks…") || !tt.HasText("Rename…") || !tt.HasText("Delete…") {
		t.Fatalf("expected playlist edit buttons in Full Manage mode, texts=%q", tt.Texts())
	}
	dumpShot(t, tt, "playlists-full-manage-light.png")

	// Track edit dialog saves changes to device.
	ctrl.openEditTracks([]uint32{1})
	tt.Advance(350 * time.Millisecond)
	if !tt.HasText("Edit Track Info") {
		t.Fatalf("expected Edit Track Info dialog, texts=%q", tt.Texts())
	}
	dumpShot(t, tt, "edit-track-info-light.png")
	ctrl.trackEditTitle.Set("Starlight (Edited)")
	tt.Advance(80 * time.Millisecond)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if got, _ := s.State().Index.Item(1); got.Title != "Starlight (Edited)" {
		t.Fatalf("expected updated track title, got %q", got.Title)
	}
	if len(fake.UpdatedTracks) != 1 {
		t.Fatalf("expected 1 UpdateTrackMetadata call, got %d", len(fake.UpdatedTracks))
	}

	// Album edit dialog renames album while keeping tracks intact.
	ctrl.openEditAlbum(model.AlbumEntry{
		Key:           model.AlbumKey{Name: "Black Holes", AlbumArtist: "Muse"},
		AlbumObjectID: ptrUint32(10),
		ItemIDs:       []uint32{1, 2},
	})
	tt.Advance(120 * time.Millisecond)
	if !tt.HasText("Edit Album") {
		t.Fatalf("expected Edit Album dialog, texts=%q", tt.Texts())
	}
	ctrl.albumEditName.Set("Black Holes (Deluxe)")
	tt.Advance(80 * time.Millisecond)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if len(fake.UpdatedAlbums) != 1 || fake.UpdatedAlbums[0].Name != "Black Holes (Deluxe)" || len(fake.UpdatedAlbums[0].ItemIDs) != 2 {
		t.Fatalf("unexpected UpdatedAlbums: %+v", fake.UpdatedAlbums)
	}
}

func ptrUint32(v uint32) *uint32 { return &v }

func TestUIBrowsingNavigationAndSearch(t *testing.T) {
	fake, s, _, ctrl, tt := newTestUI(t, false)
	s.DeviceAttached(context.Background())
	tt.Frame()
	tt.Advance(200 * time.Millisecond)

	// Switch to Grid view (Dark) and back to List (Light).
	tt.SetDark(true)
	if err := tt.Click("Grid"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("Black Holes") || !tt.HasText("Rush of Blood") {
		t.Errorf("expected album grid cards, texts=%q", tt.Texts())
	}
	dumpShot(t, tt, "v2-04-grid-dark.png")
	if err := tt.Click("List"); err != nil {
		t.Fatal(err)
	}
	tt.SetDark(false)
	tt.Advance(200 * time.Millisecond)

	// Genres view
	if err := tt.Click("Genres"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("Alt Rock") || !tt.HasText("Britpop") {
		t.Errorf("expected genres list, texts=%q", tt.Texts())
	}
	dumpShot(t, tt, "v2-05-genres-light.png")

	// Playlists view (read-only in first release — edit/delete buttons hidden even in Add-Only).
	if err := tt.Click("Playlists"); err != nil {
		t.Fatal(err)
	}
	ctrl.playlistSel.Set(200)
	_ = s.SetSafetyMode(model.SafetyAddOnly)
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("Night Drive") || !tt.HasText("Clocks") || !tt.HasText("Starlight") {
		t.Errorf("expected playlist tracks, texts=%q", tt.Texts())
	}
	if tt.HasText("Add Tracks…") || tt.HasText("Rename…") || tt.HasText("Delete…") {
		t.Errorf("playlist edit/delete buttons must be hidden in Add-Only mode")
	}

	// Photos and Videos stay browse-only.
	_ = s.SetSafetyMode(model.SafetyReadOnly)
	if err := tt.Click("Photos"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("sunset.jpg") || !tt.HasText("cityline.jpg") {
		t.Errorf("expected Photos grid items, texts=%q", tt.Texts())
	}
	dumpShot(t, tt, "photos-light.png")
	if err := tt.Click("Videos"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("demo_clip.wmv") {
		t.Errorf("expected Videos table item, texts=%q", tt.Texts())
	}
	dumpShot(t, tt, "videos-light.png")

	// Artists, sidebar toggle, and search.
	if err := tt.Click("Artists"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if err := tt.Click("Hide sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("Show sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Focus("Search library"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Star")
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("1 song") || !tt.HasText("Starlight") {
		t.Errorf("expected filtered 1 song, texts=%q", tt.Texts())
	}
	if len(fake.SentSongs) != 0 || len(fake.DeletedIDs) != 0 {
		t.Fatalf("browsing/search must trigger zero device writes")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestUIPlanPreviewAndCancelZeroWrites(t *testing.T) {
	fake, s, f, _, tt := newTestUI(t, false)
	s.DeviceAttached(context.Background())
	tt.Frame()
	tt.Advance(200 * time.Millisecond)

	dir := t.TempDir()
	mp3 := filepath.Join(dir, "preview.mp3")
	if err := testutil.WriteMP3(mp3, testutil.MP3Options{Title: "Preview Track", Artist: "Test", Album: "Test Alb", Seconds: 1}); err != nil {
		t.Fatal(err)
	}
	f.Start([]string{mp3})
	tt.Advance(500 * time.Millisecond)
	if !tt.HasText("Sync Plan Preview") || !tt.HasText("Read-Only preview only") {
		t.Fatalf("expected Read-Only Sync Plan Preview dialog, texts=%q", tt.Texts())
	}
	dumpShot(t, tt, "v2-09-plan-preview-light.png")

	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if len(fake.SentSongs) != 0 || len(fake.CreatedAlbums) != 0 {
		t.Fatalf("closing Read-Only preview must trigger zero device writes")
	}
}
