package catalog

import (
	"regexp"
	"strconv"
	"strings"
)

// Ports are ports of one type, their names written together where they count on: Ethernet1/[1-48].
type Ports struct {
	Names string
	// Type is the port's type by NetBox's name for it, such as 10gbase-x-sfpp. Empty for none.
	Type string
	// Watts is the most that each power supply gives, 0 when the library does not say.
	Watts int64
	// Positions is how many front ports each rear port of a patch panel is wired to, 0 and 1 for one.
	Positions int64
}

// MostPorts is how many names one text stands for at the most: a chassis with every slot full has some
// thousand, and more is a slip.
const MostPorts = 4096

// reCount is a part of a name that counts on: [1-48], [01-24]. One in brackets that is no count is a
// part of the name.
var reCount = regexp.MustCompile(`\[(\d{1,6})-(\d{1,6})\]`)

// Count is how many names a text stands for, MostPorts+1 for more than that.
func Count(names string) int {
	if names == "" {
		return 0
	}
	n := 1
	for _, m := range reCount.FindAllStringSubmatch(names, -1) {
		from, _ := strconv.Atoi(m[1])
		to, _ := strconv.Atoi(m[2])
		if to < from {
			return 0
		}
		if n *= to - from + 1; n > MostPorts {
			return MostPorts + 1
		}
	}
	return n
}

// CountAll is how many ports a list has.
func CountAll(p []Ports) int {
	n := 0
	for _, x := range p {
		n += Count(x.Names)
	}
	return n
}

// Unfold is every name a text stands for, in order. A count that goes down stands for none, and nothing
// past MostPorts is given.
func Unfold(names string) []string {
	n := Count(names)
	if n == 0 {
		return nil
	}
	out := make([]string, 0, min(n, MostPorts))
	var walk func(done, rest string)
	walk = func(done, rest string) {
		if len(out) >= MostPorts {
			return
		}
		at := reCount.FindStringSubmatchIndex(rest)
		if at == nil {
			out = append(out, done+rest)
			return
		}
		first := rest[at[2]:at[3]]
		from, _ := strconv.Atoi(first)
		to, _ := strconv.Atoi(rest[at[4]:at[5]])
		for i := from; i <= to; i++ {
			s := strconv.Itoa(i)
			// [01-24] is written with as many digits as its first.
			if len(first) > 1 && first[0] == '0' && len(s) < len(first) {
				s = strings.Repeat("0", len(first)-len(s)) + s
			}
			walk(done+rest[:at[0]]+s, rest[at[1]:])
		}
	}
	walk("", names)
	return out
}

// Fold writes names together where one follows the other: Eth1 to Eth48 are Eth[1-48]. What it gives
// stands for the same names in the same order.
func Fold(names []string) []string {
	// Twice, as the ports of a module are ports of one of several: 1/[1-48], 2/[1-48].
	return foldOnce(foldOnce(names))
}

// reNumber is a number in a name, or a count of a name that is written together already, which is no
// number to count on from.
var reNumber = regexp.MustCompile(`\[\d+-\d+\]|\d+`)

func foldOnce(names []string) []string {
	var out []string
	for i := 0; i < len(names); {
		best, text := 1, names[i]
		// Each number of the name may be the one that counts: the one that goes on the longest is.
		for _, at := range reNumber.FindAllStringIndex(names[i], -1) {
			num := names[i][at[0]:at[1]]
			from, err := strconv.Atoi(num)
			if err != nil || len(num) > 6 {
				continue
			}
			before, after := names[i][:at[0]], names[i][at[1]:]
			n := 1
			for i+n < len(names) {
				next := strconv.Itoa(from + n)
				if num[0] == '0' && len(num) > 1 && len(next) < len(num) {
					next = strings.Repeat("0", len(num)-len(next)) + next
				}
				if names[i+n] != before+next+after {
					break
				}
				n++
			}
			if n > best {
				last := strconv.Itoa(from + n - 1)
				best, text = n, before+"["+num+"-"+last+"]"+after
			}
		}
		out = append(out, text)
		i += best
	}
	return out
}

// readPorts reads ports as writePorts writes them.
func readPorts(s string) []Ports {
	if s == "" {
		return nil
	}
	var out []Ports
	kind := ""
	for part := range strings.SplitSeq(s, ";") {
		// The type is written once for the ports that follow each other with it.
		if t, rest, ok := strings.Cut(part, "="); ok {
			kind, part = t, rest
		}
		p := Ports{Type: kind}
		if names, n, ok := cutNumber(part, "@"); ok {
			part, p.Watts = names, n
		}
		if names, n, ok := cutNumber(part, "*"); ok {
			part, p.Positions = names, n
		}
		p.Names = part
		out = append(out, p)
	}
	return out
}

// cutNumber takes a number after a mark off the end of a text.
func cutNumber(s, mark string) (string, int64, bool) {
	i := strings.LastIndex(s, mark)
	if i < 0 {
		return s, 0, false
	}
	n, err := strconv.ParseInt(s[i+1:], 10, 64)
	if err != nil {
		return s, 0, false
	}
	return s[:i], n, true
}

func writePorts(list []Ports) string {
	var b strings.Builder
	kind := ""
	for i, p := range list {
		if i > 0 {
			b.WriteByte(';')
		}
		if p.Type != kind {
			b.WriteString(p.Type + "=")
			kind = p.Type
		}
		b.WriteString(p.Names)
		if p.Positions > 1 {
			b.WriteString("*" + strconv.FormatInt(p.Positions, 10))
		}
		if p.Watts > 0 {
			b.WriteString("@" + strconv.FormatInt(p.Watts, 10))
		}
	}
	return b.String()
}
