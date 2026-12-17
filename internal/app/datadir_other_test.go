//go:build !windows

package app

import (
	"os"
	"path/filepath"
	"testing"
)

// A new data folder is for this account only; one that is there keeps its mode.
func TestDataFolderIsPrivate(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "data")
	if err := makeDataFolder(dir); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("new folder: %v %v", fi.Mode(), err)
	}
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := makeDataFolder(dir); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o750 {
		t.Fatalf("a folder that was there changed: %v %v", fi.Mode(), err)
	}
}
