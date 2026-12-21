package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// chain is the sample with a chain of power: two sources, a panel in each hall named North, and
// the PDUs of A01 on two circuits.
func chain() *Document {
	d := sample()
	d.Devices = append(d.Devices,
		Device{Name: "pdu-a", Kind: "pdu", Site: "North", Room: "Hall A", Rack: "A01", HeightU: ptr(int64(0)), PDUVolts: ptr(int64(230)), PDUAmps: ptr(int64(16))},
		Device{Name: "pdu-b", Kind: "pdu", Site: "North", Room: "Hall A", Rack: "A01", HeightU: ptr(int64(0)), PDUVolts: ptr(int64(230)), PDUAmps: ptr(int64(16))})
	d.PowerSources = []PowerSource{{Name: "UPS-A", Side: "A", RatedW: ptr(int64(40000))}, {Name: "Utility", Kind: "utility", Side: "B"}}
	d.PowerPanels = []PowerPanel{
		{Site: "North", Room: "Hall A", Name: "PP-A", Source: "UPS-A", Volts: ptr(int64(400)), Amps: ptr(int64(125))},
		{Site: "North", Room: "Hall A", Name: "PP-B", Source: "Utility", Phases: 1},
		{Site: "South", Room: "Hall A", Name: "PP-A", Source: "UPS-A"},
	}
	d.PowerCircuits = []PowerCircuit{
		{Site: "North", Room: "Hall A", Panel: "PP-A", Name: "A-1", Breaker: "1,3,5", Volts: 400, Amps: 32, Phases: 3, PDUs: []string{"pdu-a"}},
		{Site: "North", Room: "Hall A", Panel: "PP-B", Name: "B-1", Volts: 230, Amps: 16, PDUs: []string{"pdu-b"}},
		{Site: "South", Room: "Hall A", Panel: "PP-A", Name: "A-1", Volts: 230, Amps: 16},
	}
	return d
}

// The chain goes out and comes back as it was, and a second import changes nothing.
func TestPowerRoundTrip(t *testing.T) {
	a := openStore(t)
	res := run(t, a, chain(), Options{})
	if !res.Applied || res.Counts["power_source"].Created != 2 || res.Counts["power_panel"].Created != 3 || res.Counts["power_circuit"].Created != 3 || res.Counts["pdu_circuit"].Created != 2 {
		t.Fatalf("%s", asJSON(t, res))
	}
	first := export(t, a)
	if len(first.PowerCircuits) != 3 || !slices.Equal(first.PowerCircuits[0].PDUs, []string{"pdu-a"}) || first.PowerSources[1].Kind != "utility" || first.PowerPanels[0].Phases != 3 {
		t.Fatalf("%s", asJSON(t, first))
	}
	var again Document
	if err := json.Unmarshal([]byte(asJSON(t, first)), &again); err != nil {
		t.Fatal(err)
	}
	b := openStore(t)
	if res := run(t, b, &again, Options{}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}
	if got, want := asJSON(t, export(t, b)), asJSON(t, first); got != want {
		t.Fatalf("the second export differs:\n%s\nfirst:\n%s", got, want)
	}
	res = run(t, b, &again, Options{Mode: "update"})
	for entity, c := range res.Counts {
		if c.Created+c.Updated != 0 {
			t.Fatalf("%s changed on a second import: %+v", entity, c)
		}
	}

	// A PDU moved to another circuit in the file stays where it is on a create, and moves on an
	// update.
	moved := chain()
	moved.PowerCircuits[0].PDUs, moved.PowerCircuits[1].PDUs = []string{"pdu-a", "pdu-b"}, nil
	if res := run(t, b, moved, Options{}); !res.Applied || res.Counts["pdu_circuit"].Skipped != 1 {
		t.Fatalf("%s", asJSON(t, res.Counts))
	}
	if res := run(t, b, moved, Options{Mode: "update"}); !res.Applied || res.Counts["pdu_circuit"].Updated != 1 || res.Counts["pdu_circuit"].Unchanged != 1 {
		t.Fatalf("%s", asJSON(t, res.Counts))
	}

	// The file of one room has its panels, their circuits and the sources that feed them, and none
	// of the other hall's.
	south, err := b.RoomIDByName(context.Background(), b.Read(), "South", "Hall A")
	if err != nil {
		t.Fatal(err)
	}
	one, err := Export(context.Background(), b, b.Read(), time.Unix(0, 0), ExportOptions{RoomID: south})
	if err != nil {
		t.Fatal(err)
	}
	if len(one.PowerPanels) != 1 || len(one.PowerCircuits) != 1 || len(one.PowerSources) != 1 || one.PowerSources[0].Name != "UPS-A" || len(one.PowerCircuits[0].PDUs) != 0 {
		t.Fatalf("%s", asJSON(t, one))
	}
}

// The example's chain comes out with it, and what someone hung on it of their own stops that: a
// circuit of theirs on an example panel, a panel of theirs fed by an example source, and a PDU of
// theirs plugged into an example circuit.
func TestRemoveExampleChain(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	e := loadExample(t, s)
	list, err := s.ListPowerCircuits(ctx, s.Read(), 0)
	if err != nil || len(list) != 12 {
		t.Fatalf("%d circuits, %v", len(list), err)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		hall, err := s.RoomIDByName(ctx, tx, "", "Hall A")
		if err != nil {
			return err
		}
		if _, err := s.CreatePowerCircuit(ctx, tx, &model.PowerCircuitInput{PanelID: list[0].PanelID, Name: "mine", Volts: 230, Amps: 16, Phases: 1}); err != nil {
			return err
		}
		if _, err := s.CreatePowerPanel(ctx, tx, &model.PowerPanelInput{RoomID: hall, SourceID: list[0].SourceID, Name: "my panel", Phases: 3}); err != nil {
			return err
		}
		in := model.DeviceInput{Name: "my-pdu", Kind: "pdu", Status: "active", Face: "front", Bays: 1, Bay: 1, PDUPhases: 1, SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", Tags: model.Tags{}}
		pdu, err := s.CreateDevice(ctx, tx, &in, false)
		if err != nil {
			return err
		}
		return s.SetPDUCircuit(ctx, tx, pdu, &list[1].ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	res := removeExample(t, s, e)
	if res.Applied {
		t.Fatal("the example went with someone's own things hung on it")
	}
	got := map[string]bool{}
	for _, p := range res.Problems {
		got[p.Entity+" "+p.Key] = true
	}
	for _, want := range []string{"power_circuit PP-A1/mine", "power_panel my panel", "device my-pdu"} {
		if !got[want] {
			t.Errorf("no problem for %s in %+v", want, res.Problems)
		}
	}
	if after, _ := s.ListPowerCircuits(ctx, s.Read(), 0); len(after) != 13 {
		t.Fatalf("%d circuits left of 13", len(after))
	}
}

// What the chain names has to be there: every name that leads nowhere is a problem, and nothing
// is stored. A source whose UPS is no device does not end the sources: one after it with a kind
// that is none is a problem too, and the good ones are counted, as a dry run shows them.
func TestPowerProblems(t *testing.T) {
	s := openStore(t)
	d := chain()
	d.PowerSources = append([]PowerSource{{Name: "UPS-X", Device: "ghost"}}, append(d.PowerSources, PowerSource{Name: "UPS-Y", Kind: "battery"})...)
	d.PowerPanels = append(d.PowerPanels, PowerPanel{Site: "North", Room: "Hall A", Name: "PP-C", Source: "UPS-Z"})
	d.PowerCircuits = append(d.PowerCircuits,
		PowerCircuit{Site: "North", Room: "Hall A", Panel: "PP-Z", Name: "Z-1", Volts: 230, Amps: 16},
		PowerCircuit{Site: "North", Room: "Hall A", Panel: "PP-A", Name: "A-2", Volts: 230, Amps: 16, PDUs: []string{"ghost"}},
		// A server is plugged into the outlets of a PDU, not into a circuit.
		PowerCircuit{Site: "North", Room: "Hall A", Panel: "PP-A", Name: "A-3", Volts: 230, Amps: 16, PDUs: []string{"cn01"}},
		PowerCircuit{Site: "North", Room: "Hall A", Panel: "PP-A", Name: "A-4", Volts: 230, Amps: 0})
	res := run(t, s, d, Options{})
	if res.Applied {
		t.Fatal("applied with problems")
	}
	got := map[string]string{}
	for _, p := range res.Problems {
		got[p.Key+" "+p.Field] = p.Code
	}
	want := map[string]string{
		"North/Hall A/PP-C source": "not_found", "North/Hall A/PP-Z/Z-1 panel": "not_found", "North/Hall A/PP-A/A-2 pdus": "not_found",
		"North/Hall A/PP-A/A-3 circuit_id": "invalid", "North/Hall A/PP-A/A-4 amps": "invalid",
		"UPS-X device": "not_found", "UPS-Y kind": "invalid",
	}
	for k, code := range want {
		if got[k] != code {
			t.Errorf("%s: %q, want %q in %s", k, got[k], code, asJSON(t, res.Problems))
		}
	}
	// UPS-A and Utility, between the two that are refused.
	if c := res.Counts["power_source"]; c == nil || c.Created != 2 {
		t.Errorf("sources counted %s", asJSON(t, res.Counts))
	}
	if list, _ := s.ListPowerSources(context.Background(), s.Read()); len(list) != 0 {
		t.Fatalf("stored with problems: %v", list)
	}
}
