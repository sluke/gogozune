package testutil

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"unicode/utf16"
)

// JPEGBytes builds a synthetic solid-color JPEG image.
func JPEGBytes(width, height int) []byte {
	return JPEGColorBytes(width, height, color.RGBA{R: 60, G: 120, B: 200, A: 255})
}

// JPEGColorBytes builds a synthetic solid-color JPEG image of a given color.
func JPEGColorBytes(width, height int, c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	return buf.Bytes()
}

// PNGBytes builds a synthetic solid-color PNG image.
func PNGBytes(width, height int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	c := color.RGBA{R: 200, G: 90, B: 60, A: 255}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// AddJPEGEXIFOrientation inserts a minimal APP1 EXIF segment with the given orientation (1..8).
func AddJPEGEXIFOrientation(rawJPEG []byte, orient uint16) []byte {
	if len(rawJPEG) < 2 || rawJPEG[0] != 0xFF || rawJPEG[1] != 0xD8 {
		return rawJPEG
	}
	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(42))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8)) // IFD0 offset
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1)) // 1 entry
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3)) // SHORT
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, orient)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0)) // next IFD

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write(rawJPEG[:2])
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(payload)+2))
	out.Write(payload)
	out.Write(rawJPEG[2:])
	return out.Bytes()
}

// MP3Options describes synthetic ID3v2.3 tags and audio length.
type MP3Options struct {
	Title       string
	Artist      string
	Album       string
	AlbumArtist string
	Track       string
	Year        string
	Genre       string
	ArtworkJPEG []byte
	Seconds     int
	UseUTF16    bool
	UseID3v24   bool
}

// WriteMP3 writes a valid synthetic MPEG-1 Layer III silent MP3 file with optional ID3 tags.
func WriteMP3(path string, opts MP3Options) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data := BuildMP3(opts)
	return os.WriteFile(path, data, 0o644)
}

// BuildMP3 constructs a synthetic MP3 byte slice (ID3v2.3/v2.4 + MPEG-1 Layer III 128kbps 44.1kHz silent frames).
func BuildMP3(opts MP3Options) []byte {
	var frames bytes.Buffer
	writeText := func(id, val string) {
		if val == "" {
			return
		}
		var payload bytes.Buffer
		if opts.UseID3v24 {
			payload.WriteByte(3) // UTF-8
			payload.WriteString(val)
		} else if opts.UseUTF16 || needsUTF16(val) {
			payload.WriteByte(1) // UTF-16 LE with BOM
			payload.Write([]byte{0xFF, 0xFE})
			for _, r := range utf16.Encode([]rune(val)) {
				_ = binary.Write(&payload, binary.LittleEndian, r)
			}
		} else {
			payload.WriteByte(0) // ISO-8859-1
			payload.WriteString(val)
		}
		writeID3Frame(&frames, id, payload.Bytes(), opts.UseID3v24)
	}

	writeText("TIT2", opts.Title)
	writeText("TPE1", opts.Artist)
	writeText("TALB", opts.Album)
	writeText("TPE2", opts.AlbumArtist)
	writeText("TRCK", opts.Track)
	if opts.UseID3v24 {
		writeText("TDRC", opts.Year)
	} else {
		writeText("TYER", opts.Year)
	}
	writeText("TCON", opts.Genre)

	if len(opts.ArtworkJPEG) > 0 {
		var apic bytes.Buffer
		apic.WriteByte(0) // ISO-8859-1
		apic.WriteString("image/jpeg\x00")
		apic.WriteByte(3) // Cover (front)
		apic.WriteByte(0) // empty description
		apic.Write(opts.ArtworkJPEG)
		writeID3Frame(&frames, "APIC", apic.Bytes(), opts.UseID3v24)
	}

	var out bytes.Buffer
	if frames.Len() > 0 {
		ver := byte(3)
		if opts.UseID3v24 {
			ver = 4
		}
		out.WriteString("ID3")
		out.Write([]byte{ver, 0, 0})
		out.Write(encodeSyncSafe(frames.Len()))
		out.Write(frames.Bytes())
	}

	// MPEG-1 Layer III, 128 kbps, 44100 Hz, stereo => 417/418 bytes per frame (~26.122ms).
	// Using non-padded 417-byte frames: 38.28125 frames/sec.
	seconds := opts.Seconds
	if seconds <= 0 {
		seconds = 1
	}
	frameCount := int(float64(seconds) * 44100.0 / 1152.0)
	if frameCount < 2 {
		frameCount = 2
	}
	frame := make([]byte, 417)
	// Sync word + MPEG1 + Layer III + no CRC + 128kbps(9) + 44.1kHz(0) + no pad + stereo(0)
	frame[0] = 0xFF
	frame[1] = 0xFB
	frame[2] = 0x90
	frame[3] = 0x00
	for i := 0; i < frameCount; i++ {
		out.Write(frame)
	}
	return out.Bytes()
}

func writeID3Frame(w *bytes.Buffer, id string, payload []byte, syncSafe bool) {
	w.WriteString(id)
	if syncSafe {
		w.Write(encodeSyncSafe(len(payload)))
	} else {
		_ = binary.Write(w, binary.BigEndian, uint32(len(payload)))
	}
	w.Write([]byte{0, 0}) // flags
	w.Write(payload)
}

func encodeSyncSafe(n int) []byte {
	return []byte{
		byte((n >> 21) & 0x7F),
		byte((n >> 14) & 0x7F),
		byte((n >> 7) & 0x7F),
		byte(n & 0x7F),
	}
}

func needsUTF16(s string) bool {
	for _, r := range s {
		if r > 0x7F {
			return true
		}
	}
	return false
}
