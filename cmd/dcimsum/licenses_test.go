package main

import (
	"runtime/debug"
	"strings"
	"testing"
)

// Whoever has the program alone, as from the install script or in the image, has the licenses with it: dcimsum's own, and
// that of every module that this very program is linked with, and those of the fonts in the pages.
func TestLicenses(t *testing.T) {
	out, errs, code := cli(t, "", "licenses")
	if code != 0 || errs != "" || !strings.HasPrefix(out, "MIT License\n\nCopyright (c) ") {
		t.Fatalf("%d %q %.80q", code, errs, out)
	}
	for _, want := range []string{"SIL OPEN FONT LICENSE", "Mozilla Public License", "Apache License", "### Go "} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q", want)
		}
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok || len(bi.Deps) < 10 {
		t.Fatal("the program does not say what it is linked with")
	}
	for _, m := range bi.Deps {
		if !strings.Contains(out, "\n### "+m.Path+" "+m.Version+"\n") {
			t.Errorf("no license of %s %s", m.Path, m.Version)
		}
	}
}
