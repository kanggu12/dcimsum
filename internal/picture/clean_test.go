package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"os"
	"testing"
)

// The files of testdata are 48 by 32 points, red, green, blue and white in their quarters, with the
// notes a phone writes, written by ExifTool 13.25: the maker, a serial number, the place, the time
// and the person in Exif, XMP, IPTC and text, a small picture among them, the note that the picture
// is to be turned a quarter, and after the JPEG the beginning of a film.
func photo(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// near is whether a color is another, as far as a JPEG keeps it.
func near(got color.Color, want color.RGBA) bool {
	r, g, b, _ := got.RGBA()
	off := func(a uint32, b uint8) bool { d := int(a>>8) - int(b); return d > 24 || d < -24 }
	return !off(r, want.R) && !off(g, want.G) && !off(b, want.B)
}

var (
	red   = color.RGBA{R: 0xff, A: 0xff}
	green = color.RGBA{G: 0x80, A: 0xff}
	blue  = color.RGBA{B: 0xff, A: 0xff}
	white = color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
)

func TestClean(t *testing.T) {
	for _, name := range []string{"photo.jpg", "photo.png", "photo.webp"} {
		was := photo(t, name)
		now, err := Clean(was)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, word := range []string{"Example", "EX-1", "EXSERIAL1", "2026", "GPS", "ftyp", "http://", "Photoshop", "iCCP", "ICC"} {
			if bytes.Contains(now, []byte(word)) {
				t.Errorf("%s still has %q in it", name, word)
			}
		}
		// Seen as before, and with nothing more to take out.
		a, errA := Read(was)
		b, errB := Read(now)
		if errA != nil || errB != nil || a != b {
			t.Errorf("%s: %+v, %v; was %+v, %v", name, b, errB, a, errA)
		}
		again, err := Clean(now)
		if err != nil || !bytes.Equal(again, now) {
			t.Errorf("%s: cleaned again it is %d bytes, was %d: %v", name, len(again), len(now), err)
		}
		if name == "photo.webp" {
			continue
		}
		if a.W != 32 || a.H != 48 {
			t.Errorf("%s is seen as %d by %d", name, a.W, a.H)
		}
		// The same points, not coded anew.
		p, _, errA := image.Decode(bytes.NewReader(was))
		q, _, errB := image.Decode(bytes.NewReader(now))
		if errA != nil || errB != nil {
			t.Fatal(name, errA, errB)
		}
		for y := range 32 {
			for x := range 48 {
				if p.At(x, y) != q.At(x, y) {
					t.Fatalf("%s: another color at %d, %d", name, x, y)
				}
			}
		}
	}
}

// A picture without any notes is left as it is, and no note comes to it.
func TestCleanPlain(t *testing.T) {
	for _, kind := range []string{"png", "jpeg"} {
		was := encoded(t, 40, 30, kind)
		if now, err := Clean(was); err != nil || !bytes.Equal(now, was) {
			t.Errorf("%s: %d bytes, was %d: %v", kind, len(now), len(was), err)
		}
	}
	// Of a moving WebP its frames stay, and what a frame has beside its picture goes.
	chunk := func(kind string, body ...byte) []byte {
		b := binary.LittleEndian.AppendUint32([]byte(kind), uint32(len(body)))
		return append(append(b, body...), make([]byte, len(body)%2)...)
	}
	riff := func(body []byte) []byte {
		b := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body)+4))
		return append(append(b, "WEBP"...), body...)
	}
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	head := func(flags byte) []byte { return chunk("VP8X", flags, 0, 0, 0, 0x8f, 1, 0, 0x2b, 1, 0) }
	frame := make([]byte, 16)
	lossy := chunk("VP8 ", 1, 2, 3)
	was := riff(join(head(0x3e), chunk("ICCP", 9), chunk("ANIM", 0, 0, 0, 0, 0, 0), chunk("ANMF", join(frame, lossy, chunk("note", 7, 7))...), chunk("EXIF", 7), chunk("XMP ", 7)))
	want := riff(join(head(0x12), chunk("ANIM", 0, 0, 0, 0, 0, 0), chunk("ANMF", join(frame, lossy)...)))
	if now, err := Clean(append(was, "after it"...)); err != nil || !bytes.Equal(now, want) {
		t.Errorf("a moving WebP is\n%q, %v, and not\n%q", now, err, want)
	}
}

// A file that breaks off, or is no picture, is refused.
func TestCleanBroken(t *testing.T) {
	for _, name := range []string{"photo.jpg", "photo.png", "photo.webp"} {
		whole := photo(t, name)
		end := len(whole)
		if name == "photo.jpg" {
			// Before its end mark: the film is after it.
			end = bytes.LastIndex(whole, []byte{0xff, 0xd9})
		}
		for _, n := range []int{3, 20, end / 2, end - 9} {
			if _, err := Clean(whole[:n]); name != "photo.webp" && !errors.Is(err, ErrUnknown) {
				t.Errorf("%s cut at %d of %d: %v", name, n, end, err)
			}
		}
	}
	for _, b := range []string{"", "GIF89a", "\xff\xd8\xff\xd9", "RIFF\x04\x00\x00\x00WEBPVP8 ", "RIFF\xff\xff\xff\xffWEBPVP8 \xff\xff\xff\xff", "<svg/>"} {
		if _, err := Clean([]byte(b)); !errors.Is(err, ErrUnknown) {
			t.Errorf("%q: %v", b, err)
		}
	}
}

// The small picture is turned as the picture is seen: turned a quarter to the right, the blue of
// the lower left is at the upper left.
// A JPEG of more passes than any photo has is not taken: each empty one costs a decoder the whole
// picture again.
func TestCleanScans(t *testing.T) {
	whole, err := Clean(photo(t, "photo.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	// The photo is of ten passes itself.
	const own = 10
	scan := bytes.Index(whole, []byte{0xff, 0xda})
	with := func(n int) []byte {
		b := bytes.Clone(whole[:scan])
		for range n {
			b = append(b, whole[scan:len(whole)-2]...)
		}
		return append(b, 0xff, 0xd9)
	}
	if _, err := Clean(with(maxScans / own)); err != nil {
		t.Errorf("%d scans: %v", maxScans, err)
	}
	if _, err := Clean(with(maxScans/own + 1)); !errors.Is(err, ErrUnknown) {
		t.Errorf("%d scans: %v, want %v", maxScans+own, err, ErrUnknown)
	}
}

func TestSmall(t *testing.T) {
	for _, name := range []string{"photo.jpg", "photo.png"} {
		small, err := Small(photo(t, name), 24)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		img, format, err := image.Decode(bytes.NewReader(small))
		if err != nil || format != "jpeg" || img.Bounds() != image.Rect(0, 0, 16, 24) {
			t.Fatalf("%s: %s of %v, %v", name, format, img, err)
		}
		for at, want := range map[image.Point]color.RGBA{{X: 2, Y: 3}: blue, {X: 13, Y: 3}: red, {X: 2, Y: 20}: white, {X: 13, Y: 20}: green} {
			if got := img.At(at.X, at.Y); !near(got, want) {
				t.Errorf("%s at %v: %v, not %v", name, at, got, want)
			}
		}
	}
	// All eight ways, each with its inverse: a picture turned so and seen turned is as it was.
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for i, c := range []color.RGBA{red, green, blue, white} {
		src.SetRGBA(i%2*3, i/2, c)
	}
	corners := map[uint16][4]color.RGBA{
		1: {red, green, blue, white}, 2: {green, red, white, blue}, 3: {white, blue, green, red}, 4: {blue, white, red, green},
		5: {red, blue, green, white}, 6: {blue, red, white, green}, 7: {white, green, blue, red}, 8: {green, white, red, blue},
	}
	for turn, want := range corners {
		got := shrink(src, turn, 100)
		b := got.Bounds()
		at := [4]image.Point{{}, {X: b.Dx() - 1}, {Y: b.Dy() - 1}, {X: b.Dx() - 1, Y: b.Dy() - 1}}
		for i, p := range at {
			if got.RGBAAt(p.X, p.Y) != want[i] {
				t.Errorf("turned by %d, corner %d is %v and not %v", turn, i, got.RGBAAt(p.X, p.Y), want[i])
			}
		}
	}
	// What is not decoded here has none, and is no fault.
	if small, err := Small(photo(t, "photo.webp"), 24); small != nil || err != nil {
		t.Errorf("of a WebP: %d bytes, %v", len(small), err)
	}
	if small, err := Small(encoded(t, 4001, 4000, "png"), 24); small != nil || err != nil {
		t.Errorf("of a large one: %d bytes, %v", len(small), err)
	}
	if _, err := Small([]byte("no picture"), 24); !errors.Is(err, ErrUnknown) {
		t.Errorf("of no picture: %v", err)
	}
}

// No file makes Clean fail in another way than by saying so, and what it gives is the same picture.
func FuzzClean(f *testing.F) {
	for _, name := range []string{"photo.jpg", "photo.png", "photo.webp"} {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		now, err := Clean(b)
		if err != nil {
			return
		}
		if again, err := Clean(now); err != nil || !bytes.Equal(again, now) {
			t.Errorf("cleaned again: %v", err)
		}
		was, errWas := Read(b)
		is, errIs := Read(now)
		if errWas == nil && (errIs != nil || was != is) {
			t.Errorf("%+v, %v; was %+v", is, errIs, was)
		}
	})
}
