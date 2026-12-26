package model

import (
	"strconv"
	"strings"
)

// MediaKind identifies the type of media stored on the Zune.
type MediaKind string

const (
	MediaKindAudio   MediaKind = "audio"
	MediaKindPicture MediaKind = "picture"
	MediaKindVideo   MediaKind = "video"
)

// MediaFormat identifies the media container/codec reported by libmtp.
type MediaFormat string

const (
	FormatMP3   MediaFormat = "mp3"
	FormatM4A   MediaFormat = "m4a"
	FormatWMA   MediaFormat = "wma"
	FormatJPEG  MediaFormat = "jpeg"
	FormatPNG   MediaFormat = "png"
	FormatWMV   MediaFormat = "wmv"
	FormatMP4   MediaFormat = "mp4"
	FormatOther MediaFormat = "other"
)

// MediaItem represents a track stored on the Zune.
type MediaItem struct {
	ID          uint32
	Kind        MediaKind
	Title       string
	Artist      string
	Album       string
	Genre       string
	TrackNumber int // 0 when unknown
	DurationMs  int
	FileSize    uint64
	FileName    string
	Format      MediaFormat
}

// TrackMetadataEdit describes a partial update to an existing track's tags.
// Nil fields are left untouched on the device so unrelated properties are never clobbered.
type TrackMetadataEdit struct {
	Title       *string
	Artist      *string
	Album       *string
	Genre       *string
	TrackNumber *int
}

// IsEmpty reports whether no fields are requested for update.
func (e TrackMetadataEdit) IsEmpty() bool {
	return e.Title == nil && e.Artist == nil && e.Album == nil && e.Genre == nil && e.TrackNumber == nil
}

// AlbumObject represents the Zune's own album entry, which groups songs in its
// menus and holds the representative cover art. Artist is the album artist.
type AlbumObject struct {
	ID      uint32
	Name    string
	Artist  string
	ItemIDs []uint32
}

// PlaylistObject represents a native playlist stored on the Zune.
// ItemIDs preserves the playlist's exact playback order.
type PlaylistObject struct {
	ID      uint32
	Name    string
	ItemIDs []uint32
}

// StorageInfo describes total and free bytes on the device storage.
type StorageInfo struct {
	CapacityBytes uint64
	FreeBytes     uint64
}

// DeviceIdentity holds hardware, firmware, and MTPZ authentication details
// verified before any write operation is allowed.
type DeviceIdentity struct {
	VendorID        uint16
	ProductID       uint16
	Manufacturer    string
	Model           string
	FirmwareVersion string
	MTPZDataPresent bool
	MTPZVerified    bool
}

// IsZuneCandidate reports whether the USB VID/PID matches the Microsoft Zune family.
func (d DeviceIdentity) IsZuneCandidate() bool {
	return d.VendorID == ZuneVendorID && d.ProductID == ZuneProductID
}

// IsSupportedModel reports whether the device identifies as a Microsoft Zune
// candidate (VID/PID alone is insufficient because multiple models share it).
func (d DeviceIdentity) IsSupportedModel() bool {
	if !d.IsZuneCandidate() {
		return false
	}
	model := strings.ToLower(strings.TrimSpace(d.Model))
	mfg := strings.ToLower(strings.TrimSpace(d.Manufacturer))
	if model == "" || !strings.Contains(model, "zune") {
		return false
	}
	if mfg != "" && !strings.Contains(mfg, "microsoft") {
		return false
	}
	return true
}

// IsFirmware33 reports whether FirmwareVersion corresponds to stock Zune 3.3
// (e.g. "03.30.00039.00-00435", "3.30", or "3.3").
func (d DeviceIdentity) IsFirmware33() bool {
	v := strings.TrimSpace(d.FirmwareVersion)
	if v == "" {
		return false
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return false
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil || major != 3 {
		return false
	}
	minorStr := parts[1]
	if idx := strings.IndexAny(minorStr, "-_ "); idx >= 0 {
		minorStr = minorStr[:idx]
	}
	minor, err := strconv.Atoi(minorStr)
	if err != nil {
		return false
	}
	return minor == 3 || minor == 30
}

// FolderObject represents a directory on the Zune storage.
type FolderObject struct {
	ID       uint32
	ParentID uint32
	Name     string
}

// DeviceFolders records the device's default MTP object folder IDs (0xffffffff when unset).
type DeviceFolders struct {
	Music    uint32
	Playlist uint32
	Picture  uint32
	Video    uint32
}

// MediaFile represents a picture or video file stored on the Zune.
type MediaFile struct {
	ID       uint32
	ParentID uint32
	Kind     MediaKind
	FileName string
	FileSize uint64
	Format   MediaFormat
}

// DeviceSnapshot contains everything read from the Zune upon connection.
type DeviceSnapshot struct {
	DeviceName      string
	Identity        DeviceIdentity
	Folders         DeviceFolders
	Items           []MediaItem
	Albums          []AlbumObject
	Playlists       []PlaylistObject
	Pictures        []MediaFile
	Videos          []MediaFile
	Storage         StorageInfo
	LibraryComplete bool
	ReadWarnings    []string
}

// Clone returns a deep copy of the snapshot so callers can mutate safely.
func (s DeviceSnapshot) Clone() DeviceSnapshot {
	out := s
	out.Items = append([]MediaItem(nil), s.Items...)
	out.Albums = make([]AlbumObject, len(s.Albums))
	for i, a := range s.Albums {
		a.ItemIDs = append([]uint32(nil), a.ItemIDs...)
		out.Albums[i] = a
	}
	out.Playlists = make([]PlaylistObject, len(s.Playlists))
	for i, p := range s.Playlists {
		p.ItemIDs = append([]uint32(nil), p.ItemIDs...)
		out.Playlists[i] = p
	}
	out.Pictures = append([]MediaFile(nil), s.Pictures...)
	out.Videos = append([]MediaFile(nil), s.Videos...)
	out.ReadWarnings = append([]string(nil), s.ReadWarnings...)
	return out
}

const (
	ZuneVendorID  uint16 = 0x045E
	ZuneProductID uint16 = 0x0710
)

// ConnectStage identifies the three weighted phases of connecting to a Zune.
type ConnectStage int

const (
	StageReadingObjects ConnectStage = iota
	StageReadingSongs
	StageReadingAlbums
)

func (s ConnectStage) String() string {
	switch s {
	case StageReadingObjects:
		return "readingObjects"
	case StageReadingSongs:
		return "readingSongs"
	case StageReadingAlbums:
		return "readingAlbums"
	default:
		return "unknown"
	}
}

// ConnectProgress reports progress during connect enumeration.
type ConnectProgress struct {
	Stage ConnectStage
	Done  int
	Total int
}

// TransferProgress reports progress for an individual file upload or download.
type TransferProgress struct {
	Sent  uint64
	Total uint64
}
