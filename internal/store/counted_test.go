package store

import (
	"context"
	"fmt"
	"testing"
)

// A page that is not full says how many there are by itself: it is the number a count would give.
func TestTotalOfAPage(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	for i := range 5 {
		placed(t, s, fmt.Sprintf("node-%d", i), "server", 0, 0)
	}
	placed(t, s, "other", "server", 0, 0)
	for _, c := range []struct{ limit, offset, rows int }{{0, 0, 5}, {3, 0, 3}, {3, 3, 2}, {5, 0, 5}, {5, 5, 0}, {3, 99, 0}, {50, 0, 5}} {
		got, total, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Q: "node", Limit: c.limit, Offset: c.offset})
		if err != nil || len(got) != c.rows || total != 5 {
			t.Errorf("%d from %d: %d rows of %d, %v", c.limit, c.offset, len(got), total, err)
		}
	}
	if _, total, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Q: "nothing", Limit: 3}); err != nil || total != 0 {
		t.Errorf("nothing: %d, %v", total, err)
	}
}

// What words find comes in the order that was asked for, page after page, as the whole of it does.
func TestFoundInOrder(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	for i := range 7 {
		placed(t, s, fmt.Sprintf("node-%d", (i*3)%7), "server", 0, 0)
	}
	for _, sort := range []string{"name", "-name", "-kind", ""} {
		all, total, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Q: "node", Sort: sort})
		if err != nil || total != 7 || len(all) != 7 {
			t.Fatalf("%q: %d of %d, %v", sort, len(all), total, err)
		}
		for from := 0; from < 7; from += 3 {
			page, total, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Q: "node", Sort: sort, Limit: 3, Offset: from})
			if err != nil || total != 7 || len(page) != min(3, 7-from) {
				t.Fatalf("%q from %d: %d of %d, %v", sort, from, len(page), total, err)
			}
			for i, d := range page {
				if d.ID != all[from+i].ID {
					t.Errorf("%q: %s at %d, want %s", sort, d.Name, from+i, all[from+i].Name)
				}
			}
		}
	}
}
