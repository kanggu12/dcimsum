package store

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Every order a device list takes works both ways. The rack order has two columns, one of them
// already turned (the top unit first), and its other way once ended in "DESC DESC", which
// SQLite refuses: the page showed an error for the second click on its column.
func TestEverySortBothWays(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rackA := fixture(t, s)
	var rackB int64
	write(t, s, func(tx *sql.Tx) (err error) {
		rackB, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "B01", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
		if err != nil {
			return err
		}
		for _, d := range []struct {
			name string
			rack int64
			u    int64
		}{{"a-low", rackA, 1}, {"a-high", rackA, 5}, {"b-mid", rackB, 3}} {
			in := device(d.name)
			in.RackID, in.PositionU = &d.rack, &d.u
			if _, err := s.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
		}
		in := device("loose")
		_, err = s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	for col := range sortColumns {
		for _, sort := range []string{col, "-" + col} {
			devs, total, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Sort: sort})
			if err != nil {
				t.Fatalf("sort=%s: %v", sort, err)
			}
			if len(devs) != 4 || total != 4 {
				t.Fatalf("sort=%s: %d devices, total %d", sort, len(devs), total)
			}
		}
	}
	order := func(sort string) []string {
		devs, _, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Sort: sort, RoomID: room})
		if err != nil {
			t.Fatalf("sort=%s: %v", sort, err)
		}
		var out []string
		for _, d := range devs {
			out = append(out, d.Name)
		}
		return out
	}
	// By rack, and in a rack from the top down, as a rack is read; the other way turns both.
	if got, want := order("rack"), []string{"a-high", "a-low", "b-mid"}; !slices.Equal(got, want) {
		t.Errorf("rack: %v, want %v", got, want)
	}
	if got, want := order("-rack"), []string{"b-mid", "a-low", "a-high"}; !slices.Equal(got, want) {
		t.Errorf("-rack: %v, want %v", got, want)
	}
	if got, want := order("-name"), []string{"b-mid", "a-low", "a-high"}; !slices.Equal(got, want) {
		t.Errorf("-name: %v, want %v", got, want)
	}
}
