package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A map has the cables of a device or of a room with the devices at both ends, the port where
// LLDP sees something else, and a cable whose other end nobody wrote down.
func TestCableMap(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	_, room, rack := fixture(t, s)
	ids := map[string]int64{}
	write(t, s, func(tx *sql.Tx) error {
		for i, n := range []string{"leaf", "cn1", "cn2", "cn10", "far", "alone"} {
			in := device(n)
			if n == "leaf" {
				in.Kind = "switch"
			}
			if n != "far" && n != "alone" {
				in.RackID, in.PositionU = &rack, ptr(int64(i*2+1))
			}
			id, err := s.CreateDevice(ctx, tx, &in, false)
			if err != nil {
				return err
			}
			ids[n] = id
		}
		cable := func(kind, a, ap, b, bp string) error {
			in := model.CableInput{Kind: kind, Status: "connected", A: model.CableEnd{DeviceID: ids[a], Port: ap}}
			if b != "" {
				in.B = &model.CableEnd{DeviceID: ids[b], Port: bp}
			}
			_, err := s.CreateCable(ctx, tx, &in)
			return err
		}
		for _, c := range [][5]string{{"copper", "leaf", "1", "cn1", "eth0"}, {"copper", "cn10", "eth0", "leaf", "10"}, {"fiber", "leaf", "49", "far", "x"}, {"copper", "cn2", "eth0", "", ""}} {
			if err := cable(c[0], c[1], c[2], c[3], c[4]); err != nil {
				return err
			}
		}
		_, err := tx.Exec("INSERT INTO drift_items (device_id, kind, field, recorded, observed, since) VALUES (?, 'cable', 'eth0', 'leaf 10', 'leaf 11', 1), (?, 'neighbor', '1', '', 'other', 1)", ids["cn10"], ids["leaf"])
		return err
	})
	tell := func(f CableMapFilter) string {
		m, err := s.CableMap(ctx, s.Read(), f)
		if err != nil {
			t.Fatal(err)
		}
		name := map[int64]string{}
		var devs, cables []string
		for _, d := range m.Devices {
			name[d.ID] = d.Name
			devs = append(devs, d.Name+"@"+d.RackName)
		}
		for _, c := range m.Cables {
			line := name[c.A.DeviceID] + ":" + c.A.Port + "-"
			if c.B != nil {
				line += name[c.B.DeviceID] + ":" + c.B.Port
			}
			if c.Differs != "" {
				line += "(" + c.Differs + ")"
			}
			cables = append(cables, line)
		}
		return strings.Join(devs, " ") + " | " + strings.Join(cables, " ")
	}
	where := "@" + rackName(t, s, rack)
	for _, c := range []struct {
		f    CableMapFilter
		want string
	}{
		{CableMapFilter{RoomID: room}, "cn1# cn2# cn10# far@ leaf# | leaf:1-cn1:eth0 cn10:eth0-leaf:10(leaf 11) leaf:49-far:x cn2:eth0-"},
		{CableMapFilter{RoomID: room, Kind: "fiber"}, "far@ leaf# | leaf:49-far:x"},
		{CableMapFilter{DeviceID: ids["cn10"]}, "cn10# leaf# | cn10:eth0-leaf:10(leaf 11)"},
		{CableMapFilter{DeviceID: ids["far"]}, "far@ leaf# | leaf:49-far:x"},
		{CableMapFilter{DeviceID: ids["alone"]}, "alone@ | "},
		{CableMapFilter{RoomID: room + 100}, " | "},
	} {
		if got, want := tell(c.f), strings.ReplaceAll(c.want, "#", where); got != want {
			t.Errorf("%+v:\n got %s\nwant %s", c.f, got, want)
		}
	}
}

func rackName(t *testing.T, s *Store, id int64) string {
	t.Helper()
	var n string
	if err := s.Read().QueryRowContext(context.Background(), "SELECT name FROM racks WHERE id = ?", id).Scan(&n); err != nil {
		t.Fatal(fmt.Errorf("rack %d: %w", id, err))
	}
	return n
}
