package fakedevice

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"gogozune/internal/device"
	"gogozune/internal/local"
	"gogozune/internal/model"
)

// FakeZuneDevice is an in-memory WritableClient for offline unit tests.
type FakeZuneDevice struct {
	mu sync.Mutex

	Snapshot     model.DeviceSnapshot
	ArtByAlbum   map[uint32][]byte
	FileContents map[uint32][]byte
	NextID       uint32

	// Programmable hooks / fault injection
	ConnectErr              error
	ConnectHook             func(onProgress func(model.ConnectProgress)) error
	RefreshErr              error
	ObjectExistsHook        func(id uint32) (bool, error)
	DownloadHook            func(id uint32, destPath string, onProgress func(model.TransferProgress)) error
	AlbumArtHook            func(albumID uint32) ([]byte, error)
	SendSongHook            func(song local.Song, onProgress func(model.TransferProgress)) (model.MediaItem, error)
	UpdateTrackMetadataHook func(id uint32, edit model.TrackMetadataEdit) error
	CreateAlbumHook         func(name, artist string, itemIDs []uint32) (model.AlbumObject, error)
	UpdateAlbumHook         func(album model.AlbumObject) error
	SetAlbumArtHook         func(albumID uint32, art local.AlbumArt) error
	DeleteHook              func(id uint32) error

	// Recorded calls
	DisconnectCalls  int
	SentSongs        []local.Song
	UpdatedTracks    []model.MediaItem
	CreatedAlbums    []model.AlbumObject
	UpdatedAlbums    []model.AlbumObject
	CreatedPlaylists []model.PlaylistObject
	UpdatedPlaylists []model.PlaylistObject
	SetArtCalls      map[uint32]local.AlbumArt
	DeletedIDs       []uint32
	Operations       []string
}

func NewFakeZuneDevice(snap model.DeviceSnapshot) *FakeZuneDevice {
	if snap.Identity.VendorID == 0 {
		snap.Identity = model.DeviceIdentity{
			VendorID:        model.ZuneVendorID,
			ProductID:       model.ZuneProductID,
			Manufacturer:    "Microsoft",
			Model:           "Zune",
			FirmwareVersion: "03.30.00039.00-00435",
			MTPZDataPresent: true,
			MTPZVerified:    true,
		}
	}
	return &FakeZuneDevice{
		Snapshot:     snap.Clone(),
		ArtByAlbum:   make(map[uint32][]byte),
		FileContents: make(map[uint32][]byte),
		SetArtCalls:  make(map[uint32]local.AlbumArt),
		NextID:       1000,
	}
}

func (f *FakeZuneDevice) Connect(_ context.Context, onProgress func(model.ConnectProgress)) (model.DeviceSnapshot, error) {
	f.mu.Lock()
	f.Operations = append(f.Operations, "connect")
	hook := f.ConnectHook
	connErr := f.ConnectErr
	f.mu.Unlock()

	if hook != nil {
		if err := hook(onProgress); err != nil {
			return model.DeviceSnapshot{}, err
		}
	}
	if connErr != nil {
		return model.DeviceSnapshot{}, connErr
	}
	if onProgress != nil {
		onProgress(model.ConnectProgress{Stage: model.StageReadingObjects, Done: 1, Total: 1})
		onProgress(model.ConnectProgress{Stage: model.StageReadingSongs, Done: 1, Total: 1})
		onProgress(model.ConnectProgress{Stage: model.StageReadingAlbums, Done: 0, Total: 0})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Snapshot.Clone(), nil
}

func (f *FakeZuneDevice) RefreshStorage(_ context.Context) (model.StorageInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Operations = append(f.Operations, "refreshStorage")
	if f.RefreshErr != nil {
		return model.StorageInfo{}, f.RefreshErr
	}
	return f.Snapshot.Storage, nil
}

func (f *FakeZuneDevice) DownloadFile(ctx context.Context, id uint32, destPath string, onProgress func(model.TransferProgress)) error {
	f.mu.Lock()
	f.Operations = append(f.Operations, fmt.Sprintf("downloadfile:%d", id))
	data, ok := f.FileContents[id]
	f.mu.Unlock()
	if !ok {
		return f.Download(ctx, id, destPath, onProgress)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(destPath, data, 0o644); err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(model.TransferProgress{Sent: uint64(len(data)), Total: uint64(len(data))})
	}
	return nil
}

func (f *FakeZuneDevice) ListFolders(_ context.Context) ([]model.FolderObject, error) {
	return []model.FolderObject{
		{ID: 1, Name: "Music"},
		{ID: 2, Name: "Playlists"},
		{ID: 3, Name: "Pictures"},
		{ID: 4, Name: "Videos"},
	}, nil
}

func (f *FakeZuneDevice) ListAllFiles(_ context.Context) ([]model.MediaFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []model.MediaFile
	out = append(out, f.Snapshot.Pictures...)
	out = append(out, f.Snapshot.Videos...)
	return out, nil
}

func (f *FakeZuneDevice) SendPicture(_ context.Context, filePath string, onProgress func(model.TransferProgress)) (model.MediaFile, error) {
	return f.sendMedia(filePath, model.MediaKindPicture, model.FormatJPEG, onProgress)
}

func (f *FakeZuneDevice) SendVideo(_ context.Context, filePath string, onProgress func(model.TransferProgress)) (model.MediaFile, error) {
	return f.sendMedia(filePath, model.MediaKindVideo, model.FormatWMV, onProgress)
}

func (f *FakeZuneDevice) sendMedia(filePath string, kind model.MediaKind, fmtType model.MediaFormat, onProgress func(model.TransferProgress)) (model.MediaFile, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return model.MediaFile{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.NextID++
	mf := model.MediaFile{
		ID:       f.NextID,
		Kind:     kind,
		FileName: filepath.Base(filePath),
		FileSize: uint64(len(data)),
		Format:   fmtType,
	}
	f.FileContents[mf.ID] = data
	if kind == model.MediaKindPicture {
		f.Snapshot.Pictures = append(f.Snapshot.Pictures, mf)
	} else {
		f.Snapshot.Videos = append(f.Snapshot.Videos, mf)
	}
	f.Operations = append(f.Operations, "sendmedia:"+mf.FileName)
	if onProgress != nil {
		onProgress(model.TransferProgress{Sent: mf.FileSize, Total: mf.FileSize})
	}
	return mf, nil
}

func (f *FakeZuneDevice) ObjectExists(_ context.Context, id uint32) (bool, error) {
	f.mu.Lock()
	hook := f.ObjectExistsHook
	f.Operations = append(f.Operations, fmt.Sprintf("exists:%d", id))
	f.mu.Unlock()

	if hook != nil {
		return hook(id)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, it := range f.Snapshot.Items {
		if it.ID == id {
			return true, nil
		}
	}
	for _, a := range f.Snapshot.Albums {
		if a.ID == id {
			return true, nil
		}
	}
	for _, p := range f.Snapshot.Playlists {
		if p.ID == id {
			return true, nil
		}
	}
	for _, pic := range f.Snapshot.Pictures {
		if pic.ID == id {
			return true, nil
		}
	}
	for _, vid := range f.Snapshot.Videos {
		if vid.ID == id {
			return true, nil
		}
	}
	return false, nil
}

func (f *FakeZuneDevice) Download(_ context.Context, id uint32, destPath string, onProgress func(model.TransferProgress)) error {
	f.mu.Lock()
	hook := f.DownloadHook
	f.Operations = append(f.Operations, fmt.Sprintf("download:%d", id))
	f.mu.Unlock()

	if hook != nil {
		return hook(id, destPath, onProgress)
	}
	f.mu.Lock()
	var item *model.MediaItem
	for i := range f.Snapshot.Items {
		if f.Snapshot.Items[i].ID == id {
			cp := f.Snapshot.Items[i]
			item = &cp
			break
		}
	}
	data, hasData := f.FileContents[id]
	f.mu.Unlock()

	if item == nil {
		return device.NewError(device.KindLibMTP, "download", "object not found")
	}
	if !hasData {
		data = make([]byte, item.FileSize)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(destPath, data, 0o644); err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(model.TransferProgress{Sent: uint64(len(data)), Total: uint64(len(data))})
	}
	return nil
}

func (f *FakeZuneDevice) AlbumArt(_ context.Context, albumID uint32) ([]byte, error) {
	f.mu.Lock()
	hook := f.AlbumArtHook
	f.Operations = append(f.Operations, fmt.Sprintf("art:%d", albumID))
	f.mu.Unlock()

	if hook != nil {
		return hook(albumID)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if data, ok := f.ArtByAlbum[albumID]; ok {
		return append([]byte(nil), data...), nil
	}
	return nil, nil
}

func (f *FakeZuneDevice) SendSong(_ context.Context, song local.Song, onProgress func(model.TransferProgress)) (model.MediaItem, error) {
	f.mu.Lock()
	hook := f.SendSongHook
	f.Operations = append(f.Operations, "send:"+song.Title)
	f.mu.Unlock()

	if hook != nil {
		item, err := hook(song, onProgress)
		if err == nil {
			f.mu.Lock()
			f.SentSongs = append(f.SentSongs, song)
			f.mu.Unlock()
		}
		return item, err
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.NextID++
	item := model.MediaItem{
		ID:          f.NextID,
		Kind:        model.MediaKindAudio,
		Title:       song.Title,
		Artist:      song.Artist,
		Album:       song.Album,
		Genre:       song.Genre,
		TrackNumber: song.TrackNumber,
		DurationMs:  song.DurationMs,
		FileSize:    song.FileSize,
		FileName:    filepath.Base(song.Path),
		Format:      model.FormatMP3,
	}
	f.Snapshot.Items = append(f.Snapshot.Items, item)
	if f.Snapshot.Storage.FreeBytes >= song.FileSize {
		f.Snapshot.Storage.FreeBytes -= song.FileSize
	}
	f.SentSongs = append(f.SentSongs, song)
	if onProgress != nil {
		onProgress(model.TransferProgress{Sent: song.FileSize, Total: song.FileSize})
	}
	return item, nil
}

func (f *FakeZuneDevice) UpdateTrackMetadata(_ context.Context, id uint32, edit model.TrackMetadataEdit) error {
	f.mu.Lock()
	hook := f.UpdateTrackMetadataHook
	f.Operations = append(f.Operations, fmt.Sprintf("uptrack:%d", id))
	f.mu.Unlock()

	if hook != nil {
		return hook(id, edit)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.Snapshot.Items {
		if f.Snapshot.Items[i].ID == id {
			if edit.Title != nil {
				f.Snapshot.Items[i].Title = *edit.Title
			}
			if edit.Artist != nil {
				f.Snapshot.Items[i].Artist = *edit.Artist
			}
			if edit.Album != nil {
				f.Snapshot.Items[i].Album = *edit.Album
			}
			if edit.Genre != nil {
				f.Snapshot.Items[i].Genre = *edit.Genre
			}
			if edit.TrackNumber != nil {
				f.Snapshot.Items[i].TrackNumber = *edit.TrackNumber
			}
			f.UpdatedTracks = append(f.UpdatedTracks, f.Snapshot.Items[i])
			return nil
		}
	}
	return device.NewError(device.KindLibMTP, "update track metadata", "track not found")
}

func (f *FakeZuneDevice) CreateAlbum(_ context.Context, name, artist string, itemIDs []uint32) (model.AlbumObject, error) {
	f.mu.Lock()
	hook := f.CreateAlbumHook
	f.Operations = append(f.Operations, "mkalbum:"+name)
	f.mu.Unlock()

	if hook != nil {
		return hook(name, artist, itemIDs)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.NextID++
	a := model.AlbumObject{
		ID:      f.NextID,
		Name:    name,
		Artist:  artist,
		ItemIDs: append([]uint32(nil), itemIDs...),
	}
	f.Snapshot.Albums = append(f.Snapshot.Albums, a)
	f.CreatedAlbums = append(f.CreatedAlbums, a)
	return a, nil
}

func (f *FakeZuneDevice) UpdateAlbum(_ context.Context, album model.AlbumObject) error {
	f.mu.Lock()
	hook := f.UpdateAlbumHook
	f.Operations = append(f.Operations, fmt.Sprintf("upalbum:%d", album.ID))
	f.mu.Unlock()

	if hook != nil {
		return hook(album)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.Snapshot.Albums {
		if f.Snapshot.Albums[i].ID == album.ID {
			f.Snapshot.Albums[i] = album
			f.UpdatedAlbums = append(f.UpdatedAlbums, album)
			return nil
		}
	}
	return device.NewError(device.KindLibMTP, "update album", "album not found")
}

func (f *FakeZuneDevice) SetAlbumArt(_ context.Context, albumID uint32, art local.AlbumArt) error {
	f.mu.Lock()
	hook := f.SetAlbumArtHook
	f.Operations = append(f.Operations, fmt.Sprintf("setart:%d", albumID))
	f.mu.Unlock()

	if hook != nil {
		return hook(albumID, art)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ArtByAlbum[albumID] = append([]byte(nil), art.JPEG...)
	f.SetArtCalls[albumID] = art
	return nil
}

func (f *FakeZuneDevice) CreatePlaylist(_ context.Context, name string, itemIDs []uint32) (model.PlaylistObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Operations = append(f.Operations, "mkplaylist:"+name)
	f.NextID++
	pl := model.PlaylistObject{
		ID:      f.NextID,
		Name:    name,
		ItemIDs: append([]uint32(nil), itemIDs...),
	}
	f.Snapshot.Playlists = append(f.Snapshot.Playlists, pl)
	f.CreatedPlaylists = append(f.CreatedPlaylists, pl)
	return pl, nil
}

func (f *FakeZuneDevice) UpdatePlaylist(_ context.Context, playlist model.PlaylistObject) (model.PlaylistObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Operations = append(f.Operations, fmt.Sprintf("upplaylist:%d", playlist.ID))
	for i := range f.Snapshot.Playlists {
		if f.Snapshot.Playlists[i].ID == playlist.ID {
			cp := model.PlaylistObject{
				ID:      playlist.ID,
				Name:    playlist.Name,
				ItemIDs: append([]uint32(nil), playlist.ItemIDs...),
			}
			f.Snapshot.Playlists[i] = cp
			f.UpdatedPlaylists = append(f.UpdatedPlaylists, cp)
			return cp, nil
		}
	}
	return model.PlaylistObject{}, device.NewError(device.KindLibMTP, "update playlist", "playlist not found")
}

func (f *FakeZuneDevice) DeleteObject(_ context.Context, id uint32) error {
	f.mu.Lock()
	hook := f.DeleteHook
	f.Operations = append(f.Operations, fmt.Sprintf("delete:%d", id))
	f.mu.Unlock()

	if hook != nil {
		return hook(id)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, it := range f.Snapshot.Items {
		if it.ID == id {
			f.Snapshot.Storage.FreeBytes += it.FileSize
			f.Snapshot.Items = append(f.Snapshot.Items[:i], f.Snapshot.Items[i+1:]...)
			f.DeletedIDs = append(f.DeletedIDs, id)
			return nil
		}
	}
	for i, a := range f.Snapshot.Albums {
		if a.ID == id {
			f.Snapshot.Albums = append(f.Snapshot.Albums[:i], f.Snapshot.Albums[i+1:]...)
			f.DeletedIDs = append(f.DeletedIDs, id)
			return nil
		}
	}
	for i, p := range f.Snapshot.Playlists {
		if p.ID == id {
			f.Snapshot.Playlists = append(f.Snapshot.Playlists[:i], f.Snapshot.Playlists[i+1:]...)
			f.DeletedIDs = append(f.DeletedIDs, id)
			return nil
		}
	}
	for i, pic := range f.Snapshot.Pictures {
		if pic.ID == id {
			f.Snapshot.Pictures = append(f.Snapshot.Pictures[:i], f.Snapshot.Pictures[i+1:]...)
			f.DeletedIDs = append(f.DeletedIDs, id)
			return nil
		}
	}
	for i, vid := range f.Snapshot.Videos {
		if vid.ID == id {
			f.Snapshot.Videos = append(f.Snapshot.Videos[:i], f.Snapshot.Videos[i+1:]...)
			f.DeletedIDs = append(f.DeletedIDs, id)
			return nil
		}
	}
	return device.NewError(device.KindLibMTP, "delete", "object not found")
}

func (f *FakeZuneDevice) Disconnect(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.DisconnectCalls++
	f.Operations = append(f.Operations, "disconnect")
	return nil
}
