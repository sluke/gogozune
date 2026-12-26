package local

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
)

// Zune30MaxWidth / Zune30MaxHeight match the original Zune 30 QVGA display.
const (
	Zune30PictureMaxSide = 640 // crisp on Zune 30 while staying small & fast to decode
)

// PrepareZunePicture reads a JPEG or PNG, applies EXIF orientation correction,
// scales it down to fit within maxSide (never upscaling), and encodes it as
// JPEG quality 88 into outPath.
func PrepareZunePicture(srcPath, outPath string, maxSide int) (width, height int, size uint64, err error) {
	if maxSide <= 0 {
		maxSide = Zune30PictureMaxSide
	}
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return 0, 0, 0, err
	}
	if !validImageConfig(raw) {
		return 0, 0, 0, fmt.Errorf("image dimensions invalid or exceed safety limits")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("decode image: %w", err)
	}
	if orient := jpegEXIFOrientation(raw); orient > 1 && orient <= 8 {
		img = applyOrientation(img, orient)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0, 0, fmt.Errorf("invalid image dimensions")
	}
	dstW, dstH := fitWithin(w, h, maxSide)
	var out image.Image = img
	if dstW != w || dstH != h {
		dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
		out = dst
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 88}); err != nil {
		return 0, 0, 0, err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, 0, 0, err
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return 0, 0, 0, err
	}
	return dstW, dstH, uint64(buf.Len()), nil
}

// IsSupportedPicture reports whether path has a supported image extension.
func IsSupportedPicture(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png":
		return true
	default:
		return false
	}
}

// IsSupportedVideo reports whether path has a supported video extension.
func IsSupportedVideo(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wmv", ".mp4", ".m4v":
		return true
	default:
		return false
	}
}
