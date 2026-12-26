//go:build darwin && cgo

package mtp

import (
	"context"
	"os"
	"time"

	"gogozune/internal/device"
	"gogozune/internal/local"
	"gogozune/internal/model"
)

const (
	connectTimeout  = 300 * time.Second
	callTimeout     = 90 * time.Second
	downloadTimeout = 600 * time.Second
)

// LiveDevice talks to a real Zune 30 via libmtp-zune, serializing every call
// through a single DeviceWorker with timeout circuit breaking.
type LiveDevice struct {
	worker  *device.Worker
	session *session // only touched inside worker bodies
}

// NewLiveDevice returns a new LiveDevice satisfying both ReadOnlyClient and WritableClient.
func NewLiveDevice() *LiveDevice {
	return &LiveDevice{
		worker: device.NewWorker(),
	}
}

func transferTimeout(bytes uint64) time.Duration {
	return callTimeout + time.Duration(bytes/1_000_000)*time.Second
}

func (d *LiveDevice) withSession(op string, timeout time.Duration, fn func(s *session) (any, error)) (any, error) {
	return d.worker.Run(op, timeout, func() (any, error) {
		if d.session == nil {
			return nil, device.NewError(device.KindNoDevice, op, "")
		}
		return fn(d.session)
	})
}

func (d *LiveDevice) Connect(_ context.Context, onProgress func(model.ConnectProgress)) (model.DeviceSnapshot, error) {
	val, err := d.worker.Run("connect", connectTimeout, func() (any, error) {
		if d.session != nil {
			d.session.close()
			d.session = nil
		}
		s, err := openSession(throttled(model.StageReadingObjects, onProgress))
		if err != nil {
			return nil, err
		}
		// Keep ownership local until the entire snapshot scan succeeds so failed
		// connects never leak an open session or leave half-initialized state.
		committed := false
		defer func() {
			if !committed {
				s.close()
			}
		}()

		items, itemErrs := s.listItems(throttled(model.StageReadingSongs, onProgress))
		if len(itemErrs) > 0 && len(items) == 0 {
			return nil, device.NewError(device.KindPartialLibrary, "read tracks", joinErrors(itemErrs))
		}
		if onProgress != nil {
			onProgress(model.ConnectProgress{Stage: model.StageReadingAlbums, Done: 0, Total: 0})
		}
		albums, err := s.listAlbums()
		if err != nil {
			return nil, err
		}
		playlists, plErrs := s.listPlaylists()
		folders, folderErrs := s.defaultFolders(), s.lastErrorMsgs
		allFiles, fileErrs := s.listAllFiles()
		pictures, videos := filterMediaFiles(allFiles, folders)
		storage, err := s.storage()
		if err != nil {
			return nil, err
		}

		var warnings []string
		libraryComplete := true
		if len(itemErrs) > 0 {
			libraryComplete = false
			warnings = append(warnings, "tracks: "+joinErrors(itemErrs))
		}
		if len(plErrs) > 0 {
			warnings = append(warnings, "playlists: "+joinErrors(plErrs))
		}
		if len(folderErrs) > 0 {
			warnings = append(warnings, "folders: "+joinErrors(folderErrs))
		}
		if len(fileErrs) > 0 {
			warnings = append(warnings, "files: "+joinErrors(fileErrs))
		}

		d.session = s
		committed = true
		return model.DeviceSnapshot{
			DeviceName:      s.deviceName(),
			Identity:        s.identity,
			Folders:         folders,
			Items:           items,
			Albums:          albums,
			Playlists:       playlists,
			Pictures:        pictures,
			Videos:          videos,
			Storage:         storage,
			LibraryComplete: libraryComplete,
			ReadWarnings:    warnings,
		}, nil
	})
	if err != nil {
		return model.DeviceSnapshot{}, err
	}
	return val.(model.DeviceSnapshot), nil
}

func throttled(stage model.ConnectStage, report func(model.ConnectProgress)) progressFunc {
	if report == nil {
		return nil
	}
	last := -1
	return func(done, total uint64) {
		step := int(total) / 200
		if step < 1 {
			step = 1
		}
		n := int(done)
		if n == int(total) || n/step != last {
			last = n / step
			report(model.ConnectProgress{Stage: stage, Done: n, Total: int(total)})
		}
	}
}

func (d *LiveDevice) RefreshStorage(_ context.Context) (model.StorageInfo, error) {
	val, err := d.withSession("read storage", callTimeout, func(s *session) (any, error) {
		return s.storage()
	})
	if err != nil {
		return model.StorageInfo{}, err
	}
	return val.(model.StorageInfo), nil
}

func (d *LiveDevice) ObjectExists(_ context.Context, id uint32) (bool, error) {
	val, err := d.withSession("check object", callTimeout, func(s *session) (any, error) {
		return s.objectExists(id)
	})
	if err != nil {
		return false, err
	}
	return val.(bool), nil
}

func (d *LiveDevice) Download(_ context.Context, id uint32, destPath string, onProgress func(model.TransferProgress)) error {
	_, err := d.withSession("copy to Mac", downloadTimeout, func(s *session) (any, error) {
		return nil, s.download(id, destPath, func(sent, total uint64) {
			if onProgress != nil {
				onProgress(model.TransferProgress{Sent: sent, Total: total})
			}
		})
	})
	return err
}

func (d *LiveDevice) DownloadFile(_ context.Context, id uint32, destPath string, onProgress func(model.TransferProgress)) error {
	_, err := d.withSession("download file", downloadTimeout, func(s *session) (any, error) {
		return nil, s.downloadFile(id, destPath, func(sent, total uint64) {
			if onProgress != nil {
				onProgress(model.TransferProgress{Sent: sent, Total: total})
			}
		})
	})
	return err
}

func (d *LiveDevice) ListFolders(_ context.Context) ([]model.FolderObject, error) {
	val, err := d.withSession("list folders", callTimeout, func(s *session) (any, error) {
		folders, errs := s.listFolders()
		if len(errs) > 0 && len(folders) == 0 {
			return nil, device.NewError(device.KindLibMTP, "list folders", joinErrors(errs))
		}
		return folders, nil
	})
	if err != nil {
		return nil, err
	}
	return val.([]model.FolderObject), nil
}

func (d *LiveDevice) ListAllFiles(_ context.Context) ([]model.MediaFile, error) {
	val, err := d.withSession("list files", callTimeout, func(s *session) (any, error) {
		files, errs := s.listAllFiles()
		if len(errs) > 0 && len(files) == 0 {
			return nil, device.NewError(device.KindLibMTP, "list files", joinErrors(errs))
		}
		return files, nil
	})
	if err != nil {
		return nil, err
	}
	return val.([]model.MediaFile), nil
}

func (d *LiveDevice) SendPicture(_ context.Context, filePath string, onProgress func(model.TransferProgress)) (model.MediaFile, error) {
	info, _ := os.Stat(filePath)
	var size uint64
	if info != nil {
		size = uint64(info.Size())
	}
	val, err := d.withSession("send picture", transferTimeout(size), func(s *session) (any, error) {
		return s.sendMediaFile(filePath, model.MediaKindPicture, func(sent, total uint64) {
			if onProgress != nil {
				onProgress(model.TransferProgress{Sent: sent, Total: total})
			}
		})
	})
	if err != nil {
		return model.MediaFile{}, err
	}
	return val.(model.MediaFile), nil
}

func (d *LiveDevice) SendVideo(_ context.Context, filePath string, onProgress func(model.TransferProgress)) (model.MediaFile, error) {
	info, _ := os.Stat(filePath)
	var size uint64
	if info != nil {
		size = uint64(info.Size())
	}
	val, err := d.withSession("send video", transferTimeout(size), func(s *session) (any, error) {
		return s.sendMediaFile(filePath, model.MediaKindVideo, func(sent, total uint64) {
			if onProgress != nil {
				onProgress(model.TransferProgress{Sent: sent, Total: total})
			}
		})
	})
	if err != nil {
		return model.MediaFile{}, err
	}
	return val.(model.MediaFile), nil
}

func (d *LiveDevice) AlbumArt(_ context.Context, albumID uint32) ([]byte, error) {
	val, err := d.withSession("read album art", callTimeout, func(s *session) (any, error) {
		return s.albumArt(albumID)
	})
	if err != nil {
		return nil, err
	}
	return val.([]byte), nil
}

func (d *LiveDevice) SendSong(_ context.Context, song local.Song, onProgress func(model.TransferProgress)) (model.MediaItem, error) {
	val, err := d.withSession("copy to Zune", transferTimeout(song.FileSize), func(s *session) (any, error) {
		return s.sendTrack(song, func(sent, total uint64) {
			if onProgress != nil {
				onProgress(model.TransferProgress{Sent: sent, Total: total})
			}
		})
	})
	if err != nil {
		return model.MediaItem{}, err
	}
	return val.(model.MediaItem), nil
}

func (d *LiveDevice) UpdateTrackMetadata(_ context.Context, id uint32, edit model.TrackMetadataEdit) error {
	_, err := d.withSession("update track metadata", callTimeout, func(s *session) (any, error) {
		return nil, s.updateTrackMetadata(id, edit)
	})
	return err
}

func (d *LiveDevice) CreateAlbum(_ context.Context, name, artist string, itemIDs []uint32) (model.AlbumObject, error) {
	val, err := d.withSession("create album", callTimeout, func(s *session) (any, error) {
		return s.createAlbum(name, artist, itemIDs)
	})
	if err != nil {
		return model.AlbumObject{}, err
	}
	return val.(model.AlbumObject), nil
}

func (d *LiveDevice) UpdateAlbum(_ context.Context, album model.AlbumObject) error {
	_, err := d.withSession("update album", callTimeout, func(s *session) (any, error) {
		return nil, s.updateAlbum(album)
	})
	return err
}

func (d *LiveDevice) SetAlbumArt(_ context.Context, albumID uint32, art local.AlbumArt) error {
	_, err := d.withSession("set album art", callTimeout, func(s *session) (any, error) {
		return nil, s.setAlbumArt(albumID, art)
	})
	return err
}

func (d *LiveDevice) CreatePlaylist(_ context.Context, name string, itemIDs []uint32) (model.PlaylistObject, error) {
	val, err := d.withSession("create playlist", callTimeout, func(s *session) (any, error) {
		return s.createPlaylist(name, itemIDs)
	})
	if err != nil {
		return model.PlaylistObject{}, err
	}
	return val.(model.PlaylistObject), nil
}

func (d *LiveDevice) UpdatePlaylist(_ context.Context, playlist model.PlaylistObject) (model.PlaylistObject, error) {
	val, err := d.withSession("update playlist", callTimeout, func(s *session) (any, error) {
		return s.updatePlaylist(playlist)
	})
	if err != nil {
		return model.PlaylistObject{}, err
	}
	return val.(model.PlaylistObject), nil
}

func (d *LiveDevice) DeleteObject(_ context.Context, id uint32) error {
	_, err := d.withSession("delete", callTimeout, func(s *session) (any, error) {
		return nil, s.deleteObject(id)
	})
	return err
}

func (d *LiveDevice) Disconnect(_ context.Context) error {
	if d.worker.IsStuck() {
		return device.NewError(device.KindNotResponding, "disconnect", "worker stuck")
	}
	_, err := d.worker.Run("disconnect", 30*time.Second, func() (any, error) {
		if d.session != nil {
			d.session.close()
			d.session = nil
		}
		return nil, nil
	})
	// Stop the serial worker goroutine so unplug/reconnect cycles don't leak goroutines.
	d.worker.Close()
	if err != nil && !device.IsStuck(err) {
		// Treat closing an already-closed worker as idempotent success.
		if de, ok := err.(*device.Error); ok && de.Kind == device.KindNoDevice {
			return nil
		}
	}
	return err
}

func joinErrors(errs []string) string {
	if len(errs) == 0 {
		return ""
	}
	out := errs[0]
	for _, e := range errs[1:] {
		out += "\n" + e
	}
	return out
}
