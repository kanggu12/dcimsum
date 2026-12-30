package redfish

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/masking"
	"github.com/kanggu12/dcimsum/internal/masking/maskingtest"
)

// private are the facts of a BMC that are of a machine and not of its kind.
var private = []string{
	"bmc.system.serial", "bmc.system.uuid", "bmc.system.asset_tag", "bmc.chassis.serial", "bmc.board.serial", "bmc.mac", "bmc.ip", "os.hostname",
	"serial", "uuid", "wwn", "mac",
	// Some name a network port by its MAC address.
	"bmc.nics.name",
}

// A BMC that gives the masked answers is read as the one that gave them.
func TestMaskedAnswersReadTheSame(t *testing.T) {
	names, _ := filepath.Glob(filepath.Join("testdata", "*.json"))
	if len(names) == 0 {
		t.Fatal("no answers in testdata")
	}
	for _, name := range names {
		name = filepath.Base(name)
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, name)
			before := read(t, f.target(), collect.Full)
			masked, said := maskingtest.Mask(masking.JSON, before.Raw, before.Facts)
			var log struct {
				Responses []struct {
					URI    string          `json:"uri"`
					Status int             `json:"status"`
					Body   json.RawMessage `json:"body"`
				} `json:"responses"`
			}
			if err := json.Unmarshal([]byte(masked), &log); err != nil {
				t.Fatalf("no JSON any more: %v", err)
			}
			f.responses = map[string]recorded{}
			for _, r := range log.Responses {
				f.responses[r.URI] = recorded{Status: r.Status, Body: r.Body}
			}
			after := read(t, f.target(), collect.Full)
			// It is measured against the time of now.
			delete(before.Facts, "bmc.clock_offset_seconds")
			delete(said, "bmc.clock_offset_seconds")
			delete(after.Facts, "bmc.clock_offset_seconds")
			for _, d := range maskingtest.Differences(before.Facts, after.Facts, private...) {
				t.Error(d)
			}
			// What the file says was read is what is read of the file.
			for _, d := range maskingtest.Differences(said, after.Facts) {
				t.Errorf("facts and answer: %s", d)
			}
			for _, l := range maskingtest.Left(before.Facts, masked, private...) {
				t.Errorf("still there: %s", l)
			}
			if t.Failed() && os.Getenv("SHOW") != "" {
				t.Log(masked)
			}
		})
	}
}
