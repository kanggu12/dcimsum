package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A check ended early with rest "leave" keeps the devices it did not mark not marked, and is
// partial: it says how many, the rack still counts as not checked since its last whole check, and
// the partial check is given beside that one while it is the later of the two.
func TestPartialCheck(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	var web1, web2 int64
	write(t, s, func(tx *sql.Tx) (err error) {
		d := device("web1")
		d.RackID, d.PositionU = &rack, ptr(int64(10))
		if web1, err = s.CreateDevice(ctx, tx, &d, false); err != nil {
			return err
		}
		d = device("web2")
		d.RackID, d.PositionU = &rack, ptr(int64(12))
		web2, err = s.CreateDevice(ctx, tx, &d, false)
		return err
	})
	// begin starts a check, marks web1 missing and ends it with rest.
	begin := func(rest string) int64 {
		t.Helper()
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) {
			if id, _, err = s.StartCheck(ctx, tx, rack, "otto"); err != nil {
				return err
			}
			_, err = s.MarkDevice(ctx, tx, id, web1, 0, &model.CheckMark{Verdict: "missing"}, "otto")
			return err
		})
		if rest != "" {
			write(t, s, func(tx *sql.Tx) error { return s.EndCheck(ctx, tx, id, rest, "otto") })
		}
		return id
	}
	last := func() model.RackChecked {
		t.Helper()
		racks, err := s.RacksChecked(ctx, s.Read(), rack, 30)
		if err != nil || len(racks) != 1 {
			t.Fatalf("racks checked: %v %v", racks, err)
		}
		return racks[0]
	}
	day := model.Millis(24 * hourMS)

	// Without a rest the device left is refused, and named.
	first := begin("")
	err := s.Write(ctx, func(tx *sql.Tx) error { return s.EndCheck(ctx, tx, first, "", "otto") })
	var ue *UnmarkedError
	if !errors.As(err, &ue) || len(ue.Devices) != 1 || ue.Devices[0].ID != web2 {
		t.Fatalf("ended with a device not marked: %v", err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.EndCheck(ctx, tx, first, "leave", "otto") })
	c, err := s.GetCheck(ctx, s.Read(), first)
	if err != nil {
		t.Fatal(err)
	}
	// web2 stays not marked: no mark is made for it, and the check says which it was.
	if c.EndedAt == nil || c.Unmarked != 1 || len(c.Items) != 1 || c.Missing != 1 || c.AsRecorded != 0 || len(c.ToCheck) != 1 || c.ToCheck[0].ID != web2 {
		t.Fatalf("partial check: %+v", c)
	}
	if list, _, err := s.ListChecks(ctx, s.Read(), CheckFilter{RackID: rack, State: "done"}); err != nil || len(list) != 1 || list[0].Unmarked != 1 {
		t.Fatalf("listed: %+v %v", list, err)
	}
	// The rack was never checked whole: it is due, and the partial check is given.
	if r := last(); r.CheckID != nil || r.EndedAt != nil || !r.Overdue || r.Partial == nil || r.Partial.CheckID != first || r.Partial.Unmarked != 1 || r.Partial.EndedBy != "otto" {
		t.Fatalf("after a partial check: %+v %+v", r, r.Partial)
	}
	// The rack's fault for a check that is due is opened all the same.
	overdue := func() int {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error { _, err := s.RecheckOverdue(ctx, tx, 30); return err })
		var n int
		if err := s.Read().QueryRowContext(ctx, "SELECT count(*) FROM issues WHERE rack_id = ? AND code = ? AND closed_at IS NULL", rack, model.CheckOverdue).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := overdue(); n != 1 {
		t.Fatalf("faults after a partial check: %d", n)
	}

	// A whole check after it is the rack's last check, and the partial one is not given.
	write(t, s, func(tx *sql.Tx) error { return s.DateCheck(ctx, tx, first, model.Now()-3*day) })
	whole := begin("as_recorded")
	write(t, s, func(tx *sql.Tx) error { return s.DateCheck(ctx, tx, whole, model.Now()-2*day) })
	if r := last(); r.CheckID == nil || *r.CheckID != whole || r.Overdue || r.Partial != nil {
		t.Fatalf("after a whole check: %+v %+v", r, r.Partial)
	}
	if n := overdue(); n != 0 {
		t.Fatalf("faults after a whole check: %d", n)
	}
	// A partial check later than that is given beside it, and the whole one stays the last.
	later := begin("leave")
	if r := last(); r.CheckID == nil || *r.CheckID != whole || r.Overdue || r.Partial == nil || r.Partial.CheckID != later {
		t.Fatalf("after a later partial check: %+v %+v", r, r.Partial)
	}
}
