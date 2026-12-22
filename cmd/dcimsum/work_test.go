package main

import (
	"strings"
	"testing"
)

// Work orders from the command line: the example's two, and one planned here and worked through,
// whose step finds the records changed since it was planned.
func TestWorkCommands(t *testing.T) {
	signedIn(t)
	want(t, []string{"work", "list"}, "Install gpu09 at A08", "Rack gpu08 for burn-in", "0/3", "3/3", "A08")
	if out := want(t, []string{"work", "list", "--open"}, "Install gpu09 at A08"); strings.Contains(out, "gpu08") {
		t.Errorf("--open lists a done work order:\n%s", out)
	}
	want(t, []string{"work", "show", "2"}, "Rack gpu08 for burn-in (done, install)", "move gpu08 to A08 U13",
		"connect gpu08 eth0 - leaf-a08 Ethernet4", "OPS-1017", "done ")
	if list := jsonItems(t, "work", "list", "--rack", "A08"); len(list) != 2 {
		t.Errorf("A08 has %d work orders", len(list))
	}

	want(t, []string{"work", "add", "Move cn060", "--kind", "move", "--state", "planned", "--assignee", "admin", "--at", "2030-01-02 10:00",
		"--until", "2030-01-02 12:00", "--ticket", "https://tickets.example.net/browse/OPS-9"}, "Added work order 3: Move cn060 (planned)")
	wantError(t, []string{"work", "add", "Bad", "--ticket", "ftp://tickets.example.net/9"}, "ticket_url")
	wantError(t, []string{"work", "add", "Bad", "--assignee", "nobody"}, `no operator or admin "nobody"`)
	wantError(t, []string{"work", "add", "Bad", "--until", "2030-01-02 12:00"}, "starts_at")

	want(t, []string{"work", "step", "3", "disconnect", "cn060", "eth0"}, "Planned step 1: disconnect cn060 eth0 - leaf-a06 Ethernet10")
	want(t, []string{"work", "step", "3", "move", "cn060", "N04", "U20"}, "Planned step 2: move cn060 to N04 U20")
	wantError(t, []string{"work", "step", "3", "connect", "cn060", "eth0", "patch-n04", "20"}, "F1 to F24 at the front")
	want(t, []string{"work", "step", "3", "connect", "cn060", "eth0", "patch-n04", "front 20"}, "Planned step 3: connect cn060 eth0 - patch-n04 F20")
	want(t, []string{"work", "step", "3", "note", "Label both ends."}, "Planned step 4: Label both ends.")
	wantError(t, []string{"work", "step", "3", "move", "cn060", "N04", "U47"}, "position_u")
	wantError(t, []string{"work", "step", "3", "disconnect", "cn060", "eth9"}, `no cable on record in port "eth9"`)
	want(t, []string{"work", "show", "3"}, "Move cn060 (planned, move)", "When:", "Assignee: admin", "OPS-9", "move cn060 to N04 U20")

	// Nothing has changed yet.
	want(t, []string{"device", "cn060"}, "A06")
	want(t, []string{"work", "done", "3", "1"}, "Done, step 1: disconnect cn060 eth0 - leaf-a06 Ethernet10")
	// Someone else moves it first: the step says so, and does it when told to.
	want(t, []string{"move", "cn060", "--rack", "N03", "--u", "20"})
	out := want(t, []string{"work", "show", "3"}, "under way")
	if !strings.Contains(out, "and is at N03 U20 now") {
		t.Errorf("the step does not say the device was moved:\n%s", out)
	}
	wantError(t, []string{"work", "done", "3", "2"}, "--anyway")
	want(t, []string{"work", "done", "3", "2", "--anyway"}, "Done, step 2")
	want(t, []string{"device", "cn060"}, "N04")
	wantError(t, []string{"work", "done", "3", "2"}, "step 2 was done ")
	// A move is taken back while its device stands where it put it: back where it stood.
	want(t, []string{"work", "undo", "3", "2"}, "Took back step 2: move cn060 to N04 U20")
	want(t, []string{"device", "cn060"}, "N03")
	wantError(t, []string{"work", "undo", "3", "2"}, "step 2 is not done")
	want(t, []string{"work", "done", "3", "2", "--anyway"}, "Done, step 2")
	// A disconnect is changed back by hand.
	wantError(t, []string{"work", "undo", "3", "1"}, "changed back by hand")
	want(t, []string{"work", "done", "3", "4"}, "Done, step 4")
	want(t, []string{"work", "undo", "3", "4"}, "Took back step 4: Label both ends.")
	want(t, []string{"work", "drop", "3", "4"}, "Deleted step 4: Label both ends.")
	want(t, []string{"work", "done", "3", "3"}, "Done, step 3")
	// A connect taken back deletes the cable it made, and the work order is under way again.
	want(t, []string{"work", "undo", "3", "3"}, "Took back step 3: connect cn060 eth0 - patch-n04 F20")
	want(t, []string{"work", "show", "3"}, "under way")
	want(t, []string{"work", "done", "3", "3"}, "Done, step 3")
	want(t, []string{"work", "list", "--state", "done"}, "Move cn060", "3/3")
	want(t, []string{"work", "set", "3", "--notes", "Done early."}, "Changed work order 3: Move cn060 (done)")
	wantError(t, []string{"work", "done", "3", "9"}, "has 3 steps")
	want(t, []string{"work", "delete", "3"}, "Deleted Move cn060")
	want(t, []string{"device", "cn060"}, "N04")
}
