package api

import (
	"bytes"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
)

// A NetBox is read once and taken in whole, or with problems not at all; with skip_problems the
// rest goes in and what was left out is listed. The token is in no log.
func TestImportNetBox(t *testing.T) {
	nb := netboxtest.Serve(t)
	e := newEnv(t)
	// The server's log is kept, to look for the token in it.
	var logs bytes.Buffer
	e.srv.log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	a := e.setup()
	body := map[string]any{"url": nb.URL, "token": netboxtest.Token}

	// Reading a NetBox makes devices and sets nothing secret, but it changes the whole inventory:
	// an admin's to do.
	op := e.user(a, "olga", "operator")
	op.do("POST", "/import/netbox", body).want(t, 403)

	// It stands on this host, which the server reads only when it was started to.
	if r := a.do("POST", "/import/netbox", body).want(t, 422); !strings.Contains(string(r.raw), "--allow-this-host") {
		t.Fatalf("%s", r.raw)
	}
	e.srv.cfg.AllowThisHost = true

	// The demo NetBox has devices with no name and cables to circuits: nothing is stored, and
	// every problem is listed, keyed by its NetBox object.
	r := a.do("POST", "/import/netbox", body).want(t, 200)
	res := r.body["result"].(map[string]any)
	problems := res["problems"].([]any)
	if res["applied"] != false || len(problems) != 93 || r.body["netbox_version"] != "4.7.7" || len(r.body["left_out"].([]any)) != 0 {
		t.Fatalf("%.2000s", r.raw)
	}
	first := problems[0].(map[string]any)
	if first["entity"] != "netbox" || !strings.Contains(first["key"].(string), "(id ") {
		t.Fatalf("%v", first)
	}
	if read := r.body["read"].(map[string]any); read["devices"].(float64) != 76 || read["cables"].(float64) != 111 {
		t.Fatalf("%v", read)
	}
	if len(r.body["notes"].([]any)) != 18 {
		t.Fatalf("%v", r.body["notes"])
	}
	if n := e.do(a, "/overview")["devices"].(float64); n != 0 {
		t.Fatalf("%v devices stored with problems", n)
	}

	// Leaving those out: a dry run says what would go in, then it goes in.
	body["skip_problems"], body["dry_run"] = true, true
	r = a.do("POST", "/import/netbox", body).want(t, 200)
	res = r.body["result"].(map[string]any)
	if res["applied"] != false || len(res["problems"].([]any)) != 0 || len(r.body["left_out"].([]any)) != 93 {
		t.Fatalf("%.2000s", r.raw)
	}
	if c := res["counts"].(map[string]any)["device"].(map[string]any); c["created"].(float64) != 52 {
		t.Fatalf("%v", c)
	}
	body["dry_run"] = false
	r = a.do("POST", "/import/netbox", body).want(t, 200)
	if res := r.body["result"].(map[string]any); res["applied"] != true {
		t.Fatalf("%.2000s", r.raw)
	}
	if n := e.do(a, "/overview")["devices"].(float64); n != 52 {
		t.Fatalf("%v devices", n)
	}
	list := a.do("GET", "/devices?q=dmi01-akron-srv01", nil).want(t, 200)
	if !strings.Contains(string(list.raw), `"host_ip":"203.0.113.10"`) || !strings.Contains(string(list.raw), `"rack_name":"Comms closet"`) {
		t.Fatalf("%s", list.raw)
	}

	// Read again to update: NetBox has not changed, so nothing does.
	body["mode"] = "update"
	r = a.do("POST", "/import/netbox", body).want(t, 200)
	res = r.body["result"].(map[string]any)
	for entity, c := range res["counts"].(map[string]any) {
		if c := c.(map[string]any); c["created"].(float64)+c["updated"].(float64) != 0 {
			t.Fatalf("%s changed on a second read: %v", entity, c)
		}
	}

	// A token NetBox refuses, and a NetBox that is not there, are each the request's field.
	bad := a.do("POST", "/import/netbox", map[string]any{"url": nb.URL, "token": "nbt_wrong.wrongwrongwrong"}).want(t, 422, "invalid")
	if f := bad.body["fields"].([]any)[0].(map[string]any); f["field"] != "token" || !strings.Contains(f["message"].(string), "Invalid v2 token") {
		t.Fatalf("%s", bad.raw)
	}
	gone := httptest.NewServer(nil)
	gone.Close()
	bad = a.do("POST", "/import/netbox", map[string]any{"url": gone.URL, "token": netboxtest.Token}).want(t, 422, "invalid")
	if f := bad.body["fields"].([]any)[0].(map[string]any); f["field"] != "url" {
		t.Fatalf("%s", bad.raw)
	}
	a.do("POST", "/import/netbox", map[string]any{"token": netboxtest.Token}).want(t, 422)

	// The token went to NetBox and nowhere else.
	audit := a.do("GET", "/audit?limit=500", nil).want(t, 200)
	if !strings.Contains(string(audit.raw), "import: ") {
		t.Fatalf("the import is not in the audit log: %.500s", audit.raw)
	}
	secret := netboxtest.Token[strings.Index(netboxtest.Token, ".")+1:]
	for name, text := range map[string]string{"audit log": string(audit.raw), "server log": logs.String(), "answer": string(r.raw)} {
		if strings.Contains(text, secret) {
			t.Fatalf("the token is in the %s", name)
		}
	}
}
