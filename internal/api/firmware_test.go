package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// The versions there are, the wanted one said, changed and forgotten, the devices that differ, and their issues.
func TestFirmware(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v, o := e.user(a, "vera", "viewer"), e.user(a, "otto", "operator")
	for i, version := range []string{"2.9.4", "2.14.1", "2.9.4"} {
		id := int64(o.do("POST", "/devices", map[string]any{"name": fmt.Sprintf("srv%d", i+1), "kind": "server", "recorded_manufacturer": "Dell", "recorded_model": "PowerEdge R760"}).want(t, 201).body["id"].(float64))
		e.saw(id, &store.Observation{Facts: map[string]any{"bios.version": version, "storage.disks": []any{map[string]any{"name": "sda", "model": "GOODDISK 7T", "revision": "GDC5602Q"}}}})
	}
	// said is the list, a line for each model with its versions.
	said := func(c *client, query string) string {
		t.Helper()
		var b strings.Builder
		for _, x := range c.do("GET", "/firmware"+query, nil).want(t, 200).body["items"].([]any) {
			m := x.(map[string]any)
			fmt.Fprintf(&b, "%v %v %v/%v:", m["part"], m["model"], m["differ"], m["devices"])
			for _, y := range m["versions"].([]any) {
				y := y.(map[string]any)
				fmt.Fprintf(&b, " %v=%v", y["version"], y["devices"])
			}
			b.WriteString("; ")
		}
		return b.String()
	}
	is := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	is("the list", said(v, ""), "bios PowerEdge R760 0/3: 2.9.4=2 2.14.1=1; disk GOODDISK 7T 0/3: GDC5602Q=3; ")
	is("a part", said(v, "?part=disk"), "disk GOODDISK 7T 0/3: GDC5602Q=3; ")
	is("words", said(v, "?q=r760+dell"), "bios PowerEdge R760 0/3: 2.9.4=2 2.14.1=1; ")
	is("what differs", said(v, "?differ=true"), "")
	v.do("GET", "/firmware?part=cpu", nil).want(t, 422)

	want := map[string]any{"part": "bios", "manufacturer": "Dell", "model": "PowerEdge R760", "firmware": "2.14.1", "tell": true, "note": "the fix for the memory errors"}
	v.do("POST", "/firmware/wants", want).want(t, 403)
	r := o.do("POST", "/firmware/wants", want).want(t, 201)
	if r.body["rule"] != "least" {
		t.Errorf("%s", r.raw)
	}
	path, tag := fmt.Sprintf("/firmware/wants/%v", r.body["id"]), r.header.Get("ETag")
	o.do("POST", "/firmware/wants", want).want(t, 409, "taken")
	// It is in the list at once, though that is kept while nothing changes, and with the answer the devices have their issues.
	is("what differs", said(v, "?differ=true"), "bios PowerEdge R760 2/3: 2.9.4=2 2.14.1=1; ")
	issues := func() string {
		t.Helper()
		var out []string
		for _, x := range v.do("GET", "/issues?code=life.firmware", nil).want(t, 200).body["items"].([]any) {
			i := x.(map[string]any)
			out = append(out, fmt.Sprintf("%v %v %v: %v; ", i["device_name"], i["level"], i["subject"], i["detail"]))
		}
		slices.Sort(out)
		return strings.Join(out, "")
	}
	is("issues", issues(), "srv1 warning BIOS: 2.9.4, wanted 2.14.1 or later; srv3 warning BIOS: 2.9.4, wanted 2.14.1 or later; ")
	r = v.do("GET", "/firmware/devices?part=bios&manufacturer=Dell+Inc.&model=poweredge+r760&version=2.9.4&limit=1", nil).want(t, 200)
	if one := r.body["items"].([]any); r.body["total"] != 2.0 || len(one) != 1 || one[0].(map[string]any)["device_name"] != "srv1" || one[0].(map[string]any)["wanted"] != "2.14.1" || one[0].(map[string]any)["differs"] != true {
		t.Errorf("%s", r.raw)
	}
	if n := v.do("GET", "/firmware/devices?device=1", nil).want(t, 200).body["total"]; n != 2.0 {
		t.Errorf("%v parts of one device", n)
	}
	if n := v.do("GET", "/firmware/devices?no_model=true", nil).want(t, 200).body["total"]; n != 0.0 {
		t.Errorf("%v parts of no model", n)
	}

	// As sheets.
	csv := func(query string) string {
		return strings.TrimPrefix(string(v.do("GET", "/firmware/export"+query, nil).want(t, 200).raw), "\ufeff")
	}
	is("the versions as a sheet", strings.ReplaceAll(csv("?part=bios"), "\r", ""), "part,manufacturer,model,version,devices,parts,differs,baseline,rule,note,url\n"+
		"bios,Dell,PowerEdge R760,2.9.4,2,2,yes,2.14.1,least,the fix for the memory errors,\nbios,Dell,PowerEdge R760,2.14.1,1,1,,2.14.1,least,the fix for the memory errors,\n")
	is("the devices as a sheet", strings.ReplaceAll(csv("?of=devices&differ=true"), "\r", ""), "device,room,rack,position_u,part,manufacturer,model,slots,version,differs,baseline,rule\n"+
		"srv1,,,,bios,Dell,PowerEdge R760,,2.9.4,yes,2.14.1,least\nsrv3,,,,bios,Dell,PowerEdge R760,,2.9.4,yes,2.14.1,least\n")
	if x := csv("?format=xlsx"); !strings.HasPrefix(x, "PK") {
		t.Errorf("%.20q is no workbook", x)
	}

	// The wrong part was meant: what it was of is looked at too.
	want["part"], want["manufacturer"], want["model"], want["firmware"] = "disk", "", "GOODDISK 7T", "GDC7202Q"
	o.do("PUT", path, want).want(t, 428)
	r = o.do("PUT", path, want, "If-Match", tag).want(t, 200)
	is("issues of the other", issues(), "srv1 warning GOODDISK 7T: GDC5602Q, wanted GDC7202Q or later; srv2 warning GOODDISK 7T: GDC5602Q, wanted GDC7202Q or later; srv3 warning GOODDISK 7T: GDC5602Q, wanted GDC7202Q or later; ")
	o.do("PUT", path, want, "If-Match", tag).want(t, 409, "version_conflict")
	want["firmware"] = "N/A"
	o.do("PUT", path, want, "If-Match", r.header.Get("ETag")).want(t, 422)
	v.do("DELETE", path, nil, "If-Match", r.header.Get("ETag")).want(t, 403)
	o.do("DELETE", path, nil, "If-Match", r.header.Get("ETag")).want(t, 204)
	is("issues of none", issues(), "")
	v.do("GET", path, nil).want(t, 404)

	// The log says who wanted what.
	var log []string
	for _, x := range o.do("GET", "/audit?entity=firmware_want", nil).want(t, 200).body["items"].([]any) {
		x := x.(map[string]any)
		log = append(log, fmt.Sprintf("%v %v %v", x["actor"], x["action"], x["summary"]))
	}
	is("the log", strings.Join(log, "; "), "otto firmware_want.delete GOODDISK 7T GDC7202Q; otto firmware_want.update GOODDISK 7T GDC7202Q; otto firmware_want.create Dell PowerEdge R760 BIOS 2.14.1")
}
