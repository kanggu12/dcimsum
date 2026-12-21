package clusters

import (
	"strconv"
	"strings"
)

// Slurm writes a list of nodes as a hostlist: names apart by commas, and numbers in brackets, as
// gpu[01-04,07],login1 or rack[1-2]-n[01-02]. A range keeps the width of its first number, so
// [08-10] is 08, 09 and 10.

// expandHosts gives the names of a hostlist, at most most of them; ok is false for one that is not
// a hostlist or has more names.
func expandHosts(list string, most int) (names []string, ok bool) {
	for _, part := range splitTop(list) {
		if part == "" {
			continue
		}
		var more []string
		if more, ok = expandOne(part, most-len(names)); !ok {
			return nil, false
		}
		names = append(names, more...)
	}
	return names, true
}

// splitTop cuts a hostlist at the commas that are not in brackets.
func splitTop(list string) []string {
	var out []string
	depth, from := 0, 0
	for i, c := range list {
		switch c {
		case '[':
			depth++
		case ']':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, list[from:i])
				from = i + 1
			}
		}
	}
	return append(out, list[from:])
}

// expandOne gives the names of one part of a hostlist, which may have several brackets: each of
// them with each of the next.
func expandOne(part string, most int) ([]string, bool) {
	open := strings.IndexByte(part, '[')
	if open < 0 {
		if strings.ContainsAny(part, "]") || most < 1 {
			return nil, false
		}
		return []string{part}, true
	}
	end := strings.IndexByte(part[open:], ']')
	if end < 0 {
		return nil, false
	}
	end += open
	head, inside, tail := part[:open], part[open+1:end], part[end+1:]
	rest, ok := expandOne("x"+tail, most)
	if !ok {
		return nil, false
	}
	var out []string
	for _, r := range strings.Split(inside, ",") {
		lo, hi, ranged := strings.Cut(r, "-")
		a, err := strconv.ParseUint(lo, 10, 32)
		if err != nil {
			return nil, false
		}
		b := a
		if ranged {
			if b, err = strconv.ParseUint(hi, 10, 32); err != nil || b < a {
				return nil, false
			}
		}
		// Counted before it is made: a range of a billion is refused, not spelled out.
		if (b-a+1)*uint64(len(rest)) > uint64(max(most-len(out), 0)) {
			return nil, false
		}
		for n := a; n <= b; n++ {
			num := strconv.FormatUint(n, 10)
			if pad := len(lo) - len(num); pad > 0 {
				num = strings.Repeat("0", pad) + num
			}
			for _, t := range rest {
				out = append(out, head+num+t[1:])
			}
		}
	}
	return out, true
}
