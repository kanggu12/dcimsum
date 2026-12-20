package main

import (
	"encoding/xml"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// qrServer answers what the command asks: the installation's address, a device and two racks of
// one name.
func qrServer(t *testing.T, publicURL string) string {
	t.Helper()
	ownConfig(t)
	answers := map[string]string{
		"/api/v1/info":    fmt.Sprintf(`{"public_url":%q}`, publicURL),
		"/api/v1/devices": `{"items":[{"id":7,"name":"gpu-01"},{"id":8,"name":"gpu-011"}],"total":2}`,
		"/api/v1/racks":   `{"items":[{"id":3,"name":"A02","room_name":"Hall A"},{"id":4,"name":"A02","room_name":"Hall B"},{"id":5,"name":"A03","room_name":"Hall A"}],"total":3}`,
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(s.Close)
	t.Setenv("DCIMSUM_SERVER", s.URL)
	t.Setenv("DCIMSUM_TOKEN", "dcs_made_up")
	return s.URL
}

func TestQR(t *testing.T) {
	qrServer(t, "https://dcim.example.net/")
	out := want(t, []string{"qr", "GPU-01"}, "GPU-01  https://dcim.example.net/devices/7")
	// The code of 36 bytes is 29 modules wide, 37 with its edge, and two rows of it make a line.
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	middle := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(lines[10], "")
	if len(lines) != 20 || len([]rune(middle)) != 37 {
		t.Errorf("%d lines, one of them %q", len(lines), middle)
	}
	want(t, []string{"qr", "--rack", "A03"}, "A03  https://dcim.example.net/racks/5")
	want(t, []string{"qr", "--rack", "a02", "--room", "Hall B"}, "https://dcim.example.net/racks/4")
	want(t, []string{"qr", "--rack", "A03", "--json"}, `"url": "https://dcim.example.net/racks/5"`)

	dir := t.TempDir()
	svg, pic := filepath.Join(dir, "a03.svg"), filepath.Join(dir, "a03.PNG")
	want(t, []string{"qr", "--rack", "A03", "--out", svg, "--json"}, `"file": "`+svg+`"`)
	if _, err := os.Stat(svg); err != nil {
		t.Error("with --json the file was not written: ", err)
	}
	want(t, []string{"qr", "--rack", "A03", "--out", svg}, "The QR code of A03 is in "+svg)
	b, err := os.ReadFile(svg)
	if err != nil {
		t.Fatal(err)
	}
	var drawing struct {
		Title string `xml:"title"`
	}
	if err := xml.Unmarshal(b, &drawing); err != nil || drawing.Title != "A03 https://dcim.example.net/racks/5" {
		t.Errorf("%q, %v", drawing.Title, err)
	}
	want(t, []string{"qr", "gpu-01", "--out", pic})
	f, err := os.Open(pic)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if img, err := png.Decode(f); err != nil || img.Bounds().Dx() != 37*16 {
		t.Errorf("the picture: %v, %v", img, err)
	}

	wantError(t, []string{"qr"}, "give one device, or one rack")
	wantError(t, []string{"qr", "gpu-01", "--rack", "A03"}, "give one device, or one rack")
	wantError(t, []string{"qr", "gpu-01", "gpu-011"}, "give one device, or one rack")
	wantError(t, []string{"qr", "gpu-01", "--room", "Hall A"}, "--room goes with --rack")
	wantError(t, []string{"qr", "gpu-01", "--out", filepath.Join(dir, "a.jpg")}, "ends in .svg or .png")
	wantError(t, []string{"qr", "gpu-09"}, `there is no device "gpu-09"`)
	wantError(t, []string{"qr", "--rack", "A02"}, "say which with --room")
	if _, err := os.Stat(filepath.Join(dir, "a.jpg")); err == nil {
		t.Error("a file was made for a kind there is none of")
	}
}

// Without an address of its own the installation is where this machine reaches it, and one that only
// this machine reaches is said to be that.
func TestQRWithoutPublicURL(t *testing.T) {
	url := qrServer(t, "")
	out, errs, code := cli(t, "", "qr", "gpu-01")
	if code != 0 || !strings.Contains(out, "gpu-01  "+url+"/devices/7") || !strings.Contains(errs, "answers on this machine only") {
		t.Errorf("exit %d: %s\n%s", code, out, errs)
	}
	qrServer(t, "http://192.0.2.10:8740")
	if _, errs, code := cli(t, "", "qr", "gpu-01"); code != 0 || errs != "" {
		t.Errorf("exit %d: %s", code, errs)
	}
	// Longer than a code of the sizes made here holds.
	qrServer(t, "https://dcim.example.net/"+strings.Repeat("a/", 100))
	wantError(t, []string{"qr", "gpu-01"}, "longer than 213 bytes")
}
