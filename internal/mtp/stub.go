//go:build !darwin || !cgo

package mtp

import (
	"context"

	"gogozune/internal/device"
	"gogozune/internal/local"
	"gogozune/internal/model"
)

// LiveDevice stub compiled when CGO or macOS is disabled.
type LiveDevice struct{}

func NewLiveDevice() *LiveDevice { return &LiveDevice{} }

func errUnavailable(op string) error {
	return device.NewError(device.KindNoDevice, op, "libmtp requires building on macOS with CGO_ENABLED=1")
}

func (d *LiveDevice) Connect(context.Context, func(model.ConnectProgress)) (model.DeviceSnapshot, error) {
	return model.DeviceSnapshot{}, errUnavailable("connect")
}
func (d *LiveDevice) RefreshStorage(context.Context) (model.StorageInfo, error) {
	return model.StorageInfo{}, errUnavailable("read storage")
}
func (d *LiveDevice) ObjectExists(context.Context, uint32) (bool, error) {
	return false, errUnavailable("check object")
}
func (d *LiveDevice) Download(context.Context, uint32, string, func(model.TransferProgress)) error {
	return errUnavailable("download")
}
func (d *LiveDevice) DownloadFile(context.Context, uint32, string, func(model.TransferProgress)) error {
	return errUnavailable("download file")
}
func (d *LiveDevice) ListFolders(context.Context) ([]model.FolderObject, error) {
	return nil, errUnavailable("list folders")
}
func (d *LiveDevice) ListAllFiles(context.Context) ([]model.MediaFile, error) {
	return nil, errUnavailable("list files")
}
func (d *LiveDevice) SendPicture(context.Context, string, func(model.TransferProgress)) (model.MediaFile, error) {
	return model.MediaFile{}, errUnavailable("send picture")
}
func (d *LiveDevice) SendVideo(context.Context, string, func(model.TransferProgress)) (model.MediaFile, error) {
	return model.MediaFile{}, errUnavailable("send video")
}
func (d *LiveDevice) AlbumArt(context.Context, uint32) ([]byte, error) {
	return nil, errUnavailable("read album art")
}
func (d *LiveDevice) SendSong(context.Context, local.Song, func(model.TransferProgress)) (model.MediaItem, error) {
	return model.MediaItem{}, errUnavailable("send song")
}
func (d *LiveDevice) UpdateTrackMetadata(context.Context, uint32, model.TrackMetadataEdit) error {
	return errUnavailable("update track metadata")
}
func (d *LiveDevice) CreateAlbum(context.Context, string, string, []uint32) (model.AlbumObject, error) {
	return model.AlbumObject{}, errUnavailable("create album")
}
func (d *LiveDevice) UpdateAlbum(context.Context, model.AlbumObject) error {
	return errUnavailable("update album")
}
func (d *LiveDevice) SetAlbumArt(context.Context, uint32, local.AlbumArt) error {
	return errUnavailable("set album art")
}
func (d *LiveDevice) CreatePlaylist(context.Context, string, []uint32) (model.PlaylistObject, error) {
	return model.PlaylistObject{}, errUnavailable("create playlist")
}
func (d *LiveDevice) UpdatePlaylist(context.Context, model.PlaylistObject) (model.PlaylistObject, error) {
	return model.PlaylistObject{}, errUnavailable("update playlist")
}
func (d *LiveDevice) DeleteObject(context.Context, uint32) error {
	return errUnavailable("delete")
}
func (d *LiveDevice) Disconnect(context.Context) error { return nil }
