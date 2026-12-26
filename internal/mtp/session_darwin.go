//go:build darwin && cgo

package mtp

/*
#cgo CFLAGS: -I${SRCDIR}/../../../.local-build/mtp/include
#cgo LDFLAGS: -L${SRCDIR}/../../../.local-build/mtp/lib -lmtp -Wl,-rpath,${SRCDIR}/../../../.local-build/mtp/lib
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include "bridge.h"
*/
import "C"

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/cgo"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"gogozune/internal/device"
	"gogozune/internal/local"
	"gogozune/internal/model"
)

var libmtpInitOnce sync.Once

type progressFunc func(sent, total uint64)

//export gogozuneProgressCB
func gogozuneProgressCB(sent, total C.uint64_t, data unsafe.Pointer) C.int {
	if data != nil {
		h := cgo.Handle(uintptr(data))
		if fn, ok := h.Value().(progressFunc); ok && fn != nil {
			fn(uint64(sent), uint64(total))
		}
	}
	// Never cancel mid-file: stopping a transfer midway can leave the Zune stuck.
	return 0
}

// session wraps one open libmtp device. Not thread-safe: only DeviceWorker calls it.
type session struct {
	dev           *C.LIBMTP_mtpdevice_t
	identity      model.DeviceIdentity
	lastErrorMsgs []string
}

func mtpzDataPresent() bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(home, ".mtpz-data"))
	return err == nil && !info.IsDir() && info.Size() > 0
}

func openSession(onProgress progressFunc) (*session, error) {
	libmtpInitOnce.Do(func() {
		C.LIBMTP_Init()
	})

	var raw *C.LIBMTP_raw_device_t
	var count C.int
	status := C.LIBMTP_Detect_Raw_Devices(&raw, &count)
	if raw != nil {
		defer C.free(unsafe.Pointer(raw))
	}
	if status != C.LIBMTP_ERROR_NONE || count <= 0 || raw == nil {
		return nil, device.NewError(device.KindNoDevice, "connect", "")
	}

	// Strictly filter for Microsoft Zune (045E:0710) and refuse ambiguous multi-device setups.
	slice := unsafe.Slice(raw, int(count))
	var candidates []C.LIBMTP_raw_device_t
	for _, r := range slice {
		if uint16(r.device_entry.vendor_id) == model.ZuneVendorID &&
			uint16(r.device_entry.product_id) == model.ZuneProductID {
			candidates = append(candidates, r)
		}
	}
	if len(candidates) == 0 {
		return nil, device.NewError(device.KindWrongDevice, "connect", "no 045E:0710 device found")
	}
	if len(candidates) > 1 {
		return nil, device.NewError(device.KindMultipleDevices, "connect",
			fmt.Sprintf("found %d matching Zune candidates", len(candidates)))
	}

	target := candidates[0]
	h := cgo.NewHandle(onProgress)
	defer h.Delete()

	// Capture C stdout during open because libmtp reports MTPZ handshake
	// outcomes via LIBMTP_INFO (stdout) instead of LIBMTP_Get_Errorstack.
	var dev *C.LIBMTP_mtpdevice_t
	capturedOut := captureCStdout(func() {
		dev = C.gz_open_raw_device(&target, C.uintptr_t(h))
	})
	if capturedOut != "" {
		_, _ = os.Stdout.WriteString(capturedOut)
	}
	if dev == nil {
		return nil, device.NewError(device.KindLibMTP, "connect", "Could not open the Zune.")
	}

	s := &session{dev: dev}
	hasMTPZ := mtpzDataPresent()

	// Inspect both the error stack and captured stdout: libmtp.c can return a
	// non-nil device pointer even when MTPZ authentication failed.
	openErrs := s.drainErrorStack()
	mtpzVerified, authFailed, authReason := ParseMTPZStatus(capturedOut, "", hasMTPZ, openErrs)

	s.identity = model.DeviceIdentity{
		VendorID:        uint16(target.device_entry.vendor_id),
		ProductID:       uint16(target.device_entry.product_id),
		Manufacturer:    cStringFree(C.LIBMTP_Get_Manufacturername(dev)),
		Model:           cStringFree(C.LIBMTP_Get_Modelname(dev)),
		FirmwareVersion: cStringFree(C.LIBMTP_Get_Deviceversion(dev)),
		MTPZDataPresent: hasMTPZ,
		MTPZVerified:    mtpzVerified,
	}

	// Stop immediately on MTPZ authentication failure to protect the library.
	if authFailed {
		s.close()
		kind := device.KindMTPZAuthFailed
		if !hasMTPZ {
			kind = device.KindMTPZMissing
		}
		return nil, device.NewError(kind, "connect", authReason)
	}

	// Clear any benign non-auth enumeration messages before returning.
	s.drainErrorStack()
	return s, nil
}

// captureCStdout redirects fd 1 to a pipe for the duration of fn so C printf/fprintf(stdout)
// output from libmtp can be inspected reliably.
func captureCStdout(fn func()) string {
	C.fflush(C.stdout)
	origFD, err := syscall.Dup(syscall.Stdout)
	if err != nil {
		fn()
		return ""
	}
	defer syscall.Close(origFD)

	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		fn()
		return ""
	}
	rFile := os.NewFile(uintptr(p[0]), "libmtp-stdout-r")
	defer rFile.Close()

	var buf strings.Builder
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(&buf, rFile)
	}()

	if err := syscall.Dup2(p[1], syscall.Stdout); err != nil {
		_ = syscall.Close(p[1])
		<-done
		fn()
		return ""
	}
	_ = syscall.Close(p[1])

	func() {
		defer func() {
			C.fflush(C.stdout)
			_ = syscall.Dup2(origFD, syscall.Stdout)
		}()
		fn()
	}()
	<-done
	return buf.String()
}

func (s *session) close() {
	if s.dev != nil {
		C.LIBMTP_Release_Device(s.dev)
		s.dev = nil
	}
}

func (s *session) deviceName() string {
	name := cStringFree(C.LIBMTP_Get_Friendlyname(s.dev))
	if name == "" {
		return "Zune"
	}
	return name
}

func (s *session) storage() (model.StorageInfo, error) {
	if C.LIBMTP_Get_Storage(s.dev, C.LIBMTP_STORAGE_SORTBY_NOTSORTED) != 0 {
		return model.StorageInfo{}, s.error("read storage")
	}
	var info model.StorageInfo
	for node := s.dev.storage; node != nil; node = node.next {
		info.CapacityBytes += uint64(node.MaxCapacity)
		info.FreeBytes += uint64(node.FreeSpaceInBytes)
	}
	return info, nil
}

func (s *session) listItems(onProgress progressFunc) ([]model.MediaItem, []string) {
	h := cgo.NewHandle(onProgress)
	defer h.Delete()

	var items []model.MediaItem
	for node := C.gz_get_tracklisting(s.dev, C.uintptr_t(h)); node != nil; {
		next := node.next
		items = append(items, convertTrack(node))
		C.LIBMTP_destroy_track_t(node)
		node = next
	}
	errs := s.drainErrorStack()
	return items, errs
}

func (s *session) listAlbums() ([]model.AlbumObject, error) {
	var albums []model.AlbumObject
	for node := C.LIBMTP_Get_Album_List(s.dev); node != nil; {
		next := node.next
		n := int(node.no_tracks)
		var ids []uint32
		if n > 0 && node.tracks != nil {
			ids = make([]uint32, n)
			for i := 0; i < n; i++ {
				ids[i] = uint32(C.gz_album_track_at(node, C.uint32_t(i)))
			}
		}
		albums = append(albums, model.AlbumObject{
			ID:      uint32(node.album_id),
			Name:    goString(node.name),
			Artist:  goString(node.artist),
			ItemIDs: ids,
		})
		C.LIBMTP_destroy_album_t(node)
		node = next
	}
	// Never silently ignore album list errors even if some albums were returned;
	// a partial album list would risk creating duplicate album objects.
	if errs := s.drainErrorStack(); len(errs) > 0 {
		return nil, device.NewError(device.KindAlbumListFailed, "read albums", strings.Join(errs, "\n"))
	}
	return albums, nil
}

func (s *session) defaultFolders() model.DeviceFolders {
	return model.DeviceFolders{
		Music:    uint32(s.dev.default_music_folder),
		Playlist: uint32(s.dev.default_playlist_folder),
		Picture:  uint32(s.dev.default_picture_folder),
		Video:    uint32(s.dev.default_video_folder),
	}
}

func (s *session) listFolders() ([]model.FolderObject, []string) {
	root := C.LIBMTP_Get_Folder_List(s.dev)
	if root == nil {
		return nil, s.drainErrorStack()
	}
	defer C.LIBMTP_destroy_folder_t(root)

	var out []model.FolderObject
	var walk func(node *C.LIBMTP_folder_t)
	walk = func(node *C.LIBMTP_folder_t) {
		for cur := node; cur != nil; cur = cur.sibling {
			out = append(out, model.FolderObject{
				ID:       uint32(cur.folder_id),
				ParentID: uint32(cur.parent_id),
				Name:     goString(cur.name),
			})
			if cur.child != nil {
				walk(cur.child)
			}
		}
	}
	walk(root)
	return out, s.drainErrorStack()
}

func (s *session) listAllFiles() ([]model.MediaFile, []string) {
	h := cgo.NewHandle(progressFunc(nil))
	defer h.Delete()

	var out []model.MediaFile
	for node := C.gz_get_filelisting(s.dev, C.uintptr_t(h)); node != nil; {
		next := node.next
		kind, format := classifyFileType(node.filetype)
		out = append(out, model.MediaFile{
			ID:       uint32(node.item_id),
			ParentID: uint32(node.parent_id),
			Kind:     kind,
			FileName: goString(node.filename),
			FileSize: uint64(node.filesize),
			Format:   format,
		})
		C.LIBMTP_destroy_file_t(node)
		node = next
	}
	return out, s.drainErrorStack()
}

func classifyFileType(ft C.LIBMTP_filetype_t) (model.MediaKind, model.MediaFormat) {
	switch ft {
	case C.LIBMTP_FILETYPE_JPEG:
		return model.MediaKindPicture, model.FormatJPEG
	case C.LIBMTP_FILETYPE_PNG:
		return model.MediaKindPicture, model.FormatPNG
	case C.LIBMTP_FILETYPE_WMV:
		return model.MediaKindVideo, model.FormatWMV
	case C.LIBMTP_FILETYPE_MP4:
		return model.MediaKindVideo, model.FormatMP4
	case C.LIBMTP_FILETYPE_MP3:
		return model.MediaKindAudio, model.FormatMP3
	case C.LIBMTP_FILETYPE_M4A:
		return model.MediaKindAudio, model.FormatM4A
	case C.LIBMTP_FILETYPE_WMA:
		return model.MediaKindAudio, model.FormatWMA
	default:
		return "", model.FormatOther
	}
}

func filterMediaFiles(all []model.MediaFile, folders model.DeviceFolders) (pictures, videos []model.MediaFile) {
	for _, f := range all {
		switch f.Kind {
		case model.MediaKindPicture:
			// Keep only pictures (exclude album art/association files stored under album/music folders if any).
			if folders.Picture != 0 && folders.Picture != 0xffffffff && f.ParentID != 0 {
				if f.ParentID == folders.Picture || (f.ParentID != folders.Music && f.ParentID != folders.Playlist) {
					pictures = append(pictures, f)
				}
			} else {
				pictures = append(pictures, f)
			}
		case model.MediaKindVideo:
			videos = append(videos, f)
		}
	}
	return pictures, videos
}

func (s *session) downloadFile(id uint32, destPath string, onProgress progressFunc) error {
	cPath := C.CString(destPath)
	defer C.free(unsafe.Pointer(cPath))

	h := cgo.NewHandle(onProgress)
	defer h.Delete()

	if C.gz_get_file_to_file(s.dev, C.uint32_t(id), cPath, C.uintptr_t(h)) != 0 {
		return s.error(fmt.Sprintf("download file %d", id))
	}
	return nil
}

func (s *session) sendMediaFile(filePath string, kind model.MediaKind, onProgress progressFunc) (model.MediaFile, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return model.MediaFile{}, err
	}
	ext := strings.ToLower(filepath.Ext(filePath))
	var ft C.LIBMTP_filetype_t
	var format model.MediaFormat
	var parentID C.uint32_t

	switch kind {
	case model.MediaKindPicture:
		parentID = s.dev.default_picture_folder
		if ext == ".png" {
			ft = C.LIBMTP_FILETYPE_PNG
			format = model.FormatPNG
		} else {
			ft = C.LIBMTP_FILETYPE_JPEG
			format = model.FormatJPEG
		}
	case model.MediaKindVideo:
		parentID = s.dev.default_video_folder
		if ext == ".mp4" || ext == ".m4v" {
			ft = C.LIBMTP_FILETYPE_MP4
			format = model.FormatMP4
		} else {
			ft = C.LIBMTP_FILETYPE_WMV
			format = model.FormatWMV
		}
	default:
		return model.MediaFile{}, fmt.Errorf("unsupported media kind: %s", kind)
	}
	if uint32(parentID) == 0xffffffff {
		parentID = 0
	}

	fd := C.LIBMTP_new_file_t()
	if fd == nil {
		return model.MediaFile{}, s.error("allocate file")
	}
	defer C.LIBMTP_destroy_file_t(fd)

	fd.filename = C.CString(filepath.Base(filePath))
	fd.filesize = C.uint64_t(info.Size())
	fd.filetype = ft
	fd.parent_id = parentID
	fd.storage_id = 0

	cPath := C.CString(filePath)
	defer C.free(unsafe.Pointer(cPath))

	h := cgo.NewHandle(onProgress)
	defer h.Delete()

	if C.gz_send_file_from_file(s.dev, cPath, fd, C.uintptr_t(h)) != 0 {
		return model.MediaFile{}, s.error(fmt.Sprintf("send '%s' to Zune", filepath.Base(filePath)))
	}
	return model.MediaFile{
		ID:       uint32(fd.item_id),
		ParentID: uint32(fd.parent_id),
		Kind:     kind,
		FileName: filepath.Base(filePath),
		FileSize: uint64(info.Size()),
		Format:   format,
	}, nil
}

func (s *session) listPlaylists() ([]model.PlaylistObject, []string) {
	var playlists []model.PlaylistObject
	for node := C.LIBMTP_Get_Playlist_List(s.dev); node != nil; {
		next := node.next
		n := int(node.no_tracks)
		var ids []uint32
		if n > 0 && node.tracks != nil {
			ids = make([]uint32, n)
			for i := 0; i < n; i++ {
				ids[i] = uint32(C.gz_playlist_track_at(node, C.uint32_t(i)))
			}
		}
		playlists = append(playlists, model.PlaylistObject{
			ID:      uint32(node.playlist_id),
			Name:    goString(node.name),
			ItemIDs: ids,
		})
		C.LIBMTP_destroy_playlist_t(node)
		node = next
	}
	// Preserve playlist enumeration errors separately so optional read issues are visible.
	return playlists, s.drainErrorStack()
}

func (s *session) objectExists(id uint32) (bool, error) {
	switch C.LIBMTP_Object_Exists_On_Device(s.dev, C.uint32_t(id)) {
	case 1:
		return true, nil
	case 0:
		return false, nil
	default:
		return false, s.error(fmt.Sprintf("check object %d", id))
	}
}

func (s *session) download(id uint32, destPath string, onProgress progressFunc) error {
	cPath := C.CString(destPath)
	defer C.free(unsafe.Pointer(cPath))

	h := cgo.NewHandle(onProgress)
	defer h.Delete()

	if C.gz_get_track_to_file(s.dev, C.uint32_t(id), cPath, C.uintptr_t(h)) != 0 {
		return s.error(fmt.Sprintf("copy %d to Mac", id))
	}
	return nil
}

func (s *session) albumArt(albumID uint32) ([]byte, error) {
	sample := C.LIBMTP_new_filesampledata_t()
	if sample == nil {
		return nil, nil
	}
	defer C.LIBMTP_destroy_filesampledata_t(sample)

	if C.LIBMTP_Get_Representative_Sample(s.dev, C.uint32_t(albumID), sample) != 0 {
		s.clearErrors()
		return nil, nil
	}
	if sample.size == 0 || sample.data == nil {
		return nil, nil
	}
	return C.GoBytes(unsafe.Pointer(sample.data), C.int(sample.size)), nil
}

func (s *session) sendTrack(song local.Song, onProgress progressFunc) (model.MediaItem, error) {
	track := C.LIBMTP_new_track_t()
	if track == nil {
		return model.MediaItem{}, s.error("allocate track")
	}
	defer C.LIBMTP_destroy_track_t(track)

	// libmtp frees these C strings inside LIBMTP_destroy_track_t.
	track.title = C.CString(song.Title)
	track.artist = C.CString(song.Artist)
	track.album = C.CString(song.Album)
	track.genre = C.CString(song.Genre)
	if song.Year > 0 {
		track.date = C.CString(fmt.Sprintf("%04d0101T000000.0", song.Year))
	}
	track.filename = C.CString(filepath.Base(song.Path))
	if song.TrackNumber > 0 {
		if song.TrackNumber > 65535 {
			track.tracknumber = 65535
		} else {
			track.tracknumber = C.uint16_t(song.TrackNumber)
		}
	}
	if song.DurationMs > 0 {
		track.duration = C.uint32_t(song.DurationMs)
	}
	track.filesize = C.uint64_t(song.FileSize)
	track.filetype = C.LIBMTP_FILETYPE_MP3
	track.parent_id = s.dev.default_music_folder
	track.storage_id = 0

	cPath := C.CString(song.Path)
	defer C.free(unsafe.Pointer(cPath))

	h := cgo.NewHandle(onProgress)
	defer h.Delete()

	if C.gz_send_track_from_file(s.dev, cPath, track, C.uintptr_t(h)) != 0 {
		return model.MediaItem{}, s.error(fmt.Sprintf("copy '%s' to Zune", song.Title))
	}
	return convertTrack(track), nil
}

func (s *session) updateTrackMetadata(id uint32, edit model.TrackMetadataEdit) error {
	setStr := func(prop C.LIBMTP_property_t, val string, label string) error {
		cs := C.CString(val)
		defer C.free(unsafe.Pointer(cs))
		if C.LIBMTP_Set_Object_String(s.dev, C.uint32_t(id), prop, cs) != 0 {
			return s.error(fmt.Sprintf("update track %d %s", id, label))
		}
		return nil
	}
	// Update only explicitly modified properties so duration, bitrate, sample rate,
	// play counts, and ratings are never overwritten with zero values.
	if edit.Title != nil {
		if err := setStr(C.LIBMTP_PROPERTY_Name, *edit.Title, "title"); err != nil {
			return err
		}
	}
	if edit.Artist != nil {
		if err := setStr(C.LIBMTP_PROPERTY_Artist, *edit.Artist, "artist"); err != nil {
			return err
		}
	}
	if edit.Album != nil {
		if err := setStr(C.LIBMTP_PROPERTY_AlbumName, *edit.Album, "album"); err != nil {
			return err
		}
	}
	if edit.Genre != nil {
		if err := setStr(C.LIBMTP_PROPERTY_Genre, *edit.Genre, "genre"); err != nil {
			return err
		}
	}
	if edit.TrackNumber != nil {
		trk := *edit.TrackNumber
		if trk < 0 {
			trk = 0
		} else if trk > 65535 {
			trk = 65535
		}
		if C.LIBMTP_Set_Object_u16(s.dev, C.uint32_t(id), C.LIBMTP_PROPERTY_Track, C.uint16_t(trk)) != 0 {
			return s.error(fmt.Sprintf("update track %d track number", id))
		}
	}
	return nil
}

func (s *session) createAlbum(name, artist string, itemIDs []uint32) (model.AlbumObject, error) {
	album := s.newAlbum(name, artist, itemIDs)
	defer C.LIBMTP_destroy_album_t(album)

	if C.LIBMTP_Create_New_Album(s.dev, album) != 0 {
		return model.AlbumObject{}, s.error(fmt.Sprintf("create album '%s'", name))
	}
	return model.AlbumObject{
		ID:      uint32(album.album_id),
		Name:    name,
		Artist:  artist,
		ItemIDs: append([]uint32(nil), itemIDs...),
	}, nil
}

func (s *session) updateAlbum(obj model.AlbumObject) error {
	album := s.newAlbum(obj.Name, obj.Artist, obj.ItemIDs)
	defer C.LIBMTP_destroy_album_t(album)
	album.album_id = C.uint32_t(obj.ID)

	if C.LIBMTP_Update_Album(s.dev, album) != 0 {
		return s.error(fmt.Sprintf("update album '%s'", obj.Name))
	}
	return nil
}

func (s *session) setAlbumArt(albumID uint32, art local.AlbumArt) error {
	if len(art.JPEG) == 0 {
		return nil
	}
	sample := C.LIBMTP_new_filesampledata_t()
	if sample == nil {
		return s.error("allocate album art")
	}
	defer C.LIBMTP_destroy_filesampledata_t(sample)

	buf := C.malloc(C.size_t(len(art.JPEG)))
	if buf == nil {
		return s.error("allocate album art buffer")
	}
	C.memcpy(buf, unsafe.Pointer(&art.JPEG[0]), C.size_t(len(art.JPEG)))
	sample.data = (*C.char)(buf)
	sample.size = C.uint64_t(len(art.JPEG))
	sample.width = C.uint32_t(art.Width)
	sample.height = C.uint32_t(art.Height)
	sample.filetype = C.LIBMTP_FILETYPE_JPEG

	if C.LIBMTP_Send_Representative_Sample(s.dev, C.uint32_t(albumID), sample) != 0 {
		return s.error("set album art")
	}
	return nil
}

func (s *session) createPlaylist(name string, itemIDs []uint32) (model.PlaylistObject, error) {
	pl := s.newPlaylist(name, itemIDs)
	if pl == nil {
		return model.PlaylistObject{}, s.error("allocate playlist")
	}
	defer C.LIBMTP_destroy_playlist_t(pl)

	if C.LIBMTP_Create_New_Playlist(s.dev, pl) != 0 {
		return model.PlaylistObject{}, s.error(fmt.Sprintf("create playlist '%s'", name))
	}
	return model.PlaylistObject{
		ID:      uint32(pl.playlist_id),
		Name:    name,
		ItemIDs: append([]uint32(nil), itemIDs...),
	}, nil
}

func (s *session) updatePlaylist(obj model.PlaylistObject) (model.PlaylistObject, error) {
	pl := s.newPlaylist(obj.Name, obj.ItemIDs)
	if pl == nil {
		return model.PlaylistObject{}, s.error("allocate playlist")
	}
	defer C.LIBMTP_destroy_playlist_t(pl)
	pl.playlist_id = C.uint32_t(obj.ID)

	if C.LIBMTP_Update_Playlist(s.dev, pl) != 0 {
		return model.PlaylistObject{}, s.error(fmt.Sprintf("update playlist '%s'", obj.Name))
	}
	// libmtp documents that playlist_id may change on update; return the device's ID.
	return model.PlaylistObject{
		ID:      uint32(pl.playlist_id),
		Name:    obj.Name,
		ItemIDs: append([]uint32(nil), obj.ItemIDs...),
	}, nil
}

func (s *session) newPlaylist(name string, itemIDs []uint32) *C.LIBMTP_playlist_t {
	pl := C.LIBMTP_new_playlist_t()
	if pl == nil {
		return nil
	}
	pl.name = C.CString(name)
	if len(itemIDs) > 0 {
		size := C.size_t(len(itemIDs)) * C.size_t(unsafe.Sizeof(C.uint32_t(0)))
		ptr := (*C.uint32_t)(C.malloc(size))
		dst := unsafe.Slice(ptr, len(itemIDs))
		for i, id := range itemIDs {
			dst[i] = C.uint32_t(id)
		}
		C.gz_set_playlist_tracks(pl, ptr, C.uint32_t(len(itemIDs)))
	}
	pl.parent_id = 0
	pl.storage_id = 0
	return pl
}

func (s *session) deleteObject(id uint32) error {
	if C.LIBMTP_Delete_Object(s.dev, C.uint32_t(id)) != 0 {
		return s.error(fmt.Sprintf("delete %d", id))
	}
	return nil
}

func (s *session) newAlbum(name, artist string, itemIDs []uint32) *C.LIBMTP_album_t {
	album := C.LIBMTP_new_album_t()
	album.name = C.CString(name)
	album.artist = C.CString(artist)
	if len(itemIDs) > 0 {
		size := C.size_t(len(itemIDs)) * C.size_t(unsafe.Sizeof(C.uint32_t(0)))
		ptr := (*C.uint32_t)(C.malloc(size))
		dst := unsafe.Slice(ptr, len(itemIDs))
		for i, id := range itemIDs {
			dst[i] = C.uint32_t(id)
		}
		C.gz_set_album_tracks(album, ptr, C.uint32_t(len(itemIDs)))
	}
	album.parent_id = 0
	album.storage_id = 0
	return album
}

func (s *session) drainErrorStack() []string {
	var msgs []string
	for node := C.LIBMTP_Get_Errorstack(s.dev); node != nil; node = node.next {
		if node.error_text != nil {
			msgs = append(msgs, C.GoString(node.error_text))
		}
	}
	C.LIBMTP_Clear_Errorstack(s.dev)
	return msgs
}

func (s *session) clearErrors() {
	C.LIBMTP_Clear_Errorstack(s.dev)
}

func (s *session) error(op string) error {
	msgs := s.drainErrorStack()
	raw := "The Zune reported an error."
	if len(msgs) > 0 {
		raw = strings.Join(msgs, "\n")
	}
	return device.NewError(device.KindLibMTP, op, raw)
}

func convertTrack(t *C.LIBMTP_track_t) model.MediaItem {
	return model.MediaItem{
		ID:          uint32(t.item_id),
		Kind:        model.MediaKindAudio,
		Title:       goString(t.title),
		Artist:      goString(t.artist),
		Album:       goString(t.album),
		Genre:       goString(t.genre),
		TrackNumber: int(t.tracknumber),
		DurationMs:  int(t.duration),
		FileSize:    uint64(t.filesize),
		FileName:    goString(t.filename),
		Format:      convertFormat(t.filetype),
	}
}

func convertFormat(ft C.LIBMTP_filetype_t) model.MediaFormat {
	switch ft {
	case C.LIBMTP_FILETYPE_MP3:
		return model.FormatMP3
	case C.LIBMTP_FILETYPE_M4A, C.LIBMTP_FILETYPE_MP4:
		return model.FormatM4A
	case C.LIBMTP_FILETYPE_WMA:
		return model.FormatWMA
	default:
		return model.FormatOther
	}
}

func goString(p *C.char) string {
	if p == nil {
		return ""
	}
	return C.GoString(p)
}

func cStringFree(p *C.char) string {
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p)
}
