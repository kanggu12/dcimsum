package api

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// photoList is the photos a query finds, by caption in their order, and how many there are.
func photoList(a *client, query string) string {
	a.e.t.Helper()
	r := a.do("GET", "/photos"+query, nil).want(a.e.t, 200)
	out := ""
	for _, v := range r.body["items"].([]any) {
		p := v.(map[string]any)
		out += fmt.Sprintf("%s@%s/%s/%s ", p["caption"], p["room_name"], p["rack_name"], p["device_name"])
	}
	return out + fmt.Sprint(r.body["total"])
}

// Photos are added to racks and devices, found by where they are and by words, captioned and
// deleted, each from the version that was seen.
func TestPhotos(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	planOf(a)
	a.do("POST", "/devices", map[string]any{"name": "db01", "kind": "server", "rack_id": 1, "position_u": 3}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "spare", "kind": "server"}).want(t, 201)

	a.do("POST", "/photos", map[string]any{"rack_id": 1, "caption": " front ", "file": pngOf(t, 200, 100)}).want(t, 201)
	r := a.do("POST", "/photos", map[string]any{"device_id": 1, "caption": "label", "file": pngOf(t, 1000, 500)}).want(t, 201)
	if p := r.body; p["w_px"] != 1000.0 || p["h_px"] != 500.0 || p["type"] != "image/png" || p["created_by"] != "admin" || p["rack_id"] != 1.0 || p["rack_name"] != "A01" || p["room_id"] != 1.0 {
		t.Errorf("a photo: %s", r.raw)
	}
	a.do("POST", "/photos", map[string]any{"device_id": 2, "caption": "", "file": pngOf(t, 20, 10)}).want(t, 201)
	a.do("POST", "/photos", map[string]any{"rack_id": 2, "caption": "100% full", "file": pngOf(t, 20, 10)}).want(t, 201)

	// The last one first; a rack's are its own and those of its devices.
	for query, want := range map[string]string{
		"":                        "100% full@Hall/A02/ @//spare label@Hall/A01/db01 front@Hall/A01/ 4",
		"?limit=1&offset=2":       "label@Hall/A01/db01 4",
		"?device_id=1":            "label@Hall/A01/db01 1",
		"?rack_id=1":              "label@Hall/A01/db01 front@Hall/A01/ 2",
		"?room_id=1":              "100% full@Hall/A02/ label@Hall/A01/db01 front@Hall/A01/ 3",
		"?q=a01+FRONT":            "front@Hall/A01/ 1",
		"?q=db01":                 "label@Hall/A01/db01 1",
		"?q=100%25":               "100% full@Hall/A02/ 1",
		"?q=admin+hall&rack_id=2": "100% full@Hall/A02/ 1",
		"?q=nothing":              "0",
		"?device_id=99":           "0",
		"?rack_id=1&device_id=2":  "0",
	} {
		if got := photoList(a, query); got != want {
			t.Errorf("photos%s: %s, not %s", query, got, want)
		}
	}

	// The caption is all that changes.
	tag := r.header.Get("ETag")
	a.do("PUT", "/photos/2", map[string]any{"caption": "x"}).want(t, 428)
	now := a.do("PUT", "/photos/2", map[string]any{"caption": "the label"}, "If-Match", tag).want(t, 200)
	if now.body["caption"] != "the label" || now.body["hash"] != r.body["hash"] || now.body["version"] != 2.0 {
		t.Errorf("after a change: %s", now.raw)
	}
	a.do("PUT", "/photos/2", map[string]any{"caption": "y"}, "If-Match", tag).want(t, 409, "version_conflict")
	a.do("PUT", "/photos/2", map[string]any{"caption": strings.Repeat("x", 501)}, "If-Match", `"2"`).want(t, 422)
	a.do("DELETE", "/photos/2", nil).want(t, 428)
	a.do("DELETE", "/photos/2", nil, "If-Match", tag).want(t, 409, "version_conflict")
	a.do("DELETE", "/photos/2", nil, "If-Match", `"2"`).want(t, 204)
	a.do("GET", "/photos/2", nil).want(t, 404)
	a.do("GET", "/photos/2/file", nil).want(t, 404)
	a.do("GET", "/photos/2/thumbnail", nil).want(t, 404)

	// What cannot be added.
	file := pngOf(t, 4, 4)
	a.do("POST", "/photos", map[string]any{"file": file}).want(t, 422, "invalid")
	a.do("POST", "/photos", map[string]any{"rack_id": 1, "device_id": 1, "file": file}).want(t, 422, "invalid")
	a.do("POST", "/photos", map[string]any{"rack_id": 99, "file": file}).want(t, 422, "not_found")
	a.do("POST", "/photos", map[string]any{"rack_id": 1, "file": []byte("<svg/>")}).want(t, 422, "not_a_picture")
	a.do("POST", "/photos", map[string]any{"rack_id": 1, "file": file[:len(file)-6]}).want(t, 422, "not_a_picture")
	a.do("POST", "/photos", map[string]any{"rack_id": 1}).want(t, 422)

	// Viewers look.
	v := e.user(a, "looker", "viewer")
	v.do("GET", "/photos", nil).want(t, 200)
	v.do("GET", "/photos/1/file", nil).want(t, 200)
	v.do("POST", "/photos", map[string]any{"rack_id": 1, "file": file}).want(t, 403)

	// The records of it hold no file.
	log := a.do("GET", "/audit?entity=photo&limit=20", nil).want(t, 200)
	if len(log.body["items"].([]any)) != 6 || len(log.raw) > 8000 || !bytes.Contains(log.raw, []byte(`"summary":"db01: the label"`)) {
		t.Errorf("the records of the photos, %d bytes: %s", len(log.raw), log.raw)
	}
	// They go with what they are of.
	a.do("DELETE", "/devices/1", nil, "If-Match", `"1"`).want(t, 204)
	a.do("DELETE", "/racks/1", nil, "If-Match", `"1"`).want(t, 204)
	if got := photoList(a, ""); got != "100% full@Hall/A02/ @//spare 2" {
		t.Errorf("after the rack went: %s", got)
	}
}

// What a phone writes beside the picture does not stay on the server, and the photo is seen the way
// it was taken.
func TestPhotoSaysNothingOfWhere(t *testing.T) {
	a := newEnv(t).setup()
	planOf(a)
	for i, name := range []string{"photo.jpg", "photo.png", "photo.webp"} {
		// With the place, the time, the maker and the person: see internal/picture.
		was, err := os.ReadFile("../picture/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(was, []byte("Example Phones")) {
			t.Fatalf("%s has nothing to take out", name)
		}
		p := a.do("POST", "/photos", map[string]any{"rack_id": 1, "file": was}).want(t, 201).body
		for _, kind := range []string{"file", "thumbnail"} {
			got := a.do("GET", fmt.Sprintf("/photos/%d/%s", i+1, kind), nil).want(t, 200)
			for _, word := range []string{"Example", "EXSERIAL1", "2026:01:02", "GPS"} {
				if bytes.Contains(got.raw, []byte(word)) {
					t.Errorf("the %s of %s still says %s", kind, name, word)
				}
			}
			if got.header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" || got.header.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("the %s of %s: %v", kind, name, got.header)
			}
			if name == "photo.webp" {
				continue
			}
			// On its side in the file: the photo is taller than wide, and the small one is turned.
			c, _, err := image.DecodeConfig(bytes.NewReader(got.raw))
			if side := map[string]int{"file": 48, "thumbnail": 32}[kind]; err != nil || c.Width != side {
				t.Errorf("the %s of %s is %d wide, %v", kind, name, c.Width, err)
			}
			if p["w_px"] != 32.0 || p["h_px"] != 48.0 {
				t.Errorf("%s is said to be %v by %v", name, p["w_px"], p["h_px"])
			}
		}
	}
}

// A photo is kept by those who have seen it, and the small one is small.
func TestPhotoFiles(t *testing.T) {
	a := newEnv(t).setup()
	planOf(a)
	file := pngOf(t, 1200, 900)
	p := a.do("POST", "/photos", map[string]any{"rack_id": 1, "file": file}).want(t, 201).body
	if p["bytes"] != float64(len(file)) {
		t.Errorf("of %d bytes it says %v", len(file), p["bytes"])
	}
	tags := map[string]bool{}
	for kind, name := range map[string]string{"file": "photo-1.png", "thumbnail": "photo-1.jpeg"} {
		at := "/photos/1/" + kind
		got := a.do("GET", at, nil).want(t, 200)
		tag := got.header.Get("ETag")
		tags[tag] = true
		if got.header.Get("Cache-Control") != "private, no-cache" || got.header.Get("Content-Disposition") != `inline; filename="`+name+`"` {
			t.Errorf("the %s: %v", kind, got.header)
		}
		if kept := a.do("GET", at+"?v="+p["hash"].(string), nil).want(t, 200); !strings.Contains(kept.header.Get("Cache-Control"), "immutable") {
			t.Errorf("the %s by its hash: %v", kind, kept.header)
		}
		if same := a.do("GET", at, nil, "If-None-Match", tag).want(t, 304); len(same.raw) != 0 || same.header.Get("ETag") != tag {
			t.Errorf("the %s again: %d bytes, %v", kind, len(same.raw), same.header)
		}
		a.do("GET", at, nil, "If-None-Match", `"other"`).want(t, 200)
		c, format, err := image.DecodeConfig(bytes.NewReader(got.raw))
		if kind == "thumbnail" && (err != nil || format != "jpeg" || c.Width != 480 || c.Height != 360) {
			t.Errorf("the small one is %s of %v, %v", format, c, err)
		}
	}
	if len(tags) != 2 {
		t.Errorf("the two files have the tags %v", tags)
	}
	// There is an end to them.
	for range store.MaxPhotos - 1 {
		a.do("POST", "/photos", map[string]any{"rack_id": 1, "file": pngOf(t, 2, 2)}).want(t, 201)
	}
	a.do("POST", "/photos", map[string]any{"rack_id": 1, "file": pngOf(t, 2, 2)}).want(t, 422, "too_many_photos")
	a.do("POST", "/photos", map[string]any{"rack_id": 2, "file": pngOf(t, 2, 2)}).want(t, 201)
}
