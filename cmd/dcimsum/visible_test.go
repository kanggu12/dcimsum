package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hostile is a name with what a terminal acts on: ESC sequences that set the window's title and
// clear the screen, the C1 form of a control sequence, DEL, a newline, and a mark that turns the
// text around it.
const hostile = "x\x1b]0;owned\x07\x1b[2J\u009b31m\x7f\n\u202eevil"

// rawControl is whether s holds anything a terminal would act on.
func rawControl(s string) bool {
	return strings.ContainsAny(s, "\x1b\x07\x7f\u009b\u202e")
}

// Whatever the server sends, the command line prints it so that a terminal shows it and does not
// act on it: anyone who may name a device chooses what an admin's terminal gets. The server here
// is a stand-in, so the test does not depend on what a real one lets through.
func TestServerTextIsShownNotActedOn(t *testing.T) {
	ownConfig(t)
	dev := map[string]any{"id": 1, "name": hostile, "kind": "server\x1b[2J", "status": "active", "rack_name": hostile,
		"host_ip": "10.0.0.1\x1b[2J", "collect_enabled": true, "observed": map[string]any{"power_state": hostile, "last_ssh": hostile}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/devices", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"items": []any{dev}, "total": 1})
	})
	mux.HandleFunc("GET /api/v1/export", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"devices": []any{map[string]any{"name": hostile}}})
	})
	mux.HandleFunc("POST /api/v1/import/table", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"preview": map[string]any{"columns": []string{"Hostname", hostile}, "guess": map[string]int{"name": 0, hostile: 1}},
			"result": map[string]any{"counts": map[string]any{hostile: map[string]int{}},
				"problems": []any{map[string]string{"entity": hostile, "key": hostile, "field": hostile, "message": hostile}}},
		})
	})
	mux.HandleFunc("POST /api/v1/collect", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]any{"status": 409, "detail": hostile, "fields": []any{map[string]string{"field": hostile, "message": hostile}}})
	})
	// The lists of rooms and what stands in them, whose every word is someone's too.
	items := func(path string, item map[string]any) {
		mux.HandleFunc("GET /api/v1/"+path, func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"items": []any{item}, "total": 1})
		})
	}
	items("rooms", map[string]any{"id": 1, "name": hostile, "site_name": hostile, "description": hostile})
	items("presence", map[string]any{"room_id": 1, "name": hostile})
	items("racks", map[string]any{"id": 1, "room_id": 1, "name": hostile, "room_name": hostile, "row_label": hostile, "status": hostile})
	end := map[string]any{"device_name": hostile, "port": hostile, "rack_name": hostile}
	items("cables", map[string]any{"a": end, "b": end, "kind": hostile, "status": hostile, "label": hostile})
	items("photos", map[string]any{"id": 1, "caption": hostile, "type": hostile, "device_name": hostile, "rack_name": hostile, "room_name": hostile, "created_by": hostile, "created_at": hostile})
	mux.HandleFunc("GET /api/v1/rooms/1/plan.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<svg><text>\u009b31m\x7f\u202eevil</text></svg>"))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	t.Setenv("DCIMSUM_SERVER", ts.URL)
	t.Setenv("DCIMSUM_TOKEN", "dcs_test")

	out, errs, code := cli(t, "", "devices")
	if code != 0 || rawControl(out+errs) || !strings.Contains(out, `x\x1b]0;owned\x07\x1b[2J\u009b31m\x7f\x0a\u202eevil`) {
		t.Errorf("devices: %d %q %q", code, out, errs)
	}
	// JSON keeps the name as it is, written so that a terminal does not act on it.
	out, errs, code = cli(t, "", "devices", "--json")
	var list []device
	if code != 0 || rawControl(out) || json.Unmarshal([]byte(out), &list) != nil || len(list) != 1 || list[0].Name != hostile {
		t.Errorf("devices --json: %d %q %q", code, out, errs)
	}
	for _, args := range [][]string{{"rooms"}, {"rooms", "--json"}, {"racks"}, {"racks", "--json"}, {"cables"}, {"cables", "--json"}, {"photos"}, {"photos", "--json"}, {"plan", hostile}} {
		if out, errs, code = cli(t, "", args...); code != 0 || rawControl(out+errs) || !strings.Contains(out, "evil") {
			t.Errorf("%q: %d %q %q", args[0], code, out, errs)
		}
	}
	out, errs, code = cli(t, "", "export")
	var doc struct {
		Devices []struct{ Name string } `json:"devices"`
	}
	if code != 0 || rawControl(out) || json.Unmarshal([]byte(out), &doc) != nil || len(doc.Devices) != 1 || doc.Devices[0].Name != hostile {
		t.Errorf("export: %d %q %q", code, out, errs)
	}
	sheet := filepath.Join(t.TempDir(), "s.csv")
	if err := os.WriteFile(sheet, []byte("Hostname\nx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errs, code = cli(t, "", "import", sheet)
	if code != 1 || rawControl(out+errs) || !strings.Contains(out, `\x1b]0;owned`) {
		t.Errorf("import: %d %q %q", code, out, errs)
	}
	// An error the server answers with.
	out, errs, code = cli(t, "", "collect", "--all")
	if code != 1 || rawControl(out+errs) || !strings.Contains(errs, `\x1b[2J`) {
		t.Errorf("collect: %d %q %q", code, out, errs)
	}
}

// visible leaves ordinary text, other scripts included, as it is.
func TestVisibleKeepsOrdinaryText(t *testing.T) {
	for _, s := range []string{"cn001", "랙 A-01", "Größe 4U", "10.0.0.1", ""} {
		if got := visible(s); got != s {
			t.Errorf("visible(%q) = %q", s, got)
		}
	}
	if got := visible("a\xffb"); got != "a\ufffdb" {
		t.Errorf("a byte that is not UTF-8: %q", got)
	}
	b := []byte("{\n  \"name\": \"cn001 \u009b\"\n}")
	if got := string(visibleJSON(b)); got != "{\n  \"name\": \"cn001 \\u009b\"\n}" {
		t.Errorf("visibleJSON: %q", got)
	}
}
