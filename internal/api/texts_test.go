package api

import (
	"bytes"
	"image"
	"regexp"
	"strings"
	"testing"
)

// A picture for a text is sent by who may write, and its file is there for everyone who has its name.
func TestTextPictures(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	p := a.do("POST", "/pictures", map[string]any{"file": pngOf(t, 1200, 900)}).want(t, 201).body
	src, _ := p["src"].(string)
	if !regexp.MustCompile(`^/pictures/1200x900-[a-z0-9]{20}$`).MatchString(src) || p["key"] != strings.TrimPrefix(src, "/pictures/") || p["w_px"] != 1200.0 || p["created_by"] != "admin" {
		t.Errorf("a picture: %v", p)
	}
	for query, want := range map[string][2]any{"": {"png", 1200}, "?small=true": {"jpeg", 480}} {
		got := a.do("GET", src+query, nil).want(t, 200)
		c, format, err := image.DecodeConfig(bytes.NewReader(got.raw))
		if err != nil || format != want[0] || c.Width != want[1] {
			t.Errorf("%q: %s of %d, %v", query, format, c.Width, err)
		}
		if h := got.header; !strings.Contains(h.Get("Cache-Control"), "immutable") || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
			t.Errorf("%q: %v", query, h)
		}
		a.do("GET", src+query, nil, "If-None-Match", got.header.Get("ETag")).want(t, 304)
	}
	a.do("GET", src[:len(src)-1]+"_", nil).want(t, 422)
	a.do("GET", "/pictures/1200x900-aaaaaaaaaaaaaaaaaaaa", nil).want(t, 404)
	a.do("POST", "/pictures", map[string]any{"file": []byte("<svg/>")}).want(t, 422, "not_a_picture")
}
