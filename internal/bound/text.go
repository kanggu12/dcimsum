package bound

import (
	"strings"
	"unicode/utf8"
)

// Text is a text that came from outside as it is kept or shown: on one line, without characters that
// do not show, without the secrets, which an error can repeat, and no longer than most bytes. The
// secrets go before it is cut, as of one at the end of a long text the first half would be left.
func Text(s string, most int, secrets ...string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		// Control characters, and those that turn the direction of writing.
		case r < ' ' || r == 0x7f || r == utf8.RuneError || r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s))
	for _, v := range secrets {
		// One of three letters is in many words.
		if len(v) >= 4 {
			s = strings.ReplaceAll(s, v, "[hidden]")
		}
	}
	if len(s) <= most {
		return s
	}
	cut := most - 3
	// Not in the middle of a letter.
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}
