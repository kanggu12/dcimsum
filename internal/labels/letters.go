package labels

import "strings"

// The letters of a label are measured without a browser, which sets them later in whatever fonts it has. mono is a font
// whose letters are all as wide, three fifths of their size. sans is Arial, or one of those made to take the same room
// (Helvetica, Liberation Sans, Arimo); where a browser has none of them, the words are set into the room that was reckoned.
const (
	fontMono = "DejaVu Sans Mono, Menlo, Consolas, Liberation Mono, monospace"
	fontSans = "Arial, Helvetica, Liberation Sans, Arimo, Noto Sans KR, Malgun Gothic, Apple SD Gothic Neo, sans-serif"
)

// The widths of Arial and of Arial Bold in thousandths of their size, from the space to the tilde.
var (
	arial = [95]int{
		278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
		556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
		1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
		667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
		333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
		556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
	}
	arialBold = [95]int{
		278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
		556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611,
		975, 722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778,
		667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 333, 278, 333, 584, 556,
		333, 556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611,
		611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500, 389, 280, 389, 584,
	}
)

// wide tells the letters that are as wide as they are tall: Hangul, kana, Chinese characters.
func wide(r rune) bool { return r >= 0x1100 && (r <= 0x115f || r >= 0x2e80) }

// width is how wide a text is, in parts of the size that it is set at.
func width(s string, mono, bold bool) float64 {
	var n float64
	for _, r := range s {
		switch {
		case mono && wide(r):
			n += 1.2
		case mono:
			n += 0.6
		case wide(r):
			n += 0.92
		case r < ' ' || r > '~':
			n += 0.6
		case bold:
			n += float64(arialBold[r-' ']) / 1000
		default:
			n += float64(arial[r-' ']) / 1000
		}
	}
	return n
}

// halves splits a line at the space that leaves its two parts nearest in width; ok is false for a
// line with no space inside it.
func halves(line string, mono, bold bool) (string, string, bool) {
	best, at := -1.0, -1
	for i, r := range line {
		if r != ' ' {
			continue
		}
		left, right := strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
		if left == "" || right == "" {
			continue
		}
		if w := max(width(left, mono, bold), width(right, mono, bold)); best < 0 || w < best {
			best, at = w, i
		}
	}
	if at < 0 {
		return line, "", false
	}
	return strings.TrimSpace(line[:at]), strings.TrimSpace(line[at+1:]), true
}
