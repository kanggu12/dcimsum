package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

// noted is an API that keeps the last request and answers with an empty object.
type noted struct {
	API
	last *Request
}

func (n *noted) Do(ctx context.Context, r *Request) (*Response, error) {
	// The description is the real one.
	if r.Path == "/openapi.json" {
		return n.API.Do(ctx, r)
	}
	if r.Method == http.MethodGet {
		return &Response{Status: 200, Header: http.Header{"Content-Type": {"application/json"}, "Etag": {`"7"`}}, Body: []byte(`{"version":7,"picture":{"version":7}}`)}, nil
	}
	n.last = r
	return &Response{Status: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: []byte(`{}`)}, nil
}

// Every operation of the API can be called with api_call, with its path filled in and the version
// it needs, or is in the list of those left out with a reason.
func TestEveryOperation(t *testing.T) {
	l := newLab(t)
	doc := l.doc()
	if len(doc.ops) < 170 {
		t.Fatalf("only %d operations", len(doc.ops))
	}
	for id := range leftOut {
		if doc.byID[strings.ToLower(id)] == nil {
			t.Errorf("%s is left out and does not exist", id)
		}
	}
	api := &noted{API: l.remote(admin)}
	c := &call{api: api, catalog: &catalog{}}
	for _, o := range doc.ops {
		values := map[string]any{}
		for _, p := range o.Parameters {
			if p.In == "path" {
				values[p.Name] = 3
				if strings.Contains(string(p.Schema), `"string"`) {
					values[p.Name] = "ssh"
				}
			}
		}
		_, err := apiCall(t.Context(), c, &callInput{Operation: o.ID, Path: values})
		if why, out := leftOut[o.ID]; out {
			if err == nil || !strings.Contains(err.Error(), why) || !strings.Contains(err.Error(), "do not belong in a conversation") {
				t.Errorf("%s: %v", o.ID, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", o.ID, err)
			continue
		}
		if o.Method == http.MethodGet {
			continue
		}
		if api.last.Method != o.Method || strings.Contains(api.last.Path, "{") || strings.Count(api.last.Path, "/") != strings.Count(o.Path, "/") {
			t.Errorf("%s went to %s %s", o.ID, api.last.Method, api.last.Path)
		}
		if o.versioned() != (api.last.Version == 7) {
			t.Errorf("%s was sent version %d", o.ID, api.last.Version)
		}
		// Each can be described within the size of an answer.
		if text, err := render(doc.described(o)); err != nil || len(text) >= maxAnswer {
			t.Errorf("%s is described in %d bytes: %v", o.ID, len(text), err)
		}
	}
}

// What api_call does with real operations.
func TestAPICall(t *testing.T) {
	l := newLab(t)
	// A version is read and sent when none is given, and one that is given is sent as it is.
	l.works(operator, "api_call", obj{"operation": "updateSite", "path": obj{"id": 1}, "body": obj{"name": "Renamed campus"}}, `"Renamed campus"`, `"version":2`)
	l.fails(operator, "api_call", obj{"operation": "updateSite", "path": obj{"id": 1}, "version": 1, "body": obj{"name": "Again"}}, `"code":"version_conflict"`)
	// A body written as text, with the JSON in it.
	l.works(operator, "api_call", obj{"operation": "createSite", "body": `{"name":"Second"}`}, `"Second"`)
	l.works(viewer, "api_call", obj{"operation": "LISTDEVICES", "query": obj{"status": []string{"planned", "staged"}, "limit": 2}}, `"total":6`, `"next":{"offset":2}`)
	l.works(operator, "api_call", obj{"operation": "listAudit", "query": obj{"limit": 2}}, `"next":{"before":`)
	l.works(admin, "api_call", obj{"operation": "deleteSite", "path": obj{"id": 2}}, `"done":true`)
	// Files are named, not shown.
	made := l.works(admin, "make_backup", nil)
	l.works(admin, "api_call", obj{"operation": "getBackup", "path": obj{"name": in(t, made, "made", "name")}}, `"file":"GET /api/v1/backups/dcimsum-`, "fetches it")
	l.works(viewer, "api_call", obj{"operation": "exportDevices", "query": obj{"format": "xlsx"}}, `"file":"GET /api/v1/devices/export?format=xlsx"`, `"bytes":`)
	l.works(viewer, "api_call", obj{"operation": "exportDevices", "query": obj{"format": "csv", "rack": 1}}, `"content_type":"text/csv"`, "cn001")
	l.works(operator, "api_call", obj{"operation": "exportSSHConfig", "query": obj{"rack": 1}}, "Host cn001")

	for _, c := range []struct {
		args obj
		want string
	}{
		{obj{"operation": "listDevice"}, "Close to it"},
		{obj{"operation": "getDevice"}, "id"},
		{obj{"operation": "getDevice", "path": obj{"id": 99999}}, `"status":404`},
		{obj{"operation": "getDevice", "path": obj{"id": 1, "name": "x"}}, "name"},
		{obj{"operation": "listDevices", "query": obj{"colour": "red"}}, "colour"},
		{obj{"operation": "listDevices", "body": obj{}}, "takes no body"},
		{obj{"operation": "createRack", "body": obj{"name": "", "room_id": 1}}, `"fields"`},
		{obj{"operation": "createToken", "body": obj{}}, "its answer is a token"},
		{obj{"operation": "login"}, "Signing in and out"},
		{obj{}, "required property operation"},
	} {
		if text := l.fails(admin, "api_call", c.args); !strings.Contains(text, c.want) && !strings.Contains(strings.ToLower(text), strings.ToLower(c.want)) {
			t.Errorf("%v: no %q in %s", c.args, c.want, text)
		}
	}
	// What is in the way of a deletion comes along.
	l.fails(admin, "api_call", obj{"operation": "deleteRoom", "path": obj{"id": 1}}, `"status":409`, `"blockers"`, `"A01"`)

	l.works(viewer, "api_search", obj{"query": ""}, `"next":{"offset":25}`)
	l.works(viewer, "api_search", obj{"query": "make token"}, `"left_out"`)
	l.works(viewer, "api_search", obj{"query": "credential", "method": "PUT"}, `"updateCredential"`)
	l.works(viewer, "api_describe", obj{"operation": "updateRack"}, `"version"`, `"body"`)
}

// An answer is cut between two rows, says so and how to get the rest.
func TestLongAnswers(t *testing.T) {
	l := newLab(t)
	text := l.works(viewer, "api_call", obj{"operation": "listDevices", "query": obj{"limit": 1000}}, `"total":111`, `"note":"Cut at 60 KB`, `"next":{"offset":`)
	if len(text) > maxAnswer {
		t.Errorf("%d bytes", len(text))
	}
	// Going on from where each ends gives every device once.
	seen := map[any]bool{}
	offset := 0
	for range 20 {
		text := l.works(viewer, "api_call", obj{"operation": "listDevices", "query": obj{"limit": 1000, "offset": offset}})
		for _, it := range in(t, text, "items").([]any) {
			id := it.(obj)["id"]
			if seen[id] {
				t.Errorf("%v came twice", id)
			}
			seen[id] = true
		}
		next, more := in(t, text, "next").(obj)
		if !more {
			break
		}
		offset = int(next["offset"].(float64))
	}
	if len(seen) != 111 {
		t.Errorf("%d devices of 111", len(seen))
	}
}

// How a list is written when it does not fit.
func TestRender(t *testing.T) {
	row := func(n int) any { return obj{"id": n, "text": strings.Repeat("가", 5000)} }
	l := &list{total: 10, offset: 3, narrow: "limit", head: []any{"empty", []int{}, "name", "<a>"}, rows: []any{row(1), row(2), row(3), row(4), row(5)}}
	text, err := l.render()
	if err != nil || len(text) > maxAnswer || !json.Valid([]byte(text)) {
		t.Fatalf("%v, %d bytes", err, len(text))
	}
	if n := len(in(t, text, "items").([]any)); n != 3 || in(t, text, "next", "offset") != 6.0 || in(t, text, "name") != "<a>" || strings.Contains(text, "empty") {
		t.Errorf("%d rows, next %v", n, in(t, text, "next"))
	}
	if note := in(t, text, "note"); note != "Cut at 60 KB: the first 3 of these 5. Narrow it with limit." {
		t.Error(note)
	}
	// By id instead of by place.
	l = &list{total: -1, rows: []any{row(9), row(8), row(7), row(6)}, before: func(i int) int64 { return int64(9 - i) }}
	if text, _ := l.render(); in(t, text, "next", "before") != 7.0 || strings.Contains(text, "total") {
		t.Errorf("%v", in(t, text, "next"))
	}
	// One row that is too large alone is cut in the text, at the end of a letter.
	l = &list{total: 2, rows: []any{obj{"text": strings.Repeat("가", 50000)}, row(1)}, narrow: "limit"}
	text, _ = l.render()
	if len(text) > maxAnswer+200 || !strings.Contains(text, "[Cut: these are the first 60 KB of 151 KB. Narrow it with limit.]") || strings.ContainsRune(text, '\uFFFD') {
		t.Errorf("%d bytes ending in %q", len(text), text[len(text)-100:])
	}

	if got := string(squeeze([]byte(`{"a":null,"b":"","c":[],"d":{"e":null},"f":0,"g":false,"h":[null,"",{"i":[]}],"n":12345678901234567890,"z":"<&>"}`))); got !=
		`{"f":0,"g":false,"h":[null,"",{}],"n":12345678901234567890,"z":"<&>"}` {
		t.Error(got)
	}
}

// The list of tools, as a client sees it.
func TestToolList(t *testing.T) {
	s := New("test", discard())
	if len(s.byName) != len(s.tools) {
		t.Error("two tools have one name")
	}
	stops := []string{"delete_devices", "delete_cables", "release_address", "set_power", "do_work_step", "undo_work_step", "unmark_rack_device", "delete_rack_check", "api_call", "delete_spare", "delete_snmp_definition", "end_reservations", "delete_field", "delete_gateway", "finish_disposals"}
	total := 0
	for _, tool := range s.tools {
		total += len(tool.listed)
		var v struct {
			Name, Title, Description string
			InputSchema              struct {
				Type       string
				Properties map[string]obj
				Required   []string
			}
			Annotations map[string]any
		}
		if err := json.Unmarshal(tool.listed, &v); err != nil {
			t.Fatal(err)
		}
		if v.InputSchema.Type != "object" || v.Title == "" || len(v.Description) < 20 || len(v.Description) > 420 || !strings.HasSuffix(v.Description, ".") {
			t.Errorf("%s: %s %q", v.Name, v.InputSchema.Type, v.Description)
		}
		if strings.Trim(v.Name, "abcdefghijklmnopqrstuvwxyz_") != "" {
			t.Errorf("the name %s", v.Name)
		}
		if strings.Contains(string(tool.listed), "$ref") {
			t.Errorf("%s has a reference", v.Name)
		}
		if got := v.Annotations["destructiveHint"] == true; got != slices.Contains(stops, v.Name) {
			t.Errorf("%s: destructiveHint is %v", v.Name, got)
		}
		if got := v.Annotations["readOnlyHint"] == true; got != (tool.reads && v.Name != "api_call") {
			t.Errorf("%s: readOnlyHint is %v", v.Name, got)
		}
		for name, p := range v.InputSchema.Properties {
			if p["type"] == nil {
				t.Errorf("%s.%s has no type", v.Name, name)
			}
		}
	}
	t.Log(strconv.Itoa(len(s.tools)) + " tools in " + strconv.Itoa(total) + " bytes")
}

// A client may ask for the tools about some things. What finds its way to the rest is there always, and a tool that is not in its
// list works as ever.
func TestParts(t *testing.T) {
	s := New("test", discard())
	names := func(text string) []string {
		parts, err := PartsOf(text)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, raw := range s.listed(&caller{parts: parts}) {
			var v struct{ Name string }
			json.Unmarshal(raw, &v)
			out = append(out, v.Name)
		}
		return out
	}
	all := names("")
	if len(all) != len(s.tools) {
		t.Errorf("%d of %d tools with no parts named", len(all), len(s.tools))
	}
	some := names(" devices, issues,")
	for _, want := range []string{"get_overview", "search", "get_device", "list_issues", "api_search", "api_call"} {
		if !slices.Contains(some, want) {
			t.Errorf("%s is not among those about devices and issues", want)
		}
	}
	if slices.Contains(some, "set_power") || len(some) >= len(all)/2 {
		t.Errorf("devices and issues are %v", some)
	}
	// Each tool is of a part, or of those that are always there.
	seen := map[string]bool{}
	for _, name := range PartNames() {
		for _, x := range names(name) {
			seen[x] = true
		}
	}
	for _, x := range all {
		if !seen[x] {
			t.Errorf("no part has %s", x)
		}
	}
	if _, err := PartsOf("devices,cats"); err == nil || !strings.Contains(err.Error(), "cats") || !strings.Contains(err.Error(), "clusters") {
		t.Errorf("a part there is not: %v", err)
	}
}

// The guide names every part, and lists every tool with the role it needs, in the order the tools are offered in.
func TestGuide(t *testing.T) {
	b, err := os.ReadFile("../../docs/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	var got, want []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\| ([^|]+) \\|").FindAllStringSubmatch(string(b), -1) {
		got = append(got, m[1])
		if tool := New("test", discard()).byName[m[1]]; tool != nil && m[2] != tool.role && !strings.Contains(m[2], "power.role") && m[2] != "the same" {
			t.Errorf("the guide says %s needs %s, not %s", m[1], m[2], tool.role)
		}
	}
	for _, tool := range allTools() {
		want = append(want, tool.Name)
	}
	for _, part := range PartNames() {
		if !strings.Contains(string(b), "| part `"+part+"` |") {
			t.Errorf("the guide does not say which tools the part %s has", part)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the guide has %v\nand the tools are %v", got, want)
	}
}

// Arguments are checked before anything is asked of the API, and taken as they are meant.
func TestArguments(t *testing.T) {
	l := newLab(t)
	l.works(viewer, "get_device", obj{"device": 4}, `"cn001"`)
	l.works(viewer, "list_devices", obj{"status": "active", "limit": "2"}, `"next":{"offset":2}`)
	l.works(viewer, "list_devices", obj{"limit": 2, "query": nil}, `"next":{"offset":2}`)
	l.fails(viewer, "list_devices", obj{"limit": 5000}, `"field":"limit"`, "500")
	l.fails(viewer, "list_devices", obj{"statsu": "active"}, `statsu`)
	l.fails(viewer, "list_devices", obj{"status": "broken"}, `"field":"status[0]"`)
	l.fails(viewer, "get_device", obj{}, `device`)
	l.fails(viewer, "search", obj{"q": "cn001"}, "search takes query", "may take")
	l.fails(viewer, "get_overview", obj{"q": "cn001"}, "get_overview takes none")
	l.fails(viewer, "get_device", []int{1}, `arguments`)
	l.fails(viewer, "get_device", obj{"device": "cn999"}, `"field":"device"`, "cn999")
	l.fails(viewer, "list_devices", obj{"room": "Hall"}, `"field":"room"`, "Hall A", "Hall B")
	l.fails(viewer, "get_metrics", obj{"device": "cn001", "from": "yesterday"}, `"field":"from"`)
	l.fails(operator, "update_devices", obj{"devices": []string{"cn001", "cn002"}, "serial": "X"}, "one device")
	l.fails(operator, "update_devices", obj{"devices": []string{"cn001"}})
	l.fails(operator, "collect_now", obj{}, "one of devices, rack and all")
	l.fails(admin, "set_credential", obj{"devices": []string{"cn001"}, "way": "ssh"}, "one of credential and by_rules")
	l.fails(operator, "collect_now", obj{"all": true, "rack": "A01"}, "one of devices, rack and all")
	l.fails(operator, "add_maintenance", obj{"until": "2h"}, "one of device, rack, room and everything")
	l.fails(operator, "add_maintenance", obj{"until": "2h", "everything": true, "rack": "A01"}, "one of device, rack, room and everything")
	l.fails(operator, "delete_devices", obj{"devices": []string{"cn001"}}, `"status":409`, "cable")
	l.fails(operator, "add_devices", obj{"items": []obj{{"name": "cn001"}}}, `"status":409`, `"code":"taken"`)
	l.fails(operator, "move_devices", obj{"items": []obj{{"device": "cn001", "rack": "A01", "position_u": 3}}}, `"status":409`)
	l.works(operator, "delete_devices", obj{"devices": []string{"cn001"}, "with_cables": true}, `"cn001"`)
}
