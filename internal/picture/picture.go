// Package picture reads what a plan's background picture or a photo is from its first bytes: PNG,
// JPEG or WebP, and its size. What the file calls itself is not asked, and SVG is not taken: it can
// hold scripts and links to elsewhere, where a picture is to be only looked at. Of a photo it takes
// out everything but the picture, and makes the small one for lists.
package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/jpeg" // For image.DecodeConfig.
	_ "image/png"
)

// Limits of a picture. A hall scanned at 300 dpi on A1 is under both; a browser draws no side
// longer than 16384 pixels on some graphics cards, and holds four bytes for each pixel.
const (
	MaxBytes  = 8 << 20
	MaxSide   = 16384
	MaxPixels = 64_000_000
)

// What a file can be refused for.
var (
	ErrUnknown = errors.New("the file is not a PNG, JPEG or WebP picture")
	ErrBytes   = errors.New("the file is larger than 8 MB")
	ErrPixels  = errors.New("the picture has more than 64 megapixels, or a side longer than 16384 pixels")
)

// Info is what a picture is: its media type and its size as it is seen.
type Info struct {
	Type string
	W, H int64
}

// Read tells what data is, or why it is not taken.
func Read(data []byte) (Info, error) {
	if len(data) > MaxBytes {
		return Info{}, ErrBytes
	}
	var i Info
	if w, h, ok := webp(data); ok {
		i = Info{Type: "image/webp", W: w, H: h}
	} else {
		c, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return Info{}, ErrUnknown
		}
		i = Info{Type: "image/" + format, W: int64(c.Width), H: int64(c.Height)}
		// A photo taken with the camera on its side says so in a note, and browsers turn it.
		turn := turnOfPNG
		if format == "jpeg" {
			turn = turnOfJPEG
		}
		if onSide(turn(data)) {
			i.W, i.H = i.H, i.W
		}
	}
	if i.W < 1 || i.H < 1 {
		return Info{}, ErrUnknown
	}
	if i.W > MaxSide || i.H > MaxSide || i.W*i.H > MaxPixels {
		return Info{}, ErrPixels
	}
	return i, nil
}

// webp reads the size of a WebP picture: the standard library knows PNG and JPEG only. It is in
// the first chunk, in a place of its own for each of the three kinds of it.
func webp(b []byte) (w, h int64, ok bool) {
	if len(b) < 30 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	switch string(b[12:16]) {
	case "VP8 ":
		// Lossy: a frame's tag, its start code and two sizes of 14 bits.
		if !bytes.Equal(b[23:26], []byte{0x9d, 0x01, 0x2a}) {
			return 0, 0, false
		}
		return int64(binary.LittleEndian.Uint16(b[26:]) & 0x3fff), int64(binary.LittleEndian.Uint16(b[28:]) & 0x3fff), true
	case "VP8L":
		// Lossless: a signature, then both sizes less one, 14 bits each.
		if b[20] != 0x2f {
			return 0, 0, false
		}
		v := binary.LittleEndian.Uint32(b[21:])
		return int64(v&0x3fff) + 1, int64(v>>14&0x3fff) + 1, true
	case "VP8X":
		// With an alpha channel, notes or an animation: both sizes less one, 24 bits each.
		at := func(i int) int64 { return int64(b[i]) | int64(b[i+1])<<8 | int64(b[i+2])<<16 }
		return at(24) + 1, at(27) + 1, true
	}
	return 0, 0, false
}

// onSide is whether a picture that is turned so is seen with its sides swapped: 5 to 8 are the
// quarter turns.
func onSide(turn uint16) bool { return turn >= 5 && turn <= 8 }

// turnOfJPEG is how a JPEG's Exif note says the picture is to be turned to be seen, as Exif counts
// it: 1 is as it is, and 0 that nothing is said.
func turnOfJPEG(b []byte) uint16 {
	// The segments before the picture itself: a mark, a length that counts itself, and the rest.
	for at := 2; at+4 <= len(b) && b[at] == 0xff; {
		mark, size := b[at+1], int(binary.BigEndian.Uint16(b[at+2:]))
		if mark == 0xda || size < 2 || at+2+size > len(b) {
			return 0
		}
		seg := b[at+4 : at+2+size]
		at += 2 + size
		if mark != 0xe1 || !bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
			continue
		}
		return turnIn(seg[6:])
	}
	return 0
}

// turnOfPNG is the same for a PNG, which has the note in a chunk of its own.
func turnOfPNG(b []byte) uint16 {
	for at := len(pngMark); ; {
		kind, body, end, ok := pngChunk(b, at)
		if !ok || kind == "IEND" {
			return 0
		}
		if kind == "eXIf" {
			return turnIn(body)
		}
		at = end
	}
}

// turnIn looks the orientation up in the first table of an Exif note.
func turnIn(t []byte) uint16 {
	if len(t) < 8 {
		return 0
	}
	var o binary.ByteOrder = binary.BigEndian
	if string(t[:2]) == "II" {
		o = binary.LittleEndian
	}
	table := int64(o.Uint32(t[4:]))
	if table < 8 || table+2 > int64(len(t)) {
		return 0
	}
	for n, at := int(o.Uint16(t[table:])), int(table)+2; n > 0 && at+12 <= len(t); n, at = n-1, at+12 {
		if o.Uint16(t[at:]) == 0x0112 {
			if v := o.Uint16(t[at+8:]); v >= 1 && v <= 8 {
				return v
			}
			return 0
		}
	}
	return 0
}
