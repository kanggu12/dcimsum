package labels

import "errors"

// The bars of Code 128 (ISO/IEC 15417): for each value the widths of three bars and three spaces in turn, a bar first. The
// last is the stop, with a fourth bar.
var patterns = [107]string{
	"212222", "222122", "222221", "121223", "121322", "131222", "122213", "122312", "132212", "221213",
	"221312", "231212", "112232", "122132", "122231", "113222", "123122", "123221", "223211", "221132",
	"221231", "213212", "223112", "312131", "311222", "321122", "321221", "312212", "322112", "322211",
	"212123", "212321", "232121", "111323", "131123", "131321", "112313", "132113", "132311", "211313",
	"231113", "231311", "112133", "112331", "132131", "113123", "113321", "133121", "313121", "211331",
	"231131", "213113", "213311", "213131", "311123", "311321", "331121", "312113", "312311", "332111",
	"314111", "221411", "431111", "111224", "111422", "121124", "121421", "141122", "141221", "112214",
	"112412", "122114", "122411", "142112", "142211", "241211", "221114", "413111", "241112", "134111",
	"111242", "121142", "121241", "114212", "124112", "124211", "411212", "421112", "421211", "212141",
	"214121", "412121", "111143", "111341", "131141", "114113", "114311", "411113", "411311", "113141",
	"114131", "311141", "411131", "211412", "211214", "211232", "2331112",
}

const (
	toC    = 99
	toB    = 100
	startB = 104
	startC = 105
	stop   = 106
	// Quiet is how many modules stay white on either side of the bars, which a reader needs to find them.
	quiet = 10
)

// errNoBars is for a text with letters that the code does not have.
var errNoBars = errors.New("a barcode holds the letters, digits and signs of ASCII")

// code128 is the modules of a barcode, true where it is dark, without the quiet zones. Digits go two in one where that
// makes it shorter: four or more at either end of it, and six or more in the middle.
func code128(text string) ([]bool, error) {
	if text == "" {
		return nil, errNoBars
	}
	for _, r := range text {
		if r < ' ' || r > '~' {
			return nil, errNoBars
		}
	}
	digits := func(at int) int {
		n := 0
		for at+n < len(text) && text[at+n] >= '0' && text[at+n] <= '9' {
			n++
		}
		return n
	}
	var values []int
	inC := false
	for at := 0; at < len(text); {
		n := digits(at)
		if inC {
			if n >= 2 {
				values = append(values, int(text[at]-'0')*10+int(text[at+1]-'0'))
				at += 2
				continue
			}
			inC = false
			values = append(values, toB)
		}
		if n >= 6 || n >= 4 && (at == 0 || at+n == len(text)) || n == 2 && len(text) == 2 {
			// Of an odd number of digits behind letters the first stays with those, so that it is pairs up to the end.
			if n%2 == 1 && at > 0 {
				values = append(values, int(text[at]-' '))
				at++
			}
			if len(values) == 0 {
				values = append(values, startC)
			} else {
				values = append(values, toC)
			}
			inC = true
			continue
		}
		if len(values) == 0 {
			values = append(values, startB)
		}
		values = append(values, int(text[at]-' '))
		at++
	}
	sum := values[0]
	for i, v := range values[1:] {
		sum += (i + 1) * v
	}
	values = append(values, sum%103, stop)
	var out []bool
	for _, v := range values {
		dark := true
		for _, w := range patterns[v] {
			for range int(w - '0') {
				out = append(out, dark)
			}
			dark = !dark
		}
	}
	return out, nil
}
