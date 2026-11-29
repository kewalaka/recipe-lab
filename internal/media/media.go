package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	MaxUploadBytes     = 10 << 20  // 10 MB
	MaxHeroWidth       = 1600
	DefaultJPEGQuality = 82
	maxImagePixels     = 48_000_000 // 48 MP cap against decompression bombs
	maxDecodedBytes    = 256 << 20  // 256 MB estimated decoded pixel buffer budget
)

var (
	ErrNotFound     = errors.New("image not found")
	ErrTooLarge     = errors.New("image exceeds 10 MB limit")
	ErrInvalidImage = errors.New("unsupported or corrupt image")
)

type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// ProcessHeroImage validates a JPEG/PNG/WebP upload up to MaxUploadBytes,
// resizes it to at most MaxHeroWidth preserving aspect ratio, and encodes it as JPEG.
func ProcessHeroImage(r io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxUploadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	if len(raw) == 0 {
		return nil, ErrInvalidImage
	}
	if len(raw) > MaxUploadBytes {
		return nil, ErrTooLarge
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidImage, err)
	}
	switch format {
	case "jpeg", "png", "webp":
	default:
		return nil, fmt.Errorf("%w: format %q not allowed", ErrInvalidImage, format)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("%w: invalid dimensions %dx%d", ErrInvalidImage, cfg.Width, cfg.Height)
	}
	pixels := int64(cfg.Width) * int64(cfg.Height)
	if pixels > maxImagePixels || pixels*bytesPerPixel(cfg.ColorModel) > maxDecodedBytes {
		return nil, fmt.Errorf("%w: image dimensions %dx%d exceed decode budget", ErrInvalidImage, cfg.Width, cfg.Height)
	}

	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidImage, err)
	}

	if format == "jpeg" {
		if orientation := readJPEGExifOrientation(raw); orientation != 1 {
			src = applyOrientation(src, orientation)
		}
	}

	bounds := src.Bounds()
	dstW := bounds.Dx()
	dstH := bounds.Dy()
	if dstW > MaxHeroWidth {
		dstH = max(1, int(math.Round(float64(dstH)*float64(MaxHeroWidth)/float64(dstW))))
		dstW = MaxHeroWidth
	}

	// Composite onto a white RGBA canvas so transparent PNG/WebP regions encode cleanly in JPEG.
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	if dstW != bounds.Dx() || dstH != bounds.Dy() {
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
	} else {
		draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Over)
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: DefaultJPEGQuality}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return out.Bytes(), nil
}

func bytesPerPixel(cm color.Model) int64 {
	switch cm {
	case color.RGBA64Model, color.NRGBA64Model:
		return 8
	case color.Gray16Model, color.Alpha16Model:
		return 2
	case color.GrayModel, color.AlphaModel:
		return 1
	default:
		if _, ok := cm.(color.Palette); ok {
			return 1
		}
		return 4
	}
}

// readJPEGExifOrientation extracts EXIF Orientation (tag 0x0112) from a JPEG's APP1 segment.
// Returns 1 (normal) if no valid EXIF orientation tag is found.
func readJPEGExifOrientation(raw []byte) int {
	if len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+1 < len(raw) {
		if raw[i] != 0xFF {
			return 1
		}
		for i < len(raw) && raw[i] == 0xFF {
			i++
		}
		if i >= len(raw) {
			return 1
		}
		marker := raw[i]
		i++
		// SOS (0xDA) starts entropy-coded scan data; EOI (0xD9) ends the image.
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		// Standalone markers with no payload length.
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if i+2 > len(raw) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(raw[i : i+2]))
		if segLen < 2 || i+segLen > len(raw) {
			return 1
		}
		payload := raw[i+2 : i+segLen]
		i += segLen
		if marker == 0xE1 && len(payload) >= 14 && string(payload[:6]) == "Exif\x00\x00" {
			if orient := parseTIFFOrientation(payload[6:]); orient >= 1 && orient <= 8 {
				return orient
			}
		}
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 42 {
		return 1
	}
	ifdOffset := int(bo.Uint32(tiff[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
		return 1
	}
	numEntries := int(bo.Uint16(tiff[ifdOffset : ifdOffset+2]))
	entryStart := ifdOffset + 2
	for n := 0; n < numEntries; n++ {
		off := entryStart + n*12
		if off+12 > len(tiff) {
			break
		}
		tag := bo.Uint16(tiff[off : off+2])
		fieldType := bo.Uint16(tiff[off+2 : off+4])
		count := bo.Uint32(tiff[off+4 : off+8])
		if tag == 0x0112 && fieldType == 3 && count == 1 {
			val := int(bo.Uint16(tiff[off+8 : off+10]))
			if val >= 1 && val <= 8 {
				return val
			}
		}
	}
	return 1
}

func applyOrientation(src image.Image, orientation int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.RGBA
	switch orientation {
	case 2, 3, 4:
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	case 5, 6, 7, 8:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	default:
		return src
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			switch orientation {
			case 2: // flip horizontal
				dst.Set(w-1-x, y, c)
			case 3: // rotate 180
				dst.Set(w-1-x, h-1-y, c)
			case 4: // flip vertical
				dst.Set(x, h-1-y, c)
			case 5: // transpose
				dst.Set(y, x, c)
			case 6: // rotate 90 CW
				dst.Set(h-1-y, x, c)
			case 7: // transverse
				dst.Set(h-1-y, w-1-x, c)
			case 8: // rotate 270 CW (90 CCW)
				dst.Set(y, w-1-x, c)
			}
		}
	}
	return dst
}
