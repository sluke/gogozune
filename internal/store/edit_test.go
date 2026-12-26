package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/unicode/norm"

	"gogozune/internal/device"
	"gogozune/internal/model"
	"gogozune/internal/testutil"
	"gogozune/internal/testutil/fakedevice"
)

func strPtr(s string) *string { return &s }
func intPtr(n int) *int       { return &n }

func TestUnlockFullManageRequiresConfirmationAndResetsOnDetach(t *testing.T) {
	ctx := context.Background()
	fake := fakedevice.NewFakeZuneDevice(baseSnapshot())
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	if err := s.UnlockFullManage(WriteConfirmation{}); err == nil {
		t.Fatalf("expected error without full confirmation")
	}
	if s.State().SafetyMode != model.SafetyReadOnly || s.State().FullManageEnable {
		t.Fatalf("expected mode to stay locked ReadOnly")
	}

	if err := s.UnlockFullManage(fullAck()); err != nil {
		t.Fatalf("UnlockFullManage failed: %v", err)
	}
	if s.State().SafetyMode != model.SafetyFullManage || !s.State().FullManageEnable {
		t.Fatalf("expected FullManage enabled, got %+v", s.State())
	}

	// Detach & reconnect resets Full Manage back to locked Read-Only.
	s.DeviceDetached()
	s.DeviceAttached(ctx)
	if s.State().SafetyMode != model.SafetyReadOnly || s.State().FullManageEnable {
		t.Fatalf("expected reconnect to reset Full Manage lock, got mode=%v enabled=%v", s.State().SafetyMode, s.State().FullManageEnable)
	}
}

func TestUpdateTrackMetadataPartialDiffAndSafetyGates(t *testing.T) {
	ctx := context.Background()
	snap := baseSnapshot()
	snap.Items = append(snap.Items, model.MediaItem{
		ID: 2, Kind: model.MediaKindAudio, Title: "Second", Artist: "Artist", Album: "Album", Genre: "Rock", TrackNumber: 2, FileSize: 1000, Format: model.FormatMP3,
	})
	snap.Albums[0].ItemIDs = []uint32{1, 2}

	fake := fakedevice.NewFakeZuneDevice(snap)
	var seenEdit model.TrackMetadataEdit
	fake.UpdateTrackMetadataHook = func(id uint32, edit model.TrackMetadataEdit) error {
		seenEdit = edit
		for i := range fake.Snapshot.Items {
			if fake.Snapshot.Items[i].ID == id {
				if edit.Title != nil {
					fake.Snapshot.Items[i].Title = *edit.Title
				}
				if edit.Genre != nil {
					fake.Snapshot.Items[i].Genre = *edit.Genre
				}
			}
		}
		return nil
	}

	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)

	// Blocked in Read-Only and Add-Only.
	if s.UpdateTrackMetadata(ctx, 1, model.TrackMetadataEdit{Title: strPtr("Nope")}) {
		t.Fatalf("expected UpdateTrackMetadata blocked in Read-Only")
	}
	if err := s.SetSafetyMode(model.SafetyAddOnly); err != nil {
		t.Fatal(err)
	}
	if s.UpdateTrackMetadata(ctx, 1, model.TrackMetadataEdit{Title: strPtr("Nope")}) {
		t.Fatalf("expected UpdateTrackMetadata blocked in Add-Only")
	}
	if len(fake.Operations) != 1 { // only connect
		t.Fatalf("unexpected device ops while blocked: %v", fake.Operations)
	}

	// Unlock Full Manage.
	if err := s.UnlockFullManage(fullAck()); err != nil {
		t.Fatal(err)
	}

	// Validation: empty title & out-of-range track number rejected with zero device calls.
	if s.UpdateTrackMetadata(ctx, 1, model.TrackMetadataEdit{Title: strPtr("   ")}) {
		t.Fatalf("expected empty title rejected")
	}
	if s.UpdateTrackMetadata(ctx, 1, model.TrackMetadataEdit{TrackNumber: intPtr(70000)}) {
		t.Fatalf("expected invalid track number rejected")
	}

	// Only changed field (NFD title normalized to NFC) is sent; unchanged Artist is nil!
	nfdTitle := norm.NFD.String("Café Song")
	if !s.UpdateTrackMetadata(ctx, 1, model.TrackMetadataEdit{Title: strPtr(nfdTitle), Artist: strPtr("Artist")}) {
		t.Fatalf("expected UpdateTrackMetadata success, summary=%+v", s.State().LastSummary)
	}
	if seenEdit.Title == nil || *seenEdit.Title != norm.NFC.String("Café Song") {
		t.Fatalf("expected NFC normalized title sent, got %+v", seenEdit)
	}
	if seenEdit.Artist != nil || seenEdit.Album != nil || seenEdit.Genre != nil || seenEdit.TrackNumber != nil {
		t.Fatalf("expected untouched fields to remain nil, got %+v", seenEdit)
	}

	// Batch edit updates genre on both tracks.
	if !s.UpdateTracksMetadata(ctx, []uint32{1, 2}, model.TrackMetadataEdit{Genre: strPtr("Indie")}) {
		t.Fatalf("expected batch UpdateTracksMetadata success, summary=%+v", s.State().LastSummary)
	}
	it1, _ := s.State().Index.Item(1)
	it2, _ := s.State().Index.Item(2)
	if it1.Genre != "Indie" || it2.Genre != "Indie" {
		t.Fatalf("expected both tracks updated to Indie, got %q %q", it1.Genre, it2.Genre)
	}

	// Uncertain error stops batch immediately and revokes write permissions.
	calls := 0
	fake.UpdateTrackMetadataHook = func(_ uint32, _ model.TrackMetadataEdit) error {
		calls++
		return device.NewError(device.KindLibMTP, "uptrack", "usb reset")
	}
	if s.UpdateTracksMetadata(ctx, []uint32{1, 2}, model.TrackMetadataEdit{Genre: strPtr("Jazz")}) {
		t.Fatalf("expected batch edit to fail on uncertain error")
	}
	if calls != 1 {
		t.Fatalf("expected batch to abort after 1st uncertain call, got %d", calls)
	}
	if s.State().SafetyMode != model.SafetyReadOnly || !s.State().RescanRequired {
		t.Fatalf("expected ReadOnly + RescanRequired after uncertain edit")
	}
}

func TestAlbumRenameArtAndGroupTracks(t *testing.T) {
	ctx := context.Background()
	snap := baseSnapshot()
	snap.Items = append(snap.Items, model.MediaItem{
		ID: 2, Kind: model.MediaKindAudio, Title: "Loose", Artist: "Other", Album: "Singles", TrackNumber: 1, FileSize: 1000, Format: model.FormatMP3,
	})
	fake := fakedevice.NewFakeZuneDevice(snap)
	s := New(func() device.ReadOnlyClient { return fake })
	s.DeviceAttached(ctx)
	if err := s.UnlockFullManage(fullAck()); err != nil {
		t.Fatal(err)
	}

	// Rename existing album while preserving its track references.
	if !s.UpdateAlbumDetails(ctx, 10, "Renamed Album", "New Album Artist") {
		t.Fatalf("UpdateAlbumDetails failed: %+v", s.State().LastSummary)
	}
	alb := s.State().Snapshot.Albums[0]
	if alb.Name != "Renamed Album" || alb.Artist != "New Album Artist" || len(alb.ItemIDs) != 1 || alb.ItemIDs[0] != 1 {
		t.Fatalf("unexpected updated album: %+v", alb)
	}

	// Replace album cover art and confirm cache refresh.
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(imgPath, testutil.PNGBytes(400, 400), 0o644); err != nil {
		t.Fatal(err)
	}
	if !s.SetAlbumArtFromFile(ctx, 10, imgPath) {
		t.Fatalf("SetAlbumArtFromFile failed: %+v", s.State().LastSummary)
	}
	art, ok := fake.SetArtCalls[10]
	if !ok || art.Width != 240 || art.Height != 240 {
		t.Fatalf("expected scaled 240x240 cover art, got ok=%v %+v", ok, art)
	}
	if cached := s.AlbumArt(ctx, 10); len(cached) == 0 {
		t.Fatalf("expected updated cover art in cache")
	}

	// Group loose track into a new album object.
	created, ok := s.CreateAlbumFromItems(ctx, "Singles Collection", "Other", []uint32{2})
	if !ok || created.ID == 0 || len(created.ItemIDs) != 1 || created.ItemIDs[0] != 2 {
		t.Fatalf("CreateAlbumFromItems failed: ok=%v album=%+v", ok, created)
	}
}
