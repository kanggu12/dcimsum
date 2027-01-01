package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Root cause analyses from the command line, on the example: those it comes with, and one that is written down, filled in,
// read, and deleted.
func TestRCACommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverOf(t, nil, true)); code != 0 {
		t.Fatalf("sign in: %d %s", code, errs)
	}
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
	// Those of the example: each fits the issues that it is of.
	const cut = "Rack A04 was cut off when its switch failed"
	has(ok("rca"), "LASTED", cut, "design", "2 of 4 done, 1 late", "cn044 hung", "ups-b ran on battery", "gpu03 lost one of its GPUs", "goes on")
	has(ok("rca", "--late"), cut)
	if out := ok("rca", "--open"); strings.Contains(out, cut) || !strings.Contains(out, "gpu03") {
		t.Errorf("those that are not done:\n%s", out)
	}
	has(ok("rca", "--cause", "external"), "ups-b")
	has(ok("rca", "show", cut), "RCA:", "done, critical", "Noticed:", "What happened", "leaf-a04", "why? ", "the root, design", "What is done about it", "late, due ", "Timeline", "issue opened", "The switch has no light on")
	has(ok("rca", "sheet", "gpu03 lost one of its GPUs"), "not yet, since", "Example Systems R-5517760 (approved)")
	has(ok("rca", "actions", "--late"), "Write down the spare switch", "late, due ")
	has(ok("rca", "analysis"), "Analyses", "4 (1 draft, 1 in review, 2 done)", "hardware", "MONTH", "AGAIN")

	// One that is written down for an issue that is there.
	var open []struct {
		ID     int64  `json:"id"`
		Device string `json:"device_name"`
		Code   string `json:"code"`
	}
	if err := json.Unmarshal([]byte(ok("issues", "--json")), &open); err != nil {
		t.Fatal(err)
	}
	id := ""
	for _, i := range open {
		if i.Device == "cn019" && i.Code == "ssh" {
			b, _ := json.Marshal(i.ID)
			id = string(b)
		}
	}
	if id == "" {
		t.Fatalf("no issue of cn019 among %+v", open)
	}
	has(ok("rca", "suggest", id), "Began ", "named", "cn019")
	made := ok("rca", "add", "cn019 does not answer", "--issue", "#"+id, "--device", "cn020", "--severity", "minor")
	has(made, "cn019 does not answer (draft, minor): 2 devices, 0 causes, 0 actions")
	nr := regexp.MustCompile(`#\d+`).FindString(made)
	has(ok("rca", "suggest", id), "There is one already: "+nr)
	has(ok("rca", "set", nr, "--summary", "It hangs.\nA restart helps.", "--state", "review", "--noticed", "none"), "(review, minor)")
	has(ok("rca", "cause", nr, "The", "kernel", "hangs", "--kind", "software", "--why", "It did not answer", "--why", "It was stuck"), "1 cause,")
	has(ok("rca", "action", nr, "Update the kernel", "--owner", "Kim", "--by", "2020-01-31"), "1 action")
	has(ok("rca", "done", nr, "1"), "1. Update the kernel (done ")
	has(ok("rca", "done", nr, "1", "--undo"), "late, due 2020-01-31")
	has(ok("rca", "done", nr, "1", "--rma", "SR-2092870"), "late, due")
	ok("rca", "note", nr, "Looked", "at", "it", "--at", "00:00")
	has(ok("rca", "gather", nr), "lines")
	out := ok("rca", "show", nr)
	has(out, "It hangs.\nA restart helps.", "why? It did not answer", "Looked at it", "prevents it, late, due 2020-01-31, Kim, Example Systems R-5517760")
	if strings.Contains(out, "Noticed:") {
		t.Errorf("when it was noticed was taken away:\n%s", out)
	}
	var whole model.RCA
	if err := json.Unmarshal([]byte(ok("rca", "show", "cn019 does not answer", "--json")), &whole); err != nil || len(whole.Entries) == 0 || len(whole.Issues) != 1 {
		t.Errorf("%v: %+v", err, whole)
	}
	file := filepath.Join(t.TempDir(), "rca.xlsx")
	ok("rca", "sheet", nr, "--out", file)
	if b, err := os.ReadFile(file); err != nil || !strings.HasPrefix(string(b), "PK") {
		t.Errorf("%.20q %v", b, err)
	}
	file = filepath.Join(t.TempDir(), "all.csv")
	ok("rca", "--state", "review", "--out", file)
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), "cn019 does not answer") || strings.Contains(string(b), cut) {
		t.Errorf("%s %v", b, err)
	}
	has(ok("rca", "drop", nr, "cause", "1"), "0 causes")
	has(ok("rca", "add", "The lights went out", "--from", "2026-12-24 18:00", "--to", "2026-12-24 19:30"), "0 devices")
	has(ok("rca", "The lights"), "1h 30m")

	for want, args := range map[string][]string{
		"one of them":                     {"rca", "--open", "--late"},
		"no analysis has the number":      {"rca", "show", "Nothing of the kind"},
		"say with --issue":                {"rca", "add", "Something"},
		"is not the id of an issue":       {"rca", "suggest", "x"},
		"has no action":                   {"rca", "done", nr, "2"},
		"has no cause 1":                  {"rca", "drop", nr, "cause", "1"},
		"say cause or action":             {"rca", "drop", nr, "device", "1"},
		"say what to write in it":         {"rca", "set", nr},
		"is not a time like":              {"rca", "note", nr, "x", "--at", "noon"},
		"name one analysis, and say what": {"rca", "cause", nr},
	} {
		wantError(t, args, want)
	}
	has(ok("rca", "delete", nr), "cn019 does not answer is deleted.")
	wantError(t, []string{"rca", "show", nr}, "no such thing")
}
