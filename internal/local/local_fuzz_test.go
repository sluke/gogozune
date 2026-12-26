package local

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"gogozune/internal/testutil"
)

func TestMalformedAndTruncatedInputsNoPanic(t *testing.T) {
	// Truncated ID3v2 headers and frames of varying lengths.
	cases := [][]byte{
		[]byte("ID3"),
		[]byte("ID3\x03\x00\x00\x00\x00\x00\x10"),
		[]byte("ID3\x04\x00\x40\x00\x00\x00\x02\x7f\x7f"),
		[]byte("ID3\x03\x00\x40\x00\x00\x00\x08\xff\xff\xff\xffABCD"),
		[]byte("ID3\x02\x00\x00\x00\x00\x00\x06TT2\xff\xff\xff"),
		[]byte("ID3\x03\x00\x00\x00\x00\x00\x0cAPIC\x00\x00\x00\x02\x00\x00\x01\x00"),
		[]byte("ID3\x03\x00\x00\x00\x00\x00\x0eTIT2\x00\x00\x00\x04\x00\x00\x01\xff\xfeA"),
		bytes.Repeat([]byte{0xFF}, 64),
	}
	dir := t.TempDir()
	for i, data := range cases {
		var song Song
		if len(data) >= 10 && string(data[:3]) == "ID3" {
			parseID3v2(data[3], data[5], data[10:], &song)
		}
		p := filepath.Join(dir, "case.mp3")
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadTag(p); err != nil {
			t.Fatalf("case %d: unexpected ReadTag error on truncated data: %v", i, err)
		}
	}

	// Truncated / malformed JPEG & EXIF inputs.
	imgCases := [][]byte{
		nil,
		{0xFF, 0xD8},
		{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x02},
		{0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF, 'E', 'x', 'i', 'f', 0, 0},
		[]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x7f\x00\x00\x00\x7f\x00\x00\x00\x08\x02\x00\x00\x00"),
	}
	for i, data := range imgCases {
		_ = jpegEXIFOrientation(data)
		if _, ok := ZuneAlbumArt(data); ok {
			t.Fatalf("imgCase %d: expected malformed image to fail decode", i)
		}
	}

	// Oversized PNG header claiming 20000x20000 must be rejected before decoding pixels.
	var hugePNG bytes.Buffer
	hugePNG.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	_ = binary.Write(&hugePNG, binary.BigEndian, uint32(13))
	hugePNG.WriteString("IHDR")
	_ = binary.Write(&hugePNG, binary.BigEndian, uint32(20000))
	_ = binary.Write(&hugePNG, binary.BigEndian, uint32(20000))
	hugePNG.Write([]byte{8, 2, 0, 0, 0, 0, 0, 0, 0})
	if validImageConfig(hugePNG.Bytes()) {
		t.Fatalf("expected oversized PNG header to be rejected before decoding")
	}

	// Valid sample artwork still decodes identically.
	good := testutil.JPEGBytes(300, 300)
	if !validImageConfig(good) {
		t.Fatalf("expected valid 300x300 JPEG config to pass")
	}
	art, ok := ZuneAlbumArt(good)
	if !ok || art.Width != 240 || art.Height != 240 {
		t.Fatalf("unexpected valid art output: ok=%v %dx%d", ok, art.Width, art.Height)
	}
}

func FuzzParseID3v2(f *testing.F) {
	f.Add(byte(3), byte(0), []byte("TIT2\x00\x00\x00\x05\x00\x00\x03Test"))
	f.Add(byte(4), byte(0x40), []byte("\x00\x00\x00\x06\x00\x00TIT2\x00\x00\x00\x02\x00\x00\x03X"))
	f.Add(byte(2), byte(0), []byte("TT2\x00\x00\x03\x03Hi"))
	f.Add(byte(3), byte(0), []byte("APIC\x00\x00\x00\x0a\x00\x00\x00image/jpeg\x00"))
	f.Fuzz(func(t *testing.T, version, flags byte, data []byte) {
		if len(data) > 64*1024 {
			return
		}
		var s Song
		parseID3v2(version, flags, data, &s)
	})
}

func FuzzZuneAlbumArt(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x10, 'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0})
	f.Add(testutil.JPEGBytes(32, 32))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 256*1024 {
			return
		}
		_ = jpegEXIFOrientation(data)
		_, _ = ZuneAlbumArt(data)
	})
}
