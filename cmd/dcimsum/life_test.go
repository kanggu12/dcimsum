package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// The warranties, the models' days and the spare parts of the example, from the command line.
func TestLifeCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverWith(t, &fakeCollector{})); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	ok := func(args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: exit %d: %s", args, code, errs)
		}
		return out
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, want) {
			t.Fatalf("%q: exit %d, %q, %q", args, code, out, errs)
		}
	}

	// The example's storage servers' warranties end within the 90 days, and its bastion's model
	// is out of support.
	if out := ok("warranty", "--warranty-within", "90"); !strings.Contains(out, "st01") || !strings.Contains(out, "Example Storage parts and labour") || strings.Contains(out, "cn001") {
		t.Errorf("%s", out)
	}
	// Days below 0 are no filter, and did not say so: the answer was every device.
	wantError(t, []string{"warranty", "--warranty-within", "-5"}, "warranty_within")
	if out := ok("warranty", "--support-ended"); !strings.Contains(out, "bastion") || strings.Contains(out, "st01") {
		t.Errorf("%s", out)
	}
	if out := ok("warranty", "--by-month"); !strings.Contains(out, "MONTH") || !strings.Contains(out, "within 90 days") {
		t.Errorf("%s", out)
	}
	var months struct{ Months []any }
	if json.Unmarshal([]byte(ok("warranty", "--by-month", "--json")), &months) != nil || len(months.Months) != 12 {
		t.Errorf("%+v", months)
	}

	// A model's days, kept once for all its devices; none takes one away.
	if out := ok("models", "ex-1100"); !strings.Contains(out, "EX-1100") || !strings.Contains(out, "SUPPORTED UNTIL") {
		t.Errorf("%s", out)
	}
	ok("set-model", "EX-1100", "--end-of-support", "none")
	if out := ok("warranty", "--support-ended"); strings.Contains(out, "bastion") {
		t.Errorf("after the day was taken away: %s", out)
	}
	refused("end_of_support", "set-model", "EX-1100", "--end-of-support", "2027-02-30")
	// A model no device is recorded with yet keeps its days for the ones to come.
	ok("set-model", "EX-9999", "--maker", "Example", "--end-of-sale", "2027-01-31")
	if out := ok("models", "ex-9999"); !strings.Contains(out, "2027-01-31") {
		t.Errorf("%s", out)
	}
	refused("say what to keep", "set-model", "EX-9999")

	// Days of devices set from the command line.
	ok("set", "cn001", "--warranty", "2027-01-15", "--contract-number", "ESC-9")
	if out := ok("warranty", "cn001"); !strings.Contains(out, "2027-01-15") || !strings.Contains(out, "ESC-9") {
		t.Errorf("%s", out)
	}

	// The devices of one month, from its first day to its last, as warranty --by-month counts
	// them; a month that is none is refused, naming the field.
	ok("set", "cn001", "--warranty", "2031-05-31")
	ok("set", "cn002", "--warranty", "2031-06-01")
	if out := ok("warranty", "--warranty-month", "2031-05"); !strings.Contains(out, "cn001") || strings.Contains(out, "cn002") {
		t.Errorf("%s", out)
	}
	if out := ok("devices", "--warranty-month", "2031-06"); !strings.Contains(out, "cn002") || strings.Contains(out, "cn001") {
		t.Errorf("%s", out)
	}
	refused("warranty_month", "warranty", "--warranty-month", "2031-13")

	// Spare parts: the one the example keeps too few of, one taken out into a device, the count
	// after counting the shelf.
	if out := ok("spares", "--low"); !strings.Contains(out, "NVMe drive 3.84 TB") || strings.Contains(out, "Fan module") {
		t.Errorf("%s", out)
	}
	if out := ok("spares", "take", "power supply 1600 w", "--room", "Hall A", "--device", "cn002", "--note", "PSU 1 failed"); !strings.Contains(out, "3 left") {
		t.Errorf("%s", out)
	}
	refused("fewer than 9", "spares", "take", "Power supply 1600 W", "--count", "9")
	ok("spares", "put", "Power supply 1600 W", "--count", "2")
	if out := ok("spares", "moves", "--device", "cn002"); !strings.Contains(out, "1 out") || !strings.Contains(out, "PSU 1 failed") || strings.Contains(out, "2 in") {
		t.Errorf("what went into cn002:\n%s", out)
	}
	// A room alone narrows them too, and one that there is not is said.
	if out := ok("spares", "moves", "--room", "Hall B"); strings.Contains(out, "PSU 1 failed") {
		t.Errorf("the moves of another room: %s", out)
	}
	wantError(t, []string{"spares", "moves", "--room", "nope"}, "nope")
	if out := ok("spares", "moves", "Power supply 1600 W", "--room", "Hall A"); !strings.Contains(out, "2 in") || !strings.Contains(out, "cn002") {
		t.Errorf("the moves of the part:\n%s", out)
	}
	ok("spares", "add", "Rail kit", "--room", "Hall B", "--quantity", "2", "--minimum", "1", "--where", "Cage 3")
	ok("spares", "set", "Rail kit", "--quantity", "0")
	// A number below 0 is refused, and was taken for one that was not given.
	wantError(t, []string{"spares", "set", "Rail kit", "--quantity", "-5"}, "0 or more")
	wantError(t, []string{"set", "cn011", "--weight", "-5"}, "0 or more")
	// The help says no mark of the program's own as a default.
	if _, errs, _ := cli(t, "", "set", "-h"); strings.Contains(errs, "default -1") {
		t.Errorf("the help of set:\n%s", errs)
	}
	if out := ok("spares", "list", "rail", "--low"); !strings.Contains(out, "Rail kit") {
		t.Errorf("%s", out)
	}
	ok("spares", "delete", "Rail kit")
	refused(`no spare part is named "Rail kit"`, "spares", "take", "Rail kit")
}
