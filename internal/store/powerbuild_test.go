package store

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A room of many racks takes about as many statements as one of few: each is a way to the server of the database and back,
// and a thousand racks took 84,000 of them.
func TestBuildPowerTogether(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var room int64
	racks := func(from, to int) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			for i := from; i < to; i++ {
				if _, err := s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: fmt.Sprintf("R%03d", i), XMM: int64(600 * i), WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active"}); err != nil {
					return err
				}
			}
			return nil
		})
	}
	write(t, s, func(tx *sql.Tx) error {
		site, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "Seoul"})
		if err != nil {
			return err
		}
		room, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall", WidthMM: 200000, DepthMM: 100000, TileMM: 600})
		return err
	})
	build := func() (said int64, out *model.PowerBuilt) {
		t.Helper()
		var n atomic.Int64
		s.scoping.said = func(string) { n.Add(1) }
		defer func() { s.scoping.said = nil }()
		write(t, s, func(tx *sql.Tx) (err error) {
			out, err = s.BuildPower(ctx, tx, &model.PowerBuildInput{RoomID: room, Volts: 220, Amps: 32, Phases: 1, Sides: []model.PowerBuildSide{
				{Side: "A", Source: "UPS-A", SourceKind: "ups", Panel: "PDP-A"}, {Side: "B", Source: "UPS-B", SourceKind: "ups", Panel: "PDP-B"}}})
			return err
		})
		return n.Load(), out
	}
	racks(0, 3)
	few, _ := build()
	racks(3, 153)
	many, out := build()
	if out.Circuits != 300 || out.PDUs != 300 {
		t.Fatalf("%d circuits and %d PDUs", out.Circuits, out.PDUs)
	}
	if few == 0 || many > few+60 {
		t.Fatalf("%d statements for 3 racks and %d for 150", few, many)
	}
	// Each PDU is on the circuit that the answer says, of its own rack and side.
	for _, r := range out.Racks {
		for i, f := range r.Feeds {
			if !f.NewPDU {
				continue
			}
			on, err := s.PDUCircuit(ctx, s.Read(), f.PDU.ID)
			if err != nil || on == nil || *on != f.Circuit.ID {
				t.Fatalf("%s is on %v, %v", f.PDU.Name, on, err)
			}
			c, err := s.GetPowerCircuit(ctx, s.Read(), *on)
			if err != nil || c.Name != r.RackName || c.PanelName != "PDP-"+f.Side || len(c.PDUs) != 1 || c.PDUs[0].Name != r.RackName+"-PDU-"+string("AB"[i]) {
				t.Fatalf("%+v %v", c, err)
			}
			d, err := s.GetDevice(ctx, s.Read(), f.PDU.ID)
			if err != nil || d.RackID == nil || *d.RackID != r.RackID || d.Version != 1 || d.Kind != "pdu" {
				t.Fatalf("%+v %v", d, err)
			}
		}
	}
}
