package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A cable with one end on record is stored and listed as such, gets its other end later, and is
// found by the filter for such cables only until then.
func TestCableWithOneEnd(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var a, b, id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		ia, ib := device("sw01"), device("cn01")
		if a, err = s.CreateDevice(ctx, tx, &ia, false); err != nil {
			return err
		}
		if b, err = s.CreateDevice(ctx, tx, &ib, false); err != nil {
			return err
		}
		id, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "dac", Status: "connected", A: model.CableEnd{DeviceID: a, Port: "Ethernet7"}})
		return err
	})
	c, err := s.GetCable(ctx, s.Read(), id)
	if err != nil || c.B != nil || c.EndNames(" ") != "sw01 Ethernet7 - ?" {
		t.Fatalf("%+v %v", c, err)
	}
	open := func() int64 {
		_, n, err := s.ListCables(ctx, s.Read(), CableFilter{Open: true})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := open(); n != 1 {
		t.Fatalf("%d cables with one end, want 1", n)
	}
	in := c.CableInput
	in.B = &model.CableEnd{DeviceID: b, Port: "eth0"}
	write(t, s, func(tx *sql.Tx) error { return s.UpdateCable(ctx, tx, id, c.Version, &in) })
	c, err = s.GetCable(ctx, s.Read(), id)
	if err != nil || c.B == nil || c.B.DeviceName != "cn01" || open() != 0 {
		t.Fatalf("%+v %v, %d still open", c, err, open())
	}
	// And the other end can be taken off again: its port is free after.
	in.B = nil
	write(t, s, func(tx *sql.Tx) error { return s.UpdateCable(ctx, tx, id, c.Version, &in) })
	if _, n, _ := s.ListCables(ctx, s.Read(), CableFilter{DeviceID: b}); n != 0 || open() != 1 {
		t.Fatalf("cn01 still has %d cables", n)
	}
	// Found by its id, for a link from the audit log.
	if l, n, _ := s.ListCables(ctx, s.Read(), CableFilter{ID: id}); n != 1 || l[0].ID != id {
		t.Fatalf("by id: %v", l)
	}
}
