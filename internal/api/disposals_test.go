package api

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// aRack makes a rack in a room of its own, and newDevice a device; both give the id.
func aRack(t *testing.T, a *client, name string) int64 {
	t.Helper()
	site := a.do("POST", "/sites", map[string]any{"name": "Site of " + name}).want(t, 201).body["id"]
	room := a.do("POST", "/rooms", map[string]any{"site_id": site, "name": "Hall of " + name, "width_mm": 10000, "depth_mm": 8000}).want(t, 201).body["id"]
	return int64(a.do("POST", "/racks", map[string]any{"room_id": room, "name": name, "x_mm": 1000, "y_mm": 1000}).want(t, 201).body["id"].(float64))
}

func newDevice(t *testing.T, o *client, body map[string]any) int64 {
	t.Helper()
	return int64(o.do("POST", "/devices", body).want(t, 201).body["id"].(float64))
}

// A device that leaves: written down with what it was and its disks, finished, and still to be found once it is gone.
func TestDisposal(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "vera", "viewer")
	o := e.user(a, "otto", "operator")
	rack := aRack(t, a, "A01")
	id := newDevice(t, o, map[string]any{"name": "old01", "kind": "server", "rack_id": rack, "position_u": 7, "height_u": 2, "recorded_manufacturer": "Example", "recorded_model": "EX-2200",
		"recorded_serial": "SN-OLD-1", "asset_tag": "AT-1", "bought_on": "2019-03-01"})
	e.saw(id, &store.Observation{Facts: map[string]any{"storage.disks": []map[string]any{
		{"name": "sdb", "vendor": "ATA", "model": "ST4000", "serial": "DISK-B", "size_bytes": 4000787030016.0, "rotational": true, "transport": "sata"},
		{"name": "sda", "vendor": "ATA", "model": "ST4000", "serial": "DISK-A", "size_bytes": 4000787030016.0, "rotational": true, "transport": "sata"},
	}}})
	if p := v.do("GET", fmt.Sprintf("/devices/%d/parts", id), nil).want(t, 200); !strings.Contains(string(p.raw), "DISK-A") || !strings.Contains(string(p.raw), `"media":"hdd"`) {
		t.Fatalf("its parts: %s", p.raw)
	}

	body := map[string]any{"device_id": id, "way": "recycled", "planned_on": "2027-04-30", "receiver": "Example Recycling"}
	v.do("POST", "/disposals", body).want(t, 403)
	d := o.do("POST", "/disposals", body).want(t, 201)
	for _, want := range []string{`"name":"old01"`, `"serial":"SN-OLD-1"`, `"asset_tag":"AT-1"`, `"bought_on":"2019-03-01"`, `"model":"EX-2200"`, `U7"`, `"by":"otto"`, `"disk_count":2`, `"unerased":2`, `"done_on":null`} {
		if !strings.Contains(string(d.raw), want) {
			t.Errorf("no %s in %s", want, d.raw)
		}
	}
	disks := d.body["disks"].([]any)
	if disks[0].(map[string]any)["serial"] != "DISK-A" {
		t.Errorf("the disks are not in the order of their names: %v", disks)
	}
	// One at a time.
	again := o.do("POST", "/disposals", body).want(t, 409, "in_use")
	if !strings.Contains(string(again.raw), `"entity":"disposal"`) {
		t.Errorf("what is in the way: %s", again.raw)
	}
	o.do("POST", "/disposals", map[string]any{"serial": "X"}).want(t, 422)
	o.do("POST", "/disposals", map[string]any{"name": "x", "way": "lost"}).want(t, 422)
	o.do("POST", "/disposals", map[string]any{"name": "x", "planned_on": "2027-02-30"}).want(t, 422)

	// A change that says nothing of the disks leaves them; one that does replaces them all.
	path := fmt.Sprintf("/disposals/%v", d.body["id"])
	put := map[string]any{"device_id": id, "name": "old01", "kind": "server", "serial": "SN-OLD-1", "way": "destroyed", "planned_on": "2026-01-01"}
	o.do("PUT", path, put).want(t, 428)
	r := o.do("PUT", path, put, "If-Match", d.header.Get("ETag")).want(t, 200)
	if r.body["disk_count"] != float64(2) || r.body["late"] != true || r.body["way"] != "destroyed" {
		t.Errorf("after a change without disks: %s", r.raw)
	}
	put["disks"] = []map[string]any{{"name": "sda", "serial": "DISK-A", "erased": "wiped", "erased_on": "2026-01-02", "certificate": "W-17"}}
	r = o.do("PUT", path, put, "If-Match", r.header.Get("ETag")).want(t, 200)
	if r.body["disk_count"] != float64(1) || r.body["unerased"] != float64(0) {
		t.Errorf("after a change of the disks: %s", r.raw)
	}

	// It leaves: a cable in the way is told, and goes with it.
	other := newDevice(t, o, map[string]any{"name": "sw01", "kind": "switch", "rack_id": rack, "position_u": 40})
	o.do("POST", "/cables", map[string]any{"a": map[string]any{"device_id": id, "port": "eth0"}, "b": map[string]any{"device_id": other, "port": "1"}}).want(t, 201)
	item := func() []map[string]any {
		now := o.do("GET", path, nil).want(t, 200).body
		return []map[string]any{{"id": now["id"], "version": now["version"]}}
	}
	v.do("POST", "/disposals/finish", map[string]any{"items": item()}).want(t, 403)
	o.do("POST", "/disposals/finish", map[string]any{"items": []map[string]any{{"id": d.body["id"], "version": 1}}}).want(t, 409, "version_conflict")
	o.do("POST", "/disposals/finish", map[string]any{"items": item()}).want(t, 409, "in_use")
	o.do("GET", fmt.Sprintf("/devices/%d", id), nil).want(t, 200)
	done := o.do("POST", "/disposals/finish", map[string]any{"items": item(), "with_cables": true, "document": "RC-2026-9", "done_by": "Kim"}).want(t, 200)
	if s := string(done.raw); !strings.Contains(s, `"document":"RC-2026-9"`) || !strings.Contains(s, `"device_id":null`) || strings.Contains(s, `"done_on":null`) {
		t.Errorf("finished: %s", s)
	}
	o.do("GET", fmt.Sprintf("/devices/%d", id), nil).want(t, 404)
	o.do("GET", fmt.Sprintf("/devices/%d", other), nil).want(t, 200)

	// It is found by the number of a disk that was in it, and the lists tell the two states apart.
	for query, n := range map[string]float64{"": 1, "?state=open": 0, "?state=done": 1, "?q=disk-a": 1, "?q=nowhere": 0, "?from=2000-01-01&to=2001-01-01": 0, "?from=2000-01-01": 1} {
		if got := v.do("GET", "/disposals"+query, nil).want(t, 200); got.body["total"] != n {
			t.Errorf("%q: %s, want %v", query, got.raw, n)
		}
	}
	if s := string(v.do("GET", "/search?q=DISK-A", nil).want(t, 200).raw); !strings.Contains(s, `"entity":"disposal"`) || !strings.Contains(s, `"state":"done"`) {
		t.Errorf("the search: %s", s)
	}
	if s := string(v.do("GET", "/disposals/export", nil).want(t, 200).raw); !strings.Contains(s, "disks_not_erased") || !strings.Contains(s, "SN-OLD-1") {
		t.Errorf("the sheet: %s", s)
	}
	if s := string(v.do("GET", "/disposals/export?rows=disks", nil).want(t, 200).raw); !strings.Contains(s, "DISK-A") || !strings.Contains(s, "W-17") {
		t.Errorf("the sheet of the disks: %s", s)
	}
	if x := v.do("GET", "/disposals/export?rows=disks&format=xlsx", nil).want(t, 200); !bytes.HasPrefix(x.raw, []byte("PK")) {
		t.Error("the sheet is no XLSX")
	}
	for _, want := range []string{`"action":"disposal.finish"`, `"entity":"disposal"`} {
		if s := string(o.do("GET", "/audit?entity=disposal", nil).want(t, 200).raw); !strings.Contains(s, want) {
			t.Errorf("no %s in the audit log: %s", want, s)
		}
	}
	o.do("DELETE", path, nil, "If-Match", fmt.Sprintf(`"%v"`, item()[0]["version"])).want(t, 204)
}

// Many at once are all written down or none, and the devices may stay on record.
func TestDisposals(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	rack := aRack(t, a, "A01")
	var ids []int64
	for i := range 3 {
		ids = append(ids, newDevice(t, o, map[string]any{"name": fmt.Sprintf("n%d", i), "kind": "server", "rack_id": rack, "position_u": i + 1}))
	}
	o.do("POST", "/disposals", map[string]any{"device_id": ids[2]}).want(t, 201)
	if r := o.do("POST", "/disposals/batch", map[string]any{"device_ids": ids, "way": "sold"}).want(t, 409, "in_use"); !strings.Contains(string(r.raw), "n2") {
		t.Errorf("which is in the way: %s", r.raw)
	}
	if r := o.do("GET", "/disposals", nil).want(t, 200); r.body["total"] != float64(1) {
		t.Errorf("some of them were written down: %s", r.raw)
	}
	many := o.do("POST", "/disposals/batch", map[string]any{"device_ids": []int64{ids[0], ids[1], ids[0]}, "way": "sold", "receiver": "Buyer"}).want(t, 201)
	if many.body["total"] != float64(2) {
		t.Fatalf("many: %s", many.raw)
	}
	var items []map[string]any
	for _, x := range many.body["items"].([]any) {
		m := x.(map[string]any)
		items = append(items, map[string]any{"id": m["id"], "version": m["version"]})
	}
	r := o.do("POST", "/disposals/finish", map[string]any{"items": items, "done_on": "2026-02-03", "keep_devices": true}).want(t, 200)
	if n := strings.Count(string(r.raw), `"done_on":"2026-02-03"`); n != 2 || !strings.Contains(string(r.raw), `"receiver":"Buyer"`) {
		t.Errorf("finished: %s", r.raw)
	}
	o.do("GET", fmt.Sprintf("/devices/%d", ids[0]), nil).want(t, 200)
	// Once it has left, it may be written down again: it came back.
	o.do("POST", "/disposals", map[string]any{"device_id": ids[0]}).want(t, 201)
	// Deleted by hand, the device leaves its record, whose version changes with that.
	dev := o.do("GET", fmt.Sprintf("/devices/%d", ids[2]), nil).want(t, 200)
	o.do("DELETE", fmt.Sprintf("/devices/%d", ids[2]), nil, "If-Match", dev.header.Get("ETag")).want(t, 204)
	if s := string(o.do("GET", "/disposals?state=open&q=n2", nil).want(t, 200).raw); !strings.Contains(s, `"device_id":null`) || !strings.Contains(s, `"version":2`) {
		t.Errorf("after its device was deleted: %s", s)
	}
}

// The proof of what was done with a disk has its day, and goes with what it was of.
func TestDisposalDisks(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	id := newDevice(t, o, map[string]any{"name": "old01", "kind": "server", "rack_id": aRack(t, a, "A01"), "position_u": 7})
	today := a.do("GET", "/warranties", nil).want(t, 200).body["today"]
	// Written down before anything was collected of it.
	d := o.do("POST", "/disposals", map[string]any{"device_id": id}).want(t, 201)
	path := fmt.Sprintf("/disposals/%v", d.body["id"])
	saw := func(serials ...string) {
		var rows []map[string]any
		for i, s := range serials {
			rows = append(rows, map[string]any{"name": fmt.Sprintf("sd%c", 'a'+i), "model": "ST4000", "serial": s, "size_bytes": 4000787030016.0, "rotational": true, "transport": "sata"})
		}
		e.saw(id, &store.Observation{Facts: map[string]any{"storage.disks": rows}})
	}
	unlisted := func(want ...string) {
		t.Helper()
		var got []string
		list, _ := o.do("GET", path, nil).want(t, 200).body["unlisted_disks"].([]any)
		for _, k := range list {
			got = append(got, k.(map[string]any)["serial"].(string))
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("not in the record: %v, want %v", got, want)
		}
	}
	unlisted()
	saw("DISK-A", "DISK-B")
	unlisted("DISK-A", "DISK-B")
	put := func(disk map[string]any) reply {
		t.Helper()
		now := o.do("GET", path, nil).want(t, 200)
		return o.do("PUT", path, map[string]any{"device_id": id, "disks": []any{disk}}, "If-Match", now.header.Get("ETag")).want(t, 200)
	}
	disk := func(r reply) map[string]any { return r.body["disks"].([]any)[0].(map[string]any) }
	k := disk(put(map[string]any{"name": "sda", "serial": "DISK-A", "erased": "wiped", "erased_by": "Kim", "certificate": "W-1"}))
	if k["erased_on"] != today {
		t.Errorf("wiped on %v, want today", k["erased_on"])
	}
	unlisted("DISK-B")
	k["erased"] = "none"
	if k = disk(put(k)); k["erased_on"] != nil || k["erased_by"] != nil || k["certificate"] != nil {
		t.Errorf("nothing was done with it, and there is proof of it: %v", k)
	}
	now := o.do("GET", path, nil).want(t, 200)
	for _, day := range []string{"2199-01-01", "1950-01-01"} {
		o.do("PUT", path, map[string]any{"device_id": id, "disks": []any{map[string]any{"erased": "wiped", "erased_on": day}}}, "If-Match", now.header.Get("ETag")).want(t, 422)
		o.do("POST", "/disposals/finish", map[string]any{"items": []any{map[string]any{"id": now.body["id"], "version": now.body["version"]}}, "done_on": day}).want(t, 422)
	}
	o.do("GET", fmt.Sprintf("/devices/%d", id), nil).want(t, 200)

	// A record without a disk gets those that were seen, as nobody can ask the device any more.
	now = o.do("PUT", path, map[string]any{"device_id": id, "disks": []any{}}, "If-Match", now.header.Get("ETag")).want(t, 200)
	done := o.do("POST", "/disposals/finish", map[string]any{"items": []any{map[string]any{"id": now.body["id"], "version": now.body["version"]}}}).want(t, 200)
	if s := string(done.raw); !strings.Contains(s, `"disk_count":2`) || !strings.Contains(s, `"unerased":2`) {
		t.Errorf("once it has left: %s", s)
	}
	unlisted()
}

// The team of a device is told with its records, for the page to know whose they are.
func TestLeavingOfATeam(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	team := a.do("POST", "/teams", map[string]any{"name": "Storage"}).want(t, 201).body["id"]
	id := newDevice(t, a, map[string]any{"name": "st01", "kind": "storage", "rack_id": aRack(t, a, "A01"), "position_u": 7, "team_id": team})
	want := fmt.Sprintf(`"team_id":%v`, team)
	if r := a.do("POST", "/rmas", map[string]any{"vendor": "Example", "items": []any{map[string]any{"device_id": id}}}).want(t, 201); !strings.Contains(string(r.raw), want) {
		t.Errorf("the return: %s", r.raw)
	}
	a.do("POST", "/disposals", map[string]any{"device_id": id}).want(t, 201)
	if r := a.do("GET", "/disposals", nil).want(t, 200); !strings.Contains(string(r.raw), want) {
		t.Errorf("the disposal: %s", r.raw)
	}
}
