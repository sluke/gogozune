package library

import (
	"fmt"

	"gogozune/internal/model"
)

// SongRowKind distinguishes headings and tracks in the flattened Songs list.
type SongRowKind int

const (
	RowArtistHeading SongRowKind = iota
	RowAlbumHeading
	RowSong
)

// SongRow is one flat row in the Songs column.
// Flattening headings into ordinary rows avoids nested section issues.
type SongRow struct {
	Kind        SongRowKind
	ID          string
	Artist      string
	Album       model.AlbumKey
	UnderArtist string // non-empty when an album heading sits beneath an artist heading
	Item        model.MediaItem
	ShowTrack   bool
}

// IsHeader reports whether the row is an artist or album heading.
func (r SongRow) IsHeader() bool {
	return r.Kind != RowSong
}

// BuildSongRows flattens grouped songs for the Songs column.
// Everything: artist + album headings. One artist: album headings. One album: songs only.
func BuildSongRows(index *Index, artist *string, album *model.AlbumKey, query string) []SongRow {
	if index == nil {
		return nil
	}
	groups := index.SongGroups(artist, album, query)
	if album != nil {
		var rows []SongRow
		for _, g := range groups {
			for _, ag := range g.Albums {
				for _, item := range ag.Items {
					rows = append(rows, songRow(item))
				}
			}
		}
		return rows
	}

	var rows []SongRow
	for _, g := range groups {
		if artist == nil {
			rows = append(rows, SongRow{
				Kind:   RowArtistHeading,
				ID:     "artist\x1f" + g.Artist,
				Artist: g.Artist,
			})
		}
		for _, ag := range g.Albums {
			under := ""
			if artist == nil {
				under = g.Artist
			}
			rows = append(rows, SongRow{
				Kind:        RowAlbumHeading,
				ID:          fmt.Sprintf("album\x1f%s\x1f%s\x1f%s", under, ag.Album.Name, ag.Album.AlbumArtist),
				Album:       ag.Album,
				UnderArtist: under,
			})
			for _, item := range ag.Items {
				rows = append(rows, songRow(item))
			}
		}
	}
	return rows
}

func songRow(item model.MediaItem) SongRow {
	return SongRow{
		Kind:      RowSong,
		ID:        fmt.Sprintf("song\x1f%d", item.ID),
		Item:      item,
		ShowTrack: true,
	}
}
