package planning

import (
	"fmt"

	"gogozune/internal/library"
	"gogozune/internal/model"
)

// DeletePlan describes the items and emptied album objects to delete.
type DeletePlan struct {
	ItemIDs              []uint32
	AlbumObjectsToDelete []uint32
	TotalBytes           uint64
	ConfirmationText     string
}

// PlanDelete resolves a selection into concrete item IDs, identifies album objects
// that will become empty, and formats the confirmation text.
func PlanDelete(sel model.Selection, index *library.Index, albums []model.AlbumObject) DeletePlan {
	items := index.Resolve(sel)
	deleted := make(map[uint32]struct{}, len(items))
	var totalBytes uint64
	ids := make([]uint32, 0, len(items))
	for _, item := range items {
		deleted[item.ID] = struct{}{}
		ids = append(ids, item.ID)
		totalBytes += item.FileSize
	}

	var emptied []uint32
	for _, album := range albums {
		var present []uint32
		allDeleted := true
		for _, id := range album.ItemIDs {
			if _, ok := index.Item(id); ok {
				present = append(present, id)
				if _, gone := deleted[id]; !gone {
					allDeleted = false
				}
			}
		}
		if len(present) > 0 && allDeleted {
			emptied = append(emptied, album.ID)
		}
	}

	songWord := "songs"
	if len(items) == 1 {
		songWord = "song"
	}
	count := fmt.Sprintf("%d %s", len(items), songWord)
	size := FormatBytes(totalBytes)

	var what string
	switch sel.Kind {
	case model.SelectionAlbum:
		what = fmt.Sprintf("'%s' by %s (%s, %s)", sel.Album.Name, sel.Album.AlbumArtist, count, size)
	case model.SelectionArtist:
		what = fmt.Sprintf("all songs by %s (%s, %s)", sel.Artist, count, size)
	default:
		if len(items) == 1 {
			what = fmt.Sprintf("'%s' by %s (%s, %s)", items[0].Title, items[0].Artist, count, size)
		} else {
			what = fmt.Sprintf("%s (%s)", count, size)
		}
	}

	return DeletePlan{
		ItemIDs:              ids,
		AlbumObjectsToDelete: emptied,
		TotalBytes:           totalBytes,
		ConfirmationText:     fmt.Sprintf("Delete %s from your Zune? This can't be undone.", what),
	}
}
