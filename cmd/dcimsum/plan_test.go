package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The plan from the command line: rooms and racks listed, many racks changed at once, the picture
// under the plan put, moved and taken away, the plan and one room written to files, and that file
// taken in again.
func TestPlanCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	at := server(t)
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", at); code != 0 {
		t.Fatal(errs)
	}
	dir := t.TempDir()
	// good runs a command that is to end well, bad one that is to say why it does not.
	good := func(args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: %d %s%s", args, code, out, errs)
		}
		return out
	}
	bad := func(says string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, says) {
			t.Errorf("%q: %d %s%s", args, code, out, errs)
		}
	}

	good("set-room", "Hall A", "--description", "behind the second door")
	if out := good("rooms"); !strings.Contains(out, "Hall A") || !strings.Contains(out, "behind the second door") {
		t.Errorf("the rooms: %s", out)
	}
	bad("no room is named", "set-room", "Hall Z", "--name", "x")
	bad("say what to change", "set-room", "Hall A")

	// Racks: by text, as a table and as JSON, then a row of them changed in one save.
	racks := func(args ...string) []map[string]any {
		t.Helper()
		var list []map[string]any
		if err := json.Unmarshal([]byte(good(append([]string{"racks", "--json"}, args...)...)), &list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	row := racks("--room", "Hall A")
	if len(row) < 2 {
		t.Fatalf("the racks of the hall: %v", row)
	}
	first := row[0]["name"].(string)
	if out := good("racks", first, "--room", "hall a"); !strings.Contains(out, first) {
		t.Errorf("one rack: %s", out)
	}
	if out := good("set-racks", "*", "--room", "Hall A", "--budget", "6000", "--tags", "a, b", "--lock", "--row", "Z"); !strings.Contains(out, "racks in Hall A") {
		t.Errorf("%s", out)
	}
	for i, r := range racks("--room", "Hall A") {
		if r["power_budget_w"] != 6000.0 || r["locked"] != true || r["row_label"] != "Z" || len(r["tags"].([]any)) != 2 {
			t.Fatalf("a rack after the change: %v", r)
		}
		// What was not named is as it was.
		if r["x_mm"] != row[i]["x_mm"] || r["status"] != row[i]["status"] || r["height_u"] != row[i]["height_u"] {
			t.Fatalf("the change moved more than was asked: %v, before %v", r, row[i])
		}
	}
	good("set-racks", first, "--room", "Hall A", "--lock=false", "--budget", "0", "--tags", "")
	if r := racks(first, "--room", "Hall A")[0]; r["locked"] == true || r["power_budget_w"] != nil || r["tags"] != nil {
		t.Errorf("a rack let go: %v", r)
	}
	bad("no rack is named", "set-racks", "nope", "--status", "planned")
	bad("say what to change", "set-racks", first)
	bad("status", "set-racks", first, "--room", "Hall A", "--status", "melted")

	if out := good("cables", "--rack", first, "--room", "Hall A"); !strings.HasPrefix(out, "RACK") {
		t.Errorf("the cables: %s", out)
	}
	if out := good("cables", "--json"); !strings.HasPrefix(out, "[") {
		t.Errorf("the cables as JSON: %.100s", out)
	}

	// The picture under the plan.
	bad("has no picture", "room-picture", "Hall A")
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "floor.png")
	if err := os.WriteFile(file, img.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := good("room-picture", "Hall A", file, "--opacity", "40"); !strings.Contains(out, "40 x 20 pixels") || !strings.Contains(out, "opacity 40%") {
		t.Errorf("%s", out)
	}
	if out := good("room-picture", "Hall A", "--x", "-500", "--width", "4000"); !strings.Contains(out, "4 m wide at -0.5") || !strings.Contains(out, "opacity 40%") {
		t.Errorf("%s", out)
	}
	back := filepath.Join(dir, "back.png")
	good("room-picture", "Hall A", "--out", back)
	if b, err := os.ReadFile(back); err != nil || !bytes.Equal(b, img.Bytes()) {
		t.Errorf("the picture came back with %d bytes: %v", len(b), err)
	}
	bad("stand alone", "room-picture", "Hall A", file, "--remove")

	// Photos: files added to a rack and to a device, listed, saved into a folder, said something
	// else of and deleted.
	if out := good("add-photos", file, file, "--rack", first, "--room", "Hall A", "--caption", "the front"); strings.Count(out, "40 x 20 pixels") != 2 {
		t.Errorf("photos added: %s", out)
	}
	good("add-photos", file, "--device", "cn001")
	bad("there is no rack", "add-photos", file, "--rack", "Z99")
	// For a text: the line that puts it there, and nothing that would end its name.
	if out := good("add-pictures", file); !regexp.MustCompile(`^!\[[^\]]*\]\(/pictures/40x20-[a-z0-9]{20}\)\n$`).MatchString(out) {
		t.Errorf("the line of a picture: %q", out)
	}
	bad("give PNG, JPEG or WebP files", "add-pictures")
	bad("give PNG, JPEG or WebP files", "add-photos", file)
	bad("give PNG, JPEG or WebP files", "add-photos", file, "--rack", first, "--device", "cn001")
	words := filepath.Join(dir, "words.txt")
	if err := os.WriteFile(words, []byte("no picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad("words.txt", "add-photos", file, words, "--rack", first, "--room", "Hall A")
	var list []map[string]any
	if err := json.Unmarshal([]byte(good("photos", "--json")), &list); err != nil || len(list) != 3 {
		t.Fatalf("%d photos: %v", len(list), err)
	}
	if out := good("photos", "--rack", first, "--room", "Hall A", "the", "front"); strings.Count(out, "the front") != 2 || !strings.Contains(out, "40 x 20") {
		t.Errorf("the photos of a rack: %s", out)
	}
	folder := filepath.Join(dir, "photos")
	good("photos", "--device", "cn001", "--out", folder)
	if b, err := os.ReadFile(filepath.Join(folder, "cn001-3.png")); err != nil || !bytes.Equal(b, img.Bytes()) {
		t.Errorf("a saved photo has %d bytes: %v", len(b), err)
	}
	good("set-photo", "1", "--caption", "the rear")
	bad("one change", "set-photo", "1")
	bad("one change", "set-photo", "1", "--caption", "x", "--delete")
	good("set-photo", "2", "--delete")
	if out := good("photos", "--room", "Hall A"); !strings.Contains(out, "the rear") || strings.Contains(out, "the front") {
		t.Errorf("after the changes: %s", out)
	}

	// The plan as a picture, with and without what is under it.
	svg := filepath.Join(dir, "hall.svg")
	good("plan", "Hall A", "--out", svg, "--paint", "fill", "--lang", "ko")
	if b, err := os.ReadFile(svg); err != nil || !bytes.Contains(b, []byte("<svg")) || !bytes.Contains(b, []byte("data:image/png")) {
		t.Errorf("the plan: %.200s %v", b, err)
	}
	if out := good("plan", "Hall A", "--hide", "picture,walls"); strings.Contains(out, "data:image/png") || !strings.Contains(out, first) {
		t.Errorf("the plan without the picture: %.200s", out)
	}
	bad("paint", "plan", "Hall A", "--paint", "mood")

	// One room into a file, and back.
	hall := filepath.Join(dir, "hall.json")
	good("export", "--room", "Hall A", "--out", hall)
	var doc map[string]any
	if b, err := os.ReadFile(hall); err != nil || json.Unmarshal(b, &doc) != nil || len(doc["rooms"].([]any)) != 1 || doc["credentials"] != nil {
		t.Errorf("the file of one room: %.300s %v", b, err)
	}
	if out := good("export", "--room", "Hall A", "--no-pictures"); strings.Contains(out, `"picture"`) {
		t.Error("the picture is in the file without pictures")
	}
	good("room-picture", "Hall A", "--remove")
	good("import", hall, "--update")
	if out := good("room-picture", "Hall A"); !strings.Contains(out, "4 m wide") {
		t.Errorf("the picture from the file: %s", out)
	}
}

// The names asked for: in any case, with * for a row, and only racks of one room in one change.
func TestPickRacks(t *testing.T) {
	racks := []rack{{ID: 1, RoomID: 1, RoomName: "One", Name: "A01"}, {ID: 2, RoomID: 1, RoomName: "One", Name: "A/02"}, {ID: 3, RoomID: 2, RoomName: "Two", Name: "B[1]"}, {ID: 4, RoomID: 2, RoomName: "Two", Name: "A01"}}
	for _, c := range []struct {
		names []string
		in    []rack
		want  int
		says  string
	}{
		{[]string{"a*", "A01"}, racks[:2], 2, ""},
		{[]string{"b[1]"}, racks, 1, ""},
		{[]string{"a01"}, racks, 0, "--room"},
		{[]string{"A01", "C1"}, racks[:2], 0, "no rack"},
		{[]string{"[*"}, racks, 0, "not a name"},
	} {
		got, err := pickRacks(c.in, c.names)
		if len(got) != c.want || (err == nil) != (c.says == "") || (err != nil && !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%q: %d racks, %v", c.names, len(got), err)
		}
	}
}

// A photo is saved inside the folder that was asked for, whatever the server calls its device.
func TestPhotoFileNames(t *testing.T) {
	for _, c := range []struct {
		p    photo
		want string
	}{
		{photo{ID: 7, Device: "cn001", Rack: "A01", Type: "image/jpeg"}, "cn001-7.jpg"},
		{photo{ID: 8, Rack: "랙 A/01", Type: "image/webp"}, "랙_A_01-8.webp"},
		{photo{ID: 9, Device: "../../etc/x\x00", Type: "image/png"}, "_.._etc_x_-9.png"},
		{photo{ID: 10, Device: "..", Type: "text/html"}, "-10.jpg"},
	} {
		if got := c.p.file(); got != c.want {
			t.Errorf("%q: %q and not %q", c.p.Device, got, c.want)
		}
	}
}
