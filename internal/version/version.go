// Package version is dcimsum's version, set when a release is built.
package version

import (
	"debug/buildinfo"
	"os"
	"regexp"
	"runtime/debug"
	"strconv"
)

// Version is set by the release build with -ldflags "-X .../version.Version=v0.1.0". A build
// without it reports "dev" and the commit it was built from, when Go recorded one.
var Version = ""

// String is the version to show.
func String() string {
	if Version != "" {
		return Version
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				return "dev-" + s.Value[:7]
			}
		}
	}
	return "dev"
}

// release is a version that a release has, and no other build.
var release = regexp.MustCompile(`^v(\d{1,9})\.(\d{1,9})\.(\d{1,9})$`)

// Newer is whether a release came after another. Of a build that is no release nothing is known, so it is false then.
func Newer(v, than string) bool {
	a, b := release.FindStringSubmatch(v), release.FindStringSubmatch(than)
	if a == nil || b == nil {
		return false
	}
	for i := range a[1:] {
		x, _ := strconv.Atoi(a[i+1])
		y, _ := strconv.Atoi(b[i+1])
		if x != y {
			return x > y
		}
	}
	return false
}

// OfFile is the release that a dcimsum in a file is, empty when it is none or there is no such file. The file is only
// read: whoever asks may be root, and the file somebody else's. Go writes the tag that a program was built from into it.
func OfFile(path string) string {
	// What is opened has to be a file: a pipe would never end.
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	bi, err := buildinfo.ReadFile(path)
	if err != nil || bi.Path != "github.com/kanggu12/dcimsum/cmd/dcimsum" || !release.MatchString(bi.Main.Version) {
		return ""
	}
	return bi.Main.Version
}
