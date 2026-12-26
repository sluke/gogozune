package planning

import (
	"gogozune/internal/library"
	"gogozune/internal/local"
	"gogozune/internal/model"
)

// DuplicateKey identifies a song the same way the Zune does:
// artist, album, and title after NFC + Trim + CaseFold.
type DuplicateKey struct {
	Artist string
	Album  string
	Title  string
}

func NewDuplicateKey(artist, album, title string) DuplicateKey {
	return DuplicateKey{
		Artist: library.NormalizeKey(artist),
		Album:  library.NormalizeKey(album),
		Title:  library.NormalizeKey(title),
	}
}

// Duplicate pairs an incoming local song with ALL matching copies on the Zune
// (supporting multi-format duplicates such as M4A + MP3).
type Duplicate struct {
	Incoming local.Song
	Existing []model.MediaItem
}

// Primary returns the first matching copy on the device.
func (d Duplicate) Primary() model.MediaItem {
	if len(d.Existing) == 0 {
		return model.MediaItem{}
	}
	return d.Existing[0]
}

// DuplicateChoice records the user's decision for a duplicate track.
type DuplicateChoice int

const (
	ChoiceSkip DuplicateChoice = iota
	ChoiceOverwrite
)

// FindDuplicates matches incoming songs against existing items on the device,
// preserving every matching copy across all audio formats.
func FindDuplicates(incoming []local.Song, existing []model.MediaItem) []Duplicate {
	byKey := make(map[DuplicateKey][]model.MediaItem)
	for _, item := range existing {
		k := NewDuplicateKey(item.Artist, item.Album, item.Title)
		byKey[k] = append(byKey[k], item)
	}
	var out []Duplicate
	for _, song := range incoming {
		k := NewDuplicateKey(song.Artist, song.Album, song.Title)
		if matches, ok := byKey[k]; ok && len(matches) > 0 {
			out = append(out, Duplicate{
				Incoming: song,
				Existing: append([]model.MediaItem(nil), matches...),
			})
		}
	}
	return out
}
