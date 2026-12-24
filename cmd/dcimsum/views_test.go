package main

import (
	"encoding/json"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// TestViewsCommand: the filters of a page are saved under a name from its address, and the lists take
// them by the name.
func TestViewsCommand(t *testing.T) {
	signedIn(t)
	want(t, []string{"views", "save", "GPU servers", "https://dcim.example.net/devices?q=gpu0&kind=server&offset=50&sort=-name"}, `Saved "GPU servers" of devices: kind=server&q=gpu0&sort=-name`)
	out := want(t, []string{"devices", "--view", "gpu SERVERS"}, "gpu08")
	if strings.Index(out, "gpu08") > strings.Index(out, "gpu01") || strings.Contains(out, "cn001") {
		t.Errorf("the view is not what is listed:\n%s", out)
	}
	// What is typed comes on top of the view.
	if l := jsonItems(t, "devices", "gpu03", "--view", "GPU servers"); len(l) != 1 {
		t.Errorf("gpu03 of the view: %d devices", len(l))
	}
	if l := jsonItems(t, "devices", "--view", "GPU servers", "--status", "planned"); len(l) != 0 {
		t.Errorf("the planned ones of the view: %d devices", len(l))
	}

	// The racks are cut down and put in order as the page does it.
	want(t, []string{"views", "save", "Fullest", "racks?sort=-units&show=free", "--shared"}, "Saved")
	racks := jsonItems(t, "racks", "--view", "Fullest")
	if len(racks) < 3 {
		t.Fatalf("%d racks", len(racks))
	}
	share := func(i int) float64 { return racks[i]["used_u"].(float64) / racks[i]["height_u"].(float64) }
	for i := 1; i < len(racks); i++ {
		if share(i) > share(i-1) || share(i) >= 1 {
			t.Errorf("rack %v stands after a rack that is less full, or is full", racks[i]["name"])
		}
	}
	want(t, []string{"views", "save", "Critical", "issues?level=critical"}, "Saved")
	for _, i := range jsonItems(t, "issues", "--view", "Critical") {
		if i["level"] != "critical" {
			t.Errorf("a view of critical issues has %v", i)
		}
	}
	want(t, []string{"views", "save", "This week", "/audit?period=7d&action=create&entity=view"}, "Saved")
	if l := jsonItems(t, "audit", "--view", "This week"); len(l) != 4 {
		t.Errorf("the views saved this week: %d entries", len(l))
	}

	want(t, []string{"views", "list"}, "GPU servers", "everybody", "show=free&sort=-units")
	if l := jsonItems(t, "views", "list", "--page", "racks"); len(l) != 1 {
		t.Errorf("views of racks: %v", l)
	}
	want(t, []string{"views", "set", "critical", "--name", "Down", "--address", "issues?code=ssh"}, `Changed "Down" of issues: code=ssh`)
	want(t, []string{"views", "delete", "Down"}, "Deleted Down of issues")

	wantError(t, []string{"issues", "--view", "Down"}, "there is no saved view")
	wantError(t, []string{"views", "save", "x", "https://dcim.example.net/cables?q=a"}, "views are of the pages")
	wantError(t, []string{"views", "save", "x", "devices"}, "no filters")
	wantError(t, []string{"views", "set", "Fullest"}, "what to change")
	wantError(t, []string{"views", "set", "Fullest", "--address", "devices?q=a"}, "is a view of racks")
}

// A view of a day's entries counts back from when it is opened.
func TestViewFilters(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	q, err := viewFilters(savedView{Page: "audit", Query: "period=1d&user=3&view=9"}, now)
	if err != nil || q.Encode() != "since=2026-12-19T12%3A00%3A00Z&user_id=3" {
		t.Errorf("%v, %v", q.Encode(), err)
	}
	q, err = viewFilters(savedView{Page: "devices", Query: "failing=1&room=4&kind=server"}, now)
	if err != nil || q.Encode() != "failing=true&kind=server&room=4" {
		t.Errorf("%v, %v", q.Encode(), err)
	}
	for _, page := range []string{"devices", "racks"} {
		one, _ := viewFilters(savedView{Page: page, Query: "team=3"}, now)
		none, _ := viewFilters(savedView{Page: page, Query: "team=-1"}, now)
		if one.Encode() != "team=3" || none.Encode() != "no_team=true" {
			t.Errorf("a view of %s by team: %v, and by none: %v", page, one, none)
		}
	}
}

// A view by custom fields has all of them, and puts racks in the order of the choices of one.
func TestViewsByCustomFields(t *testing.T) {
	for _, page := range []string{"devices", "racks"} {
		q, err := viewFilters(savedView{Page: page, Query: url.Values{"field": {"team=A, B", "rent>=10"}, "cols": {"team"}}.Encode()}, time.Now())
		if err != nil || !slices.Equal(q["field"], []string{"team=A, B", "rent>=10"}) || q.Has("cols") {
			t.Errorf("%s: %v, %v", page, q, err)
		}
	}
	fields := []customField{{CustomFieldInput: model.CustomFieldInput{Key: "level", Kind: model.FieldChoice, Choices: model.Tags{"Public", "Internal"}}}, {CustomFieldInput: model.CustomFieldInput{Key: "rent", Kind: model.FieldNumber}}}
	var list []rackRow
	if err := json.Unmarshal([]byte(`[{"name":"A1","fields":{"level":"Internal","rent":9}},{"name":"A2"},{"name":"A3","fields":{"level":"Public","rent":100}}]`), &list); err != nil {
		t.Fatal(err)
	}
	for sort, want := range map[string]string{"field.level": "A3 A1 A2", "-field.level": "A1 A3 A2", "field.rent": "A1 A3 A2", "-field.rent": "A3 A1 A2"} {
		got, _ := rackView(&savedView{Page: "racks", Query: "sort=" + sort}, list, make([]json.RawMessage, len(list)), fields...)
		var names []string
		for _, r := range got {
			names = append(names, r.Name)
		}
		if strings.Join(names, " ") != want {
			t.Errorf("%s: %v, not %s", sort, names, want)
		}
	}
}

// What the pages can be cut down to and ordered by is told here by the pages themselves: a filter
// that came later was let pass without a word, and the list was longer than the view.
func TestViewsKnowTheFiltersOfThePages(t *testing.T) {
	page := func(name string) string {
		b, err := os.ReadFile("../../web/src/pages/" + name + ".tsx")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	names := func(text, re string) (out []string) {
		for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(text, -1) {
			out = append(out, m[1])
		}
		if len(out) < 4 {
			t.Fatalf("%s finds %v in the page", re, out)
		}
		return out
	}

	asked := page("Devices")
	asked = asked[strings.Index(asked, "const query = {"):]
	asked = asked[:strings.Index(asked, "};")]
	for _, k := range names(asked, `(?m)^    (\w+)[:,]`) {
		if slices.Contains([]string{"limit", "offset"}, k) {
			continue
		}
		q, err := viewFilters(savedView{Page: "devices", Query: k + "=1"}, time.Now())
		if err != nil || !q.Has(k) {
			t.Errorf("a view of devices by %s loses it: %v, %v", k, q, err)
		}
	}

	racks := page("Racks")
	// Two racks that every filter and every order tells apart: the second is full, hot and broken.
	var list []rackRow
	var raw []json.RawMessage
	if err := json.Unmarshal([]byte(`[
		{"id":1,"name":"A1","room_name":"Hall A","height_u":42,"used_u":40,"devices":1,"weight_kg":10,"max_weight_kg":900,"power_budget_w":900,"stats":{"power_w":10,"inlet_max_c":20},"checked_ms":1000,"team":{"name":"Blue"}},
		{"id":2,"name":"A2","room_name":"Hall B","height_u":42,"used_u":42,"devices":9,"weight_kg":990,"max_weight_kg":900,"power_budget_w":900,"stats":{"power_w":990,"inlet_max_c":40,"critical":1,"drift":1},"checked_ms":2000,"team":{"name":"Red"}}]`), &list); err != nil {
		t.Fatal(err)
	}
	raw = make([]json.RawMessage, len(list))
	line := racks[strings.Index(racks, "const shows = ["):]
	for _, show := range names(line[:strings.Index(line, "]")], `"(\w+)"`) {
		if got, _ := rackView(&savedView{Query: "show=" + show}, list, raw); len(got) != 1 {
			t.Errorf("racks cut down to %s are %d of 2", show, len(got))
		}
	}
	line = racks[strings.Index(racks, "const by = {"):]
	for _, col := range names(line[:strings.Index(line, "} as const")], `(?m)^  (\w+):`) {
		if got, _ := rackView(&savedView{Query: "sort=-" + col}, list, raw); len(got) != 2 || got[0].ID != 2 {
			t.Errorf("racks by %s, the most first, begin with %v", col, got)
		}
	}
}

// A rack is free while it has units that hold no device and are not reserved.
func TestRackViewFree(t *testing.T) {
	list := []rackRow{{Name: "A01", HeightU: 42, UsedU: 30, ReservedU: 12}, {Name: "A02", HeightU: 42, UsedU: 30, ReservedU: 11}, {Name: "A03", HeightU: 42, UsedU: 42}}
	got, _ := rackView(&savedView{Page: "racks", Query: "show=free"}, list, make([]json.RawMessage, len(list)))
	if len(got) != 1 || got[0].Name != "A02" {
		t.Errorf("%+v", got)
	}
}
