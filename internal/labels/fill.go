package labels

import (
	"regexp"
	"strings"
	"unicode"
)

// PageField is the address of the page of what a label is for.
const PageField = "page"

var inBraces = regexp.MustCompile(`\{([a-z][a-z0-9_]*(?:\.[a-z][a-z0-9_]*)?)\}`)

// Fields are the fields that a text names in braces, in the order they stand.
func Fields(text string) []string {
	var out []string
	for _, m := range inBraces.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// Fill puts the values into a text. One that names fields and has a value for none of them comes to nothing: the "S/N" of
// a device without a serial number is not worth a line. Where one of several is empty, the space beside it goes too.
func Fill(text string, values map[string]string) string {
	named := Fields(text)
	if len(named) > 0 {
		some := false
		for _, f := range named {
			some = some || strings.TrimSpace(values[f]) != ""
		}
		if !some {
			return ""
		}
	}
	full := inBraces.ReplaceAllStringFunc(text, func(m string) string { return values[m[1:len(m)-1]] })
	// What a device says of itself can have signs in it that no picture and no printer takes.
	full = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\ufffe' || r == '\uffff' {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(full, ""))
	return strings.Trim(strings.Join(strings.Fields(full), " "), " ,")
}
