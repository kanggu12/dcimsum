package settings

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// zones are names a time zone may be given as, and whether each is one.
var zones = map[string]bool{"UTC": true, "Asia/Seoul": true, "Europe/Berlin": true, "America/New_York": true,
	"Local": false, "": false, "Mars/Olympus": false, "../etc/passwd": false}

// A time zone is a named zone: not "Local", whose meaning is the machine's.
func TestTimeZoneSetting(t *testing.T) {
	for zone, ok := range zones {
		b, _ := json.Marshal(zone)
		_, err := Check("install.timezone", b)
		if (err == nil) != ok {
			t.Errorf("%q: %v", zone, err)
		}
	}
}

// The zones are known on a machine where Go is not installed, as on any server a release runs
// on: run again with GOROOT naming no folder, so that the zone files Go comes with are not
// found, and on Windows, which has none of its own, only the zones in the binary are left.
func TestTimeZonesWithoutGo(t *testing.T) {
	if os.Getenv("DCIMSUM_ZONE_CHILD") == "1" {
		TestTimeZoneSetting(t)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTimeZonesWithoutGo$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "DCIMSUM_ZONE_CHILD=1", "GOROOT="+t.TempDir()+"/none", "ZONEINFO=")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "PASS") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// A setting with a few values takes those and nothing else.
// A warning limit over its critical one is refused, at the one that was changed.
func TestCheckTogether(t *testing.T) {
	const warn, crit = "health.disk_warning_percent", "health.disk_critical_percent"
	for _, c := range []struct {
		stored, changed map[string]string
		at              string
	}{
		{nil, map[string]string{warn: "80"}, ""},
		{nil, map[string]string{warn: "98"}, warn},
		{map[string]string{warn: "95"}, map[string]string{crit: "94"}, crit},
		{map[string]string{crit: "94"}, map[string]string{warn: "99", crit: "90"}, crit},
		{map[string]string{crit: "94"}, map[string]string{warn: "94"}, ""},
		// Stored by an older version: another setting can still be changed.
		{map[string]string{warn: "99"}, map[string]string{"health.memory_warning_percent": "80"}, ""},
	} {
		got := CheckTogether(c.stored, c.changed)
		if (c.at == "" && len(got) > 0) || (c.at != "" && got[c.at] == nil) {
			t.Errorf("%v over %v: %v, want it at %q", c.changed, c.stored, got, c.at)
		}
	}
}

func TestOptions(t *testing.T) {
	for v, ok := range map[string]bool{`"admin"`: true, `"operator"`: true, `"viewer"`: false, `""`: false, `"Admin"`: false, `1`: false} {
		if _, err := Check("power.role", json.RawMessage(v)); (err == nil) != ok {
			t.Errorf("%s: %v", v, err)
		}
	}
}
