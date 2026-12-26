package local

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/unicode/norm"

	"gogozune/internal/testutil"
)

func TestScanAndCoverImage(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "02.mp3"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "10.mp3"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".hidden.mp3"), []byte("x"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, ".Trash"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, ".Trash", "ignored.mp3"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "Folder.JPG"), []byte("img"), 0o644)

	res := Scan([]string{dir})
	if len(res.MP3s) != 2 {
		t.Fatalf("mp3s = %v, want 2", res.MP3s)
	}
	if filepath.Base(res.MP3s[0]) != "02.mp3" || filepath.Base(res.MP3s[1]) != "10.mp3" {
		t.Errorf("unexpected natural sort: %v", res.MP3s)
	}
	if len(res.Skipped) != 2 { // notes.txt + Folder.JPG
		t.Errorf("skipped = %v, want 2", res.Skipped)
	}

	cover := CoverImage(res.MP3s[0])
	if filepath.Base(cover) != "Folder.JPG" {
		t.Errorf("cover = %q, want Folder.JPG", cover)
	}
}

func TestReadTagID3v23AndUTF16AndNFC(t *testing.T) {
	dir := t.TempDir()
	art := testutil.JPEGBytes(120, 120)
	nfdTitle := norm.NFD.String("Café Résumé")

	path := filepath.Join(dir, "01.mp3")
	err := testutil.WriteMP3(path, testutil.MP3Options{
		Title:       nfdTitle,
		Artist:      "Artist One",
		Album:       "Album One",
		AlbumArtist: "Album Artist",
		Track:       "3/12",
		Year:        "2026",
		Genre:       "Rock",
		ArtworkJPEG: art,
		Seconds:     4,
		UseUTF16:    true,
	})
	if err != nil {
		t.Fatal(err)
	}

	song, err := ReadTag(path)
	if err != nil {
		t.Fatal(err)
	}
	if song.Title != norm.NFC.String("Café Résumé") {
		t.Errorf("title not NFC normalized: %q", song.Title)
	}
	if song.Artist != "Artist One" || song.Album != "Album One" || song.AlbumArtist != "Album Artist" {
		t.Errorf("unexpected tags: %+v", song)
	}
	if song.TrackNumber != 3 || song.Year != 2026 || song.Genre != "Rock" {
		t.Errorf("unexpected numeric/genre tags: track=%d year=%d genre=%q", song.TrackNumber, song.Year, song.Genre)
	}
	if song.DurationMs < 3500 || song.DurationMs > 4500 {
		t.Errorf("duration = %dms, expected ~4000ms", song.DurationMs)
	}
	if len(song.EmbeddedArtwork) == 0 {
		t.Errorf("expected embedded artwork")
	}
}

func TestReadTagFallbackAndID3v24AndGBK(t *testing.T) {
	dir := t.TempDir()

	// No title tag -> fallback to filename without extension.
	noTagPath := filepath.Join(dir, "My Fallback Song.mp3")
	if err := testutil.WriteMP3(noTagPath, testutil.MP3Options{Seconds: 2}); err != nil {
		t.Fatal(err)
	}
	song, err := ReadTag(noTagPath)
	if err != nil {
		t.Fatal(err)
	}
	if song.Title != "My Fallback Song" {
		t.Errorf("fallback title = %q", song.Title)
	}

	// ID3v2.4 UTF-8
	v24Path := filepath.Join(dir, "v24.mp3")
	if err := testutil.WriteMP3(v24Path, testutil.MP3Options{
		Title:     "你好世界",
		Artist:    "测试艺人",
		Year:      "2025-07-01",
		UseID3v24: true,
		Seconds:   1,
	}); err != nil {
		t.Fatal(err)
	}
	s24, err := ReadTag(v24Path)
	if err != nil {
		t.Fatal(err)
	}
	if s24.Title != "你好世界" || s24.Year != 2025 {
		t.Errorf("id3v2.4 mismatch: %+v", s24)
	}

	// Legacy GBK-encoded ISO-8859-1 frame
	gbkBytes, _ := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("中文标题"))
	var frame bytes.Buffer
	frame.WriteString("TIT2")
	_ = binary.Write(&frame, binary.BigEndian, uint32(1+len(gbkBytes)))
	frame.Write([]byte{0, 0, 0}) // flags + encoding 0
	frame.Write(gbkBytes)
	var file bytes.Buffer
	file.WriteString("ID3")
	file.Write([]byte{3, 0, 0})
	n := frame.Len()
	file.Write([]byte{byte((n >> 21) & 0x7F), byte((n >> 14) & 0x7F), byte((n >> 7) & 0x7F), byte(n & 0x7F)})
	file.Write(frame.Bytes())
	file.Write([]byte{0xFF, 0xFB, 0x90, 0x00})
	gbkPath := filepath.Join(dir, "gbk.mp3")
	_ = os.WriteFile(gbkPath, file.Bytes(), 0o644)
	sgbk, err := ReadTag(gbkPath)
	if err != nil {
		t.Fatal(err)
	}
	if sgbk.Title != "中文标题" {
		t.Errorf("GBK title = %q, want 中文标题", sgbk.Title)
	}

	// Empty file errors cleanly
	emptyPath := filepath.Join(dir, "empty.mp3")
	_ = os.WriteFile(emptyPath, nil, 0o644)
	if _, err := ReadTag(emptyPath); err == nil {
		t.Errorf("expected error for empty file")
	}
}

func TestZuneAlbumArt(t *testing.T) {
	// Large JPEG scales down to <= 240 preserving aspect ratio
	big := testutil.JPEGBytes(600, 300)
	art, ok := ZuneAlbumArt(big)
	if !ok {
		t.Fatal("expected valid album art")
	}
	if art.Width != 240 || art.Height != 120 {
		t.Errorf("scaled = %dx%d, want 240x120", art.Width, art.Height)
	}

	// Small PNG is never upscaled
	small := testutil.PNGBytes(80, 60)
	art2, ok := ZuneAlbumArt(small)
	if !ok {
		t.Fatal("expected valid PNG album art")
	}
	if art2.Width != 80 || art2.Height != 60 {
		t.Errorf("small = %dx%d, want 80x60", art2.Width, art2.Height)
	}

	// EXIF Orientation 6 swaps dimensions (rotate 90 CW)
	rotated := testutil.AddJPEGEXIFOrientation(testutil.JPEGBytes(200, 100), 6)
	art3, ok := ZuneAlbumArt(rotated)
	if !ok {
		t.Fatal("expected valid rotated art")
	}
	if art3.Width != 100 || art3.Height != 200 {
		t.Errorf("EXIF rotated = %dx%d, want 100x200", art3.Width, art3.Height)
	}
	if img, _, err := image.Decode(bytes.NewReader(art3.JPEG)); err != nil || img.Bounds().Dx() != 100 {
		t.Errorf("decoded jpeg mismatch: err=%v bounds=%v", err, img.Bounds())
	}

	// Non-image returns false
	if _, ok := ZuneAlbumArt([]byte("not an image")); ok {
		t.Errorf("expected false for invalid data")
	}
}

func TestPrepareZunePictureAndMediaExtensions(t *testing.T) {
	dir := t.TempDir()

	// Large JPEG scales down to fit maxSide (640)
	bigPath := filepath.Join(dir, "big.jpg")
	if err := os.WriteFile(bigPath, testutil.JPEGBytes(1280, 960), 0o644); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, "out", "big.jpg")
	w, h, sz, err := PrepareZunePicture(bigPath, outPath, Zune30PictureMaxSide)
	if err != nil {
		t.Fatal(err)
	}
	if w != 640 || h != 480 || sz == 0 {
		t.Errorf("scaled = %dx%d size=%d, want 640x480 size>0", w, h, sz)
	}

	// EXIF Orientation 6 rotates and scales without upscaling
	rotPath := filepath.Join(dir, "rot.jpg")
	if err := os.WriteFile(rotPath, testutil.AddJPEGEXIFOrientation(testutil.JPEGBytes(400, 200), 6), 0o644); err != nil {
		t.Fatal(err)
	}
	rotOut := filepath.Join(dir, "out", "rot.jpg")
	rw, rh, _, err := PrepareZunePicture(rotPath, rotOut, Zune30PictureMaxSide)
	if err != nil {
		t.Fatal(err)
	}
	if rw != 200 || rh != 400 {
		t.Errorf("rotated = %dx%d, want 200x400", rw, rh)
	}
	rawOut, err := os.ReadFile(rotOut)
	if err != nil {
		t.Fatal(err)
	}
	if img, format, err := image.Decode(bytes.NewReader(rawOut)); err != nil || format != "jpeg" || img.Bounds().Dx() != 200 || img.Bounds().Dy() != 400 {
		t.Errorf("decoded output mismatch: format=%s err=%v bounds=%v", format, err, img.Bounds())
	}

	// PNG converts to JPEG cleanly
	pngPath := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(pngPath, testutil.PNGBytes(100, 80), 0o644); err != nil {
		t.Fatal(err)
	}
	pw, ph, psz, err := PrepareZunePicture(pngPath, filepath.Join(dir, "out", "pic.jpg"), 0)
	if err != nil || pw != 100 || ph != 80 || psz == 0 {
		t.Errorf("png->jpg mismatch: %dx%d size=%d err=%v", pw, ph, psz, err)
	}

	// Supported extensions
	if !IsSupportedPicture("a.JPG") || !IsSupportedPicture("b.jpeg") || !IsSupportedPicture("c.png") || IsSupportedPicture("d.wmv") {
		t.Errorf("IsSupportedPicture returned unexpected result")
	}
	if !IsSupportedVideo("a.WMV") || !IsSupportedVideo("b.mp4") || !IsSupportedVideo("c.m4v") || IsSupportedVideo("d.jpg") {
		t.Errorf("IsSupportedVideo returned unexpected result")
	}
}
