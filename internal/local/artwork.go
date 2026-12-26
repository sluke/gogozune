package local

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	_ "image/png"
	"math"

	"golang.org/x/image/draw"
)

// MaxAlbumArtPixels is the maximum cover art dimension supported by the Zune.
const MaxAlbumArtPixels = 240

// MaxDecodeSide and MaxDecodeArea guard image.Decode against malformed headers
// claiming gigantic dimensions before allocating pixel buffers.
const (
	MaxDecodeSide = 16384
	MaxDecodeArea = 64 * 1024 * 1024
)

func validImageConfig(data []byte) bool {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return false
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxDecodeSide || cfg.Height > MaxDecodeSide {
		return false
	}
	return int64(cfg.Width)*int64(cfg.Height) <= MaxDecodeArea
}

// ZuneAlbumArt decodes imageData (JPEG or PNG), applies EXIF orientation if
// present, scales down to fit within 240x240 without upscaling, and encodes as
// JPEG at quality 85. Returns (AlbumArt, true) on success, or zero/false if
// imageData cannot be decoded.
func ZuneAlbumArt(imageData []byte) (AlbumArt, bool) {
	if len(imageData) == 0 || !validImageConfig(imageData) {
		return AlbumArt{}, false
	}
	src, _, err := image.Decode(bytes.NewReader(imageData))
	if err != nil {
		return AlbumArt{}, false
	}

	if orient := jpegEXIFOrientation(imageData); orient > 1 && orient <= 8 {
		src = applyOrientation(src, orient)
	}

	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return AlbumArt{}, false
	}

	dstW, dstH := fitWithin(w, h, MaxAlbumArtPixels)
	var outImg image.Image
	if dstW == w && dstH == h {
		outImg = src
	} else {
		dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
		outImg = dst
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, outImg, &jpeg.Options{Quality: 85}); err != nil {
		return AlbumArt{}, false
	}
	return AlbumArt{
		JPEG:   buf.Bytes(),
		Width:  dstW,
		Height: dstH,
	}, true
}

func fitWithin(w, h, maxSide int) (int, int) {
	if w <= maxSide && h <= maxSide {
		return w, h
	}
	var scale float64
	if w >= h {
		scale = float64(maxSide) / float64(w)
	} else {
		scale = float64(maxSide) / float64(h)
	}
	nw := int(math.Round(float64(w) * scale))
	nh := int(math.Round(float64(h) * scale))
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	return nw, nh
}

// jpegEXIFOrientation parses the TIFF Orientation tag (0x0112) from a JPEG APP1 EXIF segment.
func jpegEXIFOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			return 1
		}
		marker := data[pos+1]
		pos += 2
		if marker == 0xD9 || marker == 0xDA { // EOI / SOS
			return 1
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if pos+2 > len(data) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			return 1
		}
		seg := data[pos+2 : pos+segLen]
		pos += segLen

		if marker == 0xE1 && len(seg) >= 14 && string(seg[:6]) == "Exif\x00\x00" {
			return parseTIFFOrientation(seg[6:])
		}
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(tiff[2:4]) != 42 {
		return 1
	}
	ifdOff := int(order.Uint32(tiff[4:8]))
	if ifdOff < 0 || ifdOff+2 > len(tiff) {
		return 1
	}
	count := int(order.Uint16(tiff[ifdOff : ifdOff+2]))
	entryOff := ifdOff + 2
	for i := 0; i < count; i++ {
		if entryOff+12 > len(tiff) {
			break
		}
		tag := order.Uint16(tiff[entryOff : entryOff+2])
		typ := order.Uint16(tiff[entryOff+2 : entryOff+4])
		if tag == 0x0112 && typ == 3 {
			return int(order.Uint16(tiff[entryOff+8 : entryOff+10]))
		}
		entryOff += 12
	}
	return 1
}

func applyOrientation(src image.Image, orient int) image.Image {
	if orient <= 1 || orient > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()

	// Convert to tightly packed *image.RGBA once so pixel transforms copy
	// 4 bytes directly instead of boxing color.Color on every pixel.
	var rgba *image.RGBA
	if r, ok := src.(*image.RGBA); ok {
		rgba = r
	} else {
		rgba = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
		b = rgba.Bounds()
	}

	swapped := orient >= 5 && orient <= 8
	dstW, dstH := w, h
	if swapped {
		dstW, dstH = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	srcPix := rgba.Pix
	srcStride := rgba.Stride
	dstPix := dst.Pix
	dstStride := dst.Stride

	for y := 0; y < h; y++ {
		srcRow := (y+b.Min.Y-rgba.Rect.Min.Y)*srcStride + (b.Min.X-rgba.Rect.Min.X)*4
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orient {
			case 2: // Flip horizontal
				dx, dy = w-1-x, y
			case 3: // Rotate 180
				dx, dy = w-1-x, h-1-y
			case 4: // Flip vertical
				dx, dy = x, h-1-y
			case 5: // Transpose
				dx, dy = y, x
			case 6: // Rotate 90 CW
				dx, dy = h-1-y, x
			case 7: // Transverse
				dx, dy = h-1-y, w-1-x
			case 8: // Rotate 270 CW
				dx, dy = y, w-1-x
			}
			si := srcRow + x*4
			di := dy*dstStride + dx*4
			copy(dstPix[di:di+4], srcPix[si:si+4])
		}
	}
	return dst
}
