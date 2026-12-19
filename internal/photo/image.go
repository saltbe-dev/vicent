// Package photo is Vicent's image pipeline for presets: it reads photos
// (JPEG, PNG, WebP, TIFF), turns them upright, makes working copies, and
// renders Lightroom-style develop settings and 3D LUTs on them, in plain Go.
//
// Develop settings are an approximation of Adobe's look, for previews; a
// LUT is exact. Nothing here writes over a file: callers save results as
// new files.
package photo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// MaxPixels bounds the photos Vicent decodes (100 megapixels).
const MaxPixels = 100_000_000

// ErrFormat is a file that is not a photo Vicent reads.
var ErrFormat = errors.New("not a photo Vicent can read: use JPEG, PNG, WebP or TIFF (RAW files come later)")

// Decode reads a photo, refusing huge ones before decoding them, and turns
// it upright from its EXIF orientation.
func Decode(data []byte) (*image.NRGBA, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrFormat
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, fmt.Errorf("the photo is too big (%d×%d): at most %d megapixels", cfg.Width, cfg.Height, MaxPixels/1_000_000)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrFormat
	}
	return Orient(NRGBA(img), Orientation(data)), nil
}

// NRGBA is img as 8-bit RGBA without premultiplied alpha, at (0, 0).
func NRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Rect, img, b.Min, draw.Src)
	return out
}

// Fit scales img down so its long edge is at most edge pixels.
func Fit(img *image.NRGBA, edge int) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w <= edge && h <= edge {
		return img
	}
	if w >= h {
		h, w = max(1, h*edge/w), edge
	} else {
		w, h = max(1, w*edge/h), edge
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(out, out.Rect, img, img.Rect, xdraw.Src, nil)
	return out
}

// JPEG encodes img.
func JPEG(img image.Image, quality int) ([]byte, error) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Orientation is a JPEG's EXIF orientation (1 to 8; 1 when it has none).
func Orientation(data []byte) int {
	if seg := exifSegment(data); seg != nil {
		return exifOrientation(seg[6:])
	}
	return 1
}

// exifSegment is a JPEG's EXIF segment ("Exif\0\0" and the TIFF data), or nil.
func exifSegment(data []byte) []byte {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil
	}
	r := bytes.NewReader(data[2:])
	for {
		var m [4]byte
		if _, err := io.ReadFull(r, m[:]); err != nil || m[0] != 0xFF {
			return nil
		}
		n := int(binary.BigEndian.Uint16(m[2:])) - 2
		if n < 0 || m[1] == 0xDA {
			return nil
		}
		seg := make([]byte, n)
		if _, err := io.ReadFull(r, seg); err != nil {
			return nil
		}
		if m[1] == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return seg
		}
	}
}

// KeepEXIF puts the EXIF data of src (a JPEG: camera, lens, date…) into
// out (a JPEG Vicent made from it), with the orientation set to upright,
// since Vicent turns pictures upright. Without EXIF in src, out as it is.
func KeepEXIF(src, out []byte) []byte {
	seg := exifSegment(src)
	if seg == nil || len(seg)+2 > 0xFFFF || len(out) < 2 || out[0] != 0xFF || out[1] != 0xD8 {
		return out
	}
	seg = append([]byte(nil), seg...)
	if e := orientationEntry(seg[6:]); e >= 0 {
		t := seg[6:]
		if string(t[:2]) == "II" {
			binary.LittleEndian.PutUint16(t[e+8:], 1)
		} else {
			binary.BigEndian.PutUint16(t[e+8:], 1)
		}
	}
	b := make([]byte, 0, len(out)+len(seg)+4)
	b = append(b, 0xFF, 0xD8, 0xFF, 0xE1)
	b = binary.BigEndian.AppendUint16(b, uint16(len(seg)+2))
	b = append(b, seg...)
	return append(b, out[2:]...)
}

func exifOrientation(t []byte) int {
	e := orientationEntry(t)
	if e < 0 {
		return 1
	}
	var v int
	if string(t[:2]) == "II" {
		v = int(binary.LittleEndian.Uint16(t[e+8:]))
	} else {
		v = int(binary.BigEndian.Uint16(t[e+8:]))
	}
	if v >= 1 && v <= 8 {
		return v
	}
	return 1
}

// orientationEntry is where, in TIFF data, the orientation entry of the
// first directory starts, or -1.
func orientationEntry(t []byte) int {
	if len(t) < 8 {
		return -1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return -1
	}
	off := int(bo.Uint32(t[4:8]))
	if off < 8 || off+2 > len(t) {
		return -1
	}
	n := int(bo.Uint16(t[off:]))
	for i := range n {
		e := off + 2 + i*12
		if e+12 > len(t) {
			return -1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			return e
		}
	}
	return -1
}

// Orient turns img upright from an EXIF orientation.
func Orient(img *image.NRGBA, o int) *image.NRGBA {
	if o <= 1 || o > 8 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := range h {
		for x := range w {
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			copy(out.Pix[ny*out.Stride+nx*4:ny*out.Stride+nx*4+4], img.Pix[y*img.Stride+x*4:y*img.Stride+x*4+4])
		}
	}
	return out
}
