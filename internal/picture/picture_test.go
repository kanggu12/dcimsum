package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

func encoded(t *testing.T, w, h int, kind string) []byte {
	t.Helper()
	var b bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, w, h))
	var err error
	if kind == "png" {
		err = png.Encode(&b, img)
	} else {
		err = jpeg.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// webpHead is the first 30 bytes of a WebP file of a kind.
func webpHead(kind string, rest ...byte) []byte {
	b := append([]byte("RIFF\x00\x00\x00\x00WEBP"+kind+"\x00\x00\x00\x00"), rest...)
	return append(b, make([]byte, 30)...)
}

// turned puts an Exif note with an orientation into a JPEG.
func turned(jpg []byte, order string, orientation uint16) []byte {
	var o binary.AppendByteOrder = binary.BigEndian
	if order == "II" {
		o = binary.LittleEndian
	}
	t := append([]byte("Exif\x00\x00"), order...)
	t = o.AppendUint16(t, 42)
	t = o.AppendUint32(t, 8)
	t = o.AppendUint16(t, 1)
	t = o.AppendUint16(t, 0x0112)
	t = o.AppendUint16(t, 3)
	t = o.AppendUint32(t, 1)
	t = o.AppendUint16(t, orientation)
	t = append(t, 0, 0, 0, 0, 0, 0)
	seg := binary.BigEndian.AppendUint16([]byte{0xff, 0xe1}, uint16(len(t)+2))
	return append(append(append([]byte{}, jpg[:2]...), append(seg, t...)...), jpg[2:]...)
}

func TestRead(t *testing.T) {
	jpg := encoded(t, 40, 30, "jpeg")
	for name, c := range map[string]struct {
		data []byte
		want Info
		err  error
	}{
		"png":               {encoded(t, 40, 30, "png"), Info{"image/png", 40, 30}, nil},
		"jpeg":              {jpg, Info{"image/jpeg", 40, 30}, nil},
		"jpeg on its side":  {turned(jpg, "MM", 6), Info{"image/jpeg", 30, 40}, nil},
		"the same, Intel":   {turned(jpg, "II", 8), Info{"image/jpeg", 30, 40}, nil},
		"jpeg upside down":  {turned(jpg, "II", 3), Info{"image/jpeg", 40, 30}, nil},
		"webp, lossy":       {webpHead("VP8 ", 0, 0, 0, 0x9d, 0x01, 0x2a, 0x90, 0x41, 0x2c, 0x01), Info{"image/webp", 400, 300}, nil},
		"webp, lossless":    {webpHead("VP8L", 0x2f, 0x8f, 0xc1, 0x4a, 0x00), Info{"image/webp", 400, 300}, nil},
		"webp, extended":    {webpHead("VP8X", 0, 0, 0, 0, 0x8f, 0x01, 0, 0x2b, 0x01, 0), Info{"image/webp", 400, 300}, nil},
		"webp, broken":      {webpHead("VP8 ", 1, 2, 3), Info{}, ErrUnknown},
		"an SVG":            {[]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`), Info{}, ErrUnknown},
		"a GIF":             {[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), Info{}, ErrUnknown},
		"nothing":           {nil, Info{}, ErrUnknown},
		"a side too long":   {encoded(t, MaxSide+1, 1, "png"), Info{}, ErrPixels},
		"too many bytes":    {make([]byte, MaxBytes+1), Info{}, ErrBytes},
		"too many pixels":   {webpHead("VP8X", 0, 0, 0, 0, 0xff, 0x3f, 0, 0xff, 0x3f, 0), Info{}, ErrPixels},
		"a cut JPEG's note": {turned(jpg, "MM", 6)[:20], Info{}, ErrUnknown},
	} {
		got, err := Read(c.data)
		if !errors.Is(err, c.err) || got != c.want {
			t.Errorf("%s: %+v, %v; want %+v, %v", name, got, err, c.want, c.err)
		}
	}
}
