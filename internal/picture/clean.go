package picture

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"strings"
)

// Clean is a picture with nothing in its file but the picture: where and when a photo was taken,
// with what and by whom, the small pictures and films phones keep beside it, its comments and its
// color profile are left out. The parts a picture is made of are named here and everything else
// goes, so that a note of a kind nobody thought of does not stay. The picture itself is not coded
// anew. The way a photo is to be turned is in such a note too; it is written again, by itself.
func Clean(data []byte) ([]byte, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		return cleanJPEG(data)
	case bytes.HasPrefix(data, pngMark):
		return cleanPNG(data)
	case len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return cleanWebP(data)
	}
	return nil, ErrUnknown
}

var pngMark = []byte("\x89PNG\r\n\x1a\n")

// turnNote is an Exif table with the one entry that says how a picture is turned.
func turnNote(turn uint16) []byte {
	t := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	t = binary.BigEndian.AppendUint16(t, turn)
	return append(t, 0, 0, 0, 0, 0, 0)
}

// maxScans is the most passes over the picture a JPEG may be made of. A decoder goes over all of it
// for each, however little is in the pass: some thousands of empty ones, which take no room in a
// file, kept it busy for minutes. A photo that comes sharper step by step has about ten.
const maxScans = 100

// cleanJPEG walks the segments of a JPEG up to its end mark, through the coded picture between
// them, and keeps those a decoder needs.
func cleanJPEG(b []byte) ([]byte, error) {
	out := make([]byte, 0, len(b))
	out = append(out, 0xff, 0xd8)
	if turn := turnOfJPEG(b); turn > 1 {
		note := append([]byte("Exif\x00\x00"), turnNote(turn)...)
		out = append(out, 0xff, 0xe1)
		out = binary.BigEndian.AppendUint16(out, uint16(len(note)+2))
		out = append(out, note...)
	}
	for at, scans := 2, 0; ; {
		// A mark, after as many filling bytes as the coder liked.
		for at+1 < len(b) && b[at] == 0xff && b[at+1] == 0xff {
			at++
		}
		if at+2 > len(b) || b[at] != 0xff {
			return nil, ErrUnknown
		}
		mark := b[at+1]
		at += 2
		if mark == 0xd9 {
			// What comes after the end is another file: a film, or the picture for another screen.
			if scans == 0 {
				return nil, ErrUnknown
			}
			return append(out, 0xff, 0xd9), nil
		}
		if at+2 > len(b) {
			return nil, ErrUnknown
		}
		size := int(binary.BigEndian.Uint16(b[at:]))
		if size < 2 || at+size > len(b) {
			return nil, ErrUnknown
		}
		seg := b[at+2 : at+size]
		at += size
		switch {
		case mark == 0xe0 && bytes.HasPrefix(seg, []byte("JFIF\x00")) && len(seg) >= 14:
			// Without the small picture that may follow its sizes.
			out = append(out, 0xff, 0xe0, 0, 16)
			out = append(out, seg[:12]...)
			out = append(out, 0, 0)
		case mark == 0xee && bytes.HasPrefix(seg, []byte("Adobe")) && len(seg) >= 12:
			// How the colors were mixed: without it some pictures come out in wrong ones.
			out = append(out, 0xff, 0xee, 0, 14)
			out = append(out, seg[:12]...)
		case mark >= 0xc0 && mark <= 0xcf, mark >= 0xda && mark <= 0xdd:
			// The frame, its tables and the scans.
			out = append(out, 0xff, mark)
			out = binary.BigEndian.AppendUint16(out, uint16(size))
			out = append(out, seg...)
		}
		if mark != 0xda {
			continue
		}
		if scans++; scans > maxScans {
			return nil, ErrUnknown
		}
		// The coded picture goes on to the next mark that is not its own: FF00 is an FF in it, and
		// FFD0 to FFD7 are where a decoder may start afresh.
		from := at
		for at+1 < len(b) && (b[at] != 0xff || b[at+1] == 0 || b[at+1] >= 0xd0 && b[at+1] <= 0xd7) {
			at++
		}
		if at+1 >= len(b) {
			return nil, ErrUnknown
		}
		out = append(out, b[from:at]...)
	}
}

// pngParts are the chunks of a PNG that are the picture: its size, its colors, and itself.
const pngParts = " IHDR PLTE IDAT IEND tRNS gAMA cHRM sRGB sBIT "

// cleanPNG keeps the chunks of a PNG that are the picture, up to the one that ends it.
func cleanPNG(b []byte) ([]byte, error) {
	out := append(make([]byte, 0, len(b)), pngMark...)
	turn := turnOfPNG(b)
	for at := len(pngMark); ; {
		kind, _, end, ok := pngChunk(b, at)
		if !ok {
			return nil, ErrUnknown
		}
		if strings.Contains(pngParts, " "+kind+" ") {
			out = append(out, b[at:end]...)
		}
		at = end
		switch kind {
		case "IHDR":
			if turn > 1 {
				note := append([]byte("eXIf"), turnNote(turn)...)
				out = binary.BigEndian.AppendUint32(out, uint32(len(note)-4))
				out = append(out, note...)
				out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(note))
			}
		case "IEND":
			return out, nil
		}
	}
}

// pngChunk is the kind of the chunk at a place, what is in it, and where it ends.
func pngChunk(b []byte, at int) (kind string, body []byte, end int, ok bool) {
	if at+12 > len(b) {
		return "", nil, 0, false
	}
	size := int64(binary.BigEndian.Uint32(b[at:]))
	if size > int64(len(b)-at-12) {
		return "", nil, 0, false
	}
	end = at + 12 + int(size)
	return string(b[at+4 : at+8]), b[at+8 : end-4], end, true
}

// cleanWebP keeps the chunks of a WebP that are the picture. How it is turned is not kept, as no
// browser turns a WebP: it goes on being seen as it was.
func cleanWebP(b []byte) ([]byte, error) {
	if size := int64(binary.LittleEndian.Uint32(b[4:])) + 8; size < int64(len(b)) {
		// What comes after it is not of it.
		b = b[:max(size, 12)]
	}
	body, ok := webpParts(b[12:], true)
	if !ok {
		return nil, ErrUnknown
	}
	out := append(make([]byte, 0, len(body)+12), "RIFF"...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(body)+4))
	return append(append(out, "WEBP"...), body...), nil
}

// webpParts are the chunks that are the picture, and with them those of each frame of one that
// moves. ok is whether a picture is among them.
func webpParts(b []byte, whole bool) (out []byte, ok bool) {
	for at := 0; at+8 <= len(b); {
		kind := string(b[at : at+4])
		size := int64(binary.LittleEndian.Uint32(b[at+4:]))
		if size > int64(len(b)-at-8) {
			return nil, false
		}
		part := b[at+8 : at+8+int(size)]
		// Each is filled up to an even length.
		at += 8 + int(size) + int(size&1)
		switch {
		case kind == "VP8 " || kind == "VP8L":
			ok = true
		case kind == "ALPH", whole && kind == "ANIM":
		case whole && kind == "VP8X" && len(part) == 10:
			// It says what the file holds: a color profile, Exif and XMP no longer.
			part = append([]byte{part[0] &^ 0x2c}, part[1:]...)
		case whole && kind == "ANMF" && len(part) >= 16:
			frame, has := webpParts(part[16:], false)
			if !has {
				return nil, false
			}
			part, ok = append(append([]byte{}, part[:16]...), frame...), true
		default:
			continue
		}
		out = binary.LittleEndian.AppendUint32(append(out, kind...), uint32(len(part)))
		out = append(out, part...)
		if len(part)%2 == 1 {
			out = append(out, 0)
		}
	}
	return out, ok
}
