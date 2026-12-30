package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The electricity of the months from the command line: a bill typed in, seen in the table and in a file, and taken away;
// and meters chosen, which are devices that say what goes through them.
func TestEnergyCommands(t *testing.T) {
	signedIn(t)
	ok := func(args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: exit %d: %s", args, code, errs)
		}
		return out
	}
	has := func(out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("no %q in:\n%s", w, out)
			}
		}
	}
	has(ok("energy"), "PLACE", "IT KWH", "PUE", "everything", "Example campus/Hall A")
	has(ok("energy", "bill", "Hall B", "2025-02", "--kwh", "1234.5", "--cost", "99", "--note", "No. 7"), "The bill of Example campus/Hall B for 2025-02 is 1234.5 kWh.")
	has(ok("energy", "bills", "hall b"), "2025-02", "1234.5", "99.00", "No. 7")
	out := ok("energy", "--from", "2025-01", "--to", "2025-03", "--room", "Hall B")
	// Of the months only that of which something is known, and all of them together.
	has(out, "2025-02", "together", "bill", "COST")
	if strings.Contains(out, "2025-01") || strings.Contains(out, "everything") {
		t.Errorf("%s", out)
	}
	has(ok("energy", "--month", "2025-02", "--csv"), "month,kind,site,room,it_kwh", "2025-02,room,Example campus,Hall B,0,,,0,672,1234.5,bill,")
	has(ok("energy", "--month", "2025-02", "--json"), `"facility_kwh": 1234.5`)
	file := filepath.Join(t.TempDir(), "february.xlsx")
	ok("energy", "--month", "2025-02", "--out", file)
	if b, err := os.ReadFile(file); err != nil || !strings.HasPrefix(string(b), "PK") {
		t.Errorf("%.20q %v", b, err)
	}
	has(ok("energy", "bill", "Hall B", "2025-02", "--kwh", "0"), "has no bill for 2025-02 now")

	for want, args := range map[string][]string{
		"does not say over SNMP": {"energy", "meter", "add", "Hall B", "gpu01"},
		"is no meter of":         {"energy", "meter", "remove", "Hall B", "gpu01"},
		"say how much it was":    {"energy", "bill", "Hall B", "2025-02"},
		"name a place and a":     {"energy", "bill", "Hall B", "--kwh", "3"},
		"no room is named":       {"energy", "bill", "Hall Q", "2025-02", "--kwh", "3"},
		"no site is named":       {"energy", "--site", "Hall B"},
		"give --month, or":       {"energy", "--month", "2025-02", "--from", "2025-01"},
		"every place":            {"energy", "--room", "Hall B", "--csv"},
		"energy takes bills":     {"energy", "bils"},
		"--since is now or":      {"energy", "meter", "add", "Hall B", "gpu01", "--since", "2025"},
	} {
		if _, errs, code := cli(t, "", args...); code == 0 || !strings.Contains(errs, want) {
			t.Errorf("%q: exit %d: %s", args, code, errs)
		}
	}
}

// Meters are added to those there are and taken from them, and what they were when they were read goes with the choice.
func TestEnergyMeterCommands(t *testing.T) {
	ownConfig(t)
	const ups = `{"id":1,"site_id":3,"device_id":7,"name":"ups-a","reads":"input","watts":41000,"from":null,"until":null}`
	answers := map[string]string{
		"/api/v1/sites":   `{"items":[{"id":3,"name":"Main"}],"total":1}`,
		"/api/v1/rooms":   `{"items":[{"id":4,"site_id":3,"site_name":"Main","name":"Hall A"}],"total":1}`,
		"/api/v1/devices": `{"items":[{"id":7,"name":"ups-a"},{"id":8,"name":"ups-b"}],"total":2}`,
		"/api/v1/energy/meters": `{"items":[` + ups + `,
			{"id":2,"site_id":3,"device_id":null,"name":"ups-old","reads":"","watts":null,"from":null,"until":"2026-11-02T00:00:00Z"}],"total":2}`,
	}
	var sent, asked string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			sent = string(b)
		} else if r.URL.Path == "/api/v1/energy/meters" {
			asked = r.URL.RawQuery
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, answers[r.URL.Path])
	}))
	t.Cleanup(s.Close)
	t.Setenv("DCIMSUM_SERVER", s.URL)
	t.Setenv("DCIMSUM_TOKEN", "dcs_made_up")

	want(t, []string{"energy", "meters", "main"}, "Main", "ups-a", "input", "41.0", "ups-old", "2026-11-0")
	if asked != "site=3" {
		t.Errorf("asked for %s", asked)
	}
	want(t, []string{"energy", "meter", "add", "main", "UPS-B", "--since", "always"}, "What Main takes is read from ups-a, ups-b.")
	if !strings.Contains(sent, `"site_id":3`) || !strings.Contains(sent, `"devices":[7,8]`) || !strings.Contains(sent, `"since":"always"`) || !strings.Contains(sent, `"was":[7]`) {
		t.Errorf("sent %s", sent)
	}
	want(t, []string{"energy", "meter", "remove", "Main", "ups-a"}, "Main has no meter now.")
	if !strings.Contains(sent, `"devices":[]`) {
		t.Errorf("sent %s", sent)
	}
	wantError(t, []string{"energy", "meter", "remove", "Main", "ups-b"}, "ups-b is no meter of Main")
}
