package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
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

// Names with numbers in them come in the order a person counts, on every database: "Supply 200 W" before "Supply 1000 W".
// Spare parts are together by their rooms, also those of two sites with a room of the same name.
func TestSparesAndTeamsAsAPersonCounts(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		for _, site := range []string{"South", "North"} {
			sid, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: site})
			if err != nil {
				return err
			}
			room, err := s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: sid, Name: "Hall 1", WidthMM: 6000, DepthMM: 6000, TileMM: 600})
			if err != nil {
				return err
			}
			for _, name := range []string{"Supply 1000 W", "supply 200 W", "Fan 10", "Fan 9"} {
				if _, err := s.CreateSpare(ctx, tx, &model.SpareInput{RoomID: room, Name: name}); err != nil {
					return err
				}
			}
		}
		for _, name := range []string{"Lab 10", "Lab 2", "lab 1"} {
			if _, err := s.CreateTeam(ctx, tx, &model.TeamInput{TeamFields: model.TeamFields{Name: name}}); err != nil {
				return err
			}
		}
		return nil
	})
	spares, err := s.ListSpares(ctx, s.Read(), SpareFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range spares {
		got = append(got, p.SiteName+" "+p.Name)
	}
	want := "North Fan 9, North Fan 10, North supply 200 W, North Supply 1000 W, South Fan 9, South Fan 10, South supply 200 W, South Supply 1000 W"
	if strings.Join(got, ", ") != want {
		t.Errorf("spares: %v", got)
	}
	teams, err := s.ListTeams(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	if len(teams) != 3 || teams[0].Name != "lab 1" || teams[1].Name != "Lab 2" || teams[2].Name != "Lab 10" {
		t.Errorf("teams: %+v", teams)
	}
}
