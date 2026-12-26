package device

import (
	"context"

	"gogozune/internal/local"
	"gogozune/internal/model"
)

// ReadOnlyClient exposes only non-mutating device operations.
// Default connections, browsing, search, previews, backups, and read-only CLI
// commands depend solely on this interface.
type ReadOnlyClient interface {
	Connect(ctx context.Context, onProgress func(model.ConnectProgress)) (model.DeviceSnapshot, error)
	RefreshStorage(ctx context.Context) (model.StorageInfo, error)
	ObjectExists(ctx context.Context, id uint32) (bool, error)
	Download(ctx context.Context, id uint32, destPath string, onProgress func(model.TransferProgress)) error
	DownloadFile(ctx context.Context, id uint32, destPath string, onProgress func(model.TransferProgress)) error
	ListFolders(ctx context.Context) ([]model.FolderObject, error)
	ListAllFiles(ctx context.Context) ([]model.MediaFile, error)
	AlbumArt(ctx context.Context, albumID uint32) ([]byte, error)
	Disconnect(ctx context.Context) error
}

// AddTrackClient exposes the minimal mutating surface required for confirmed
// Add-Only track transfers: send track, attach/create album, set cover art on
// newly created albums, and read back verification via ReadOnlyClient.
type AddTrackClient interface {
	ReadOnlyClient
	SendSong(ctx context.Context, song local.Song, onProgress func(model.TransferProgress)) (model.MediaItem, error)
	CreateAlbum(ctx context.Context, name, artist string, itemIDs []uint32) (model.AlbumObject, error)
	UpdateAlbum(ctx context.Context, album model.AlbumObject) error
	SetAlbumArt(ctx context.Context, albumID uint32, art local.AlbumArt) error
}

// WritableClient extends AddTrackClient with full-management operations.
// First-release production entrypoints restrict writes to AddTrackClient.
type WritableClient interface {
	AddTrackClient
	UpdateTrackMetadata(ctx context.Context, id uint32, edit model.TrackMetadataEdit) error
	CreatePlaylist(ctx context.Context, name string, itemIDs []uint32) (model.PlaylistObject, error)
	UpdatePlaylist(ctx context.Context, playlist model.PlaylistObject) (model.PlaylistObject, error)
	SendPicture(ctx context.Context, filePath string, onProgress func(model.TransferProgress)) (model.MediaFile, error)
	SendVideo(ctx context.Context, filePath string, onProgress func(model.TransferProgress)) (model.MediaFile, error)
	DeleteObject(ctx context.Context, id uint32) error
}
