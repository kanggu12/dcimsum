package drift

import (
	"fmt"
	"strings"
	"testing"
)

func TestTwins(t *testing.T) {
	devs := []Named{
		{ID: 1, Serials: map[string]string{"record": "SN-001", "ssh": "SN001"}, Hosts: map[string]string{"ssh": "web1"}},
		{ID: 2, Serials: map[string]string{"bmc": "sn 001"}, Hosts: map[string]string{"record": "web1.example.net"}},
		{ID: 3, Serials: map[string]string{"ssh": "To Be Filled By O.E.M."}, Hosts: map[string]string{"ssh": "localhost"}},
		{ID: 4, Serials: map[string]string{"ssh": "To be filled by O.E.M."}, Hosts: map[string]string{"ssh": "localhost.localdomain"}},
		// Two names apart by their domains, and two that are the same one.
		{ID: 5, Hosts: map[string]string{"ssh": "db.a.example.net"}},
		{ID: 6, Hosts: map[string]string{"ssh": "db.b.example.net"}},
		{ID: 7, Hosts: map[string]string{"record": "db", "ssh": "DB.b.example.net"}},
		// Its record and its system differ: it is a twin by either.
		{ID: 8, Serials: map[string]string{"record": "OLD", "ssh": "NEW"}},
		{ID: 9, Serials: map[string]string{"record": "new"}},
		{ID: 10, Serials: map[string]string{"record": "old"}},
		{ID: 11},
	}
	var got []string
	for _, w := range Twins(devs) {
		s := w.Kind + " " + w.Value + ":"
		for _, on := range w.On {
			s += fmt.Sprintf(" %d(%s)", on.ID, strings.Join(on.How, "+"))
		}
		got = append(got, s)
	}
	want := []string{
		"serial NEW: 8(ssh) 9(record)",
		"serial OLD: 8(record) 10(record)",
		"serial SN-001: 1(record+ssh) 2(bmc)",
		"hostname db.b.example.net: 6(ssh) 7(record+ssh)",
		"hostname web1: 1(ssh) 2(record)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestOdds(t *testing.T) {
	const gib = 1 << 30
	group := func(name, key string, values ...any) []Member {
		var out []Member
		for i, v := range values {
			m := Member{ID: int64(i + 1), Group: name, Values: map[string]any{}}
			if v != nil {
				m.Values[key] = v
			}
			out = append(out, m)
		}
		return out
	}
	for _, tc := range []struct {
		what    string
		members []Member
		want    string
	}{
		{"one of three", group("g", "k", "a", "a", "b"), "3: b, not a (2 of 3)"},
		{"two devices say nothing of each other", group("g", "k", "a", "b"), ""},
		{"one that says nothing does not count", group("g", "k", "a", "b", nil), ""},
		{"all alike", group("g", "k", "a", "a", "a"), ""},
		{"halfway through an upgrade", group("g", "k", "a", "a", "a", "b", "b", "b"), ""},
		{"two thirds through it", group("g", "k", "b", "b", "b", "b", "a", "a"), "5: a, not b (4 of 6) 6: a, not b (4 of 6)"},
		{"memory the kernel kept some of", group("g", "k", 503.0*gib, 503.5*gib, 503.5*gib, 503.2*gib, 471.0*gib),
			fmt.Sprintf("5: %v, not %v (4 of 5)", 471.0*gib, 503.5*gib)},
		{"groups apart", append(group("g", "k", "a", "a", "a"), group("h", "k", "b", "b", "b")...), ""},
	} {
		var got []string
		for _, o := range Odds(tc.members, []string{"k"}) {
			got = append(got, fmt.Sprintf("%d: %v, not %v (%d of %d)", o.ID, o.Value, o.Usual, o.Same, o.Of))
		}
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("%s: got %q, want %q", tc.what, s, tc.want)
		}
	}
}
