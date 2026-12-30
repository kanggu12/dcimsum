package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The file of what a device answered goes to where it is asked for, and what was replaced is told beside it.
func TestDeviceAnswerCommand(t *testing.T) {
	ownConfig(t)
	var asked url.Values
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/devices":
			fmt.Fprint(w, `{"items":[{"id":7,"name":"gpu-01"}],"total":1}`)
		case "/api/v1/devices/7/answer":
			asked = r.URL.Query()
			fmt.Fprint(w, `{"name":"dcimsum-answer-x.txt","text":"host-1\u001b[2J is it\n","counts":[{"kind":"name","values":1,"places":1},{"kind":"address","values":31,"places":70},{"kind":"new kind","values":2,"places":2}],"changes":[{"line":1,"from":0,"to":6,"kind":"name"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	t.Setenv("DCIMSUM_SERVER", s.URL)
	t.Setenv("DCIMSUM_TOKEN", "dcs_made_up")

	out, errs, code := cli(t, "", "devices", "answer", "gpu-01", "--hide", "Umbrella", "--hide", "blue whale")
	if code != 0 || !strings.HasPrefix(out, "host-1") || strings.Contains(out, "\x1b") || errs != "Replaced 1 name, 31 addresses, 2 new kind\n" {
		t.Errorf("to the screen: %d %q %q", code, out, errs)
	}
	if !slices.Equal(asked["hide"], []string{"Umbrella", "blue whale"}) || asked.Get("format") != "json" {
		t.Errorf("asked with %v", asked)
	}
	// The file has what the server sent, letter for letter.
	file := filepath.Join(t.TempDir(), "a.txt")
	if out, errs, code := cli(t, "", "devices", "answer", "gpu-01", "--out", file); code != 0 || out != "" || !strings.Contains(errs, "Wrote "+file) {
		t.Errorf("to a file: %d %q %q", code, out, errs)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "host-1\x1b[2J is it\n" {
		t.Errorf("the file has %q, %v", b, err)
	}
	wantError(t, []string{"devices", "answer"}, "one device")
	wantError(t, []string{"devices", "answer", "gpu-01", "gpu-02"}, "one device")
}

// The command against the server itself.
func TestDeviceAnswerOfTheServer(t *testing.T) {
	signedIn(t)
	out := want(t, []string{"devices", "answer", "cn001"}, "What a device answered to dcimsum", "kind          server")
	if strings.Contains(out, "cn001") {
		t.Errorf("the name of the device is in it:\n%s", out)
	}
}
