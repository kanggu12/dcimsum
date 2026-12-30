// Package maskingtest compares what is read of an answer with what is read of the same answer when it was masked.
package maskingtest

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/masking"
)

// Mask masks an answer as it is done for a file: together with what was read of it, which says what much of it is, and
// with the maker known. It gives the answer, and what the file says was read of it.
func Mask(form masking.Form, raw []byte, read map[string]any) (string, map[string]any) {
	const end = "\n== end of the answer ==\n"
	pieces := []masking.Piece{{Form: form, Text: string(raw)}, {Form: masking.Fixed, Text: end}}
	for _, k := range slices.Sorted(maps.Keys(read)) {
		v, _ := json.Marshal(read[k])
		pieces = append(pieces, masking.Piece{Form: masking.Fixed, Text: k + " = "}, masking.Piece{Form: masking.Fact, Key: k, Text: string(v)}, masking.Piece{Form: masking.Fixed, Text: "\n"})
	}
	var o masking.Options
	for _, k := range []string{"system.manufacturer", "system.product", "bmc.system.manufacturer", "bmc.system.model", "bmc.model", "snmp.firmware"} {
		if s, _ := read[k].(string); s != "" {
			o.Keep = append(o.Keep, s)
		}
	}
	masked, err := masking.Mask(context.Background(), pieces, o)
	if err != nil {
		panic(err)
	}
	text, rest, _ := strings.Cut(masked.Text, end)
	facts := map[string]any{}
	for l := range strings.Lines(rest) {
		k, v, _ := strings.Cut(l, " = ")
		var x any
		if json.Unmarshal([]byte(v), &x) != nil {
			x = "no JSON any more: " + v
		}
		facts[k] = x
	}
	return text, facts
}

// Differences are the facts that are not the same in both, a line for each. private are the facts, and the columns
// of any table, that may be others: names, addresses and serial numbers. Those must still be there, and a thing that
// had a name of its own must have one still.
func Differences(before, after map[string]any, private ...string) []string {
	var out []string
	say := func(form string, a ...any) { out = append(out, fmt.Sprintf(form, a...)) }
	// Both go through JSON, as they do on their way to a file, so that a list of any type is a list.
	b, a := plain(before), plain(after)
	same := func(where, column string, x, y any) {
		if slices.Contains(private, where) || slices.Contains(private, column) {
			p, q := text(x), text(y)
			if (p == "" || p == "null") != (q == "" || q == "null") {
				say("%s: %s became %s", where, p, q)
			}
			return
		}
		if text(x) != text(y) {
			say("%s: %s became %s", where, text(x), text(y))
		}
	}
	for k, x := range b {
		y, ok := a[k]
		if !ok {
			say("%s is gone, it was %s", k, text(x))
			continue
		}
		rows, table := x.([]any)
		if table && len(rows) > 0 {
			_, table = rows[0].(map[string]any)
		}
		if !table {
			same(k, k, x, y)
			continue
		}
		now, _ := y.([]any)
		if len(now) != len(rows) {
			say("%s has %d rows and had %d", k, len(now), len(rows))
			continue
		}
		// Rows are sorted by names, which are others now, so what is left of each row is compared without an order.
		left := func(rows []any) []string {
			var out []string
			for _, r := range rows {
				var line []string
				for c, v := range r.(map[string]any) {
					if slices.Contains(private, c) || slices.Contains(private, k+"."+c) {
						// That there is one is no secret.
						v = text(v) != "" && text(v) != "null"
					}
					line = append(line, c+"="+text(v))
				}
				slices.Sort(line)
				out = append(out, strings.Join(line, " "))
			}
			slices.Sort(out)
			return out
		}
		p, q := left(rows), left(now)
		for i := range p {
			if p[i] != q[i] {
				say("%s:\n  was %s\n  is  %s", k, p[i], q[i])
			}
		}
		// Things that had different names have different names.
		for _, c := range private {
			count := func(rows []any) int {
				all := map[string]bool{}
				for _, r := range rows {
					all[text(r.(map[string]any)[c])] = true
				}
				return len(all)
			}
			if x, y := count(rows), count(now); x != y {
				say("%s.%s: %d different ones became %d", k, c, x, y)
			}
		}
	}
	for k, y := range a {
		if _, ok := b[k]; !ok {
			say("%s is new: %s", k, text(y))
		}
	}
	slices.Sort(out)
	return out
}

func plain(v map[string]any) map[string]any {
	b, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

func text(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Left are the values of private facts and columns that still stand in a masked text.
func Left(before map[string]any, text string, private ...string) []string {
	seen := map[string]bool{}
	var out []string
	look := func(where string, v any) {
		var all []any
		if l, ok := v.([]any); ok {
			all = l
		} else {
			all = []any{v}
		}
		for _, v := range all {
			s, ok := v.(string)
			if !ok || seen[s] {
				continue
			}
			seen[s] = true
			if strings.Contains(strings.ReplaceAll(s, ", ", ","), " ") {
				// A sentence, of which only some words are anybody's.
				continue
			}
			// An address stands with its network, and a list of names is one text.
			for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '/' }) {
				if host, _, err := net.SplitHostPort(w); err == nil {
					w = host
				}
				if len(w) > 2 && !nobodys[strings.ToLower(w)] && whole(text, w) {
					out = append(out, where+": "+w)
				}
			}
		}
	}
	for k, v := range plain(before) {
		rows, _ := v.([]any)
		for _, r := range rows {
			if r, ok := r.(map[string]any); ok {
				for c, v := range r {
					if slices.Contains(private, c) || slices.Contains(private, k+"."+c) {
						look(k+"."+c, v)
					}
				}
			}
		}
		if slices.Contains(private, k) {
			look(k, v)
		}
	}
	slices.Sort(out)
	return out
}

// nobodys are values that say nothing of a place.
var nobodys = map[string]bool{
	"root": true, "nobody": true, "default": true, "localhost": true, "0.0.0.0": true, "127.0.0.1": true, "::1": true, "::": true, "[::]": true, "none": true, "unknown": true, "gdm": true, "operator": true,
	"127.0.0.11": true, "_lldpd": true, "chrony": true, "probe": true, "00000000": true, "0.0.0.0/0": true, "l04": true, "mlx5_0": true, "tomanager": true, "tohost": true, "servers": true, "storage": true, "outlet1": true, "outlet2": true, "outlet3": true, "outlet4": true, "outlet5": true, "outlet6": true, "outlet7": true, "outlet8": true,
	"00:00:00:00:00:00": true, "ff:ff:ff:ff:ff:ff": true, "messagebus": true, "tcp": true, "udp": true,
}

// whole is whether a word stands in a text with no letter or digit beside it.
func whole(text, w string) bool {
	in := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
	for at := 0; ; at++ {
		i := strings.Index(text[at:], w)
		if i < 0 {
			return false
		}
		at += i
		if (at == 0 || !in(text[at-1])) && (at+len(w) == len(text) || !in(text[at+len(w)])) {
			return true
		}
	}
}
