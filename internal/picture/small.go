package picture

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"sync"
)

// maxDecoded is the most pixels a picture may have to be decoded here: a photo of a phone has
// twelve million, and takes the server up to a hundred megabytes while its small one is made.
const maxDecoded = 16_000_000

// decoding lets one picture be decoded at a time, so that many sent at once take the memory of one.
var decoding sync.Mutex

// Small is a small JPEG of a picture, turned the way the picture is seen, its long side at most
// side pixels. It is nil for one that is not decoded here: a WebP, which the standard library does
// not read, and one with more than 16 megapixels.
func Small(data []byte, side int) ([]byte, error) {
	if _, _, ok := webp(data); ok {
		return nil, nil
	}
	c, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnknown
	}
	if c.Width*c.Height > maxDecoded {
		return nil, nil
	}
	decoding.Lock()
	defer decoding.Unlock()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnknown
	}
	turn := turnOfPNG(data)
	if format == "jpeg" {
		turn = turnOfJPEG(data)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, shrink(img, turn, side), &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// shrink draws a picture turned, its long side at most side pixels and never larger than it is.
// Each point is the middle color of up to sixteen points of the picture that it covers, on white
// where the picture is clear.
func shrink(img image.Image, turn uint16, side int) *image.RGBA {
	b := img.Bounds()
	// As it is seen.
	w, h := b.Dx(), b.Dy()
	if onSide(turn) {
		w, h = h, w
	}
	by := max(1, float64(max(w, h))/float64(side))
	tw, th := max(1, int(float64(w)/by+0.5)), max(1, int(float64(h)/by+0.5))
	// from is the point of the file that is seen at (x, y), in parts of one.
	from := func(x, y float64) (float64, float64) {
		switch turn {
		case 2:
			return 1 - x, y
		case 3:
			return 1 - x, 1 - y
		case 4:
			return x, 1 - y
		case 5:
			return y, x
		case 6:
			return y, 1 - x
		case 7:
			return 1 - y, 1 - x
		case 8:
			return 1 - y, x
		}
		return x, y
	}
	n := min(4, int(by+0.999))
	out := image.NewRGBA(image.Rect(0, 0, tw, th))
	for y := range th {
		for x := range tw {
			var r, g, bl uint32
			for i := range n * n {
				u := (float64(x) + (float64(i%n)+0.5)/float64(n)) / float64(tw)
				v := (float64(y) + (float64(i/n)+0.5)/float64(n)) / float64(th)
				fx, fy := from(u, v)
				cr, cg, cb, ca := img.At(b.Min.X+min(b.Dx()-1, int(fx*float64(b.Dx()))), b.Min.Y+min(b.Dy()-1, int(fy*float64(b.Dy())))).RGBA()
				r, g, bl = r+cr+0xffff-ca, g+cg+0xffff-ca, bl+cb+0xffff-ca
			}
			k := uint32(n * n)
			out.SetRGBA(x, y, color.RGBA{R: uint8(r / k >> 8), G: uint8(g / k >> 8), B: uint8(bl / k >> 8), A: 0xff})
		}
	}
	return out
}
