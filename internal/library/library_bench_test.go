package library

import (
	"fmt"
	"testing"

	"gogozune/internal/model"
)

func buildBenchIndex(n int) *Index {
	items := make([]model.MediaItem, n)
	genres := []string{"Rock", "Jazz", "Pop", "Classical", "Electronic", ""}
	for i := 0; i < n; i++ {
		items[i] = model.MediaItem{
			ID:          uint32(i + 1),
			Kind:        model.MediaKindAudio,
			Title:       fmt.Sprintf("Track %d", i),
			Artist:      fmt.Sprintf("Artist %d", i/50),
			Album:       fmt.Sprintf("Album %d", i/10),
			Genre:       genres[i%len(genres)],
			TrackNumber: i%10 + 1,
			Format:      model.FormatMP3,
		}
	}
	return NewIndex(model.DeviceSnapshot{DeviceName: "Bench", Items: items})
}

func TestCountsEquivalenceWithLegacy(t *testing.T) {
	idx := buildBenchIndex(500)
	// Add compilation & accented duplicate to cover all semantics.
	snap := model.DeviceSnapshot{
		Items: []model.MediaItem{
			{ID: 1, Title: "Track 10", Artist: "Café", Album: "Compilation", Genre: "Rock", TrackNumber: 10},
			{ID: 2, Title: "Track 2", Artist: "Cafe", Album: "Compilation", Genre: "rock", TrackNumber: 2},
			{ID: 3, Title: "Unknown Track", Artist: "", Album: "", Genre: "", TrackNumber: 0},
			{ID: 4, Title: "Alpha", Artist: "Beta", Album: "Compilation", Genre: "Indie", TrackNumber: 1},
			{ID: 5, Title: "Solo", Artist: "Zeta", Album: "Only One", Genre: "Indie", TrackNumber: 1},
		},
		Albums: []model.AlbumObject{
			{ID: 100, Name: "Compilation", Artist: "Various Artists", ItemIDs: []uint32{1, 2, 4}},
		},
	}
	for _, tc := range []struct {
		name  string
		index *Index
		query string
	}{
		{"bench_empty", idx, ""},
		{"bench_search", idx, "Track 1"},
		{"comp_empty", NewIndex(snap), ""},
		{"comp_cafe", NewIndex(snap), "cafe"},
		{"comp_various", NewIndex(snap), "various"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			legacyArtists := tc.index.Artists(tc.query)
			legacyTotal := len(tc.index.Items(nil, nil, tc.query))
			gotTotal, gotArtists := tc.index.ArtistCounts(tc.query)
			if gotTotal != legacyTotal || len(gotArtists) != len(legacyArtists) {
				t.Fatalf("artist totals/len mismatch: got (%d, %d), want (%d, %d)", gotTotal, len(gotArtists), legacyTotal, len(legacyArtists))
			}
			for i, a := range legacyArtists {
				name := a
				wantN := len(tc.index.Items(&name, nil, tc.query))
				if gotArtists[i].Name != a || gotArtists[i].Count != wantN {
					t.Errorf("artist[%d] = %+v, want {%q %d}", i, gotArtists[i], a, wantN)
				}
			}

			legacyGenres := tc.index.Genres(tc.query)
			legacyGTotal := len(tc.index.ItemsByGenre(nil, tc.query))
			gotGTotal, gotGenres := tc.index.GenreCounts(tc.query)
			if gotGTotal != legacyGTotal || len(gotGenres) != len(legacyGenres) {
				t.Fatalf("genre totals/len mismatch: got (%d, %d), want (%d, %d)", gotGTotal, len(gotGenres), legacyGTotal, len(legacyGenres))
			}
			for i, g := range legacyGenres {
				name := g
				wantN := len(tc.index.ItemsByGenre(&name, tc.query))
				if gotGenres[i].Name != g || gotGenres[i].Count != wantN {
					t.Errorf("genre[%d] = %+v, want {%q %d}", i, gotGenres[i], g, wantN)
				}
			}
		})
	}
}

func BenchmarkArtistCountsLegacy(b *testing.B) {
	idx := buildBenchIndex(5000)
	for _, q := range []struct{ name, query string }{{"Empty", ""}, {"SearchTrack1", "Track 1"}} {
		b.Run(q.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				list := idx.Artists(q.query)
				_ = len(idx.Items(nil, nil, q.query))
				for _, a := range list {
					name := a
					_ = len(idx.Items(&name, nil, q.query))
				}
			}
		})
	}
}

func BenchmarkArtistCountsSinglePass(b *testing.B) {
	idx := buildBenchIndex(5000)
	for _, q := range []struct{ name, query string }{{"Empty", ""}, {"SearchTrack1", "Track 1"}} {
		b.Run(q.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, _ = idx.ArtistCounts(q.query)
			}
		})
	}
}

func BenchmarkGenreCountsLegacy(b *testing.B) {
	idx := buildBenchIndex(5000)
	for _, q := range []struct{ name, query string }{{"Empty", ""}, {"SearchTrack1", "Track 1"}} {
		b.Run(q.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				list := idx.Genres(q.query)
				_ = len(idx.ItemsByGenre(nil, q.query))
				for _, g := range list {
					name := g
					_ = len(idx.ItemsByGenre(&name, q.query))
				}
			}
		})
	}
}

func BenchmarkGenreCountsSinglePass(b *testing.B) {
	idx := buildBenchIndex(5000)
	for _, q := range []struct{ name, query string }{{"Empty", ""}, {"SearchTrack1", "Track 1"}} {
		b.Run(q.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, _ = idx.GenreCounts(q.query)
			}
		})
	}
}
