package local

// Song represents an MP3 on the Mac with parsed ID3 tags and metadata.
type Song struct {
	Path            string
	Title           string
	Artist          string
	Album           string
	AlbumArtist     string // empty when absent
	TrackNumber     int    // 0 when unknown
	Year            int    // 0 when unknown
	Genre           string
	DurationMs      int
	FileSize        uint64
	EmbeddedArtwork []byte
}

// EffectiveAlbumArtist returns AlbumArtist if set, otherwise Artist.
func (s Song) EffectiveAlbumArtist() string {
	if s.AlbumArtist != "" {
		return s.AlbumArtist
	}
	return s.Artist
}

// AlbumArt holds a Zune-compatible JPEG thumbnail (<= 240x240).
type AlbumArt struct {
	JPEG   []byte
	Width  int
	Height int
}
