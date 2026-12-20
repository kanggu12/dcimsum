// Package qr makes the QR code of an address, for a terminal and as a file (ISO/IEC 18004). It does
// what the one of the web app does (web/src/lib/qr.ts) and gives the same codes: bytes, error
// correction level M (15 % of a code may be dirty or torn), and up to version 10, which holds 213
// bytes. A test holds the two to one list of codes.
package qr

import (
	"errors"
	"math"
)

// Code is a square of modules, true where one is dark, without the light edge a reader needs: what
// draws a code adds it.
type Code [][]bool

// ErrTooLong is for a text that version 10 does not hold.
var ErrTooLong = errors.New("the text is longer than 213 bytes")

const versions = 10

var (
	// Of level M, for each version from 1: the correction codewords of each block, and how many
	// blocks there are.
	eccWords = [versions]int{10, 16, 26, 18, 24, 16, 18, 22, 22, 26}
	blocksOf = [versions]int{1, 1, 1, 2, 2, 4, 4, 4, 5, 5}
	// Where the alignment marks stand, for each version.
	alignAt = [versions][]int{{}, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34}, {6, 22, 38}, {6, 24, 42}, {6, 26, 46}, {6, 28, 50}}
)

// The field of 256 elements that the correction codewords are reckoned in, as powers and logarithms.
var powers, logs = field()

func field() (exp [510]byte, log [256]byte) {
	x := 1
	for i := range 255 {
		exp[i], exp[i+255] = byte(x), byte(x)
		log[x] = byte(i)
		x <<= 1
		if x > 255 {
			x ^= 0x11d
		}
	}
	return exp, log
}

func times(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return powers[int(logs[a])+int(logs[b])]
}

// correction is the remainder of a block's data by the generator polynomial of n roots.
func correction(data []byte, n int) []byte {
	gen := []byte{1}
	for i := range n {
		next := make([]byte, len(gen)+1)
		for j, c := range gen {
			next[j] ^= c
			next[j+1] ^= times(c, powers[i])
		}
		gen = next
	}
	rest := make([]byte, n)
	for _, b := range data {
		lead := b ^ rest[0]
		copy(rest, rest[1:])
		rest[n-1] = 0
		for i := range rest {
			rest[i] ^= times(gen[i+1], lead)
		}
	}
	return rest
}

// room is how many codewords a version holds, data and correction together.
func room(version int) int {
	size := version*4 + 17
	// All but the three finder corners with their format bits, the two timing lines, the module that
	// is always dark, and from version 7 the version's own bits.
	modules := size*size - 3*64 - 2*(size-16) - 31
	// The alignment marks but for the three under the finders; those on a timing line share 5 of it.
	if n := len(alignAt[version-1]); n > 0 {
		modules -= (n*n-3)*25 - (n-2)*2*5
	}
	if version >= 7 {
		modules -= 36
	}
	return modules / 8
}

// lengthBits is how long the length before the bytes is written.
func lengthBits(version int) int {
	if version > 9 {
		return 16
	}
	return 8
}

// Encode gives the code of a text, in the smallest version that holds it.
func Encode(text string) (Code, error) {
	version, space := 0, 0
	for v := 1; v <= versions && version == 0; v++ {
		space = room(v) - eccWords[v-1]*blocksOf[v-1]
		if 4+lengthBits(v)+len(text)*8 <= space*8 {
			version = v
		}
	}
	if version == 0 {
		return nil, ErrTooLong
	}
	d := newDrawing(version)
	d.words(interleave(codewords(text, version, space), version))
	d.mask()
	return d.dark, nil
}

// codewords is the data of a code: the mode, the length, the bytes, up to four zero bits, then
// padding to the end.
func codewords(text string, version, space int) []byte {
	data := make([]byte, space)
	at := 0
	put := func(value, n int) {
		for i := n - 1; i >= 0; i-- {
			data[at>>3] |= byte(value>>i&1) << (7 - at&7)
			at++
		}
	}
	put(4, 4)
	put(len(text), lengthBits(version))
	for i := range len(text) {
		put(int(text[i]), 8)
	}
	at += min(4, space*8-at)
	for pad, i := byte(0xec), (at+7)/8; i < space; i++ {
		data[i] = pad
		pad ^= 0xec ^ 0x11
	}
	return data
}

// interleave cuts the data in blocks, the short ones first, adds to each its correction, and reads
// them out a codeword of each in turn.
func interleave(data []byte, version int) []byte {
	blocks, n := blocksOf[version-1], eccWords[version-1]
	short := len(data) / blocks
	parts, ecc := make([][]byte, blocks), make([][]byte, blocks)
	for i, at := 0, 0; i < blocks; i++ {
		size := short
		if i >= blocks-len(data)%blocks {
			size++
		}
		parts[i] = data[at : at+size]
		ecc[i] = correction(parts[i], n)
		at += size
	}
	var out []byte
	for i := range short + 1 {
		for _, p := range parts {
			if i < len(p) {
				out = append(out, p[i])
			}
		}
	}
	for i := range n {
		for _, e := range ecc {
			out = append(out, e[i])
		}
	}
	return out
}

// drawing is a code in the making: dark is what is drawn, kept the modules that are not data.
type drawing struct {
	size       int
	dark, kept [][]bool
}

func square(size int) [][]bool {
	out := make([][]bool, size)
	for i := range out {
		out[i] = make([]bool, size)
	}
	return out
}

func (d *drawing) set(x, y int, on bool) {
	if x < 0 || y < 0 || x >= d.size || y >= d.size {
		return
	}
	d.dark[y][x], d.kept[y][x] = on, true
}

// newDrawing draws what every code of a version has.
func newDrawing(version int) *drawing {
	size := version*4 + 17
	d := &drawing{size: size, dark: square(size), kept: square(size)}
	for i := range size {
		d.set(6, i, i%2 == 0)
		d.set(i, 6, i%2 == 0)
	}
	// The finders in three corners, each with a light edge.
	for _, c := range [][2]int{{3, 3}, {size - 4, 3}, {3, size - 4}} {
		d.rings(c[0], c[1], 4, func(r int) bool { return r != 2 && r != 4 })
	}
	marks := alignAt[version-1]
	last := len(marks) - 1
	for i, x := range marks {
		for j, y := range marks {
			// Three of them would stand on the finders.
			if (i == 0 && j == 0) || (i == 0 && j == last) || (i == last && j == 0) {
				continue
			}
			d.rings(x, y, 2, func(r int) bool { return r != 1 })
		}
	}
	if version >= 7 {
		rem := version
		for range 12 {
			rem = rem<<1 ^ (rem>>11)*0x1f25
		}
		v := version<<12 | rem
		for i := range 18 {
			on := v>>i&1 == 1
			d.set(size-11+i%3, i/3, on)
			d.set(i/3, size-11+i%3, on)
		}
	}
	// The format bits are drawn again with the mask; here they keep their place.
	d.format(0)
	return d
}

// rings draws the squares round a middle out to a distance, dark where is says so of the distance.
func (d *drawing) rings(cx, cy, out int, is func(r int) bool) {
	for dy := -out; dy <= out; dy++ {
		for dx := -out; dx <= out; dx++ {
			d.set(cx+dx, cy+dy, is(max(dx, -dx, dy, -dy)))
		}
	}
}

// format writes which mask a code has, twice. Level M is 0 in the two bits before it.
func (d *drawing) format(mask int) {
	rem := mask
	for range 10 {
		rem = rem<<1 ^ (rem>>9)*0x537
	}
	f := (mask<<10 | rem) ^ 0x5412
	on := func(i int) bool { return f>>i&1 == 1 }
	for i := range 6 {
		d.set(8, i, on(i))
	}
	d.set(8, 7, on(6))
	d.set(8, 8, on(7))
	d.set(7, 8, on(8))
	for i := 9; i < 15; i++ {
		d.set(14-i, 8, on(i))
	}
	for i := range 8 {
		d.set(d.size-1-i, 8, on(i))
	}
	for i := 8; i < 15; i++ {
		d.set(8, d.size-15+i, on(i))
	}
	// This one is always dark.
	d.set(8, d.size-8, true)
}

// words lays the codewords, up and down in columns of two from the right, round the timing column.
func (d *drawing) words(words []byte) {
	at := 0
	for right := d.size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for i := range d.size {
			for j := range 2 {
				x, y := right-j, i
				if (right+1)&2 == 0 {
					y = d.size - 1 - i
				}
				if d.kept[y][x] || at >= len(words)*8 {
					continue
				}
				d.dark[y][x] = words[at>>3]>>(7-at&7)&1 == 1
				at++
			}
		}
	}
}

// masks are the eight patterns that turn data over, so that no large part of a code is of one color.
var masks = [8]func(x, y int) bool{
	func(x, y int) bool { return (x+y)%2 == 0 },
	func(_, y int) bool { return y%2 == 0 },
	func(x, _ int) bool { return x%3 == 0 },
	func(x, y int) bool { return (x+y)%3 == 0 },
	func(x, y int) bool { return (x/3+y/2)%2 == 0 },
	func(x, y int) bool { return x*y%2+x*y%3 == 0 },
	func(x, y int) bool { return (x*y%2+x*y%3)%2 == 0 },
	func(x, y int) bool { return ((x+y)%2+x*y%3)%2 == 0 },
}

func (d *drawing) flip(mask int) {
	for y := range d.size {
		for x := range d.size {
			if !d.kept[y][x] && masks[mask](x, y) {
				d.dark[y][x] = !d.dark[y][x]
			}
		}
	}
}

// mask puts on the one of the eight that leaves the fewest patterns a reader trips over.
func (d *drawing) mask() {
	best, least := 0, math.MaxInt
	for m := range masks {
		d.flip(m)
		d.format(m)
		if p := penalty(d.dark); p < least {
			best, least = m, p
		}
		// Turned over twice, a module is as it was.
		d.flip(m)
	}
	d.flip(best)
	d.format(best)
}

// penalty counts what makes a code hard to read: long runs, blocks of one color, runs that look like
// a finder, and far more of one color than of the other.
func penalty(m [][]bool) int {
	size, p, on := len(m), 0, 0
	line := func(at func(i int) bool) {
		run := 1
		for i := 1; i <= size; i++ {
			if i < size && at(i) == at(i-1) {
				run++
				continue
			}
			if run >= 5 {
				p += run - 2
			}
			run = 1
		}
		// 1:1:3:1:1 with four light modules on either side, as eleven bits that move along.
		bits := 0
		for i := range size {
			bits = bits << 1 & 0x7ff
			if at(i) {
				bits |= 1
			}
			if i >= 10 && (bits == 0b10111010000 || bits == 0b00001011101) {
				p += 40
			}
		}
	}
	for i := range size {
		line(func(k int) bool { return m[i][k] })
		line(func(k int) bool { return m[k][i] })
		for k := range size {
			if m[i][k] {
				on++
			}
			if i > 0 && k > 0 && m[i][k] == m[i-1][k] && m[i][k] == m[i][k-1] && m[i][k] == m[i-1][k-1] {
				p += 3
			}
		}
	}
	// Ten for each whole 5 % that the dark ones are away from half.
	all := size * size
	return p + max(on*20-all*10, all*10-on*20)/all*10
}
