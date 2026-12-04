package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// makePNGHeaderOnly constructs a minimal PNG header (signature + IHDR) with arbitrary
// dimensions and bit depth/color type so DecodeConfig inspects it without needing a huge payload.
func makePNGHeaderOnly(width, height uint32, bitDepth, colorType byte) []byte {
	var buf bytes.Buffer
	// PNG signature
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})

	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], width)
	binary.BigEndian.PutUint32(ihdr[4:8], height)
	ihdr[8] = bitDepth
	ihdr[9] = colorType

	var chunk bytes.Buffer
	chunk.WriteString("IHDR")
	chunk.Write(ihdr)

	_ = binary.Write(&buf, binary.BigEndian, uint32(len(ihdr)))
	buf.Write(chunk.Bytes())
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(chunk.Bytes()))
	return buf.Bytes()
}

func TestProcessHeroImageRejectsHighPixel16BitPNGBeforeDecode(t *testing.T) {
	// 6000x6000 16-bit RGBA (colorType=6, bitDepth=16 -> NRGBA64Model, 8 bytes/px):
	// 36 MP is under the 48 MP pixel cap, but 36M * 8 = 288 MB exceeds the 256 MB decode budget.
	// Because only the IHDR chunk is present, if ProcessHeroImage attempted full decode it would fail
	// with unexpected EOF rather than the decode-budget rejection.
	png6000 := makePNGHeaderOnly(6000, 6000, 16, 6)
	_, err := ProcessHeroImage(bytes.NewReader(png6000))
	if !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("expected ErrInvalidImage for 6000x6000 16-bit PNG, got %v", err)
	}

	// 9990x9990 16-bit RGBA also exceeds the 48 MP pixel cap.
	png9990 := makePNGHeaderOnly(9990, 9990, 16, 6)
	_, err = ProcessHeroImage(bytes.NewReader(png9990))
	if !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("expected ErrInvalidImage for 9990x9990 16-bit PNG, got %v", err)
	}
}

// injectExifOrientation inserts an APP1 EXIF segment with the given Orientation tag (1..8)
// immediately after the JPEG SOI marker (0xFF 0xD8).
func injectExifOrientation(t *testing.T, jpegData []byte, orientation uint16) []byte {
	t.Helper()
	if len(jpegData) < 2 || jpegData[0] != 0xFF || jpegData[1] != 0xD8 {
		t.Fatalf("invalid JPEG SOI")
	}

	var tiff bytes.Buffer
	tiff.WriteString("II")                                   // little-endian
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(42)) // TIFF magic
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))  // IFD0 offset
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))  // 1 IFD entry
	// Entry: tag=0x0112 (Orientation), type=3 (SHORT), count=1, value=orientation
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, orientation)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0)) // padding to 4-byte value field
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0)) // next IFD offset = 0

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write(jpegData[:2])
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(payload)+2))
	out.Write(payload)
	out.Write(jpegData[2:])
	return out.Bytes()
}

func TestProcessHeroImageRespectsEXIFOrientation6BeforeResize(t *testing.T) {
	// Landscape 2000x1200 sensor image with EXIF Orientation=6 (rotate 90° CW):
	// - Top half (y < 600) is red
	// - Bottom half (y >= 600) is blue
	// After 90° CW rotation:
	// - Portrait 1200x2000 (width 1200 <= 1600, so it must NOT be downscaled)
	// - Left half (x < 600) is blue, right half (x >= 600) is red.
	src := image.NewRGBA(image.Rect(0, 0, 2000, 1200))
	red := color.RGBA{R: 220, G: 20, B: 20, A: 255}
	blue := color.RGBA{R: 20, G: 40, B: 220, A: 255}
	for y := 0; y < 1200; y++ {
		c := red
		if y >= 600 {
			c = blue
		}
		for x := 0; x < 2000; x++ {
			src.SetRGBA(x, y, c)
		}
	}

	var rawJPEG bytes.Buffer
	if err := jpeg.Encode(&rawJPEG, src, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("encode fixture jpeg: %v", err)
	}
	withExif := injectExifOrientation(t, rawJPEG.Bytes(), 6)

	outBytes, err := ProcessHeroImage(bytes.NewReader(withExif))
	if err != nil {
		t.Fatalf("ProcessHeroImage: %v", err)
	}

	decoded, err := jpeg.Decode(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatalf("decode output jpeg: %v", err)
	}
	b := decoded.Bounds()
	if b.Dx() != 1200 || b.Dy() != 2000 {
		t.Fatalf("expected rotated portrait 1200x2000, got %dx%d", b.Dx(), b.Dy())
	}

	// Verify left side is blue and right side is red.
	lr, _, lb, _ := decoded.At(200, 1000).RGBA()
	if lb>>8 < 150 || lr>>8 > 100 {
		t.Fatalf("expected blue on left half after 90° CW rotation, got R=%d B=%d", lr>>8, lb>>8)
	}
	rr, _, rb, _ := decoded.At(1000, 1000).RGBA()
	if rr>>8 < 150 || rb>>8 > 100 {
		t.Fatalf("expected red on right half after 90° CW rotation, got R=%d B=%d", rr>>8, rb>>8)
	}
}
