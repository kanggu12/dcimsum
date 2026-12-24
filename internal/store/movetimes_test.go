package store

import (
	"testing"
	"time"
)

func TestMovedText(t *testing.T) {
	by := 40*24*time.Hour + 5*time.Hour
	for _, c := range []struct{ was, want string }{
		{"2026-12-24", "2027-02-03"},
		{`{"warranty_ends":"2026-12-24","n":1}`, `{"warranty_ends":"2027-02-03","n":1}`},
		{`{"seen_at":"2026-12-24T21:58:00.120Z","booted":"2026-12-10T00:00:00Z"}`, `{"seen_at":"2027-02-03T02:58:00.120Z","booted":"2027-01-19T05:00:00Z"}`},
		{`{"entry":"2026-12-24T02:36:00+0000 NVRM: Xid 79","time":"2026-12-24T02:36:00.250000+09:00"}`, `{"entry":"2027-02-02T07:36:00+0000 NVRM: Xid 79","time":"2027-02-02T07:36:00.250000+09:00"}`},
		// Not a day, a part of a name, and a day that there is not.
		{`"1.26.12"`, `"1.26.12"`},
		{"spare 2026-12-24", "spare 2026-12-24"},
		{"2026-13-41", "2026-13-41"},
	} {
		if got := movedText(c.was, by, 41); got != c.want {
			t.Errorf("%s: %s, want %s", c.was, got, c.want)
		}
	}
}
