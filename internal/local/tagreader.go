package local

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/unicode/norm"
)

var (
	// ErrEmptyFile is returned when a file has zero bytes.
	ErrEmptyFile = errors.New("empty file")
)

// ReadTag reads ID3v2.2 / v2.3 / v2.4 / ID3v1 tags and MP3 duration from path.
// All text values are normalized to Unicode NFC so accented characters display
// cleanly on Zune hardware.
func ReadTag(path string) (Song, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Song{}, err
	}
	if info.Size() == 0 {
		return Song{}, ErrEmptyFile
	}

	f, err := os.Open(path)
	if err != nil {
		return Song{}, err
	}
	defer f.Close()

	song := Song{
		Path:     path,
		FileSize: uint64(info.Size()),
	}

	// Parse ID3v2 header if present.
	var audioOffset int64
	header := make([]byte, 10)
	if _, err := io.ReadFull(f, header); err == nil && string(header[:3]) == "ID3" {
		version := header[3]
		flags := header[5]
		tagSize := decodeSyncSafe(header[6:10])
		audioOffset = int64(10 + tagSize)
		if flags&0x10 != 0 { // footer present (ID3v2.4)
			audioOffset += 10
		}
		if tagSize > 0 && tagSize <= 32*1024*1024 {
			tagData := make([]byte, tagSize)
			if _, err := io.ReadFull(f, tagData); err == nil {
				if flags&0x80 != 0 && version < 4 {
					tagData = removeUnsync(tagData)
				}
				parseID3v2(version, flags, tagData, &song)
			}
		}
	}

	// Fallback to ID3v1 if key fields are still missing and file is large enough.
	if info.Size() >= 128 && (song.Title == "" || song.Artist == "" || song.Album == "") {
		buf := make([]byte, 128)
		if _, err := f.ReadAt(buf, info.Size()-128); err == nil && string(buf[:3]) == "TAG" {
			parseID3v1(buf, &song)
		}
	}

	// Compute duration from MP3 frames / Xing / VBRI header.
	audioSize := info.Size() - audioOffset
	if info.Size() >= 128 {
		var tail [3]byte
		if _, err := f.ReadAt(tail[:], info.Size()-128); err == nil && string(tail[:]) == "TAG" {
			audioSize -= 128
		}
	}
	if audioSize > 0 {
		song.DurationMs = estimateMP3DurationMs(f, audioOffset, audioSize)
	}

	// Fallback title to filename without extension.
	if song.Title == "" {
		base := filepath.Base(path)
		ext := filepath.Ext(base)
		song.Title = norm.NFC.String(strings.TrimSuffix(base, ext))
	}

	// Normalize all text fields to NFC.
	song.Title = cleanNFC(song.Title)
	song.Artist = cleanNFC(song.Artist)
	song.Album = cleanNFC(song.Album)
	song.AlbumArtist = cleanNFC(song.AlbumArtist)
	song.Genre = cleanNFC(song.Genre)

	return song, nil
}

func cleanNFC(s string) string {
	return norm.NFC.String(strings.TrimSpace(strings.TrimRight(s, "\x00")))
}

func decodeSyncSafe(b []byte) int {
	if len(b) < 4 {
		return 0
	}
	return int(b[0]&0x7F)<<21 | int(b[1]&0x7F)<<14 | int(b[2]&0x7F)<<7 | int(b[3]&0x7F)
}

func removeUnsync(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		out = append(out, data[i])
		if data[i] == 0xFF && i+1 < len(data) && data[i+1] == 0x00 {
			i++
		}
	}
	return out
}

func parseID3v2(version, flags byte, data []byte, song *Song) {
	pos := 0
	// Skip extended header when present.
	if flags&0x40 != 0 && len(data) >= 4 {
		var extSize int
		if version == 4 {
			extSize = decodeSyncSafe(data[:4])
			pos = extSize
		} else if version == 3 {
			extSize = int(binary.BigEndian.Uint32(data[:4]))
			pos = 4 + extSize
		}
	}

	for pos < len(data) {
		var id string
		var size int
		var frameFlags uint16

		if version == 2 {
			if pos+6 > len(data) {
				break
			}
			if data[pos] == 0 {
				break
			}
			id = string(data[pos : pos+3])
			size = int(data[pos+3])<<16 | int(data[pos+4])<<8 | int(data[pos+5])
			pos += 6
		} else {
			if pos+10 > len(data) {
				break
			}
			if data[pos] == 0 {
				break
			}
			id = string(data[pos : pos+4])
			if version == 4 {
				size = decodeSyncSafe(data[pos+4 : pos+8])
			} else {
				size = int(binary.BigEndian.Uint32(data[pos+4 : pos+8]))
			}
			frameFlags = binary.BigEndian.Uint16(data[pos+8 : pos+10])
			pos += 10
		}

		if size <= 0 || pos+size > len(data) {
			break
		}
		payload := data[pos : pos+size]
		pos += size

		if version == 4 && frameFlags&0x0002 != 0 {
			payload = removeUnsync(payload)
		}
		// Skip compressed or encrypted frames.
		if version >= 3 && (frameFlags&0x0008 != 0 || frameFlags&0x0004 != 0) {
			continue
		}

		applyID3v2Frame(id, payload, song)
	}
}

func applyID3v2Frame(id string, payload []byte, song *Song) {
	if len(payload) == 0 {
		return
	}
	switch id {
	case "TIT2", "TT2":
		if s := decodeTextFrame(payload); s != "" {
			song.Title = s
		}
	case "TPE1", "TP1":
		if s := decodeTextFrame(payload); s != "" {
			song.Artist = s
		}
	case "TALB", "TAL":
		if s := decodeTextFrame(payload); s != "" {
			song.Album = s
		}
	case "TPE2", "TP2":
		if s := decodeTextFrame(payload); s != "" {
			song.AlbumArtist = s
		}
	case "TRCK", "TRK":
		song.TrackNumber = parseTrackNumber(decodeTextFrame(payload))
	case "TYER", "TYE", "TDRC", "TDR":
		if y := parseYear(decodeTextFrame(payload)); y > 0 {
			song.Year = y
		}
	case "TCON", "TCO":
		if s := parseGenre(decodeTextFrame(payload)); s != "" {
			song.Genre = s
		}
	case "APIC":
		if img := parseAPIC(payload); len(img) > 0 && len(song.EmbeddedArtwork) == 0 {
			song.EmbeddedArtwork = img
		}
	case "PIC":
		if img := parsePIC(payload); len(img) > 0 && len(song.EmbeddedArtwork) == 0 {
			song.EmbeddedArtwork = img
		}
	}
}

func decodeTextFrame(payload []byte) string {
	if len(payload) < 2 {
		return ""
	}
	enc := payload[0]
	raw := payload[1:]
	// Stop at the first terminator only when empty multi-value lists follow.
	return decodeID3String(enc, raw)
}

func decodeID3String(enc byte, raw []byte) string {
	switch enc {
	case 0: // ISO-8859-1 (with UTF-8 and GBK/GB18030 fallback for legacy Chinese tags)
		raw = trimNull1(raw)
		if len(raw) == 0 {
			return ""
		}
		if hasHighByte(raw) {
			if utf8.Valid(raw) {
				return string(raw)
			}
			if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); err == nil && utf8.Valid(decoded) {
				return string(decoded)
			}
		}
		return latin1ToString(raw)
	case 1: // UTF-16 with BOM
		return decodeUTF16WithBOM(raw)
	case 2: // UTF-16BE without BOM
		return decodeUTF16BE(raw)
	case 3: // UTF-8
		return string(trimNull1(raw))
	default:
		if utf8.Valid(raw) {
			return string(trimNull1(raw))
		}
		return latin1ToString(trimNull1(raw))
	}
}

func hasHighByte(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return true
		}
	}
	return false
}

func trimNull1(b []byte) []byte {
	if idx := bytes.IndexByte(b, 0); idx >= 0 {
		b = b[:idx]
	}
	return b
}

func latin1ToString(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b))
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return sb.String()
}

func decodeUTF16WithBOM(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	if b[0] == 0xFF && b[1] == 0xFE {
		return decodeUTF16LE(b[2:])
	}
	if b[0] == 0xFE && b[1] == 0xFF {
		return decodeUTF16BE(b[2:])
	}
	return decodeUTF16LE(b)
}

func decodeUTF16LE(b []byte) string {
	n := len(b) / 2
	u := make([]uint16, 0, n)
	for i := 0; i+1 < len(b); i += 2 {
		v := uint16(b[i]) | uint16(b[i+1])<<8
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return string(utf16.Decode(u))
}

func decodeUTF16BE(b []byte) string {
	n := len(b) / 2
	u := make([]uint16, 0, n)
	for i := 0; i+1 < len(b); i += 2 {
		v := uint16(b[i])<<8 | uint16(b[i+1])
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return string(utf16.Decode(u))
}

func parseAPIC(payload []byte) []byte {
	if len(payload) < 4 {
		return nil
	}
	enc := payload[0]
	rest := payload[1:]
	// MIME type (null-terminated ISO-8859-1)
	mimeEnd := bytes.IndexByte(rest, 0)
	if mimeEnd < 0 || mimeEnd+2 > len(rest) {
		return nil
	}
	// Picture type byte follows MIME terminator.
	afterType := rest[mimeEnd+2:]
	descEnd := findStringTerminator(afterType, enc)
	if descEnd < 0 || descEnd >= len(afterType) {
		return nil
	}
	img := afterType[descEnd:]
	if len(img) == 0 {
		return nil
	}
	out := make([]byte, len(img))
	copy(out, img)
	return out
}

func parsePIC(payload []byte) []byte {
	if len(payload) < 6 {
		return nil
	}
	enc := payload[0]
	// 3-byte image format + 1-byte picture type
	afterType := payload[5:]
	descEnd := findStringTerminator(afterType, enc)
	if descEnd < 0 || descEnd >= len(afterType) {
		return nil
	}
	img := afterType[descEnd:]
	if len(img) == 0 {
		return nil
	}
	out := make([]byte, len(img))
	copy(out, img)
	return out
}

func findStringTerminator(b []byte, enc byte) int {
	if enc == 1 || enc == 2 {
		for i := 0; i+1 < len(b); i += 2 {
			if b[i] == 0 && b[i+1] == 0 {
				return i + 2
			}
		}
		return -1
	}
	idx := bytes.IndexByte(b, 0)
	if idx < 0 {
		return -1
	}
	return idx + 1
}

func parseTrackNumber(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func parseYear(s string) int {
	s = strings.TrimSpace(s)
	if len(s) >= 4 {
		s = s[:4]
	}
	y, err := strconv.Atoi(s)
	if err != nil || y < 1000 || y > 9999 {
		return 0
	}
	return y
}

func parseGenre(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "(") {
		if end := strings.IndexByte(s, ')'); end > 1 {
			numStr := s[1:end]
			if idx, err := strconv.Atoi(numStr); err == nil {
				if name := id3v1Genre(idx); name != "" {
					return name
				}
			}
			rest := strings.TrimSpace(s[end+1:])
			if rest != "" {
				return rest
			}
		}
	}
	return s
}

func parseID3v1(buf []byte, song *Song) {
	if song.Title == "" {
		song.Title = decodeID3String(0, buf[3:33])
	}
	if song.Artist == "" {
		song.Artist = decodeID3String(0, buf[33:63])
	}
	if song.Album == "" {
		song.Album = decodeID3String(0, buf[63:93])
	}
	if song.Year == 0 {
		song.Year = parseYear(string(trimNull1(buf[93:97])))
	}
	if song.TrackNumber == 0 && buf[125] == 0 && buf[126] > 0 {
		song.TrackNumber = int(buf[126])
	}
	if song.Genre == "" && buf[127] != 255 {
		song.Genre = id3v1Genre(int(buf[127]))
	}
}

var id3v1Genres = [...]string{
	"Blues", "Classic Rock", "Country", "Dance", "Disco", "Funk", "Grunge",
	"Hip-Hop", "Jazz", "Metal", "New Age", "Oldies", "Other", "Pop", "R&B",
	"Rap", "Reggae", "Rock", "Techno", "Industrial", "Alternative", "Ska",
	"Death Metal", "Pranks", "Soundtrack", "Euro-Techno", "Ambient", "Trip-Hop",
	"Vocal", "Jazz+Funk", "Fusion", "Trance", "Classical", "Instrumental",
	"Acid", "House", "Game", "Sound Clip", "Gospel", "Noise", "AlternRock",
	"Bass", "Soul", "Punk", "Space", "Meditative", "Instrumental Pop",
	"Instrumental Rock", "Ethnic", "Gothic", "Darkwave", "Techno-Industrial",
	"Electronic", "Pop-Folk", "Eurodance", "Dream", "Southern Rock", "Comedy",
	"Cult", "Gangsta", "Top 40", "Christian Rap", "Pop/Funk", "Jungle",
	"Native American", "Cabaret", "New Wave", "Psychadelic", "Rave", "Showtunes",
	"Trailer", "Lo-Fi", "Tribal", "Acid Punk", "Acid Jazz", "Polka", "Retro",
	"Musical", "Rock & Roll", "Hard Rock",
}

func id3v1Genre(idx int) string {
	if idx >= 0 && idx < len(id3v1Genres) {
		return id3v1Genres[idx]
	}
	return ""
}

// MP3 frame header tables for duration calculation.
var (
	mpeg1L3Bitrates = [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mpeg2L3Bitrates = [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	mpeg1L2Bitrates = [...]int{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384, 0}
	mpeg1L1Bitrates = [...]int{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448, 0}
	mpeg2L1Bitrates = [...]int{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256, 0}

	mpeg1SampleRates = [...]int{44100, 48000, 32000, 0}
	mpeg2SampleRates = [...]int{22050, 24000, 16000, 0}
	mpeg25SampleRate = [...]int{11025, 12000, 8000, 0}
)

type mp3FrameInfo struct {
	bitrateKbps   int
	sampleRate    int
	samplesPerFrm int
	frameSize     int
	sideInfoSize  int
}

func parseMP3FrameHeader(h uint32) (mp3FrameInfo, bool) {
	if h&0xFFE00000 != 0xFFE00000 {
		return mp3FrameInfo{}, false
	}
	versionBits := (h >> 19) & 0x03
	layerBits := (h >> 17) & 0x03
	bitrateIdx := (h >> 12) & 0x0F
	sampleRateIdx := (h >> 10) & 0x03
	padding := int((h >> 9) & 0x01)
	channelMode := (h >> 6) & 0x03

	if versionBits == 1 || layerBits == 0 || bitrateIdx == 0 || bitrateIdx == 15 || sampleRateIdx == 3 {
		return mp3FrameInfo{}, false
	}

	var sampleRate int
	switch versionBits {
	case 3: // MPEG-1
		sampleRate = mpeg1SampleRates[sampleRateIdx]
	case 2: // MPEG-2
		sampleRate = mpeg2SampleRates[sampleRateIdx]
	case 0: // MPEG-2.5
		sampleRate = mpeg25SampleRate[sampleRateIdx]
	}

	var bitrate int
	var samplesPerFrame int
	var frameSize int
	var sideInfo int

	switch layerBits {
	case 1: // Layer III
		if versionBits == 3 {
			bitrate = mpeg1L3Bitrates[bitrateIdx]
			samplesPerFrame = 1152
			if channelMode == 3 {
				sideInfo = 17
			} else {
				sideInfo = 32
			}
		} else {
			bitrate = mpeg2L3Bitrates[bitrateIdx]
			samplesPerFrame = 576
			if channelMode == 3 {
				sideInfo = 9
			} else {
				sideInfo = 17
			}
		}
		frameSize = (samplesPerFrame/8)*bitrate*1000/sampleRate + padding
	case 2: // Layer II
		if versionBits == 3 {
			bitrate = mpeg1L2Bitrates[bitrateIdx]
		} else {
			bitrate = mpeg2L3Bitrates[bitrateIdx]
		}
		samplesPerFrame = 1152
		frameSize = 144*bitrate*1000/sampleRate + padding
	case 3: // Layer I
		if versionBits == 3 {
			bitrate = mpeg1L1Bitrates[bitrateIdx]
		} else {
			bitrate = mpeg2L1Bitrates[bitrateIdx]
		}
		samplesPerFrame = 384
		frameSize = (12*bitrate*1000/sampleRate + padding) * 4
	}

	if bitrate <= 0 || sampleRate <= 0 || frameSize < 4 {
		return mp3FrameInfo{}, false
	}
	return mp3FrameInfo{
		bitrateKbps:   bitrate,
		sampleRate:    sampleRate,
		samplesPerFrm: samplesPerFrame,
		frameSize:     frameSize,
		sideInfoSize:  sideInfo,
	}, true
}

func estimateMP3DurationMs(f *os.File, audioOffset, audioSize int64) int {
	const probeSize = 64 * 1024
	toRead := audioSize
	if toRead > probeSize {
		toRead = probeSize
	}
	buf := make([]byte, toRead)
	n, err := f.ReadAt(buf, audioOffset)
	if n < 4 || (err != nil && !errors.Is(err, io.EOF)) {
		return 0
	}
	buf = buf[:n]

	for i := 0; i+4 <= len(buf); i++ {
		if buf[i] != 0xFF || buf[i+1]&0xE0 != 0xE0 {
			continue
		}
		h := binary.BigEndian.Uint32(buf[i : i+4])
		info, ok := parseMP3FrameHeader(h)
		if !ok {
			continue
		}
		// Check Xing / Info VBR header inside this first frame.
		if info.sideInfoSize > 0 {
			xingOff := i + 4 + info.sideInfoSize
			if xingOff+12 <= len(buf) {
				tag := string(buf[xingOff : xingOff+4])
				if tag == "Xing" || tag == "Info" {
					flags := binary.BigEndian.Uint32(buf[xingOff+4 : xingOff+8])
					if flags&0x01 != 0 {
						frames := binary.BigEndian.Uint32(buf[xingOff+8 : xingOff+12])
						return int(uint64(frames) * uint64(info.samplesPerFrm) * 1000 / uint64(info.sampleRate))
					}
				}
			}
		}
		// Check VBRI header.
		vbriOff := i + 4 + 32
		if vbriOff+18 <= len(buf) && string(buf[vbriOff:vbriOff+4]) == "VBRI" {
			frames := binary.BigEndian.Uint32(buf[vbriOff+14 : vbriOff+18])
			return int(uint64(frames) * uint64(info.samplesPerFrm) * 1000 / uint64(info.sampleRate))
		}

		// Verify a second consecutive valid frame when possible to avoid false sync words.
		nextIdx := i + info.frameSize
		if nextIdx+4 <= len(buf) {
			if _, ok2 := parseMP3FrameHeader(binary.BigEndian.Uint32(buf[nextIdx : nextIdx+4])); !ok2 {
				continue
			}
		}

		// Constant bitrate fallback duration.
		bps := int64(info.bitrateKbps) * 1000 / 8
		if bps <= 0 {
			return 0
		}
		return int((audioSize - int64(i)) * 1000 / bps)
	}
	return 0
}
