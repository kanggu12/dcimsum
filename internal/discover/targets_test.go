package discover

import (
	"errors"
	"strings"
	"testing"
)

// words are targets as a person would write them back.
func words(list []target) string {
	var out []string
	for _, t := range list {
		if t.name != "" {
			out = append(out, t.name)
		} else {
			out = append(out, t.addr.String())
		}
	}
	return strings.Join(out, " ")
}

func TestParse(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		// The network and the broadcast address are nobody's.
		{"192.0.2.0/30", "192.0.2.1 192.0.2.2"},
		{"192.0.2.9/30", "192.0.2.9 192.0.2.10"},
		// The two of a point to point link are both hosts, and a /32 is one.
		{"192.0.2.0/31", "192.0.2.0 192.0.2.1"},
		{"192.0.2.7/32", "192.0.2.7"},
		{"192.0.2.10-12", "192.0.2.10 192.0.2.11 192.0.2.12"},
		{"192.0.2.10 - 192.0.2.11", "192.0.2.10 192.0.2.11"},
		{"192.0.2.10 ~ 11", "192.0.2.10 192.0.2.11"},
		{"192.0.2.254-192.0.3.1", "192.0.2.254 192.0.2.255 192.0.3.0 192.0.3.1"},
		// Each address once, in the order written, however they are kept apart.
		{"192.0.2.5, 192.0.2.4;192.0.2.5\n192.0.2.4-5", "192.0.2.5 192.0.2.4"},
		{"Node-01.example.com. gpu_02", "node-01.example.com gpu_02"},
		{"2001:db8::/126", "2001:db8:: 2001:db8::1 2001:db8::2 2001:db8::3"},
		{"2001:db8::a-c", "2001:db8::a 2001:db8::b 2001:db8::c"},
		{"::ffff:192.0.2.1", "192.0.2.1"},
	} {
		got, err := parse(c.in, 100)
		if err != nil || words(got) != c.want {
			t.Errorf("%q: %q, %v; want %q", c.in, words(got), err, c.want)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, c := range []struct{ in, code string }{
		{"", NothingAsked},
		{" , \n", NothingAsked},
		{"192.0.2.300", BadTarget},
		{"192.0.2", BadTarget},
		{"192.0.2.0/33", BadTarget},
		{"192.0.2.20-10", BadTarget},
		{"192.0.2.1-2001:db8::1", BadTarget},
		{"224.0.0.1", BadTarget},
		{"224.0.0.0/24", BadTarget},
		{"0.0.0.0", BadTarget},
		{"255.255.255.255", BadTarget},
		{"http://192.0.2.1", BadTarget},
		{"node 01!", BadTarget},
		{"fe80::1%eth0", BadTarget},
		// Told at once, without making a list of them first.
		{"0.0.0.0/0", TooMany},
		{"2001:db8::/64", TooMany},
		{"10.0.0.0-10.255.255.255", TooMany},
		{"192.0.2.0/25 198.51.100.0/25", TooMany},
	} {
		_, err := parse(c.in, 200)
		var e *TargetError
		if !errors.As(err, &e) || e.Code != c.code {
			t.Errorf("%q: %v; want %s", c.in, err, c.code)
		}
	}
	// A full network of the most there may be is taken.
	if got, err := parse("10.0.0.0/20", MaxAddresses); err != nil || len(got) != 4094 {
		t.Errorf("a /20: %d, %v", len(got), err)
	}
}
