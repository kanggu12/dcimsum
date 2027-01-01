// Package prose has the words of what people write at length. That is stored as Markdown, which the pages draw
// (web/src/lib/markdown.ts). Where a text goes to somebody who draws nothing of it, a ticket, a message, a terminal, its signs
// are taken off.
package prose

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	fence   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,}) *[^`]*$")
	heading = regexp.MustCompile(`^ {0,3}#{1,6} +(\S.*)$`)
	rule    = regexp.MustCompile(`^ {0,3}(-{3,}|\*{3,}|_{3,}) *$`)
	quote   = regexp.MustCompile(`^ {0,3}> ?`)
	callout = regexp.MustCompile(`(?i)^ *\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\] *$`)
	between = regexp.MustCompile(`^ {0,3}\|? *:?-+:? *(\| *:?-+:? *)*\|? *$`)
	picture = regexp.MustCompile(`^ {0,3}!\[([^\]]*)\]\(/pictures/[^)\s]*\) *$`)
	item    = regexp.MustCompile(`^( *)(- |\* |\d{1,3}[.)] )`)
	address = regexp.MustCompile(`^<((?:https?://|mailto:)[^\s<>]+)>`)
	link    = regexp.MustCompile(`^\[((?:[^\[\]\\]|\\.)+)\]\(<?((?:https?://|mailto:|tel:|/)[^\s<>]*?)>?\)`)
	path    = regexp.MustCompile(`^(?:[A-Za-z]:\\|\\\\[^\\])`)
	newLine = regexp.MustCompile(`<br ?/?>`)
)

// Lines are the lines of a text in words alone. A list keeps its signs and its boxes, as people write one in a mail, and code
// is as it was.
func Lines(text string) []string {
	var out []string
	in := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	code := ""
	for i, line := range in {
		for quote.MatchString(line) && code == "" {
			line = quote.ReplaceAllString(line, "")
		}
		if code != "" {
			if t := strings.TrimSpace(line); strings.HasPrefix(t, code) && strings.Trim(t, code[:1]) == "" {
				code = ""
				continue
			}
			out = append(out, line)
			continue
		}
		if m := fence.FindStringSubmatch(line); m != nil && closes(in[i+1:], m[1]) {
			code = m[1]
			continue
		}
		switch m := picture.FindStringSubmatch(line); {
		case rule.MatchString(line), callout.MatchString(line):
			continue
		case m != nil:
			line = m[1]
		case strings.Contains(line, "|") && i > 0 && strings.Contains(in[i-1], "|") && between.MatchString(line):
			continue
		case strings.Contains(line, "|") && inTable(in, i):
			line = cells(line)
		default:
			if h := heading.FindStringSubmatch(line); h != nil {
				line = h[1]
			}
			sign := item.FindString(line)
			line = sign + words(line[len(sign):])
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}
	return out
}

// Text is all of a text in words alone.
func Text(text string) string { return strings.TrimSpace(strings.Join(Lines(text), "\n")) }

// Line is the first line that says something, for a title.
func Line(text string) string {
	for _, l := range Lines(text) {
		if l = strings.TrimSpace(strings.TrimPrefix(l, item.FindString(l))); l != "" {
			return l
		}
	}
	return ""
}

// closes is whether code that begins with these letters ends at all. What people draw around a title does not.
func closes(rest []string, with string) bool {
	for _, l := range rest {
		if t := strings.TrimLeft(strings.TrimSpace(l), "> "); strings.HasPrefix(t, with) && strings.Trim(t, with[:1]) == "" {
			return true
		}
	}
	return with[0] == '`'
}

// inTable is whether a line is the head of a table or one below it.
func inTable(in []string, i int) bool {
	if i+1 < len(in) && strings.Contains(in[i+1], "|") && between.MatchString(in[i+1]) {
		return true
	}
	for i--; i > 0 && strings.Contains(in[i], "|"); i-- {
		if between.MatchString(in[i]) {
			return true
		}
	}
	return false
}

// cells is a line of a table with commas between what stands in it.
func cells(line string) string {
	const bar = "\x00"
	var out []string
	for c := range strings.SplitSeq(strings.ReplaceAll(line, `\|`, bar), "|") {
		if c = strings.TrimSpace(words(newLine.ReplaceAllString(strings.ReplaceAll(c, bar, "|"), " "))); c != "" {
			out = append(out, c)
		}
	}
	return strings.Join(out, ", ")
}

// words takes the signs out of one line: those that come in twos, a backslash before one, and the brackets of a link, whose
// address stands behind its words where it leads out of the program.
func words(s string) string {
	type opened struct {
		char byte
		// part is where it stands among the parts.
		part int
	}
	var parts []string
	var open []opened
	// Where a backslash ends that was written twice, for a sign behind it to have its meaning.
	free := -1
	for i := 0; i < len(s); {
		c := s[i]
		rest := s[i:]
		switch {
		case c == '\\' && len(rest) > 1 && strings.IndexByte("*_~`[]<#>-|!\\", rest[1]) >= 0 && (rest[1] != '\\' || len(rest) > 2 && strings.IndexByte("*_~`[]<", rest[2]) >= 0) && !inName(s, i):
			parts = append(parts, rest[1:2])
			i += 2
			free = i
			continue
		case c == '`':
			n := len(rest) - len(strings.TrimLeft(rest, "`"))
			ticks := rest[:n]
			if end := strings.Index(rest[n:], ticks); end > 0 {
				inner := rest[n : n+end]
				if len(inner) > 2 && inner[0] == ' ' && inner[len(inner)-1] == ' ' {
					inner = inner[1 : len(inner)-1]
				}
				parts = append(parts, inner)
				i += n + end + n
				continue
			}
			parts = append(parts, ticks)
			i += n
			continue
		case c == '<':
			if m := address.FindStringSubmatch(rest); m != nil {
				parts = append(parts, strings.TrimPrefix(m[1], "mailto:"))
				i += len(m[0])
				continue
			}
		case c == '[':
			if m := link.FindStringSubmatch(rest); m != nil {
				text := words(m[1])
				if to := m[2]; to[0] != '/' && strings.TrimPrefix(strings.TrimPrefix(to, "mailto:"), "tel:") != text {
					text += " (" + strings.TrimPrefix(strings.TrimPrefix(to, "mailto:"), "tel:") + ")"
				}
				parts = append(parts, text)
				i += len(m[0])
				continue
			}
		case c == 'h' && (strings.HasPrefix(rest, "https://") || strings.HasPrefix(rest, "http://")):
			// An address is a word, whatever letters are in it.
			n := strings.IndexFunc(rest, unicode.IsSpace)
			if n < 0 {
				n = len(rest)
			}
			n = len(strings.TrimRight(rest[:n], "*_~.,;:!?)"))
			parts = append(parts, rest[:n])
			i += n
			continue
		case c == '*' || c == '_' || c == '~':
			n := len(rest) - len(strings.TrimLeft(rest, string(c)))
			before, _ := utf8.DecodeLastRuneInString(s[:i])
			after, _ := utf8.DecodeRuneInString(s[i+n:])
			opens, closes := i+n < len(s) && !unicode.IsSpace(after), i > 0 && !unicode.IsSpace(before)
			if c == '_' {
				// Inside a name, as in rack_a_2, it is a part of it.
				opens, closes = opens && (i == 0 || !letter(before)), closes && (i+n == len(s) || !letter(after))
			}
			if c == '*' && n == 1 {
				// So is a single star in a sum or a path. It ends in a word all the same: in Korean that goes on right behind it.
				opens = opens && (i == 0 || !letter(before) && !strings.ContainsRune(`/.`, before)) && !strings.ContainsRune(`/.,`, after)
			}
			if n == 1 && before == '\\' && free != i {
				opens = false
			}
			i += n
			left := n
			if c == '~' && n != 2 {
				opens, closes = false, false
			}
			for k := len(open) - 1; closes && left > 0 && k >= 0; k-- {
				o := open[k]
				if o.char != c {
					continue
				}
				// As many as both have: two for what is bold, one for what leans, three for both.
				for left > 0 && parts[o.part] != "" {
					take := 1
					if left > 1 && len(parts[o.part]) > 1 {
						take = 2
					}
					left -= take
					parts[o.part] = parts[o.part][take:]
				}
				open = open[:k]
				if parts[o.part] != "" {
					open = append(open, o)
				}
			}
			if left == 0 {
				continue
			}
			parts = append(parts, rest[:left])
			if opens {
				open = append(open, opened{c, len(parts) - 1})
			}
			continue
		}
		_, n := utf8.DecodeRuneInString(rest)
		parts = append(parts, rest[:n])
		i += n
	}
	return strings.Join(parts, "")
}

// inName is whether a star or a line under the letters behind the backslash at a place is a part of a name, as in rack\_a and
// in a path of Windows: the backslash is then one.
func inName(s string, at int) bool {
	c := s[at+1]
	before, _ := utf8.DecodeLastRuneInString(s[:at])
	if c != '*' && c != '_' || at == 0 || !letter(before) || at+2 < len(s) && s[at+2] == c {
		return false
	}
	if after, _ := utf8.DecodeRuneInString(s[at+2:]); c == '_' && letter(after) {
		return true
	}
	return path.MatchString(s[strings.LastIndexAny(s[:at], " \t\n\"'(")+1 : at+1])
}

func letter(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }
