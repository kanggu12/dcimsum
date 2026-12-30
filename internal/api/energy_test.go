package api

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/example"
)

// num is a number in an answer, by its path; one that is not there fails the test.
func num(t *testing.T, v any, path ...string) float64 {
	t.Helper()
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("%v: no %s in %v", path, k, v)
		}
		v = m[k]
	}
	n, ok := v.(float64)
	if !ok {
		t.Fatalf("%v is %v", path, v)
	}
	return n
}

// A room draws 1 kW through the whole of last month, by the clocks of Seoul, and its bill is of half as much again. The
// report, its spreadsheet and the audit log say so.
func TestEnergyFromBillToReport(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	site := int64(a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201).body["id"].(float64))
	room := int64(a.do("POST", "/rooms", map[string]any{"site_id": site, "name": "Hall A", "width_mm": 12000, "depth_mm": 9000}).want(t, 201).body["id"].(float64))
	seoul, err := time.LoadLocation("Asia/Seoul")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(seoul)
	begin := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, seoul)
	end := begin.AddDate(0, 1, 0)
	month := begin.Format("2006-01")
	first, last := begin.Unix()/3600, end.Unix()/3600-1
	hours := float64(last - first + 1)
	if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		// With an hour on either side, which is of another month here and would be of this one in UTC.
		for h := first - 1; h <= last+1; h++ {
			for _, k := range []struct {
				kind string
				id   int64
			}{{"room", room}, {"all", 0}} {
				if _, err := tx.Exec("INSERT INTO place_hours (kind, place_id, hour, watts, peak, devices, metered) VALUES (?, ?, ?, 1000, 1200, 1, 0)", k.kind, k.id, h); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec("INSERT INTO meta (key, value) VALUES ('places.rolled', ?)", fmt.Sprintf("%d %d", 0, last+1))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	bills := func(c *client, version any, kwh, cost any) reply {
		b := map[string]any{"month": month, "kwh": kwh, "cost": cost, "note": "Invoice 17"}
		if version != nil {
			b["version"] = version
		}
		return c.do("PUT", "/energy/bills", map[string]any{"site_id": site, "bills": []any{b}})
	}
	r := bills(a, 0, hours*1.5, nil).want(t, 200)
	if r.body["count"] != 1.0 && r.body["total"] != 1.0 && len(r.body["items"].([]any)) != 1 {
		t.Errorf("%s", r.raw)
	}
	// Made from what is no longer so.
	bills(a, 0, 1, nil).want(t, 409)
	bills(e.user(a, "viewer", "viewer"), nil, 1, nil).want(t, 403)

	report := func(q string) (all, one map[string]any, body map[string]any) {
		t.Helper()
		body = a.do("GET", "/energy?"+q, nil).want(t, 200).body
		for _, p := range body["places"].([]any) {
			p := p.(map[string]any)
			if p["kind"] == "all" {
				all = p
			}
			if p["kind"] == "site" {
				one = p
			}
		}
		return all, one, body
	}
	all, one, body := report("from=" + month + "&to=" + month)
	if body["zone"] != "Asia/Seoul" || body["price"] != nil || len(body["places"].([]any)) != 3 {
		t.Errorf("%v", body)
	}
	for _, p := range []map[string]any{all, one} {
		if num(t, p, "it_kwh") != hours || num(t, p, "pue") != 1.5 || num(t, p, "hours") != hours || num(t, p, "peak_w") != 1200 || p["cost"] != nil || p["co2_kg"] != nil {
			t.Errorf("%v", p)
		}
	}
	// With a price, and what the grid gives off. Neither is a number of any kind.
	set := func(key, value string) reply {
		return a.do("PUT", "/settings", map[string]any{"values": map[string]any{key: value}}, "If-Match", a.do("GET", "/settings", nil).header.Get("ETag"))
	}
	for key, wrong := range map[string][]string{"energy.price": {"-1", "0,18", "1e3", "NaN", "a lot"}, "energy.co2": {"-4", " 400"}, "energy.currency": {"dollars", "usd", "$"}} {
		for _, v := range wrong {
			set(key, v).want(t, 422)
		}
	}
	set("energy.price", "0.2").want(t, 200)
	set("energy.currency", "USD").want(t, 200)
	set("energy.co2", "400").want(t, 200)
	all, _, body = report("from=" + month + "&to=" + month)
	near := func(what string, got, want float64) {
		t.Helper()
		if got-want > 0.01 || want-got > 0.01 {
			t.Errorf("%s is %v, want %v", what, got, want)
		}
	}
	near("the cost", num(t, all, "cost"), hours*1.5*0.2)
	near("the carbon dioxide", num(t, all, "co2_kg"), hours*1.5*0.4)
	if body["currency"] != "USD" || num(t, body, "price") != 0.2 {
		t.Errorf("%v", body)
	}
	// What the bill cost comes before the price.
	bills(a, 1, hours*1.5, 77).want(t, 200)
	all, _, _ = report("from=" + month + "&to=" + month)
	near("the cost by the bill", num(t, all, "cost"), 77)

	// Twelve months by themselves, which end with the one that is under way.
	_, _, body = report("")
	if months := body["places"].([]any)[0].(map[string]any)["months"].([]any); len(months) != 12 || body["to"] != now.Format("2006-01") {
		t.Errorf("%d months to %v", len(months), body["to"])
	}

	sheet := string(a.do("GET", "/energy/export?from="+month+"&to="+month, nil).want(t, 200).raw)
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(sheet, "\ufeff")), "\r\n")
	if len(lines) != 4 || lines[0] != "month,kind,site,room,it_kwh,average_w,peak_w,hours,hours_of,facility_kwh,facility_from,facility_hours,rooms_known,rooms,pue,total_kwh,cost,cost_partly,currency,co2_kg" {
		t.Errorf("%s", sheet)
	} else if want := fmt.Sprintf("%s,site,Main,,%v,1000,1200,%v,%v,%v,bill,,1,1,1.5,%v,77,", month, hours, hours, hours, hours*1.5, hours*1.5); !strings.HasPrefix(lines[2], want) {
		t.Errorf("%s, want %s", lines[2], want)
	}
	if x := a.do("GET", "/energy/export?format=xlsx", nil).want(t, 200); !strings.HasPrefix(string(x.raw), "PK") || !strings.Contains(x.header.Get("Content-Disposition"), ".xlsx") {
		t.Errorf("%s", x.header.Get("Content-Disposition"))
	}

	// Taken away again, and what was done is in the log with what it was.
	a.do("PUT", "/energy/bills", map[string]any{"site_id": site, "bills": []any{map[string]any{"month": month, "kwh": nil}}}).want(t, 200)
	if n := len(a.do("GET", fmt.Sprintf("/energy/bills?site=%d", site), nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Errorf("%d bills are left", n)
	}
	log := a.do("GET", "/audit?entity=site", nil).want(t, 200).body["items"].([]any)
	last3 := log[0].(map[string]any)
	if len(log) != 4 || last3["action"] != "site.energy_bills" || last3["summary"] != "Main" {
		t.Errorf("%v", log)
	}
	entry := a.do("GET", fmt.Sprintf("/audit/%v", last3["id"]), nil).want(t, 200)
	if !strings.Contains(string(entry.raw), "Invoice 17") {
		t.Errorf("%s", entry.raw)
	}
	// Named by neither or by both.
	a.do("PUT", "/energy/bills", map[string]any{"bills": []any{map[string]any{"month": month, "kwh": 1}}}).want(t, 422)
	a.do("PUT", "/energy/meters", map[string]any{"site_id": site, "room_id": room, "devices": []int64{}}).want(t, 422)
	a.do("GET", fmt.Sprintf("/energy/bills?site=%d&room=%d", site, room), nil).want(t, 422)
}

// The example comes with a year of its site's bills and of what its rooms drew, a meter, and a price: every month of its
// report has a PUE. With the example all of it goes.
func TestExampleEnergy(t *testing.T) {
	e := newEnv(t)
	world, err := example.New(examples.Example, e.st.MadeByExample)
	if err != nil {
		t.Fatal(err)
	}
	world.Know(e.st)
	e.srv.cfg.Example, e.srv.cfg.Machines = examples.Example, world
	a := e.client()
	a.csrf = a.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(t, 200).body["csrf"].(string)
	a.do("POST", "/setup/finish", map[string]any{"start": "example"}).want(t, 200)
	r := a.do("GET", "/energy", nil).want(t, 200)
	places := r.body["places"].([]any)
	all := places[0].(map[string]any)
	if len(places) != 4 || num(t, all, "months_known") < 11 || r.body["currency"] != "USD" {
		t.Fatalf("%.2000s", r.raw)
	}
	months := all["months"].([]any)
	for i, m := range months[:11] {
		if num(t, m, "facility_kwh") < 10000 || num(t, m, "cost") < 1000 {
			t.Errorf("month %d: %v", i, m)
		}
	}
	// Of twelve months, or of eleven in the first hours of one. A room draws about the same all year, and what cools it
	// more in the summer.
	pues, lowest, highest := 0, math.Inf(1), 0.0
	for i, m := range months {
		m := m.(map[string]any)
		if p, ok := m["pue"].(float64); ok {
			if pues++; p < 1.2 || p > 1.5 {
				t.Errorf("month %d has a PUE of %v: %v", i, p, m)
			}
		}
		if i < 11 {
			if m["hours"] != m["hours_of"] {
				t.Errorf("month %d: %v of %v hours", i, m["hours"], m["hours_of"])
			}
			lowest, highest = min(lowest, m["average_w"].(float64)), max(highest, m["average_w"].(float64))
		}
	}
	if pues < 11 || highest > lowest*1.1 {
		t.Errorf("%d months with a PUE, and from %.0f to %.0f W: %v", pues, lowest, highest, months)
	}
	a.do("POST", "/example/remove", nil).want(t, 200)
	r = a.do("GET", "/energy", nil).want(t, 200)
	if r.body["currency"] != nil || r.body["price"] != nil || len(r.body["places"].([]any)) != 1 || len(a.do("GET", "/energy/bills", nil).want(t, 200).body["items"].([]any)) != 0 {
		t.Errorf("after the example is gone: %.2000s", r.raw)
	}
	// What it all drew stayed, and stood in the report of an installation that went on with rooms of its own.
	var hours int
	if err := e.st.Read().QueryRow("SELECT count(*) FROM place_hours").Scan(&hours); err != nil || hours != 0 {
		t.Errorf("%d hours of places are left, %v", hours, err)
	}
}
