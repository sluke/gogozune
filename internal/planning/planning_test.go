package planning

import (
	"os"
	"path/filepath"
	"testing"

	"gogozune/internal/library"
	"gogozune/internal/local"
	"gogozune/internal/model"
)

func TestFindDuplicatesPreservesAllFormats(t *testing.T) {
	existing := []model.MediaItem{
		{ID: 1, Artist: "Art", Album: "Alb", Title: "Song", Format: model.FormatM4A},
		{ID: 2, Artist: "art ", Album: " alb", Title: "SONG", Format: model.FormatMP3},
	}
	incoming := []local.Song{
		{Path: "/a/song.mp3", Artist: "Art", Album: "Alb", Title: "Song"},
		{Path: "/a/new.mp3", Artist: "Art", Album: "Alb", Title: "New"},
	}

	dups := FindDuplicates(incoming, existing)
	if len(dups) != 1 {
		t.Fatalf("got %d duplicates, want 1", len(dups))
	}
	if len(dups[0].Existing) != 2 {
		t.Errorf("expected both M4A and MP3 copies preserved, got %+v", dups[0].Existing)
	}
}

func TestPlanAddHighWaterMarkAndSafetyModes(t *testing.T) {
	const mb = uint64(1024 * 1024)
	existing := []model.MediaItem{
		{ID: 1, Artist: "A", Album: "Al", Title: "Shrink", FileSize: 10 * mb},
		{ID: 2, Artist: "A", Album: "Al", Title: "Grow", FileSize: 2 * mb},
	}
	incoming := []local.Song{
		// Batch order puts Grow first, then Shrink. Optimizing order runs Shrink first so
		// it frees 8 MB before Grow needs space!
		{Path: "/grow.mp3", Artist: "A", Album: "Al", Title: "Grow", FileSize: 12 * mb},
		{Path: "/shrink.mp3", Artist: "A", Album: "Al", Title: "Shrink", FileSize: 2 * mb},
		// Duplicate inside same batch should be skipped
		{Path: "/grow-dup.mp3", Artist: "A", Album: "Al", Title: "Grow", FileSize: 12 * mb},
	}
	dups := FindDuplicates(incoming, existing)
	choices := map[string]DuplicateChoice{
		"/grow.mp3":   ChoiceOverwrite,
		"/shrink.mp3": ChoiceOverwrite,
	}

	// In AddOnly (allowOverwrite=false), duplicates are forced to skip.
	addOnlyPlan, err := PlanAdd(incoming, dups, choices, 100*mb, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(addOnlyPlan.Steps) != 0 || len(addOnlyPlan.SkippedDuplicates) != 2 || len(addOnlyPlan.SkippedInBatch) != 1 {
		t.Errorf("addOnlyPlan = %+v", addOnlyPlan)
	}

	// With 12 MB + 10 MB margin = 22 MB free:
	// Shrink runs first (free: 22 -> 20 -> 30 MB), then Grow (free: 30 -> 18 -> 20 MB). Fits uploadThenDelete!
	plan, err := PlanAdd(incoming, dups, choices, 22*mb, true)
	if err != nil {
		t.Fatalf("unexpected space error: %v", err)
	}
	if plan.OverwriteMode != UploadThenDelete {
		t.Errorf("expected UploadThenDelete after optimal ordering, got %v", plan.OverwriteMode)
	}
	if plan.Steps[0].Song.Title != "Shrink" {
		t.Errorf("expected net-freeing Shrink to run first, got %q", plan.Steps[0].Song.Title)
	}

	// With 13 MB free: Shrink fits uploadThenDelete (13->11->21), then Grow dips to 9 MB (<10 MB margin),
	// so UploadThenDelete must fall back to DeleteThenUpload (13+10-2=21, 21+2-12=11 >= 10).
	plan2, err := PlanAdd(incoming, dups, choices, 13*mb, true)
	if err != nil {
		t.Fatalf("expected deleteThenUpload to fit, got %v", err)
	}
	if plan2.OverwriteMode != DeleteThenUpload {
		t.Errorf("expected DeleteThenUpload, got %v", plan2.OverwriteMode)
	}

	// With only 5 MB free: even deleteThenUpload cannot keep 10 MB margin.
	if _, err := PlanAdd(incoming, dups, choices, 5*mb, true); err == nil {
		t.Errorf("expected SpaceError")
	}
}

func TestPlanDeleteAndAlbumTarget(t *testing.T) {
	snap := model.DeviceSnapshot{
		Items: []model.MediaItem{
			{ID: 1, Title: "One", Artist: "Art", Album: "Alb", FileSize: 1000},
			{ID: 2, Title: "Two", Artist: "Art", Album: "Alb", FileSize: 2000},
		},
		Albums: []model.AlbumObject{
			{ID: 50, Name: "Alb", Artist: "Art", ItemIDs: []uint32{1, 2}},
		},
	}
	idx := library.NewIndex(snap)

	p1 := PlanDelete(model.SelectItems(1), idx, snap.Albums)
	if len(p1.AlbumObjectsToDelete) != 0 {
		t.Errorf("deleting one track should not empty album: %+v", p1)
	}

	p2 := PlanDelete(model.SelectAlbum(model.AlbumKey{Name: "Alb", AlbumArtist: "Art"}), idx, snap.Albums)
	if len(p2.ItemIDs) != 2 || len(p2.AlbumObjectsToDelete) != 1 || p2.AlbumObjectsToDelete[0] != 50 {
		t.Errorf("deleting album should empty album object 50: %+v", p2)
	}

	target := AlbumTargetFor(local.Song{Artist: "art", Album: "alb"}, snap.Albums)
	if target.Existing == nil || target.Existing.ID != 50 {
		t.Errorf("expected existing album 50, got %+v", target)
	}
}

func TestExportNamingConflictsAndManifest(t *testing.T) {
	a := model.MediaItem{ID: 1, Artist: "AC/DC", Album: "..Dots:Here", Title: "A/B", TrackNumber: 2, FileName: "x.MP3", Format: model.FormatMP3}
	b := model.MediaItem{ID: 2, Artist: "AC_DC", Album: "Dots_Here", Title: "A_B", TrackNumber: 2, FileName: "y.mp3", Format: model.FormatMP3}

	rel := ExportRelativePath(a)
	want := filepath.Join("AC_DC", "Dots_Here", "02 A_B.mp3")
	if rel != want {
		t.Errorf("rel = %q, want %q", rel, want)
	}

	conflicts := DetectExportConflicts([]model.MediaItem{a, b})
	if len(conflicts) != 1 || len(conflicts[0].ItemIDs) != 2 {
		t.Errorf("expected 1 conflict for sanitized collision, got %+v", conflicts)
	}

	dir := t.TempDir()
	fpath := filepath.Join(dir, "test.bin")
	_ = os.WriteFile(fpath, []byte("hello"), 0o644)
	sum, err := FileSHA256(fpath)
	if err != nil || len(sum) != 64 {
		t.Errorf("sha256 err=%v sum=%q", err, sum)
	}
	if err := WriteBackupManifest(dir, "Zune", []BackupEntry{{ID: 1, RelativePath: rel, SHA256: sum}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		t.Errorf("manifest missing: %v", err)
	}
}
