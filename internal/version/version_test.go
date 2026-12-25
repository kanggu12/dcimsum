package version

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		v, than string
		want    bool
	}{
		{"v0.10.1", "v0.10.0", true},
		// By number and not by letter.
		{"v0.10.0", "v0.9.2", true},
		{"v0.9.2", "v0.10.0", false},
		{"v1.0.0", "v0.99.99", true},
		{"v0.10.0", "v0.10.0", false},
		// Nobody can tell what a build of somebody's own is.
		{"dev-1234567", "v0.10.0", false},
		{"v0.10.1", "dev", false},
		{"v0.11.0-snapshot", "v0.10.0", false},
		{"", "v0.10.0", false},
	} {
		if got := Newer(c.v, c.than); got != c.want {
			t.Errorf("%q newer than %q: %v", c.v, c.than, got)
		}
	}
}

// What is no dcimsum of a release is none, whatever lies there: this test's own program, a text, a folder, a pipe that
// nobody writes to, and nothing at all.
func TestOfFileIsNoRelease(t *testing.T) {
	dir := t.TempDir()
	text, pipe := filepath.Join(dir, "text"), filepath.Join(dir, "pipe")
	if err := os.WriteFile(text, []byte("#!/bin/sh\necho dcimsum v9.9.9\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/proc/self/exe", text, dir, pipe, filepath.Join(dir, "none")} {
		if got := OfFile(path); got != "" {
			t.Errorf("%s is %q", path, got)
		}
	}
}
