package library

import (
	"sync"
	"testing"

	"gogozune/internal/model"
)

func sampleSnapshot() model.DeviceSnapshot {
	return model.DeviceSnapshot{
		DeviceName: "Test Zune",
		Items: []model.MediaItem{
			{ID: 1, Kind: model.MediaKindAudio, Title: "Track 10", Artist: "Café", Album: "Compilation", TrackNumber: 10, Format: model.FormatMP3},
			{ID: 2, Kind: model.MediaKindAudio, Title: "Track 2", Artist: "Cafe", Album: "Compilation", TrackNumber: 2, Format: model.FormatM4A},
			{ID: 3, Kind: model.MediaKindAudio, Title: "Unknown Track", Artist: "", Album: "", TrackNumber: 0, Format: model.FormatWMA},
			{ID: 4, Kind: model.MediaKindAudio, Title: "Alpha", Artist: "Beta", Album: "Compilation", TrackNumber: 1, Format: model.FormatMP3},
			{ID: 5, Kind: model.MediaKindAudio, Title: "Solo", Artist: "Zeta", Album: "Only One", TrackNumber: 1, Format: model.FormatMP3},
		},
		Albums: []model.AlbumObject{
			{ID: 100, Name: "Compilation", Artist: "Various Artists", ItemIDs: []uint32{1, 2, 4}},
		},
	}
}

func TestIndexGroupingAndNaturalOrder(t *testing.T) {
	idx := NewIndex(sampleSnapshot())

	artists := idx.Artists("")
	// "Café" and "Cafe" fold together preserving first spelling; blank -> Unknown Artist.
	wantArtists := []string{"Beta", "Café", "Unknown Artist", "Zeta"}
	if len(artists) != len(wantArtists) {
		t.Fatalf("artists = %v, want %v", artists, wantArtists)
	}
	for i := range wantArtists {
		if artists[i] != wantArtists[i] {
			t.Errorf("artists[%d] = %q, want %q", i, artists[i], wantArtists[i])
		}
	}

	// Compilation album uses album object's artist ("Various Artists")
	albums := idx.Albums(nil, "")
	if len(albums) != 3 {
		t.Fatalf("got %d albums, want 3", len(albums))
	}
	if albums[0].Key.Name != "Compilation" || albums[0].Key.AlbumArtist != "Various Artists" {
		t.Errorf("first album = %+v", albums[0].Key)
	}
	if albums[0].AlbumObjectID == nil || *albums[0].AlbumObjectID != 100 {
		t.Errorf("expected album object id 100, got %v", albums[0].AlbumObjectID)
	}

	// Filtering by artist keeps track under its own artist even in a compilation.
	betaArtist := "Beta"
	betaItems := idx.Items(&betaArtist, nil, "")
	if len(betaItems) != 1 || betaItems[0].ID != 4 {
		t.Errorf("betaItems = %+v", betaItems)
	}

	// Track order inside album: 1, 2, 10 (numeric)
	compKey := albums[0].Key
	compItems := idx.Items(nil, &compKey, "")
	if len(compItems) != 3 || compItems[0].ID != 4 || compItems[1].ID != 2 || compItems[2].ID != 1 {
		t.Errorf("unexpected track order: %+v", compItems)
	}
}

func TestSearchAndSongRowsUniqueIDs(t *testing.T) {
	idx := NewIndex(sampleSnapshot())

	// Search by album artist finds all tracks in the compilation.
	hits := idx.Items(nil, nil, "various")
	if len(hits) != 3 {
		t.Fatalf("search 'various' returned %d items, want 3", len(hits))
	}

	// Search is case- and diacritic-insensitive.
	cafeHits := idx.Items(nil, nil, "cafe")
	if len(cafeHits) != 2 {
		t.Fatalf("search 'cafe' returned %d items, want 2", len(cafeHits))
	}

	// Flattened rows have unique IDs even when a compilation album heading repeats under multiple artists.
	rows := BuildSongRows(idx, nil, nil, "")
	seen := make(map[string]bool)
	for _, r := range rows {
		if seen[r.ID] {
			t.Fatalf("duplicate row ID: %q", r.ID)
		}
		seen[r.ID] = true
	}

	// Selecting a single album produces only song rows (no headings).
	compKey := model.AlbumKey{Name: "Compilation", AlbumArtist: "Various Artists"}
	albumRows := BuildSongRows(idx, nil, &compKey, "")
	for _, r := range albumRows {
		if r.Kind != RowSong {
			t.Errorf("expected only RowSong when album is selected, got %v", r.Kind)
		}
	}
}

func TestResolveSelections(t *testing.T) {
	idx := NewIndex(sampleSnapshot())
	if got := idx.Resolve(model.SelectItems(5, 999)); len(got) != 1 || got[0].ID != 5 {
		t.Errorf("Resolve items = %+v", got)
	}
	if got := idx.Resolve(model.SelectArtist("Zeta")); len(got) != 1 || got[0].ID != 5 {
		t.Errorf("Resolve artist = %+v", got)
	}
	compKey := model.AlbumKey{Name: "Compilation", AlbumArtist: "Various Artists"}
	if got := idx.Resolve(model.SelectAlbum(compKey)); len(got) != 3 {
		t.Errorf("Resolve album len = %d, want 3", len(got))
	}
}

func TestZeroTrackNumberSortsLast(t *testing.T) {
	snap := model.DeviceSnapshot{
		Items: []model.MediaItem{
			{ID: 1, Title: "A", Artist: "Art", Album: "Alb", TrackNumber: 0},
			{ID: 2, Title: "Z", Artist: "Art", Album: "Alb", TrackNumber: 1},
		},
	}
	idx := NewIndex(snap)
	items := idx.Items(nil, nil, "")
	if len(items) != 2 || items[0].ID != 2 || items[1].ID != 1 {
		t.Errorf("expected track 1 before track 0, got %+v", items)
	}
}

func TestGenresAndPlaylists(t *testing.T) {
	snap := model.DeviceSnapshot{
		Items: []model.MediaItem{
			{ID: 1, Title: "One", Artist: "A", Album: "Al", Genre: "Rock", Format: model.FormatMP3},
			{ID: 2, Title: "Two", Artist: "B", Album: "Bl", Genre: "rock", Format: model.FormatMP3},
			{ID: 3, Title: "Three", Artist: "C", Album: "Cl", Genre: "", Format: model.FormatMP3},
		},
		Playlists: []model.PlaylistObject{
			{ID: 500, Name: "Road Trip", ItemIDs: []uint32{3, 1, 999}}, // intentionally out of alpha order + dangling ID
			{ID: 501, Name: "Chill", ItemIDs: []uint32{2}},
		},
	}
	idx := NewIndex(snap)

	genres := idx.Genres("")
	if len(genres) != 2 || genres[0] != "Rock" || genres[1] != UnknownGenre {
		t.Fatalf("genres = %v, want [Rock Unknown Genre]", genres)
	}
	rock := "Rock"
	if got := idx.ItemsByGenre(&rock, ""); len(got) != 2 {
		t.Errorf("ItemsByGenre(Rock) len = %d, want 2", len(got))
	}
	if got := BuildGenreSongRows(idx, &rock, ""); len(got) == 0 {
		t.Errorf("expected non-empty genre song rows")
	}

	pls := idx.Playlists("")
	if len(pls) != 2 || pls[0].Name != "Chill" || pls[1].Name != "Road Trip" {
		t.Fatalf("playlists = %+v", pls)
	}
	// Exact playback order preserved, missing ID 999 safely ignored.
	rt := idx.PlaylistItems(500, "")
	if len(rt) != 2 || rt[0].ID != 3 || rt[1].ID != 1 {
		t.Errorf("Road Trip order = %+v, want [3, 1]", rt)
	}
	// Search by contained song title matches playlist.
	if hit := idx.Playlists("three"); len(hit) != 1 || hit[0].ID != 500 {
		t.Errorf("Playlists('three') = %+v", hit)
	}
}

func TestConcurrentNormalizeAndCompare(t *testing.T) {
	var wg sync.WaitGroup
	samples := []string{"Track 2", "Track 10", "Café Résumé", "Cafe Resume", "朴树", "G.E.M.邓紫棋", "ASCII lower", "UPPER"}
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				a := samples[(i+id)%len(samples)]
				b := samples[(i+id+1)%len(samples)]
				_ = CompareNatural(a, b)
				_ = NormalizeNFC(a)
				_ = NormalizeKey(a)
				_ = FoldGroup(a)
				_ = ContainsFold(a, "cafe")
			}
		}(g)
	}
	wg.Wait()
}
