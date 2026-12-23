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
