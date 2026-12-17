// Package version is dcimsum's version, set when a release is built.
package version

import "runtime/debug"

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
