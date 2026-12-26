package store

import (
	"context"
	"strings"

	"gogozune/internal/device"
	"gogozune/internal/library"
	"gogozune/internal/model"
)

// CreatePlaylist creates a new native playlist on the Zune.
// Requires Full Manage mode (disabled in Add-Only and first-release production UI/CLI).
func (s *Store) CreatePlaylist(ctx context.Context, name string, itemIDs []uint32) (model.PlaylistObject, bool) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		s.publishErrorSummary("Create Playlist", "Playlist name cannot be empty.")
		return model.PlaylistObject{}, false
	}

	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanManagePlaylists() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Create Playlist", "Creating playlists is disabled in Read-Only and Add-Only modes.")
		return model.PlaylistObject{}, false
	}
	writer := s.writer
	tok, ok := s.beginOpLocked("Create Playlist", 1)
	s.mu.Unlock()
	if !ok || writer == nil {
		return model.PlaylistObject{}, false
	}

	pl, err := writer.CreatePlaylist(ctx, trimmed, itemIDs)
	if err != nil {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, trimmed, device.FriendlyMessage(err)+" Reconnect and rescan before retrying.")
		s.finish(ctx, OperationSummary{
			Title:     "Create Playlist",
			Uncertain: []Failure{{Name: trimmed, Reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying."}},
		}, tok, false, false)
		return model.PlaylistObject{}, false
	}
	exists, err := writer.ObjectExists(ctx, pl.ID)
	if err != nil || !exists {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, trimmed, "Created, but couldn't confirm on the Zune. Reconnect and rescan.")
		s.finish(ctx, OperationSummary{
			Title:     "Create Playlist",
			Uncertain: []Failure{{Name: trimmed, Reason: "Created, but couldn't confirm on the Zune. Reconnect and rescan."}},
		}, tok, false, false)
		return model.PlaylistObject{}, false
	}

	s.mu.Lock()
	if s.ownsOpLocked(tok) && s.snapshot != nil {
		s.snapshot.Playlists = append(s.snapshot.Playlists, pl)
		s.snapshotDirty = true
		s.libraryVersion++
		s.index = library.NewIndex(*s.snapshot)
		sum := OperationSummary{Title: "Create Playlist", Succeeded: []string{pl.Name}}
		s.lastSummary = &sum
		s.activity = nil
		s.activeOpID = 0
		s.mu.Unlock()
		s.notify()
		return pl, true
	}
	s.recordStaleLocked(tok, "Create Playlist", trimmed, unpluggedMessage)
	s.mu.Unlock()
	return model.PlaylistObject{}, false
}

// UpdatePlaylist updates a native playlist's name and/or ordered track IDs.
// Requires Full Manage mode and verified preconditions.
func (s *Store) UpdatePlaylist(ctx context.Context, pl model.PlaylistObject) (model.PlaylistObject, bool) {
	trimmed := strings.TrimSpace(pl.Name)
	if trimmed == "" {
		s.publishErrorSummary("Update Playlist", "Playlist name cannot be empty.")
		return model.PlaylistObject{}, false
	}
	pl.Name = trimmed

	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanManagePlaylists() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Update Playlist", "Editing playlists requires Full Manage mode and verified preconditions.")
		return model.PlaylistObject{}, false
	}
	writer := s.writer
	tok, ok := s.beginOpLocked("Update Playlist", 1)
	s.mu.Unlock()
	if !ok || writer == nil {
		return model.PlaylistObject{}, false
	}

	oldID := pl.ID
	updated, err := writer.UpdatePlaylist(ctx, pl)
	if err != nil {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, pl.Name, device.FriendlyMessage(err)+" Reconnect and rescan before retrying.")
		s.finish(ctx, OperationSummary{
			Title:     "Update Playlist",
			Uncertain: []Failure{{Name: pl.Name, Reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying."}},
		}, tok, false, false)
		return model.PlaylistObject{}, false
	}
	exists, err := writer.ObjectExists(ctx, updated.ID)
	if err != nil || !exists {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, pl.Name, "Updated, but couldn't confirm on the Zune. Reconnect and rescan.")
		s.finish(ctx, OperationSummary{
			Title:     "Update Playlist",
			Uncertain: []Failure{{Name: pl.Name, Reason: "Updated, but couldn't confirm on the Zune. Reconnect and rescan."}},
		}, tok, false, false)
		return model.PlaylistObject{}, false
	}

	s.mu.Lock()
	if s.ownsOpLocked(tok) && s.snapshot != nil {
		found := false
		for i := range s.snapshot.Playlists {
			if s.snapshot.Playlists[i].ID == oldID || s.snapshot.Playlists[i].ID == updated.ID {
				s.snapshot.Playlists[i] = updated
				found = true
				break
			}
		}
		if !found {
			s.snapshot.Playlists = append(s.snapshot.Playlists, updated)
		}
		s.snapshotDirty = true
		s.libraryVersion++
		s.index = library.NewIndex(*s.snapshot)
		sum := OperationSummary{Title: "Update Playlist", Succeeded: []string{updated.Name}}
		s.lastSummary = &sum
		s.activity = nil
		s.activeOpID = 0
		s.mu.Unlock()
		s.notify()
		return updated, true
	}
	s.recordStaleLocked(tok, "Update Playlist", pl.Name, unpluggedMessage)
	s.mu.Unlock()
	return model.PlaylistObject{}, false
}

// DeletePlaylist removes only the playlist object on the Zune; songs stay intact.
// Requires Full Manage mode and verified preconditions.
func (s *Store) DeletePlaylist(ctx context.Context, playlistID uint32) bool {
	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanDelete() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Delete Playlist", "Deleting playlists requires Full Manage mode and verified preconditions.")
		return false
	}
	name := "Playlist"
	for _, p := range s.snapshot.Playlists {
		if p.ID == playlistID {
			name = p.Name
			break
		}
	}
	writer := s.writer
	tok, ok := s.beginOpLocked("Delete Playlist", 1)
	s.mu.Unlock()
	if !ok || writer == nil {
		return false
	}

	if err := writer.DeleteObject(ctx, playlistID); err != nil {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, name, device.FriendlyMessage(err)+" Reconnect and rescan before retrying.")
		s.finish(ctx, OperationSummary{
			Title:     "Delete Playlist",
			Uncertain: []Failure{{Name: name, Reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying."}},
		}, tok, false, false)
		return false
	}
	exists, err := writer.ObjectExists(ctx, playlistID)
	if err != nil {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, name, "Could not confirm deletion. Reconnect and rescan.")
		s.finish(ctx, OperationSummary{
			Title:     "Delete Playlist",
			Uncertain: []Failure{{Name: name, Reason: "Could not confirm deletion. Reconnect and rescan."}},
		}, tok, false, false)
		return false
	}
	if exists {
		s.finish(ctx, OperationSummary{
			Title:  "Delete Playlist",
			Failed: []Failure{{Name: name, Reason: "Playlist is still on the Zune after deleting."}},
		}, tok, false, false)
		return false
	}

	s.mu.Lock()
	if s.ownsOpLocked(tok) && s.snapshot != nil {
		pls := s.snapshot.Playlists
		for i, p := range pls {
			if p.ID == playlistID {
				s.snapshot.Playlists = append(pls[:i], pls[i+1:]...)
				break
			}
		}
		s.snapshotDirty = true
		s.libraryVersion++
		s.index = library.NewIndex(*s.snapshot)
		sum := OperationSummary{Title: "Delete Playlist", Succeeded: []string{name}}
		s.lastSummary = &sum
		s.activity = nil
		s.activeOpID = 0
		s.mu.Unlock()
		s.notify()
		return true
	}
	s.recordStaleLocked(tok, "Delete Playlist", name, unpluggedMessage)
	s.mu.Unlock()
	return false
}

func (s *Store) publishErrorSummary(title, reason string) {
	sum := OperationSummary{Title: title, Failed: []Failure{{Name: title, Reason: reason}}}
	s.mu.Lock()
	s.lastSummary = &sum
	s.mu.Unlock()
	s.notify()
}

func (s *Store) publishUncertainSummary(title, name, reason string) {
	sum := OperationSummary{Title: title, Uncertain: []Failure{{Name: name, Reason: reason}}}
	s.mu.Lock()
	s.lastSummary = &sum
	s.mu.Unlock()
	s.notify()
}
