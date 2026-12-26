package store

import (
	"context"
	"fmt"
	"os"
	"strings"

	"gogozune/internal/device"
	"gogozune/internal/library"
	"gogozune/internal/local"
	"gogozune/internal/model"
)

func normalizeTrackEdit(cur model.MediaItem, req model.TrackMetadataEdit) (model.TrackMetadataEdit, error) {
	var diff model.TrackMetadataEdit
	if req.Title != nil {
		t := library.NormalizeNFC(strings.TrimSpace(*req.Title))
		if t == "" {
			return diff, fmt.Errorf("track title cannot be empty")
		}
		if t != cur.Title {
			diff.Title = &t
		}
	}
	if req.Artist != nil {
		a := library.NormalizeNFC(strings.TrimSpace(*req.Artist))
		if a != cur.Artist {
			diff.Artist = &a
		}
	}
	if req.Album != nil {
		al := library.NormalizeNFC(strings.TrimSpace(*req.Album))
		if al != cur.Album {
			diff.Album = &al
		}
	}
	if req.Genre != nil {
		g := library.NormalizeNFC(strings.TrimSpace(*req.Genre))
		if g != cur.Genre {
			diff.Genre = &g
		}
	}
	if req.TrackNumber != nil {
		n := *req.TrackNumber
		if n < 0 || n > 65535 {
			return diff, fmt.Errorf("track number must be between 0 and 65535")
		}
		if n != cur.TrackNumber {
			diff.TrackNumber = &n
		}
	}
	return diff, nil
}

func applyTrackDiff(it *model.MediaItem, diff model.TrackMetadataEdit) {
	if diff.Title != nil {
		it.Title = *diff.Title
	}
	if diff.Artist != nil {
		it.Artist = *diff.Artist
	}
	if diff.Album != nil {
		it.Album = *diff.Album
	}
	if diff.Genre != nil {
		it.Genre = *diff.Genre
	}
	if diff.TrackNumber != nil {
		it.TrackNumber = *diff.TrackNumber
	}
}

// UpdateTrackMetadata edits metadata for a single existing track, sending only
// changed properties to the device. Requires Full Manage mode.
func (s *Store) UpdateTrackMetadata(ctx context.Context, id uint32, edit model.TrackMetadataEdit) bool {
	return s.UpdateTracksMetadata(ctx, []uint32{id}, edit)
}

// UpdateTracksMetadata applies partial metadata edits to one or more existing
// tracks serially, stopping immediately and revoking write permissions on any
// uncertain outcome. Requires Full Manage mode.
func (s *Store) UpdateTracksMetadata(ctx context.Context, ids []uint32, edit model.TrackMetadataEdit) bool {
	if len(ids) == 0 {
		return false
	}
	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanEditMetadata() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Edit Track Info", "Editing track metadata requires Full Manage mode and verified preconditions.")
		return false
	}
	writer := s.writer
	items := make([]model.MediaItem, 0, len(ids))
	for _, id := range ids {
		if s.index != nil {
			if it, ok := s.index.Item(id); ok {
				items = append(items, it)
			}
		}
	}
	s.mu.Unlock()
	if writer == nil || len(items) == 0 {
		return false
	}

	// Validate all edits up front before touching the device.
	diffs := make(map[uint32]model.TrackMetadataEdit, len(items))
	for _, it := range items {
		d, err := normalizeTrackEdit(it, edit)
		if err != nil {
			s.publishErrorSummary("Edit Track Info", err.Error())
			return false
		}
		diffs[it.ID] = d
	}

	run := performOp(s, "Edit Track Info", true, items, func(it model.MediaItem) string { return it.Title }, func(tok opToken, it model.MediaItem) stepResult {
		diff := diffs[it.ID]
		if diff.IsEmpty() {
			return stepResult{kind: resSkipped, reason: fmt.Sprintf("%s (no changes)", it.Title)}
		}
		if err := writer.UpdateTrackMetadata(ctx, it.ID, diff); err != nil {
			return stepResult{
				kind:   resUncertain,
				stuck:  device.IsStuck(err),
				reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying.",
				pending: &PendingWrite{
					Title:  it.Title,
					Artist: it.Artist,
					Album:  it.Album,
					ItemID: it.ID,
					Reason: "UpdateTrackMetadata failed: " + device.FriendlyMessage(err),
				},
			}
		}
		exists, err := writer.ObjectExists(ctx, it.ID)
		if err != nil || !exists {
			return stepResult{
				kind:   resUncertain,
				stuck:  device.IsStuck(err),
				reason: "Updated, but couldn't confirm track on the Zune. Reconnect and rescan.",
				pending: &PendingWrite{
					Title:  it.Title,
					Artist: it.Artist,
					Album:  it.Album,
					ItemID: it.ID,
					Reason: "exists check failed after UpdateTrackMetadata",
				},
			}
		}
		s.mu.Lock()
		if s.ownsOpLocked(tok) && s.snapshot != nil {
			for i := range s.snapshot.Items {
				if s.snapshot.Items[i].ID == it.ID {
					applyTrackDiff(&s.snapshot.Items[i], diff)
					s.snapshotDirty = true
					s.libraryVersion++
					break
				}
			}
		}
		s.mu.Unlock()
		return stepResult{kind: resSucceeded}
	})
	if run == nil {
		return false
	}
	s.finish(ctx, run.summary, run.token, false, true)
	return !run.aborted && len(run.summary.Failed) == 0 && len(run.summary.Uncertain) == 0
}

// UpdateAlbumDetails renames an existing album object and/or changes its album
// artist while preserving every existing track reference. Requires Full Manage mode.
func (s *Store) UpdateAlbumDetails(ctx context.Context, albumID uint32, name, artist string) bool {
	cleanName := library.NormalizeNFC(strings.TrimSpace(name))
	cleanArtist := library.NormalizeNFC(strings.TrimSpace(artist))
	if cleanName == "" {
		s.publishErrorSummary("Edit Album", "Album name cannot be empty.")
		return false
	}

	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanEditMetadata() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Edit Album", "Editing albums requires Full Manage mode and verified preconditions.")
		return false
	}
	var orig *model.AlbumObject
	for i := range s.snapshot.Albums {
		if s.snapshot.Albums[i].ID == albumID {
			cp := s.snapshot.Albums[i]
			cp.ItemIDs = append([]uint32(nil), cp.ItemIDs...)
			orig = &cp
			break
		}
	}
	if orig == nil {
		s.mu.Unlock()
		s.publishErrorSummary("Edit Album", "Album object not found on device.")
		return false
	}
	writer := s.writer
	tok, ok := s.beginOpLocked("Edit Album", 1)
	s.mu.Unlock()
	if !ok || writer == nil {
		return false
	}

	updated := model.AlbumObject{
		ID:      orig.ID,
		Name:    cleanName,
		Artist:  cleanArtist,
		ItemIDs: append([]uint32(nil), orig.ItemIDs...),
	}
	if !preservesAllIDs(orig.ItemIDs, updated.ItemIDs) {
		s.finish(ctx, OperationSummary{
			Title:  "Edit Album",
			Failed: []Failure{{Name: cleanName, Reason: "Refused album update that would drop track references."}},
		}, tok, false, false)
		return false
	}

	if err := writer.UpdateAlbum(ctx, updated); err != nil {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, cleanName, device.FriendlyMessage(err)+" Reconnect and rescan before retrying.")
		s.finish(ctx, OperationSummary{
			Title:     "Edit Album",
			Uncertain: []Failure{{Name: cleanName, Reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying."}},
		}, tok, false, false)
		return false
	}
	exists, err := writer.ObjectExists(ctx, updated.ID)
	if err != nil || !exists {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, cleanName, "Updated, but couldn't confirm album on the Zune. Reconnect and rescan.")
		s.finish(ctx, OperationSummary{
			Title:     "Edit Album",
			Uncertain: []Failure{{Name: cleanName, Reason: "Updated, but couldn't confirm album on the Zune. Reconnect and rescan."}},
		}, tok, false, false)
		return false
	}

	s.storeAlbumOwned(tok, updated)
	s.finish(ctx, OperationSummary{Title: "Edit Album", Succeeded: []string{cleanName}}, tok, false, true)
	return true
}

// SetAlbumArtFromFile replaces an existing album object's cover art using a
// local JPEG or PNG (auto-oriented and scaled <= 240x240 JPEG). Requires Full Manage mode.
func (s *Store) SetAlbumArtFromFile(ctx context.Context, albumID uint32, imagePath string) bool {
	data, err := os.ReadFile(imagePath)
	if err != nil {
		s.publishErrorSummary("Set Cover Art", err.Error())
		return false
	}
	art, ok := local.ZuneAlbumArt(data)
	if !ok {
		s.publishErrorSummary("Set Cover Art", "Unsupported or invalid image file.")
		return false
	}

	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanEditMetadata() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Set Cover Art", "Changing cover art requires Full Manage mode and verified preconditions.")
		return false
	}
	label := fmt.Sprintf("Album %d", albumID)
	found := false
	for _, a := range s.snapshot.Albums {
		if a.ID == albumID {
			label = a.Name
			found = true
			break
		}
	}
	if !found {
		s.mu.Unlock()
		s.publishErrorSummary("Set Cover Art", "Album object not found on device.")
		return false
	}
	writer := s.writer
	tok, started := s.beginOpLocked("Set Cover Art", 1)
	s.mu.Unlock()
	if !started || writer == nil {
		return false
	}

	if err := writer.SetAlbumArt(ctx, albumID, art); err != nil {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, label, device.FriendlyMessage(err)+" Reconnect and rescan before retrying.")
		s.finish(ctx, OperationSummary{
			Title:     "Set Cover Art",
			Uncertain: []Failure{{Name: label, Reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying."}},
		}, tok, false, false)
		return false
	}
	exists, err := writer.ObjectExists(ctx, albumID)
	if err != nil || !exists {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, label, "Cover art sent, but couldn't confirm album on the Zune. Reconnect and rescan.")
		s.finish(ctx, OperationSummary{
			Title:     "Set Cover Art",
			Uncertain: []Failure{{Name: label, Reason: "Cover art sent, but couldn't confirm album on the Zune. Reconnect and rescan."}},
		}, tok, false, false)
		return false
	}

	s.mu.Lock()
	if s.ownsOpLocked(tok) {
		delete(s.artMissing, albumID)
		s.artCache[albumID] = append([]byte(nil), art.JPEG...)
	}
	s.mu.Unlock()
	s.finish(ctx, OperationSummary{Title: "Set Cover Art", Succeeded: []string{label}}, tok, false, false)
	return true
}

// CreateAlbumFromItems creates a new album object grouping existing tracks.
// Requires Full Manage mode.
func (s *Store) CreateAlbumFromItems(ctx context.Context, name, artist string, itemIDs []uint32) (model.AlbumObject, bool) {
	cleanName := library.NormalizeNFC(strings.TrimSpace(name))
	cleanArtist := library.NormalizeNFC(strings.TrimSpace(artist))
	if cleanName == "" || len(itemIDs) == 0 {
		s.publishErrorSummary("Create Album", "Album name and at least one track are required.")
		return model.AlbumObject{}, false
	}

	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanEditMetadata() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Create Album", "Creating albums requires Full Manage mode and verified preconditions.")
		return model.AlbumObject{}, false
	}
	writer := s.writer
	tok, ok := s.beginOpLocked("Create Album", 1)
	s.mu.Unlock()
	if !ok || writer == nil {
		return model.AlbumObject{}, false
	}

	album, err := writer.CreateAlbum(ctx, cleanName, cleanArtist, append([]uint32(nil), itemIDs...))
	if err != nil {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, cleanName, device.FriendlyMessage(err)+" Reconnect and rescan before retrying.")
		s.finish(ctx, OperationSummary{
			Title:     "Create Album",
			Uncertain: []Failure{{Name: cleanName, Reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying."}},
		}, tok, false, false)
		return model.AlbumObject{}, false
	}
	exists, err := writer.ObjectExists(ctx, album.ID)
	if err != nil || !exists {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, cleanName, "Album created, but couldn't confirm on the Zune. Reconnect and rescan.")
		s.finish(ctx, OperationSummary{
			Title:     "Create Album",
			Uncertain: []Failure{{Name: cleanName, Reason: "Album created, but couldn't confirm on the Zune. Reconnect and rescan."}},
		}, tok, false, false)
		return model.AlbumObject{}, false
	}

	s.storeAlbumOwned(tok, album)
	s.finish(ctx, OperationSummary{Title: "Create Album", Succeeded: []string{album.Name}}, tok, false, true)
	return album, true
}
