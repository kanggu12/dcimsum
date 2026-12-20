package snmp

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/snmp/agent"
)

// A list of ports as long as an answer can be, in every VLAN, makes nothing of the ports the
// bridge does not have; and a name is kept as far as a name goes.
func TestAnswersOfAnyLength(t *testing.T) {
	v := agent.NewValues().Text(sysDescr, "switch").Ticks(sysUpTime, 100).Text(sysName, strings.Repeat("s", 60_000)).
		Text(ifDescr+".1", "eth1").Text(ifAlias+".1", strings.Repeat("a", 60_000)).Int(basePortIfIndex+".1", 1)
	for i := range 32 {
		v.Text(fmt.Sprintf("%s.0.%d", vlanTagged, i+1), strings.Repeat("\xff", 64_000))
	}
	target := serve(t, &agent.Agent{Values: v, Community: "public", Size: 65_000})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	res, err := New().Read(t.Context(), target)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res.Facts)
	if len(b) > 64<<10 {
		t.Errorf("the facts take %d KB", len(b)>>10)
	}
	// All that was made in the read, kept or not: 800 MB before.
	if made := (after.TotalAlloc - before.TotalAlloc) >> 20; made > 200 {
		t.Errorf("the read made %d MB", made)
	}
	if !strings.Contains(string(b), `"tagged":"1-32"`) && !strings.Contains(string(b), "1-32") {
		t.Errorf("the VLANs of the port that is there: %.400s", b)
	}
}
