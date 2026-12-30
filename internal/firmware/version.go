// Package firmware finds the parts of a device that have firmware of their own in what was read of it, and tells which of
// two versions of firmware is the newer one. It is a pure function of what it is given, so every form that a maker writes
// its versions in is tested with plain values.
package firmware

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The rules a wanted version is held against: the same version, or it or a newer one.
const (
	Exact = "exact"
	Least = "least"
)

// Rules are both of them.
var Rules = []string{Exact, Least}

// Meets is whether a device that has a version is as wanted. A version that cannot be held against the wanted one is not:
// it is better looked at once too often than taken for fine.
func Meets(rule, want, have string) bool {
	c, ok := Compare(have, want)
	return ok && (c == 0 || rule == Least && c > 0)
}

// Compare tells which of two versions is older: -1 for a, 1 for b, and 0 for the same one. ok is false for two that say
// nothing of each other: firmware of two families, or codes whose letters are in other places.
func Compare(a, b string) (order int, ok bool) {
	x, y := read(a), read(b)
	if x.text == "" || y.text == "" {
		return 0, false
	}
	if strings.EqualFold(x.text, y.text) {
		return 0, true
	}
	if !strings.EqualFold(x.family, y.family) {
		// One may tell its number alone, as the site of a maker does and one of two ways to ask a machine: 2.68 beside
		// U30 v2.68 (07/14/2022), and 2.72 beside iLO 5 v2.72. A build that the other has with its family is not in it.
		switch {
		case x.bare() && y.family != "":
			y.parts = y.parts[:len(y.parts)-y.build]
		case y.bare() && x.family != "":
			x.parts = x.parts[:len(x.parts)-x.build]
		default:
			return 0, false
		}
	}
	// The five pairs of a GPU's are written in base 16, where A1 comes after 89.
	if rePairs.MatchString(x.text) && rePairs.MatchString(y.text) {
		return strings.Compare(strings.ToUpper(x.text), strings.ToUpper(y.text)), true
	}
	// A family with a day and no number, as an HPE server tells its system: the day is all there is to compare.
	if len(x.parts) == 0 || len(y.parts) == 0 {
		return strings.Compare(x.day, y.day), x.day != "" && y.day != ""
	}
	// Two codes of one word are compared place by place, and only when letters and numbers are in the same places: DL6P is
	// not older than DL63 because 6 is less than 63.
	if x.word && y.word && !alike(x.parts, y.parts) {
		return 0, false
	}
	p, q := x.parts, y.parts
	// The same letter behind both is the kind of the release, not a part of its number: 4.28.10M and 4.28.10.1M.
	if n, m := len(p)-1, len(q)-1; n > 0 && m > 0 && !p[n].number && !q[m].number && len(p[n].text) == 1 && p[n].text == q[m].text {
		p, q = p[:n], q[:m]
	}
	for i := 0; i < len(p) && i < len(q); i++ {
		switch {
		case p[i].number != q[i].number:
			return 0, false
		case p[i].number:
			c := number(p[i].text, q[i].text)
			if c == 0 {
				continue
			}
			// 0D beside 02 is a number of another kind, whose letters count too.
			if (hex(p, i) && len(q[i].text) == 2) != (hex(q, i) && len(p[i].text) == 2) {
				return 0, false
			}
			return c, true
		case strings.EqualFold(p[i].text, q[i].text):
		case edition(p, i) && edition(q, i) && !(train(p, i) && train(q, i)):
			// 1.02a and 1.02b.
			return strings.Compare(strings.ToLower(p[i].text), strings.ToLower(q[i].text)), true
		default:
			return 0, false
		}
	}
	switch {
	case len(p) > len(q):
		order, ok = more(p[len(q):])
	case len(p) < len(q):
		order, ok = more(q[len(p):])
		order = -order
	default:
		ok = true
	}
	// One version that was built twice is told apart by the day, where both say it.
	if ok && order == 0 && x.day != "" && y.day != "" {
		order = strings.Compare(x.day, y.day)
	}
	return order, ok
}

// part is a run of digits or of letters in a version.
type part struct {
	text   string
	number bool
	// close says that nothing stands between it and the part before.
	close bool
}

// version is a version cut into what it is compared by.
type version struct {
	// text is all of it, tidied.
	text string
	// family is a word in front that says what the firmware is for: U46 for the system of one server. Empty when there is
	// none, or when it is only letters, which are compared like any others.
	family string
	// day is when it came out, as 20240714, empty when it does not say.
	day string
	// word says that it is one word: GDC5602Q.
	word  bool
	parts []part
	// build is how many of the last parts are the build that stood in front of the version.
	build int
}

// bare is whether it is a number that says no family.
func (v version) bare() bool { return v.family == "" && len(v.parts) > 0 && v.parts[0].number }

var (
	// The brackets that Lenovo and IBM have around theirs in the tables of a machine: -[IVE178D-3.10]-.
	reBrackets = regexp.MustCompile(`^-?\[(.+?)\]-?$`)
	// A day in American order, with or without brackets around it, and one in the order of a calendar.
	reDay = regexp.MustCompile(`\(?\b(\d{1,2})/(\d{1,2})/(\d{4}|\d{2})\b\)?`)
	reISO = regexp.MustCompile(`\(?\b((?:19|20)\d{2})[-/](\d{2})[-/](\d{2})\b\)?`)
	// Lenovo: three letters for the family, four for the build, and the version.
	reLenovo = regexp.MustCompile(`^([A-Z][A-Z0-9]{2})([A-Z0-9]{3}[A-Z])[ -]+(\d+\.\d+.*)$`)
	// The time it was built at the end, month first: 0512210326 and 032120220358.
	reBuilt = regexp.MustCompile(`^(.+)\.(\d{2})(\d{2})(20\d{2}|\d{2})(\d{4})$`)
	// HPE: which of its BMCs it is for.
	reILO = regexp.MustCompile(`(?i)^(iLO) ?(\d+) +(\S*\d.*)$`)
	// The name of a board in front: C220M5 and SE5C620.
	reBoard = regexp.MustCompile(`^([A-Z]+\d+[A-Z]+\d+)\.(\d.*)$`)
	// Junos: the release, its number, and the service release or the build behind it.
	reJunos = regexp.MustCompile(`^(\d+\.\d+[A-Z]\d+)(?:-[A-Z](\d+))?(?:\.(\d+))?$`)
	// A word for version in front of its number.
	reVersion = regexp.MustCompile(`(?i)(^|[^a-z0-9])v(er|ersion)?[. ]?(\d)`)
	// The BIOS of an NVIDIA GPU: 96.00.5E.00.01.
	rePairs = regexp.MustCompile(`^[0-9A-Fa-f]{2}(\.[0-9A-Fa-f]{2}){4}$`)
	// One word with a number in it.
	reCoded = regexp.MustCompile(`^[A-Za-z]+\d+$`)
)

// Tidy is a version as it is kept: without the spaces around it, those that are doubled, and the brackets of Lenovo.
func Tidy(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if m := reBrackets.FindStringSubmatch(s); m != nil {
		s = strings.TrimSpace(m[1])
	}
	return s
}

// read cuts a version.
func read(s string) version {
	s = Tidy(s)
	v := version{text: s}
	s, v.day = cutDay(s)
	if m := reLenovo.FindStringSubmatch(s); m != nil {
		// The version counts first and the build after it.
		v.family, s, v.build = m[1], m[3]+" "+m[2], len(cut(m[2]))
	} else if m := reILO.FindStringSubmatch(s); m != nil {
		v.family, s = m[1]+m[2], m[3]
	} else if m := reBoard.FindStringSubmatch(s); m != nil {
		v.family, s = m[1], m[2]
	} else if first, rest, _ := strings.Cut(s, " "); reCoded.MatchString(first) && !reVersion.MatchString(first) && (strings.ContainsAny(rest, "0123456789") || rest == "" && v.day != "") {
		// U46 v2.10, or U46 and a day.
		v.family, s = first, rest
	}
	if m := reBuilt.FindStringSubmatch(s); m != nil && m[2] >= "01" && m[2] <= "12" && m[3] >= "01" && m[3] <= "31" {
		s = m[1] + "." + m[4][len(m[4])-2:] + "." + m[2] + "." + m[3] + "." + m[5]
	}
	if m := reJunos.FindStringSubmatch(s); m != nil {
		// 20.4R3.8 has no service release and comes before 20.4R3-S4.8.
		s = m[1] + "." + cmp.Or(m[2], "0") + "." + cmp.Or(m[3], "0")
	}
	s = reVersion.ReplaceAllString(s, "$1$3")
	v.parts = cut(s)
	v.word = !strings.ContainsFunc(s, func(r rune) bool { return !digit(r) && !letter(r) })
	return v
}

// cutDay takes the day out of a version.
func cutDay(s string) (rest, day string) {
	year, month, date := "", "", ""
	at := reDay.FindStringSubmatchIndex(s)
	if at != nil {
		month, date, year = s[at[2]:at[3]], s[at[4]:at[5]], s[at[6]:at[7]]
		if len(year) == 2 {
			// No firmware is from before 1980.
			if year >= "80" {
				year = "19" + year
			} else {
				year = "20" + year
			}
		}
	} else if at = reISO.FindStringSubmatchIndex(s); at != nil {
		year, month, date = s[at[2]:at[3]], s[at[4]:at[5]], s[at[6]:at[7]]
	} else {
		return s, ""
	}
	m, _ := strconv.Atoi(month)
	d, _ := strconv.Atoi(date)
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return s, ""
	}
	return strings.TrimSpace(s[:at[0]] + s[at[1]:]), year + two(m) + two(d)
}

// two is a number of a day or a month in two digits.
func two(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func digit(r rune) bool { return r >= '0' && r <= '9' }

func letter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

// cut makes the runs of digits and of letters of a text into parts. Everything else only stands between them.
func cut(s string) []part {
	var out []part
	end := -1
	for i := 0; i < len(s); {
		is := digit
		if letter(rune(s[i])) {
			is = letter
		} else if !digit(rune(s[i])) {
			i++
			continue
		}
		from := i
		for i < len(s) && is(rune(s[i])) {
			i++
		}
		out = append(out, part{text: s[from:i], number: digit(rune(s[from])), close: end == from})
		end = i
	}
	return out
}

// number compares two runs of digits as the numbers they are, however long.
func number(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}

// alike is whether two codes have letters and numbers in the same places.
func alike(p, q []part) bool {
	return slices.EqualFunc(p, q, func(a, b part) bool { return a.number == b.number })
}

// hex is whether the number at i is the first half of one with a letter in it: 0D.
func hex(p []part, i int) bool {
	return p[i].text == "0" && i+1 < len(p) && p[i+1].close && len(p[i+1].text) == 1 && p[i+1].text >= "A" && p[i+1].text <= "F" && !(i+2 < len(p) && p[i+2].close)
}

// edition is whether the part at i is one letter right behind a number.
func edition(p []part, i int) bool { return !p[i].number && len(p[i].text) == 1 && p[i].close }

// train is whether the letter at i begins another line of releases, which goes on beside the others: the E of 15.2(7)E4.
func train(p []part, i int) bool {
	return p[i].text < "a" && i+1 < len(p) && p[i+1].close && p[i+1].number
}

// Words behind a version. Those of the first come before it is out, and those of the second mend it.
var (
	early = []string{"rc", "beta", "alpha", "pre", "dev", "preview", "snapshot"}
	late  = []string{"sp", "patch", "hotfix", "hf", "update", "rev", "build", "release", "service"}
)

// more is how a version stands to the same one without what follows it: newer, older, or the same when only zeros follow.
func more(rest []part) (order int, ok bool) {
	for _, p := range rest {
		word := strings.ToLower(p.text)
		switch {
		case p.number && strings.Trim(p.text, "0") == "":
			continue
		case p.number, len(word) == 1, slices.Contains(late, word):
			return 1, true
		case slices.Contains(early, word):
			return -1, true
		}
		return 0, false
	}
	return 0, true
}

// Sort puts things in the order of their versions, the oldest first. Those that cannot be compared stand in groups, one
// behind the other.
func Sort[T any](list []T, of func(T) string) {
	// By the text first, so that the groups are the same whatever order they came in.
	slices.SortStableFunc(list, func(a, b T) int { return strings.Compare(of(a), of(b)) })
	var groups [][]T
next:
	for _, v := range list {
		for i, g := range groups {
			if _, ok := Compare(of(g[0]), of(v)); ok {
				groups[i] = append(g, v)
				continue next
			}
		}
		groups = append(groups, []T{v})
	}
	n := 0
	for _, g := range groups {
		slices.SortStableFunc(g, func(a, b T) int { c, _ := Compare(of(a), of(b)); return c })
		n += copy(list[n:], g)
	}
}

// Told is whether a text that a device gave for a version is one: not empty, no word for nothing, and not all zeros.
func Told(s string) bool {
	s = strings.ToLower(Tidy(s))
	if strings.Trim(s, "0. -_[]()/") == "" {
		return false
	}
	switch strings.Trim(s, "[]()<>. ") {
	case "n/a", "na", "none", "null", "unknown", "not specified", "not available", "not applicable", "default string", "to be filled by o.e.m", "undefined", "invalid":
		return false
	}
	return true
}
