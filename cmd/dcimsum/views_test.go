package main

import (
	"strings"
	"testing"
	"time"
)

// TestViewsCommand: the filters of a page are saved under a name from its address, and the lists take
// them by the name.
func TestViewsCommand(t *testing.T) {
	signedIn(t)
	want(t, []string{"views", "save", "GPU servers", "https://dcim.example.net/devices?q=gpu0&kind=server&offset=50&sort=-name"}, "Saved GPU servers of devices: kind=server&q=gpu0&sort=-name")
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
	want(t, []string{"views", "set", "critical", "--name", "Down", "--address", "issues?code=ssh"}, "Changed Down of issues: code=ssh")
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
}
