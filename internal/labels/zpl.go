package labels

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	// The pictures that a logo can be.
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// DPIs are the dots to an inch of the label printers there are.
var DPIs = []int{203, 300, 600}

// FontName is how a printer calls one of its own fonts: E:ARIALUNI.TTF.
var FontName = regexp.MustCompile(`^[A-Z]:[A-Z0-9_]{1,16}\.(TTF|TTE|FNT|OTF)$`)

// ZPL is the label for a printer that reads ZPL II, as those of Zebra and most others do, at the dots to an inch that it
// prints. Its words are set in the printer's own font, or in font, one that somebody put on the printer: the first has no
// Hangul and no Chinese characters. copies is how many of it are printed.
func (o *Drawing) ZPL(dpi int, font string, copies int) string {
	dots := func(v float64) int { return int(math.Round(v * float64(dpi) / 25.4)) }
	var b strings.Builder
	fmt.Fprintf(&b, "^XA\n^CI28\n^PW%d\n^LL%d\n^LH0,0\n", dots(o.W), dots(o.H))
	for _, m := range o.marks {
		x, y := dots(m.x), dots(m.y)
		switch m.kind {
		case ofCode:
			n := m.code.Side()
			dot := max(dots(m.w)/n, 1)
			edge := (n - len(m.code)) / 2
			b.WriteString(graphic(x, y, n*dot, n*dot, func(px, py int) bool {
				cx, cy := px/dot-edge, py/dot-edge
				return cy >= 0 && cy < len(m.code) && cx >= 0 && cx < len(m.code) && m.code[cy][cx]
			}))
		case ofBars:
			dot := max(dots(m.w)/len(m.bars), 1)
			b.WriteString(graphic(x, y, len(m.bars)*dot, dots(m.h), func(px, _ int) bool { return m.bars[px/dot] }))
		case ofPicture:
			if ink := m.picture.ink(dots(m.w), dots(m.h)); ink != "" {
				fmt.Fprintf(&b, "^FO%d,%d%s", x, y, ink)
			}
		case ofFrame:
			fmt.Fprintf(&b, "^FO%d,%d^GB%d,%d,%d,B,1^FS\n", x, y, dots(m.w), dots(m.h), max(dots(m.size), 1))
		case ofWords:
			high := dots(m.size)
			set := fmt.Sprintf("^A0N,%d", high)
			if font != "" {
				set = fmt.Sprintf("^A@N,%d,,%s", high, font)
			}
			if m.held {
				// The letters are made as narrow as they have to be.
				narrow := int(float64(high) * m.w / (width(m.text, m.mono, m.bold) * m.size))
				if set = fmt.Sprintf("^A0N,%d,%d", high, max(narrow, 10)); font != "" {
					set = fmt.Sprintf("^A@N,%d,%d,%s", high, max(narrow, 10), font)
				}
			}
			if m.middle {
				// A block whose middle is that of the words.
				half := min(x, dots(o.W)-x)
				fmt.Fprintf(&b, "^FO%d,%d%s^FB%d,1,0,C,0^FH^FD%s^FS\n", x-half, y-int(float64(high)*0.77), set, half*2, escaped(m.text))
				continue
			}
			fmt.Fprintf(&b, "^FT%d,%d%s^FH^FD%s^FS\n", x, y, set, escaped(m.text))
		}
	}
	if copies > 1 {
		fmt.Fprintf(&b, "^PQ%d\n", copies)
	}
	b.WriteString("^XZ\n")
	return b.String()
}

// escaped writes the signs that are ZPL's own as what ^FH reads.
func escaped(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '^' || r == '~' || r == '_' || r == '\\' || r < ' ' || r == 0x7f:
			fmt.Fprintf(&b, "_%02X", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// graphic is a picture of dots at a place, dark where at says so.
func graphic(x, y, w, h int, at func(x, y int) bool) string {
	line, data := dotted(w, h, at)
	return Graphic(x, y, line, data)
}

// dotted are the dots of a picture, and how many bytes each line of them has.
func dotted(w, h int, at func(x, y int) bool) (int, []byte) {
	line := (w + 7) / 8
	data := make([]byte, line*h)
	for py := range h {
		for px := range w {
			if at(px, py) {
				data[py*line+px/8] |= 0x80 >> (px % 8)
			}
		}
	}
	return line, data
}

// Graphic is a field with a picture of dots, each line of it so many bytes, the first dot the highest bit.
func Graphic(x, y, line int, data []byte) string {
	return fmt.Sprintf("^FO%d,%d%s", x, y, field(line, data))
}

// field is such a field without its place.
func field(line int, data []byte) string {
	return fmt.Sprintf("^GFA,%d,%d,%d,%s^FS\n", len(data), len(data), line, packed(data, line))
}

// Dots is a label that was drawn elsewhere, as the dots of the printer, each line beginning with a new byte.
func Dots(w, h int, data []byte, copies int) string {
	more := ""
	if copies > 1 {
		more = fmt.Sprintf("^PQ%d\n", copies)
	}
	return fmt.Sprintf("^XA\n^PW%d\n^LL%d\n^LH0,0\n%s%s^XZ\n", w, h, Graphic(0, 0, (w+7)/8, data), more)
}

// PrinterPort is where printers take what they are to print as it is.
const PrinterPort = "9100"

// hostName is a name, or an IPv4 address.
var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,251}[A-Za-z0-9])?$`)

// PrinterAddress is an address with its port, empty for what is none.
func PrinterAddress(s string) string {
	host, port := s, PrinterPort
	if ip, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return net.JoinHostPort(ip.String(), port)
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		host, port = h, p
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return ""
	}
	if _, err := netip.ParseAddr(host); err != nil && !hostName.MatchString(host) {
		return ""
	}
	return net.JoinHostPort(host, port)
}

// packed writes dots as ZPL has them, in hex, a run of one digit as its number: most of a label is white.
func packed(data []byte, line int) string {
	var b strings.Builder
	last := ""
	for at := 0; at+line <= len(data); at += line {
		s := strings.ToUpper(hex.EncodeToString(data[at : at+line]))
		if s == last {
			b.WriteByte(':')
			continue
		}
		last = s
		if t := strings.TrimRight(s, "0"); len(t) < len(s) {
			runs(&b, t)
			b.WriteByte(',')
			continue
		}
		runs(&b, s)
	}
	return b.String()
}

// runs writes digits, those that come more than twice with how often: G to Y are 1 to 19, and g to z 20 to 400 by twenties.
func runs(b *strings.Builder, s string) {
	for i := 0; i < len(s); {
		n := 1
		for i+n < len(s) && s[i+n] == s[i] && n < 400 {
			n++
		}
		if n > 2 {
			if n >= 20 {
				b.WriteByte(byte('g' + n/20 - 1))
			}
			if n%20 > 0 {
				b.WriteByte(byte('G' + n%20 - 1))
			}
			b.WriteByte(s[i])
		} else {
			b.WriteString(s[i : i+n])
		}
		i += n
	}
}

// ink is a logo of so many dots in black ones alone, without its place: what is grey is given by how close they stand.
func (p *Picture) ink(w, h int) string {
	if s, ok := p.inks[[2]int{w, h}]; ok {
		return s
	}
	if p.inks == nil {
		p.inks = map[[2]int]string{}
	}
	p.inks[[2]int{w, h}] = p.inked(w, h)
	return p.inks[[2]int{w, h}]
}

func (p *Picture) inked(w, h int) string {
	img, _, err := image.Decode(bytes.NewReader(p.Data))
	if err != nil || w < 1 || h < 1 {
		return ""
	}
	from := img.Bounds()
	// How light each dot is, as the mean of what it covers, on white where the picture is clear.
	light := make([]float64, w*h)
	for py := range h {
		for px := range w {
			x0, x1 := from.Min.X+px*from.Dx()/w, from.Min.X+max((px+1)*from.Dx()/w, px*from.Dx()/w+1)
			y0, y1 := from.Min.Y+py*from.Dy()/h, from.Min.Y+max((py+1)*from.Dy()/h, py*from.Dy()/h+1)
			var sum, n float64
			for sy := y0; sy < min(y1, from.Max.Y); sy++ {
				for sx := x0; sx < min(x1, from.Max.X); sx++ {
					c := color.NRGBAModel.Convert(img.At(sx, sy)).(color.NRGBA)
					a := float64(c.A) / 255
					sum += a*(0.299*float64(c.R)+0.587*float64(c.G)+0.114*float64(c.B)) + (1-a)*255
					n++
				}
			}
			// What is nearly black or nearly white is that: a mark in dark blue would come out with white specks in it.
			light[py*w+px] = (sum/max(n, 1) - 32) * 255 / (223 - 32)
		}
	}
	// What a dot is darker or lighter than it should be goes to those beside and under it (Floyd and Steinberg).
	return field(dotted(w, h, func(px, py int) bool {
		at := py*w + px
		dark := light[at] < 128
		rest := light[at]
		if !dark {
			rest -= 255
		}
		give := func(dx, dy int, part float64) {
			if nx, ny := px+dx, py+dy; nx >= 0 && nx < w && ny < h {
				light[ny*w+nx] += rest * part
			}
		}
		give(1, 0, 7.0/16)
		give(-1, 1, 3.0/16)
		give(0, 1, 5.0/16)
		give(1, 1, 1.0/16)
		return dark
	}))
}
