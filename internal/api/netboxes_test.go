package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
)

// field is the field that a refused request got wrong.
func (r reply) field() string {
	if list, _ := r.body["fields"].([]any); len(list) > 0 {
		return list[0].(map[string]any)["field"].(string)
	}
	return ""
}

// runNetBox runs a followed NetBox and gives its run with the report.
func (c *client) runNetBox(t *testing.T, path string) map[string]any {
	t.Helper()
	job := c.do("POST", path+"/run", nil).want(t, 202).body["job_id"].(float64)
	for range 200 {
		j := c.do("GET", fmt.Sprintf("/jobs/%v", job), nil).want(t, 200).body
		if s := j["state"]; s == "queued" || s == "running" {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		run := c.do("GET", path+"/runs?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
		if run["job_id"] != job {
			t.Fatalf("job %v left no run: %v", job, j)
		}
		return c.do("GET", fmt.Sprintf("/netbox-runs/%v", run["id"]), nil).want(t, 200).body
	}
	t.Fatal("the run does not end")
	return nil
}

// A NetBox is followed: tried, added, run, changed on both sides and run again, with what that did
// and what was kept, and an entry in the audit log for a run that changed something and for no other.
func TestFollowNetBox(t *testing.T) {
	nb := netboxtest.Serve(t)
	e := newEnv(t)
	a := e.setup()
	in := map[string]any{"name": "Main", "url": nb.URL + "/api/", "token": netboxtest.Token, "partly": true}

	// It is on this host, which the server reads only when it was started to.
	if r := a.do("POST", "/netboxes", in).want(t, 422); !strings.Contains(string(r.raw), "--allow-this-host") {
		t.Fatalf("%s", r.raw)
	}
	e.srv.cfg.AllowThisHost = true

	// Before it is stored, what its first run would do.
	tried := a.do("POST", "/netboxes/preview", in).want(t, 200)
	devices := tried.body["counts"].(map[string]any)["device"].(map[string]any)
	if tried.body["applied"] != false || devices["created"] != 52.0 || tried.body["problems_total"] != 93.0 || tried.body["netbox_version"] != "4.7.7" {
		t.Fatalf("%.1500s", tried.raw)
	}
	if c := tried.body["changes"].([]any)[0].(map[string]any); c["id"] != 0.0 || c["did"] != "created" {
		t.Errorf("something that is not there has a number: %v", c)
	}
	bad := map[string]any{"name": "Main", "url": nb.URL, "token": "of nobody", "partly": true}
	if r := a.do("POST", "/netboxes/preview", bad).want(t, 422, "invalid"); r.field() != "token" || strings.Contains(string(r.raw), "of nobody") {
		t.Errorf("%s", r.raw)
	}
	for _, missing := range []string{"token", "url", "partly"} {
		half := map[string]any{"name": "Main", "url": nb.URL, "token": netboxtest.Token, "partly": true}
		delete(half, missing)
		for _, path := range []string{"/netboxes", "/netboxes/preview"} {
			if r := a.do("POST", path, half).want(t, 422); !strings.Contains(string(r.raw), missing) {
				t.Errorf("without %s: %s", missing, r.raw)
			}
		}
	}
	a.do("POST", "/netboxes", map[string]any{"name": "x", "url": nb.URL, "token": "x", "partly": true, "ca": "no certificate"}).want(t, 422, "invalid")
	a.do("POST", "/netboxes", map[string]any{"name": "x", "url": nb.URL, "token": "x", "partly": true, "every_hours": 169}).want(t, 422)

	made := a.do("POST", "/netboxes", in).want(t, 201)
	path := fmt.Sprintf("/netboxes/%v", made.body["id"])
	if made.body["url"] != nb.URL || made.body["has_secret"] != true || made.body["differences"] != "keep" || made.body["next_at"] != nil || made.body["last_run"] != nil ||
		strings.Contains(string(made.raw), netboxtest.Token) {
		t.Fatalf("%s", made.raw)
	}
	a.do("POST", "/netboxes", in).want(t, 409, "taken")

	// Without leaving anything out, a run stores nothing and says why.
	etagOf := func() string { return a.do("GET", path, nil).want(t, 200).header.Get("ETag") }
	strict := map[string]any{"name": "Main", "url": nb.URL, "partly": false}
	a.do("PUT", path, strict, "If-Match", etagOf()).want(t, 200)
	run := a.runNetBox(t, path)
	if run["outcome"] != "refused" || run["problems"] != 93.0 || run["created"] != 0.0 || e.do(a, "/overview")["devices"] != 0.0 {
		t.Fatalf("%v", run["outcome"])
	}
	strict["partly"] = true
	a.do("PUT", path, strict, "If-Match", etagOf()).want(t, 200)
	run = a.runNetBox(t, path)
	if run["outcome"] != "partly" || run["actor"] != "admin" || e.do(a, "/overview")["devices"] != 52.0 {
		t.Fatalf("%v %v", run["outcome"], run["actor"])
	}
	runs := func() int {
		return len(a.do("GET", "/audit?entity=netbox&action=run", nil).want(t, 200).body["items"].([]any))
	}
	if runs() != 1 {
		t.Errorf("%d entries of runs", runs())
	}
	if r := a.do("GET", "/audit?q=Main%3A+dmi01-akron-spare01&entity=device", nil).want(t, 200); len(r.body["items"].([]any)) != 1 {
		t.Errorf("the device in the audit log: %s", r.raw)
	}

	// The next run has nothing to do, and one after changes there and here takes in the first and keeps
	// the second.
	if run = a.runNetBox(t, path); run["created"] != 0.0 || run["updated"] != 0.0 || runs() != 1 {
		t.Errorf("a second run: %v", run)
	}
	device := a.do("GET", "/devices?q=dmi01-akron-srv01", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	dpath := fmt.Sprintf("/devices/%v", device["id"])
	now := a.do("GET", dpath, nil).want(t, 200)
	body := map[string]any{"recorded_serial": "SN-of-a-person"}
	for _, f := range []string{"name", "kind", "status", "role_id", "rack_id", "position_u", "height_u", "face", "full_depth", "host_ip", "bmc_address",
		"recorded_manufacturer", "recorded_model", "asset_tag", "description", "tags"} {
		body[f] = now.body[f]
	}
	a.do("PUT", dpath, body, "If-Match", now.header.Get("ETag")).want(t, 200)
	nb.Change(t, "dcim/devices", func(list []map[string]any) []map[string]any {
		out := list[:0]
		for _, d := range list {
			switch d["name"] {
			case "dmi01-akron-srv01":
				d["serial"], d["description"] = "SN-of-netbox", "from NetBox"
			case "dmi01-akron-spare01":
				continue
			}
			out = append(out, d)
		}
		return out
	})
	// A preview says it and changes nothing.
	would := a.do("POST", path+"/preview", nil).want(t, 200).body
	run = a.runNetBox(t, path)
	for what, rep := range map[string]map[string]any{"the preview": would, "the run": run["report"].(map[string]any)} {
		changes, kept, gone := fmt.Sprint(rep["changes"]), fmt.Sprint(rep["kept"]), fmt.Sprint(rep["gone"])
		if rep["changes_total"] != 1.0 || !strings.Contains(changes, "to:from NetBox") || rep["kept_total"] != 1.0 || !strings.Contains(kept, "here:SN-of-a-person") ||
			!strings.Contains(kept, "there:SN-of-netbox") || !strings.Contains(gone, "dmi01-akron-spare01") {
			t.Errorf("%s: %s %s %s", what, changes, kept, gone)
		}
	}
	if d := a.do("GET", dpath, nil).want(t, 200).body; d["recorded_serial"] != "SN-of-a-person" || d["description"] != "from NetBox" {
		t.Errorf("%v %v", d["recorded_serial"], d["description"])
	}
	a.do("GET", "/devices?q=dmi01-akron-spare01", nil).want(t, 200)
	if runs() != 2 {
		t.Errorf("%d entries of runs", runs())
	}
	if l := a.do("GET", path, nil).want(t, 200).body["last_run"].(map[string]any); l["gone"] != 1.0 || l["kept"] != 1.0 || l["updated"] != 1.0 {
		t.Errorf("%v", l)
	}

	// The token goes to no other address than the one it was given for.
	other := netboxtest.Serve(t)
	moved := map[string]any{"name": "Main", "url": other.URL, "partly": true, "id": made.body["id"]}
	if r := a.do("POST", "/netboxes/preview", moved).want(t, 422, "required"); r.field() != "token" {
		t.Errorf("%s", r.raw)
	}
	delete(moved, "id")
	if r := a.do("PUT", path, moved, "If-Match", etagOf()).want(t, 422, "required"); r.field() != "token" {
		t.Errorf("%s", r.raw)
	}
	if len(other.Requests) != 0 {
		t.Errorf("sent %v", other.Requests)
	}
	// Nor to its address under TLS of someone's own: another certificate authority, or none checked.
	for field, value := range map[string]any{"ca": testCA(t), "insecure_tls": true} {
		tls := map[string]any{"name": "Main", "url": nb.URL, "partly": true, "id": made.body["id"], field: value}
		if r := a.do("POST", "/netboxes/preview", tls).want(t, 422, "required"); r.field() != "token" {
			t.Errorf("%s: %s", field, r.raw)
		}
		delete(tls, "id")
		if r := a.do("PUT", path, tls, "If-Match", etagOf()).want(t, 422, "required"); r.field() != "token" {
			t.Errorf("%s: %s", field, r.raw)
		}
	}
	// A preview with other settings uses the stored token and what came from it before.
	wins := map[string]any{"name": "Main", "url": nb.URL, "partly": true, "differences": "netbox", "id": made.body["id"]}
	if r := a.do("POST", "/netboxes/preview", wins).want(t, 200); r.body["changes_total"] != 1.0 || r.body["kept_total"] != 0.0 {
		t.Errorf("%.1500s", r.raw)
	}

	// What it says is for admins.
	op := e.user(a, "olga", "operator")
	op.do("GET", "/netboxes", nil).want(t, 403)
	op.do("POST", path+"/run", nil).want(t, 403)

	// A refused token is a run that failed, with why; what was taken in stays.
	nb.Auth = "Bearer of another"
	run = a.runNetBox(t, path)
	if run["outcome"] != "failed" || run["error"] != "auth" || run["report"] != nil {
		t.Errorf("%v", run)
	}
	if r := a.do("POST", path+"/preview", nil).want(t, 422, "invalid"); r.field() != "token" {
		t.Errorf("%s", r.raw)
	}
	if v := a.do("GET", path, nil).want(t, 200).body; v["outcome"] != "failed" || v["next_at"] != nil || v["software"] != "4.7.7" {
		t.Errorf("%v", v)
	}
	a.do("DELETE", path, nil, "If-Match", etagOf()).want(t, 204)
	if e.do(a, "/overview")["devices"] != 52.0 {
		t.Error("what came from it went with it")
	}
	a.do("GET", path, nil).want(t, 404)

	// Nothing stored or answered has the token.
	var n int
	for _, table := range []string{"netboxes", "audit", "jobs"} {
		rows, err := e.st.Read().QueryContext(context.Background(), "SELECT * FROM "+table)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			row := make([]any, len(cols))
			for i := range row {
				row[i] = new(any)
			}
			if err := rows.Scan(row...); err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(row)
			if n++; strings.Contains(string(b), "0123456789abcdefghijklmnop") {
				t.Errorf("%s has the token: %s", table, b)
			}
		}
		rows.Close()
	}
	if n == 0 {
		t.Error("nothing was looked at")
	}
}
