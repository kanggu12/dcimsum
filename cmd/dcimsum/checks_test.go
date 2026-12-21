package main

import (
	"strconv"
	"strings"
	"testing"
)

// Checks of racks from the command line: the example's three, one done here from the start to its
// end, and the example's finding settled into the record.
func TestCheckCommands(t *testing.T) {
	signedIn(t)
	want(t, []string{"checks", "list"}, "A08", "1 different", "all as recorded")
	if list := jsonItems(t, "checks", "list", "--unsettled"); len(list) != 1 {
		t.Errorf("%d checks with something to settle", len(list))
	}
	want(t, []string{"checks", "racks"}, "A06", "A01", "never")

	out := want(t, []string{"checks", "start", "A02"}, "Check 4 of A02:")
	if !strings.Contains(out, "devices to mark, 0 marked") {
		t.Errorf("start: %s", out)
	}
	want(t, []string{"checks", "start", "A02"}, "Check 4 of A02:")
	want(t, []string{"checks", "mark", "4", "cn011", "missing", "--note", "empty rails"}, "Marked cn011: missing, empty rails.")
	want(t, []string{"checks", "mark", "4", "cn012", "different", "--serial", "SN-LABEL"}, "Marked cn012: different, serial SN-LABEL")
	wantError(t, []string{"checks", "mark", "4", "cn012", "different"}, "say what is different")
	wantError(t, []string{"checks", "mark", "4", "gpu05", "missing"}, "not in the rack of the check")
	want(t, []string{"checks", "found", "4", "--u", "40", "--model", "R760"}, "U40, not on record")
	want(t, []string{"checks", "show", "4"}, "Check 4 of A02 (being done", "cn011", "missing, empty rails", "not marked")
	wantError(t, []string{"checks", "end", "4"}, "--rest leave")
	wantError(t, []string{"checks", "end", "4", "--rest", "all"}, "as_recorded or leave")
	want(t, []string{"checks", "end", "4", "--rest", "as_recorded"}, "Ended check 4 of A02: 1 missing, 1 different, 1 not on record.")
	wantError(t, []string{"checks", "delete", "4"}, "was ended")

	// One ended early leaves the rest not marked: partial, and not the rack's last check.
	want(t, []string{"checks", "start", "A03"}, "Check 5 of A03:")
	want(t, []string{"checks", "end", "5", "--rest", "leave"}, "Ended check 5 of A03: nothing found, partial: ")
	want(t, []string{"checks", "racks"}, "partly checked")
	want(t, []string{"checks", "list", "--rack", "A03"}, "partial: ")

	// The example's finding: the serial read goes into gpu05's record.
	var item string
	for _, c := range jsonItems(t, "checks", "list", "--rack", "A08") {
		for _, f := range c["findings"].([]any) {
			item = strconv.FormatInt(int64(f.(map[string]any)["id"].(float64)), 10)
		}
	}
	if item == "" {
		t.Fatal("the example's finding is not listed")
	}
	want(t, []string{"checks", "settle", "3", item, "serial"}, "serial taken by admin")
	want(t, []string{"device", "gpu05"}, "7HX2K93")
	wantError(t, []string{"checks", "settle", "3", item, "left"}, "settled already")
}
