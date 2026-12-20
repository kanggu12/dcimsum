// Package shell writes words for a person to paste into a shell.
package shell

import "strings"

// plain are the characters besides letters and digits that mean nothing to a shell, wherever in a
// word they are.
const plain = "@%+=:,./_-"

// Word is s as a shell reads it back as one word: as it is when nothing in it means anything to a
// shell, in single quotes otherwise. Inside those only the quote itself is special, which is
// closed, escaped and opened again.
func Word(s string) string {
	special := func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(plain, r))
	}
	if s != "" && !strings.ContainsFunc(s, special) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Line is several words as one command line.
func Line(words ...string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = Word(w)
	}
	return strings.Join(out, " ")
}
