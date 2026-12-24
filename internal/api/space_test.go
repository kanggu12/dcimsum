package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// The way of eight servers that come next week: a place is found for them, its units are reserved, somebody else is told
// whose they are, and the servers go in with one request that ends the reservation. The audit log has each step.
func TestFindAndReserve(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	o, v := e.user(a, "otto", "operator"), e.user(a, "vera", "viewer")

	// Rack A01 has a server at U10 and a switch at U40; A02 is empty and comes first.
	found := v.do("GET", "/space?count=8&height_u=2&power_w=800", nil).want(t, 200)
	racks := found.body["racks"].([]any)
	if len(racks) != 2 || found.body["total"] != 2.0 {
		t.Fatalf("%s", found.raw)
	}
	best := racks[0].(map[string]any)
	if best["rack_name"] != "A02" || best["devices"] != 8.0 || len(best["places"].([]any)) != 8 || best["holds"] != nil {
		t.Fatalf("%v", best)
	}
	run := best["runs"].([]any)[0].(map[string]any)

	want := map[string]any{"rack_id": best["rack_id"], "name": "Render farm", "position_u": run["position_u"], "height_u": run["height_u"], "devices": 8, "device_u": 2,
		"device_name": "render01", "model": "EX-2200", "power_w": 6400, "until": "2031-01-10", "note": "Order 1182"}
	v.do("POST", "/rack-reservations", want).want(t, 403)
	r := o.do("POST", "/rack-reservations", want).want(t, 201)
	if r.body["kept_by"] != "otto" || r.body["full_depth"] != true || r.body["open_u"] != 16.0 || r.body["rack_name"] != "A02" || r.header.Get("ETag") == "" {
		t.Fatalf("%s", r.raw)
	}
	id := r.body["id"]
	// It counts toward what is left of the rack, for a viewer too.
	if k := v.do("GET", "/racks/2", nil).want(t, 200).body; k["reserved_u"] != 16.0 || k["used_u"] != 0.0 || k["reserved_w"] != 6400.0 || k["reservations"] != 1.0 {
		t.Errorf("%v", k)
	}
	if list := v.do("GET", "/rack-reservations?q=render+A02", nil).want(t, 200); list.body["total"] != 1.0 {
		t.Errorf("%s", list.raw)
	}
	for q, n := range map[string]float64{"?mine=true": 0, "?rack=1": 0, "?over=true": 0, "?room=1": 1} {
		if got := a.do("GET", "/rack-reservations"+q, nil).want(t, 200).body["total"]; got != n {
			t.Errorf("%s: %v, want %v", q, got, n)
		}
	}
	if hits := v.do("GET", "/search?q=render01", nil).want(t, 200); !strings.Contains(string(hits.raw), `"entity":"rack_reservation"`) || !strings.Contains(string(hits.raw), `"where":"A02 U1-U16"`) {
		t.Errorf("%s", hits.raw)
	}

	// The admin did not reserve them, and is told who did; force puts a device there all the same.
	one := map[string]any{"name": "web9", "kind": "server", "rack_id": 2, "position_u": 16}
	no := a.do("POST", "/devices", one).want(t, 409, "reserved")
	if b := no.body["blockers"].([]any)[0].(map[string]any); b["entity"] != "rack_reservation" || b["name"] != "Render farm" || b["by"] != "otto" || b["id"] != id {
		t.Errorf("%s", no.raw)
	}
	a.do("POST", "/devices/move", map[string]any{"items": []any{map[string]any{"id": 1, "version": 1, "rack_id": 2, "position_u": 3}}}).want(t, 409, "reserved")
	a.do("POST", "/devices/batch", map[string]any{"items": []any{one}}).want(t, 409, "reserved")
	a.do("POST", "/devices?force=true", one).want(t, 201)
	if r = o.do("GET", fmt.Sprintf("/rack-reservations/%v", id), nil).want(t, 200); r.body["open_u"] != 15.0 || r.body["height_u"] != 16.0 {
		t.Errorf("%s", r.raw)
	}
	a.do("DELETE", "/devices/3", nil, "If-Match", `"1"`).want(t, 204)

	// Everything of them is in the reservation: the devices go in for whoever stores them and names it.
	items := []any{}
	for i := range 8 {
		items = append(items, map[string]any{"name": fmt.Sprintf("render%02d", i+1), "kind": "server", "rack_id": 2, "position_u": 1 + 2*i, "height_u": 2})
	}
	a.do("POST", "/devices/batch", map[string]any{"items": items, "reservations": []any{id}}).want(t, 201)
	v.do("GET", fmt.Sprintf("/rack-reservations/%v", id), nil).want(t, 404)
	if k := v.do("GET", "/racks/2", nil).want(t, 200).body; k["reserved_u"] != 0.0 || k["used_u"] != 16.0 {
		t.Errorf("%v", k)
	}
	var log []string
	for _, x := range a.do("GET", "/audit?entity=rack_reservation", nil).want(t, 200).body["items"].([]any) {
		x := x.(map[string]any)
		log = append(log, x["action"].(string)+" "+x["actor"].(string))
	}
	if len(log) < 2 || log[0] != "rack_reservation.filled admin" || log[len(log)-1] != "rack_reservation.create otto" {
		t.Errorf("%v", log)
	}
}

// A reservation is changed from the version it was read at, and several of them at once, all or none.
func TestReservationsTogether(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	o, v := e.user(a, "otto", "operator"), e.user(a, "vera", "viewer")
	at := func(rack, unit int) map[string]any {
		return map[string]any{"rack_id": rack, "name": "Batch", "position_u": unit, "height_u": 2, "full_depth": false, "kept_by": "Storage team"}
	}
	// The second is refused, and the first is not kept either.
	no := o.do("POST", "/rack-reservations/batch", map[string]any{"items": []any{at(1, 1), at(1, 9)}}).want(t, 409, "overlap")
	if f := no.body["fields"].([]any)[0].(map[string]any)["field"]; f != "items[1].position_u" {
		t.Errorf("%s", no.raw)
	}
	both := o.do("POST", "/rack-reservations/batch", map[string]any{"items": []any{at(1, 1), at(2, 1)}}).want(t, 201)
	if both.body["total"] != 2.0 || strings.Count(string(both.raw), `"full_depth":false`) != 2 || strings.Count(string(both.raw), `"kept_by":"Storage team"`) != 2 {
		t.Fatalf("%s", both.raw)
	}
	var list []any
	for _, x := range both.body["items"].([]any) {
		x := x.(map[string]any)
		list = append(list, map[string]any{"id": x["id"], "version": x["version"]})
	}
	path := fmt.Sprintf("/rack-reservations/%v", list[0].(map[string]any)["id"])
	in := at(1, 1)
	in["name"], in["full_depth"] = "Batch 2", true
	o.do("PUT", path, in).want(t, 428)
	if r := o.do("PUT", path, in, "If-Match", `"1"`).want(t, 200); r.body["name"] != "Batch 2" || r.body["full_depth"] != true || r.header.Get("ETag") != `"2"` {
		t.Errorf("%s", r.raw)
	}
	o.do("PUT", path, in, "If-Match", `"1"`).want(t, 409, "version_conflict")

	// The first is at another version than the list has: nothing is extended.
	o.do("POST", "/rack-reservations/extend", map[string]any{"items": list, "until": "2031-05-31"}).want(t, 409, "version_conflict")
	list[0].(map[string]any)["version"] = 2
	v.do("POST", "/rack-reservations/extend", map[string]any{"items": list, "until": "2031-05-31"}).want(t, 403)
	o.do("POST", "/rack-reservations/extend", map[string]any{"items": list, "until": "2031-02-30"}).want(t, 422)
	if r := o.do("POST", "/rack-reservations/extend", map[string]any{"items": list, "until": "2031-05-31"}).want(t, 200); strings.Count(string(r.raw), `"until":"2031-05-31"`) != 2 {
		t.Errorf("%s", r.raw)
	}
	list[0].(map[string]any)["version"], list[1].(map[string]any)["version"] = 3, 2
	v.do("POST", "/rack-reservations/delete", map[string]any{"items": list}).want(t, 403)
	o.do("POST", "/rack-reservations/delete", map[string]any{"items": list}).want(t, 204)
	if n := v.do("GET", "/rack-reservations", nil).want(t, 200).body["total"]; n != 0.0 {
		t.Errorf("%v left", n)
	}
}

// Of two people who reserve the same units at once one gets them, and the other is told who.
func TestTwoReserveAtOnce(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	people := []*client{e.user(a, "otto", "operator"), e.user(a, "olive", "operator")}
	replies := make([]reply, 2)
	var wg sync.WaitGroup
	for i, p := range people {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies[i] = p.do("POST", "/rack-reservations", map[string]any{"rack_id": 2, "name": "Mine", "position_u": 4, "height_u": 4})
		}()
	}
	wg.Wait()
	first, second := replies[0], replies[1]
	if first.status != 201 {
		first, second = second, first
	}
	first.want(t, 201)
	if b := second.want(t, 409, "reserved").body["blockers"].([]any)[0].(map[string]any); b["by"] != first.body["kept_by"] {
		t.Errorf("%s", second.raw)
	}
}

// The step of a work order puts its device into the units that whoever planned it reserved, when somebody else marks it
// done; into units reserved for something else it is asked first.
func TestStepsTakeReservedUnits(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	o, p := e.user(a, "otto", "operator"), e.user(a, "olive", "operator")
	id := o.do("POST", "/rack-reservations", map[string]any{"rack_id": 2, "name": "Batch", "position_u": 1, "height_u": 2, "devices": 2, "device_u": 1}).want(t, 201).body["id"]
	order := o.do("POST", "/work-orders", map[string]any{"title": "Rack them", "kind": "install", "state": "planned"}).want(t, 201).body["id"]
	install := func(name string, unit int) map[string]any {
		return map[string]any{"kind": "install", "device": map[string]any{"name": name, "kind": "server", "rack_id": 2, "position_u": unit}}
	}
	o.do("POST", fmt.Sprintf("/work-orders/%v/steps/batch", order), map[string]any{"steps": []any{install("n1", 1), install("n2", 2)}}).want(t, 201)
	list := steps(t, p, order)
	done(p, order, list[0]["id"], `"1"`, nil).want(t, 200)
	if r := p.do("GET", fmt.Sprintf("/rack-reservations/%v", id), nil).want(t, 200); r.body["position_u"] != 2.0 || r.body["devices"] != 1.0 {
		t.Errorf("%s", r.raw)
	}
	done(p, order, list[1]["id"], `"1"`, nil).want(t, 200)
	p.do("GET", fmt.Sprintf("/rack-reservations/%v", id), nil).want(t, 404)

	// Planned by someone else into what otto reserved.
	o.do("POST", "/rack-reservations", map[string]any{"rack_id": 2, "name": "Other", "position_u": 20}).want(t, 201)
	order = p.do("POST", "/work-orders", map[string]any{"title": "Another", "kind": "install", "state": "planned"}).want(t, 201).body["id"]
	step := p.do("POST", fmt.Sprintf("/work-orders/%v/steps", order), install("n3", 20)).want(t, 201)
	done(p, order, step.body["id"], `"1"`, nil).want(t, 409, "reserved")
	done(p, order, step.body["id"], `"1"`, map[string]any{"anyway": true}).want(t, 200)
}

// The list goes out as a sheet, and as a dcimsum file that another installation takes in, with the whole record as well.
func TestReservationFiles(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	a.do("POST", "/rack-reservations", map[string]any{"rack_id": 1, "name": "=SUM(1)", "position_u": 1, "height_u": 4, "devices": 2, "device_u": 2, "power_w": 1600, "weight_kg": 50.5, "until": "2031-01-10", "kept_by": "Storage team"}).want(t, 201)
	sheet := a.do("GET", "/rack-reservations/export", nil).want(t, 200)
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(sheet.raw, []byte("\ufeff")))).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("%v %v", rows, err)
	}
	row := map[string]string{}
	for i, name := range rows[0] {
		row[name] = rows[1][i]
	}
	// What a spreadsheet would run as a formula is text.
	if row["name"] != "'=SUM(1)" || row["site"] != "Main" || row["rack"] != "A01" || row["position_u"] != "1" || row["weight_kg"] != "50.5" || row["until"] != "2031-01-10" || row["face"] != "both" {
		t.Errorf("%v", row)
	}
	if x := a.do("GET", "/rack-reservations/export?format=xlsx", nil).want(t, 200); !bytes.HasPrefix(x.raw, []byte("PK")) {
		t.Errorf("no workbook: %.40q", x.raw)
	}
	alone := a.do("GET", "/rack-reservations/export?format=json", nil).want(t, 200)
	whole := a.do("GET", "/export", nil).want(t, 200)
	for name, file := range map[string]reply{"the reservations alone": alone, "the whole record": whole} {
		if list, _ := file.body["rack_reservations"].([]any); len(list) != 1 {
			t.Fatalf("%s: %.400s", name, file.raw)
		}
	}
	// Taken into the installation it is from, there is nothing new in it; let go here, it comes back.
	in := func(raw []byte) reply {
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		return a.do("POST", "/import?mode=update", doc).want(t, 200)
	}
	if r := in(alone.raw); r.body["applied"] != true || !strings.Contains(string(r.raw), `"rack_reservation":{"created":0,"updated":0,"unchanged":1`) {
		t.Errorf("%s", r.raw)
	}
	a.do("DELETE", "/rack-reservations/1", nil, "If-Match", `"1"`).want(t, 204)
	if r := in(whole.raw); r.body["applied"] != true || !strings.Contains(string(r.raw), `"rack_reservation":{"created":1`) {
		t.Errorf("%s", r.raw)
	}
	if r := a.do("GET", "/rack-reservations", nil).want(t, 200); !strings.Contains(string(r.raw), `"kept_by":"Storage team"`) || !strings.Contains(string(r.raw), `"power_w":1600`) {
		t.Errorf("%s", r.raw)
	}
	// A rack that is not there is a problem of the reservation.
	bad := a.do("POST", "/import", map[string]any{"format": "dcimsum", "version": 1, "rack_reservations": []any{map[string]any{"rack": "Z99", "name": "x", "position_u": 1}}}).want(t, 200)
	if bad.body["applied"] != false || !strings.Contains(string(bad.raw), `"entity":"rack_reservation"`) {
		t.Errorf("%s", bad.raw)
	}
}
