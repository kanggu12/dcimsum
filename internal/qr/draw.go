package qr

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
)

// edge is how many light modules stand round a code: without them a reader does not find it.
const edge = 4

// Side is how many modules wide a code is drawn, with its edge.
func (c Code) Side() int { return len(c) + 2*edge }

// at tells whether a module of the drawing is dark, counted from the corner of the edge.
func (c Code) at(x, y int) bool {
	x, y = x-edge, y-edge
	return y >= 0 && y < len(c) && x >= 0 && x < len(c) && c[y][x]
}

// In a terminal a module is half as tall as a character. Both colors are set, black on white from
// the fixed part of the palette, so that a code is the same whatever the terminal's own colors are.
const (
	blackFront = "\x1b[38;5;16m"
	whiteFront = "\x1b[38;5;231m"
	blackBack  = "\x1b[48;5;16m"
	whiteBack  = "\x1b[48;5;231m"
	plainAgain = "\x1b[0m"
)

// Terminal writes a code for the eyes of a phone in front of a terminal, Side characters wide.
func (c Code) Terminal(w io.Writer) error {
	out := bufio.NewWriter(w)
	for y := 0; y < c.Side(); y += 2 {
		was := ""
		for x := range c.Side() {
			// Two modules of one color are a blank on that color: a blank fills its line whole, where
			// the block characters of some fonts leave a hairline to the next.
			// Two of both are the lower half block, whose foot is that of the line in every font; the
			// upper one starts a pixel down in many, and a reader falls over the line above it. Held
			// against zbar in five fonts of three sizes each.
			now, char := whiteBack, " "
			switch top, foot := c.at(x, y), c.at(x, y+1); {
			case top && foot:
				now = blackBack
			case top:
				now, char = whiteFront+blackBack, "▄"
			case foot:
				now, char = blackFront+whiteBack, "▄"
			}
			if now != was {
				out.WriteString(now)
				was = now
			}
			out.WriteString(char)
		}
		// Back to the terminal's own colors before the line ends, which would fill the rest of it.
		out.WriteString(plainAgain + "\n")
	}
	return out.Flush()
}

// SVG writes a code as a drawing of one unit to a module, which a printer takes at any size. title is
// what it is the code of, for who cannot see it.
func (c Code) SVG(w io.Writer, title string) error {
	out := bufio.NewWriter(w)
	fmt.Fprintf(out, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" shape-rendering="crispEdges"><title>`, c.Side(), c.Side(), c.Side()*8, c.Side()*8)
	if err := xml.EscapeText(out, []byte(title)); err != nil {
		return err
	}
	fmt.Fprintf(out, `</title><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="%s"/></svg>`+"\n", c.Side(), c.Side(), c.Path())
	return out.Flush()
}

// Path is the dark modules as the d of an SVG path, a module a unit, with the edge round them:
// for a drawing that holds a code among other things, as a label does.
func (c Code) Path() string {
	var out strings.Builder
	for y := range c {
		for x := 0; x < len(c); x++ {
			if !c[y][x] {
				continue
			}
			// A run of dark modules is one box, so that no hairline shows between them.
			run := 1
			for x+run < len(c) && c[y][x+run] {
				run++
			}
			fmt.Fprintf(&out, "M%d %dh%dv1h-%dz", x+edge, y+edge, run, run)
			x += run
		}
	}
	return out.String()
}

// PNG writes a code as a picture of two colors, each module so many pixels wide.
func (c Code) PNG(w io.Writer, pixels int) error {
	img := image.NewPaletted(image.Rect(0, 0, c.Side()*pixels, c.Side()*pixels), color.Palette{color.White, color.Black})
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if c.at(x/pixels, y/pixels) {
				img.SetColorIndex(x, y, 1)
			}
		}
	}
	return (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(w, img)
}
