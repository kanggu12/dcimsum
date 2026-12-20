package importer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
)

// A bay column says which part of the width a device takes, in the ways people write it, and a
// cell that says none of them is a problem with its row.
func TestTableBays(t *testing.T) {
	table, err := ReadTable(context.Background(), "list.csv", []byte("이름,랙,U,칸\nn1,A01,1,1/4\nn2,A01,1,2 of 4\nhalf,A01,3,오른쪽\nwide,A01,4,Full\nplain,A01,5,\nodd,A01,6,5/4\nworse,A01,7,middle\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	m := GuessMapping(table.Columns)
	if m["bay"] != 3 {
		t.Fatalf("the column of bays: %v", m)
	}
	d, problems := FromTable(table, m, Place{})
	got := map[string][2]int64{}
	for _, v := range d.Devices {
		got[v.Name] = [2]int64{v.Bays, v.Bay}
	}
	for name, want := range map[string][2]int64{"n1": {4, 1}, "n2": {4, 2}, "half": {2, 2}, "wide": {1, 1}, "plain": {0, 0}} {
		if got[name] != want {
			t.Errorf("%s: bay %d of %d, want %d of %d", name, got[name][1], got[name][0], want[1], want[0])
		}
	}
	if len(problems) != 2 || problems[0].Key != "row 7" || problems[0].Field != "bay" || problems[1].Key != "row 8" {
		t.Errorf("%s", asJSON(t, problems))
	}
}

// What is exported goes back in with every node in its bay and every PDU with its rating, and
// changes nothing.
func TestBaysAndRatingsComeBack(t *testing.T) {
	const file = `{"format":"dcimsum","version":1,"sites":[{"name":"S"}],"rooms":[{"site":"S","name":"R"}],"racks":[{"site":"S","room":"R","name":"A01"}],
		"devices":[
			{"name":"n1","rack":"A01","position_u":1,"height_u":2,"bays":4,"bay":1},
			{"name":"n2","rack":"A01","position_u":1,"height_u":2,"bays":4,"bay":2},
			{"name":"pdu-a","kind":"pdu","rack":"A01","height_u":0,"pdu_volts":400,"pdu_amps":32,"pdu_phases":3,"pdu_outlets":24}]}`
	read := func(text []byte) *Document {
		var d Document
		if err := json.Unmarshal(text, &d); err != nil {
			t.Fatal(err)
		}
		return &d
	}
	s := openStore(t)
	if res := run(t, s, read([]byte(file)), Options{}); !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
	out := export(t, s)
	for _, v := range out.Devices {
		switch v.Name {
		case "n2":
			if v.Bays != 4 || v.Bay != 2 || v.Force {
				t.Errorf("%s", asJSON(t, v))
			}
		case "pdu-a":
			if v.PDUVolts == nil || *v.PDUVolts != 400 || *v.PDUAmps != 32 || v.PDUPhases != 3 || *v.PDUOutlets != 24 {
				t.Errorf("%s", asJSON(t, v))
			}
		}
	}
	b, _ := json.Marshal(out)
	if res := run(t, s, read(b), Options{Mode: "update"}); res.Counts["device"].Updated != 0 || len(res.Problems) != 0 {
		t.Errorf("its own export changed it: %s %s", asJSON(t, res.Counts["device"]), asJSON(t, res.Problems))
	}
	// A file that names only another field leaves the bay as it is.
	if res := run(t, s, read([]byte(`{"format":"dcimsum","version":1,"devices":[{"name":"n2","serial":"S2"}]}`)), Options{Mode: "update"}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
	for _, v := range export(t, s).Devices {
		if v.Name == "n2" && (v.Serial != "S2" || v.Bays != 4 || v.Bay != 2) {
			t.Errorf("%s", asJSON(t, v))
		}
	}
}

// A chassis's devices take its units side by side, by the numbers of their bays, and the chassis
// itself none: they came over in the rack and in no unit, and the chassis as one 2U device.
func TestNetBoxChassis(t *testing.T) {
	nb := netboxtest.Serve(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		nb.Config.Handler.ServeHTTP(rec, r)
		body := rec.Body.Bytes()
		if r.URL.Path == "/api/dcim/devices/" && rec.Code == http.StatusOK {
			var page map[string]any
			if err := json.Unmarshal(body, &page); err != nil {
				t.Error(err)
			}
			for _, v := range page["results"].([]any) {
				d := v.(map[string]any)
				child := func(bay string) {
					// As NetBox writes a device in a device bay: the rack and the face of its
					// chassis, no position, and the chassis with the bay in it.
					d["position"], d["face"] = nil, nil
					d["rack"] = map[string]any{"id": 1, "name": "Comms closet"}
					d["parent_device"] = map[string]any{"id": 107, "name": "dmi01-akron-srv01", "device_bay": map[string]any{"id": 1, "name": bay}}
				}
				switch d["name"] {
				case "dmi01-akron-srv01":
					if d["id"] != 107.0 {
						t.Errorf("the server's id is %v", d["id"])
					}
					d["device_bay_count"] = 4
				case "dmi01-akron-spare01":
					child("Node 3")
				case "dmi01-akron-sw01":
					child("Node 1")
				}
			}
			body, _ = json.Marshal(page)
		}
		w.WriteHeader(rec.Code)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	read, err := ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: srv.URL, Token: netboxtest.Token, PageSize: netboxtest.PageSize})
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]Device{}
	for _, v := range read.Document.Devices {
		at[v.Name] = v
	}
	for name, bay := range map[string]int64{"dmi01-akron-spare01": 3, "dmi01-akron-sw01": 1} {
		v := at[name]
		if v.Rack != "Comms closet" || v.PositionU == nil || *v.PositionU != 6 || *v.HeightU != 1 || v.Bays != 4 || v.Bay != bay {
			t.Errorf("%s: %s", name, asJSON(t, v))
		}
	}
	if v := at["dmi01-akron-srv01"]; *v.HeightU != 0 || v.Rack != "Comms closet" {
		t.Errorf("the chassis: %s", asJSON(t, v))
	}
	said := false
	for _, n := range read.Notes {
		said = said || (strings.HasPrefix(n.Key, "device dmi01-akron-srv01") && strings.Contains(n.Message, "chassis with 2"))
	}
	if !said {
		t.Errorf("no note about the chassis: %s", asJSON(t, read.Notes))
	}
	// And the whole goes in, with no overlap made of it.
	if res := run(t, openStore(t), read.Document, Options{}); !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
}
