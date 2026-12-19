package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"
)

// pngOf is a blank picture of a size.
func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A picture under a plan is put in where it fits, moved, replaced in its place and taken away,
// each from the version that was seen.
func TestRoomPicture(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	planOf(a)
	file := pngOf(t, 200, 100)
	a.do("GET", "/rooms/1/picture", nil).want(t, 404, "not_found")
	// A place alone is of no use without a picture.
	a.do("PUT", "/rooms/1/picture", map[string]any{"opacity": 30}).want(t, 422, "required")
	r := a.do("PUT", "/rooms/1/picture", map[string]any{"file": file}).want(t, 200)
	// The room is 10 by 8 metres and the picture twice as wide as deep: across all of it, in the middle.
	if p := r.body; p["x_mm"] != 0.0 || p["y_mm"] != 1500.0 || p["width_mm"] != 10000.0 || p["opacity"] != 50.0 || p["type"] != "image/png" || p["w_px"] != 200.0 {
		t.Errorf("the picture as first put: %s", r.raw)
	}
	tag := r.header.Get("ETag")
	a.do("PUT", "/rooms/1/picture", map[string]any{"opacity": 30}).want(t, 428)
	r = a.do("PUT", "/rooms/1/picture", map[string]any{"opacity": 30, "x_mm": -200, "width_mm": 5000}, "If-Match", tag).want(t, 200)
	if p := r.body; p["x_mm"] != -200.0 || p["y_mm"] != 1500.0 || p["width_mm"] != 5000.0 || p["opacity"] != 30.0 {
		t.Errorf("the picture moved: %s", r.raw)
	}
	a.do("PUT", "/rooms/1/picture", map[string]any{"opacity": 40}, "If-Match", tag).want(t, 409, "version_conflict")
	// Another file goes where the one before lay.
	r = a.do("PUT", "/rooms/1/picture", map[string]any{"file": pngOf(t, 50, 100)}, "If-Match", r.header.Get("ETag")).want(t, 200)
	if p := r.body; p["x_mm"] != -200.0 || p["width_mm"] != 5000.0 || p["w_px"] != 50.0 {
		t.Errorf("the picture replaced: %s", r.raw)
	}

	// The room tells of it, and the file comes back as it was, to be kept only under its own name.
	room := a.do("GET", "/rooms/1", nil).want(t, 200)
	told, _ := room.body["picture"].(map[string]any)
	if told["hash"] != r.body["hash"] {
		t.Fatalf("the room's picture: %v", told)
	}
	for query, cached := range map[string]bool{"": false, "?v=other": false, "?v=" + told["hash"].(string): true} {
		got := a.do("GET", "/rooms/1/picture"+query, nil).want(t, 200)
		if !bytes.Equal(got.raw, pngOf(t, 50, 100)) || got.header.Get("Content-Type") != "image/png" || got.header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("the file with %q: %d bytes, %v", query, len(got.raw), got.header)
		}
		if strings.Contains(got.header.Get("Cache-Control"), "immutable") != cached {
			t.Errorf("the file with %q may be kept: %q", query, got.header.Get("Cache-Control"))
		}
	}

	// What is not a picture, or could do more than be looked at, is refused.
	for _, bad := range []string{`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`, "GIF89a", "text"} {
		a.do("PUT", "/rooms/1/picture", map[string]any{"file": []byte(bad)}, "If-Match", r.header.Get("ETag")).want(t, 422, "not_a_picture")
	}
	v := e.user(a, "looker", "viewer")
	v.do("GET", "/rooms/1/picture", nil).want(t, 200)
	v.do("PUT", "/rooms/1/picture", map[string]any{"opacity": 30}, "If-Match", r.header.Get("ETag")).want(t, 403)

	// It is in an export, unless it is left out, and comes back from one.
	whole := a.do("GET", "/export", nil).want(t, 200)
	if !bytes.Contains(whole.raw, []byte(base64.StdEncoding.EncodeToString(pngOf(t, 50, 100)))) {
		t.Error("the picture is not in the export")
	}
	if without := a.do("GET", "/export?pictures=false", nil).want(t, 200); bytes.Contains(without.raw, []byte(`"picture"`)) {
		t.Error("the picture is in an export without pictures")
	}
	a.do("DELETE", "/rooms/1/picture", nil, "If-Match", r.header.Get("ETag")).want(t, 204)
	a.do("DELETE", "/rooms/1/picture", nil, "If-Match", r.header.Get("ETag")).want(t, 404)
	a.do("POST", "/import", json.RawMessage(whole.raw)).want(t, 200)
	if p := a.do("GET", "/rooms/1", nil).want(t, 200).body["picture"].(map[string]any); p["hash"] != told["hash"] || p["x_mm"] != -200.0 || p["opacity"] != 30.0 {
		t.Errorf("the picture from the export: %v", p)
	}
	if res := a.do("POST", "/import?mode=update", json.RawMessage(whole.raw)).want(t, 200); !bytes.Contains(res.raw, []byte(`"room_picture":{"created":0,"updated":0,"unchanged":1`)) {
		t.Errorf("the same file again: %s", res.raw)
	}
	// The records of it hold no file.
	if log := a.do("GET", "/audit?entity=room_picture&limit=10", nil).want(t, 200); len(log.body["items"].([]any)) != 5 || len(log.raw) > 8000 {
		t.Errorf("the records of the picture: %s", log.raw)
	}
	// The room goes with its picture.
	a.do("DELETE", "/racks/1", nil, "If-Match", `"1"`).want(t, 204)
	a.do("DELETE", "/racks/2", nil, "If-Match", `"1"`).want(t, 204)
	a.do("DELETE", "/rooms/1", nil, "If-Match", `"1"`).want(t, 204)
	a.do("GET", "/rooms/1/picture", nil).want(t, 404)
}
