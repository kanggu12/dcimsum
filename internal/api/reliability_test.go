package api

import (
	"archive/zip"
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/example"
)

// The example has a year behind it: its numbers, what the settings change in them, a target of its own and the files.
func TestReliabilityOfTheExample(t *testing.T) {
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
	r := a.do("GET", "/reliability?days=90", nil).want(t, 200)
	if num(t, r.body, "all", "devices") < 80 || num(t, r.body, "all", "availability") < 99 || num(t, r.body, "all", "availability") >= 100 || num(t, r.body, "all", "issues") < 10 {
		t.Errorf("%v", r.body["all"])
	}
	if num(t, r.body, "all", "repair", "median_s") <= 0 || num(t, r.body, "all", "ack", "count") < 5 || r.body["filling"] != false {
		t.Errorf("%v", r.body["all"])
	}
	// The day that the switch of a rack failed is among the longest, and the longest comes first.
	outages, leaf := r.body["outages"].([]any), false
	for i, o := range outages {
		leaf = leaf || o.(map[string]any)["device"] == "leaf-a04"
		if i > 0 && num(t, o, "seconds") > num(t, outages[i-1], "seconds") {
			t.Errorf("%v after %v", o, outages[i-1])
		}
	}
	if !leaf {
		t.Errorf("%v", outages)
	}
	if n := len(r.body["months"].([]any)); n != 12 {
		t.Errorf("%d months", n)
	}
	year := a.do("GET", "/reliability?months=12&month="+time.Now().UTC().Format("2006-01"), nil).want(t, 200)
	if year.body["part_of"] != "month" || len(year.body["parts"].([]any)) != 12 {
		t.Errorf("%v of %v", len(year.body["parts"].([]any)), year.body["part_of"])
	}
	// By the hours of work there is less time that counts.
	hours := num(t, r.body, "all", "counted_s")
	set := func(values map[string]any, code int) {
		t.Helper()
		v := a.do("GET", "/settings", nil).want(t, 200).body["version"]
		a.do("PUT", "/settings", map[string]any{"values": values}, "If-Match", etag(int64(v.(float64)))).want(t, code)
	}
	set(map[string]any{"reliability.hours": "work", "reliability.target": "99.95", "reliability.brief_min": 0}, 200)
	r = a.do("GET", "/reliability?days=90", nil).want(t, 200)
	if got := num(t, r.body, "all", "counted_s"); got > hours*0.35 || got < hours*0.2 {
		t.Errorf("%v s of %v", got, hours)
	}
	if num(t, r.body, "all", "target") != 99.95 || num(t, r.body, "all", "brief") != 0 || num(t, r.body, "rules", "brief_minutes") != 0 {
		t.Errorf("%v %v", r.body["rules"], r.body["all"])
	}
	for key, v := range map[string]any{"reliability.target": "100", "reliability.work_days": "mon,funday", "reliability.work_from": "9", "reliability.hours": "never"} {
		set(map[string]any{key: v}, 422)
	}

	sites := a.do("GET", "/sites", nil).want(t, 200).body["items"].([]any)
	site := num(t, sites[0], "id")
	a.do("PUT", "/reliability/targets", map[string]any{"site_id": site, "target": 99.5}).want(t, 200)
	if v := a.do("GET", "/reliability/targets", nil).want(t, 200).body["items"].([]any); len(v) != 1 || v[0].(map[string]any)["name"] != "Example campus" {
		t.Errorf("%v", v)
	}
	a.do("PUT", "/reliability/targets", map[string]any{"site_id": site, "target": 100}).want(t, 422)
	a.do("PUT", "/reliability/targets", map[string]any{"target": 99}).want(t, 422)
	a.do("PUT", "/reliability/targets", map[string]any{"site_id": site, "target": 0}).want(t, 200)

	for sheet, want := range map[string]string{"places": "kind,site,name,devices", "months": "month,devices", "devices": "name,kind,manufacturer", "outages": "device,room,rack,issue"} {
		f := a.do("GET", "/reliability/export?days=90&sheet="+sheet, nil).want(t, 200)
		if !strings.Contains(string(f.raw), want) {
			t.Errorf("%s: %.200s", sheet, f.raw)
		}
		if f := a.do("GET", "/reliability/export?days=90&format=xlsx&sheet="+sheet, nil).want(t, 200); !strings.HasPrefix(string(f.raw), "PK") {
			t.Errorf("%s: %.20q", sheet, f.raw)
		}
	}
	book := a.do("GET", "/reliability/export?days=90&format=xlsx", nil).want(t, 200)
	z, err := zip.NewReader(bytes.NewReader(book.raw), int64(len(book.raw)))
	if err != nil {
		t.Fatal(err)
	}
	sheets := 0
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "xl/worksheets/") {
			sheets++
		}
	}
	if sheets != 4 {
		t.Errorf("%d sheets in a workbook of all of it", sheets)
	}
	for _, q := range []string{"month=2027-13", "days=0", "days=400", "month=2199-01", "months=3", "month=2026-01&days=3", "level=warning"} {
		a.do("GET", "/reliability?"+q, nil).want(t, 422)
	}

	// The same thirty days for Prometheus, of all hours: on some days of the year none of what was away was so in those of work.
	set(map[string]any{"reliability.hours": "always"}, 200)
	token := a.do("POST", "/tokens", map[string]any{"name": "scrape", "scope": "viewer"}).want(t, 201).body["text"].(string)
	req := httptest.NewRequest("GET", "/metrics", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	e.srv.Metrics().ServeHTTP(rec, req)
	for _, l := range []string{`dcimsum_availability_ratio{of="all"} 0.99`, `dcimsum_availability_target_ratio{of="room",site="`, `dcimsum_allowed_downtime_used_ratio{of="team",team="`, `dcimsum_mttr_seconds{of="all"} `, `dcimsum_mtta_seconds{of="all"} `, `dcimsum_mtbf_seconds{of="all"} `} {
		if !strings.Contains(rec.Body.String(), "\n"+l) {
			_, lines, _ := strings.Cut(rec.Body.String(), "dcimsum_availability_ratio")
			t.Errorf("no line %s in %.400s", l, lines)
		}
	}

	// The example goes, and its year with it.
	a.do("POST", "/example/remove", nil).want(t, 200)
	if r := a.do("GET", "/reliability?days=90", nil).want(t, 200); num(t, r.body, "all", "devices") != 0 || r.body["since"] != nil {
		t.Errorf("%v since %v", r.body["all"], r.body["since"])
	}
}
