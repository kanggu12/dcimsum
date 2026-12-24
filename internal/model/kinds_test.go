package model

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The kinds of device are written out wherever one is asked for: in the record, in the conditions of an alert
// channel, in the filters of the API and of the tools. A kind that one of them does not know is refused there.
func TestEveryListOfKindsHasThemAll(t *testing.T) {
	want := []string{"cooling", "other", "patch_panel", "pdu", "sensor", "server", "storage", "switch", "ups"}
	found := 0
	for _, dir := range []string{".", "../api", "../mcp", "../importer"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range regexp.MustCompile(`enum:"([^"]*\bpatch_panel\b[^"]*)"`).FindAllStringSubmatch(string(b), -1) {
				found++
				got := slices.DeleteFunc(strings.Split(m[1], ","), func(s string) bool { return s == "" })
				if slices.Sort(got); !slices.Equal(got, want) {
					t.Errorf("%s has the kinds %v, want %v", f, got, want)
				}
			}
		}
	}
	if found < 4 {
		t.Errorf("only %d lists were looked at", found)
	}
}
