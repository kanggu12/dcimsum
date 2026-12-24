package health

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// in is a device in use that is collected, with facts given as JSON.
func in(facts ...string) Input {
	i := Input{Status: "active", Collected: true, SSH: &Run{Outcome: "ok"}, BMC: &Run{Outcome: "ok"}, Facts: map[string]json.RawMessage{}, Limits: DefaultLimits}
	for k := 0; k+1 < len(facts); k += 2 {
		i.Facts[facts[k]] = json.RawMessage(facts[k+1])
	}
	return i
}

// say is the faults in a line each, to compare.
func say(list []Issue) string {
	var out []string
	for _, i := range list {
		s := i.Level + " " + i.Code
		if i.Subject != "" {
			s += " " + i.Subject
		}
		if i.Value != nil {
			s += fmt.Sprintf(" %.0f", *i.Value)
		}
		if i.Detail != "" {
			s += " (" + i.Detail + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func TestCheck(t *testing.T) {
	at := func(now string) func(*Input) {
		return func(i *Input) {
			var err error
			if i.Now, err = time.Parse(time.RFC3339, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	with := func(i Input, f func(*Input)) Input { f(&i); return i }
	for _, c := range []struct {
		name string
		in   Input
		want string
	}{
		{"nothing wrong", in("bmc.health", `"ok"`, "bmc.power_state", `"on"`, "services.failed", `[]`, "time.synchronized", `true`), ""},
		{"no answer once", with(in(), func(i *Input) { i.SSH = &Run{"failed", "unreachable"} }), "warning ssh (unreachable)"},
		{"no answer twice", with(in(), func(i *Input) {
			i.SSH = &Run{"failed", "unreachable"}
			i.Silent = map[string]bool{NoSSH: true}
		}), "critical ssh (unreachable)"},
		// Looked at again after a run of its BMC: SSH has failed once all the same.
		{"no answer once, and open already", with(in(), func(i *Input) {
			i.SSH, i.Open = &Run{"failed", "unreachable"}, map[string]string{Issue{Code: NoSSH}.Key(): Warning}
		}), "warning ssh (unreachable)"},
		{"no answer for long, and the runs before are deleted", with(in(), func(i *Input) {
			i.SSH, i.Open = &Run{"failed", "unreachable"}, map[string]string{Issue{Code: NoSSH}.Key(): Critical}
		}), "critical ssh (unreachable)"},
		{"every GPU gone, open already and not read again", with(in("gpu.count", `2`, "pci.devices", `[{"vendor_id":"10de","class_id":"0302"},{"vendor_id":"10de","class_id":"0302"}]`), func(i *Input) {
			i.Open = map[string]string{Issue{Code: GPULost}.Key(): Warning}
		}), "warning gpu_lost 2"},
		{"a UPS with much to carry", in("ups.load_pct", `84`), "warning power.ups_load 84"},
		{"a UPS with too much to carry", in("ups.load_pct", `103`), "critical power.ups_load 103"},
		{"refused twice is a machine that is up", with(in(), func(i *Input) {
			i.SSH = &Run{"failed", "auth"}
			i.Silent = map[string]bool{NoSSH: true}
		}), "warning ssh (auth)"},
		{"waiting for an admin", with(in(), func(i *Input) { i.SSH = &Run{"failed", "reach_unconfirmed"} }), ""},
		{"planned devices do not answer yet", with(in(), func(i *Input) { i.Status = "planned"; i.SSH = &Run{"failed", "unreachable"} }), ""},
		{"not collected any more", with(in(), func(i *Input) { i.Collected = false; i.BMC = &Run{"failed", "timeout"} }), ""},
		{"off and in use", in("bmc.power_state", `"off"`), "critical power_off"},
		{"turned off from here", with(in("bmc.power_state", `"off"`), func(i *Input) {
			i.TurnedOff, i.SSH = true, &Run{"failed", "unreachable"}
		}), ""},
		{"turned off from here, and its BMC is gone too", with(in("bmc.power_state", `"off"`), func(i *Input) {
			i.TurnedOff, i.BMC = true, &Run{"failed", "timeout"}
		}), "warning bmc (timeout)"},
		{"turned off from here, and refused", with(in(), func(i *Input) { i.TurnedOff, i.SSH = true, &Run{"failed", "auth"} }), "warning ssh (auth)"},
		{"starting, and a fault before", with(in("bmc.power_state", `"off"`), func(i *Input) {
			i.Starting, i.SSH = true, &Run{"failed", "timeout"}
			i.Open = map[string]string{Issue{Code: PoweredOff}.Key(): Critical, Issue{Code: NoSSH}.Key(): Critical}
		}), "critical ssh (timeout); critical power_off"},
		{"started after a fault", with(in("bmc.power_state", `"on"`), func(i *Input) {
			i.Starting, i.SSH = true, &Run{"failed", "timeout"}
			i.Open = map[string]string{Issue{Code: PoweredOff}.Key(): Critical, Issue{Code: NoSSH}.Key(): Critical}
		}), "critical ssh (timeout)"},
		{"starting without a BMC, and a fault before", with(in(), func(i *Input) {
			i.Starting, i.SSH = true, &Run{"failed", "timeout"}
			i.Open = map[string]string{Issue{Code: NoSSH}.Key(): Critical}
		}), "critical ssh (timeout)"},
		{"starting", with(in("bmc.power_state", `"off"`), func(i *Input) { i.Starting, i.SSH = true, &Run{"failed", "timeout"} }), ""},
		{"its BMC is restarting", with(in(), func(i *Input) { i.BMCRestarting, i.BMC = true, &Run{"failed", "unreachable"} }), ""},
		{"off and recorded as offline", with(in("bmc.power_state", `"off"`), func(i *Input) { i.Status = "offline" }), ""},
		{"a part says it", in("bmc.health", `"critical"`, "bmc.psus", `[{"name":"PSU 2","state":"critical"},{"name":"PSU 1","state":"ok"}]`), "critical psu PSU 2"},
		{"only the BMC says it", in("bmc.health", `"warning"`), "warning bmc_health"},
		{"a sensor", in("bmc.sensors", `[{"name":"Fan 3","status":"critical","value":0,"unit":"rpm"},{"name":"Fan 4","status":"ok","value":5000}]`), "critical sensor Fan 3 0"},
		{"disks", in("storage.smart", `[{"name":"sda","health":"critical"},{"name":"sdb","health":"ok","pending":8},{"name":"nvme0n1","health":"ok","wear_percent":95},{"name":"sdc","health":"ok"}]`),
			"critical drive sda (smart); warning drive nvme0n1 95 (wear); warning drive sdb 8 (pending)"},
		{"one disk, said by both", in("storage.disks", `[{"name":"sda","serial":"S1"},{"name":"sdb","serial":"S2"}]`,
			"storage.smart", `[{"name":"sda","health":"ok","pending":8},{"name":"sdb","health":"ok"}]`,
			"bmc.health", `"critical"`, "bmc.drives", `[{"name":"Bay 0","serial":"S1","health":"critical","model":"M"},{"name":"Bay 1","serial":"S2","health":"warning","model":"M"},{"name":"Bay 2","serial":"","health":"warning","model":"M"}]`),
			"critical drive sda 8 (pending); warning drive Bay 1 (M); warning drive Bay 2 (M)"},
		{"one disk, said by three", in("storage.disks", `[{"name":"sda","serial":"S1"}]`, "storage.smart", `[{"name":"sda","health":"ok","pending":8}]`,
			"storage.raid_disks", `[{"name":"c0/252:0","serial":"S1","health":"critical","state":"failed"},{"name":"c0/252:1","serial":"ZR50EX01","health":"warning","state":"online"},{"name":"c0/252:2","serial":"","health":"critical","state":"offline"}]`,
			"bmc.drives", `[{"name":"Bay 1","serial":"ZR50EX010000C123","health":"critical","model":"M"},{"name":"Bay 2","serial":"","health":"critical","model":"M"}]`),
			"critical drive Bay 2 (M); critical drive c0/252:1 (predicted); critical drive c0/252:2 (offline); critical drive sda 8 (pending)"},
		{"hardware RAID", in("bmc.health", `"critical"`, "storage.raid_arrays", `[{"name":"c0/v0","state":"degraded"},{"name":"c0/v1","state":"failed"},{"name":"c1/v0","state":"rebuilding","rebuild_percent":12},{"name":"c2/v0","state":"ok"}]`,
			// What the controller says of itself is of the array that is named already, but for its battery.
			"storage.raid_controllers", `[{"name":"c0","health":"critical","battery":"ok"},{"name":"c1","health":"warning","battery":"failed"},{"name":"c2","health":"critical","battery":""},{"name":"c3","health":"ok","battery":"charging"}]`),
			"critical array c0/v0 (degraded); critical array c0/v1 (failed); critical raid_controller c2 (health); warning array c1/v0 12 (rebuilding); warning raid_controller c1 (battery_failed)"},
		{"an array in a state nobody knows", in("bmc.health", `"critical"`, "storage.raid_arrays", `[{"name":"c0/v0","state":"offline copy"}]`, "storage.raid_controllers", `[{"name":"c0","health":"critical","battery":""}]`),
			"critical raid_controller c0 (health)"},
		{"arrays", in("storage.arrays", `[{"name":"md0","state":"degraded"},{"name":"md1","state":"rebuilding","rebuild_percent":40},{"name":"md2","state":"ok"}]`),
			"critical array md0 (degraded); warning array md1 40 (rebuilding)"},
		// 91 of 100 that users can have, though df's own size holds 5 more for root.
		{"filling disks", in("storage.filesystems", `[{"mount":"/","fstype":"ext4","used_bytes":91,"available_bytes":9,"size_bytes":105},{"mount":"/data","fstype":"xfs","used_bytes":99,"available_bytes":1},{"mount":"/snap/core/1","fstype":"squashfs","used_bytes":1,"available_bytes":0},{"mount":"/var","fstype":"ext4","used_bytes":50,"available_bytes":50}]`),
			"critical filesystem /data 99; warning filesystem / 91"},
		{"memory", in("memory.used_bytes", `97`, "memory.total_bytes", `100`), "warning memory 97"},
		{"hot air", in("bmc.inlet_temp_c", `41`), "critical inlet 41"},
		{"a GPU gone from the driver", in("gpu.state", `[{"index":0,"temperature_c":50,"pcie_width":16,"pcie_width_max":16}]`,
			"pci.devices", `[{"vendor_id":"10de","class_id":"0302"},{"vendor_id":"10de","class_id":"0302"},{"vendor_id":"10de","class_id":"0680"},{"vendor_id":"1a03","class_id":"0300"}]`), "critical gpu_lost 1"},
		{"which GPU is gone", in("gpu.state", `[{"index":0,"uuid":"a"},{"index":1,"uuid":"c"}]`,
			"gpu.devices", `[{"uuid":"a","pci_slot":"0000:1b:00.0"},{"uuid":"b","pci_slot":"0000:43:00.0"},{"uuid":"c","pci_slot":"0000:91:00.0"}]`,
			"pci.devices", `[{"slot":"0000:1b:00.0","vendor_id":"10de","class_id":"0302"},{"slot":"0000:43:00.0","vendor_id":"10de","class_id":"0302"},{"slot":"0000:91:00.0","vendor_id":"10de","class_id":"0302"}]`),
			"critical gpu_lost 1 (0000:43:00.0)"},
		{"every GPU gone, seen once", in("gpu.count", `2`, "pci.devices", `[{"vendor_id":"10de","class_id":"0302"},{"vendor_id":"10de","class_id":"0302"}]`), "warning gpu_lost 2"},
		{"every GPU gone, seen twice", with(in("gpu.count", `2`, "pci.devices", `[{"vendor_id":"10de","class_id":"0302"},{"vendor_id":"10de","class_id":"0302"}]`), func(i *Input) {
			i.GPUsGone = true
		}), "critical gpu_lost 2"},
		// What it read before it went silent says nothing of now; its disks are as full as they were.
		{"silent, with memory and GPUs read before", with(in("memory.used_bytes", `97`, "memory.total_bytes", `100`, "gpu.state", `[{"index":0,"temperature_c":95}]`,
			"storage.filesystems", `[{"mount":"/","fstype":"ext4","used_bytes":99,"available_bytes":1}]`), func(i *Input) {
			i.SSH = &Run{"failed", "timeout"}
			i.Silent = map[string]bool{NoSSH: true}
		}), "critical ssh (timeout); critical filesystem / 99"},
		{"no answer once, with memory read before", with(in("memory.used_bytes", `97`, "memory.total_bytes", `100`), func(i *Input) { i.SSH = &Run{"failed", "timeout"} }), "warning ssh (timeout); warning memory 97"},
		{"a BMC gone silent with warm air", with(in("bmc.inlet_temp_c", `41`), func(i *Input) {
			i.BMC = &Run{"failed", "timeout"}
			i.Silent = map[string]bool{NoBMC: true}
		}), "warning bmc (timeout)"},
		{"no driver at all", in("gpu.state", `[]`, "pci.devices", `[{"vendor_id":"10de","class_id":"0302"}]`), ""},
		{"GPU troubles", in("gpu.state", `[{"index":2,"temperature_c":93,"ecc_errors":4,"pcie_width":8,"pcie_width_max":16}]`),
			"critical gpu_ecc GPU 2 4; critical gpu_temp GPU 2 93; warning gpu_link GPU 2 8 (x16)"},
		{"a cabled port that is down", with(in("net.interfaces", `[{"name":"eno1","state":"UP"},{"name":"eno2","state":"DOWN"},{"name":"eno3","state":"DOWN"}]`), func(i *Input) { i.Wired = []string{"eno2"} }), "warning link eno2"},
		{"InfiniBand with no subnet manager", in("ib.ports", `[{"port":"mlx5_0/1","state":"Initialize","physical_state":"LinkUp","link_layer":"InfiniBand"},{"port":"mlx5_1/1","state":"Down","physical_state":"Polling","link_layer":"InfiniBand"}]`), "warning ib_port mlx5_0/1 (Initialize)"},
		{"services", in("services.failed", `[{"name":"nfs-server.service","description":"NFS server"}]`), "warning service nfs-server.service (NFS server)"},
		{"a service without a description", in("services.failed", `[{"name":"backup.service","description":"backup.service"}]`), "warning service backup.service"},
		{"a certificate about to run out", with(in("tls.certificates", `[{"endpoint":"*:443","issued":"2026-01-01T00:00:00Z","expires":"2027-01-01T00:00:00Z"},{"endpoint":"*:8443","issued":"2026-01-01T00:00:00Z","expires":"2027-06-01T00:00:00Z"}]`), at("2026-12-27T12:00:00Z")), "warning certificate *:443 5 (soon)"},
		{"a certificate that has run out", with(in("tls.certificates", `[{"endpoint":"*:443","issued":"2026-01-01T00:00:00Z","expires":"2027-01-01T00:00:00Z"}]`), at("2027-01-01T00:00:00Z")), "warning certificate *:443 (expired)"},
		{"a certificate made for a week", with(in("tls.certificates", `[{"endpoint":"*:443","issued":"2026-12-01T00:00:00Z","expires":"2026-12-07T00:00:00Z"}]`), at("2026-12-04T00:00:00Z")), ""},
		{"a clock far off", in("time.offset_seconds", `-3.5`, "time.synchronized", `false`), "warning clock -4"},
		{"a UPS on its battery", in("ups.on_battery", `true`, "ups.battery_status", `"normal"`, "ups.charge_pct", `81`, "ups.runtime_seconds", `1260`), "warning power.on_battery 1260"},
		{"a UPS on its battery, which is low", in("ups.on_battery", `true`, "ups.battery_status", `"low"`, "ups.charge_pct", `12`, "ups.runtime_seconds", `180`),
			"critical power.battery_low 12 (low); warning power.on_battery 180"},
		{"a UPS whose battery is used up, back on the utility", in("ups.on_battery", `false`, "ups.battery_status", `"depleted"`), "critical power.battery_low (depleted)"},
		{"a UPS that is well", in("ups.on_battery", `false`, "ups.battery_status", `"normal"`, "ups.charge_pct", `100`), ""},
		{"a cooling unit with alarms and water under it", in("cooling.leak", `true`, "cooling.alarms", `[{"alarm":"Filter clogged","code":1101},{"alarm":"Water detected","code":1100}]`),
			"critical leak.detected; warning cooling.alarm Filter clogged; warning cooling.alarm Water detected"},
		{"a cooling unit that is dry", in("cooling.leak", `false`, "cooling.alarms", `[]`), ""},
		{"leak detectors of a BMC", in("bmc.leaks", `[{"name":"Moisture Leak Detector","kind":"moisture","state":"warning","place":"Chassis Moisture Detector"},{"name":"Overflow","kind":"float_switch","state":"critical","place":""},{"name":"Tray","kind":"moisture","state":"ok","place":""},{"name":"Gone","kind":"moisture","state":"absent","place":""}]`),
			"critical leak.detected Moisture Leak Detector (Chassis Moisture Detector); critical leak.detected Overflow"},
		// A UPS that stopped answering on its battery is still on it, as far as anyone knows.
		{"a UPS gone silent on its battery", with(in("ups.on_battery", `true`), func(i *Input) {
			i.SNMP = &Run{"failed", "timeout"}
			i.SNMPAnswered = true
			i.Silent = map[string]bool{NoSNMP: true}
		}), "warning snmp (timeout); warning power.on_battery"},
	} {
		if got := say(Check(c.in)); got != c.want {
			t.Errorf("%s: %s\n  want %s", c.name, got, c.want)
		}
	}
}

// A machine with a hundred failed services has one problem: the list stays readable.
func TestManyOfOneKind(t *testing.T) {
	var s []string
	for i := range 100 {
		s = append(s, fmt.Sprintf(`{"name":"unit-%d.service"}`, i))
	}
	if n := len(Check(in("services.failed", "["+strings.Join(s, ",")+"]"))); n != maxOfKind {
		t.Fatalf("%d faults", n)
	}
}

// The ones left out are the least: a critical sensor at the end of a long list of warnings is in it.
func TestTheWorstOfManyIsKept(t *testing.T) {
	var s []string
	for i := range 20 {
		s = append(s, fmt.Sprintf(`{"name":"Temp %d","status":"warning"}`, i))
	}
	s = append(s, `{"name":"Fan 9","status":"critical"}`)
	got := Check(in("bmc.sensors", "["+strings.Join(s, ",")+"]"))
	if len(got) != maxOfKind || got[0].Subject != "Fan 9" || got[0].Level != Critical {
		t.Fatalf("%d faults, the first %+v", len(got), got[0])
	}
}

// Two alert servers tell of one device: it is as bad as the worse of them says, in either order.
func TestTheWorseOfTwoAlertsIsKept(t *testing.T) {
	node := func(level, summary string) model.DeviceNode {
		n := model.DeviceNode{}
		n.State = model.NodeFiring
		n.About.Alerts = []model.ClusterAlert{{Name: "Hot", Level: level, Summary: summary}}
		return n
	}
	for _, nodes := range [][]model.DeviceNode{{node(Warning, "82"), node(Critical, "95")}, {node(Critical, "95"), node(Warning, "82")}} {
		got := Check(Input{Status: "active", Nodes: nodes})
		if len(got) != 1 || got[0].Level != Critical || got[0].Detail != "95" {
			t.Errorf("%+v", got)
		}
	}
}

// A node that was down stays a fault until it works, also once its machine was told to start; one that goes down
// because it was told to is none.
func TestANodeThatIsStarting(t *testing.T) {
	down := model.DeviceNode{}
	down.State, down.Cluster = model.NodeDown, "hpc"
	i := Input{Status: "active", Starting: true, Nodes: []model.DeviceNode{down}}
	if got := Check(i); len(got) != 0 {
		t.Errorf("a node that restarts: %+v", got)
	}
	i.Open = map[string]string{Issue{Code: ClusterNode, Subject: "hpc"}.Key(): Critical}
	if got := Check(i); len(got) != 1 || got[0].Code != ClusterNode {
		t.Errorf("a node that was down before: %+v", got)
	}
}

// A device with no fault is well only when something was read of it.
func TestWorst(t *testing.T) {
	for _, c := range []struct {
		levels        []string
		known, failed bool
		want          string
	}{{nil, true, false, "ok"}, {nil, false, false, "unknown"}, {[]string{Warning}, false, false, "warning"}, {[]string{Warning, Critical}, true, false, "critical"},
		// Recorded as failed, by someone who has seen it.
		{nil, true, true, "critical"}, {nil, false, true, "critical"}, {[]string{Warning}, true, true, "critical"}} {
		if got := Worst(c.levels, c.known, c.failed); got != c.want {
			t.Errorf("%v %v %v: %s", c.levels, c.known, c.failed, got)
		}
	}
}

// The store reads the facts in Facts and no others: a rule that reads one which is not there finds
// nothing on a server, while its own test hands it the fact.
func TestFactsAreTheOnesTheRulesRead(t *testing.T) {
	// The rules of every file of the package.
	var src []byte
	for _, name := range []string{"health.go", "plant.go", "logs.go"} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		src = append(src, b...)
	}
	read := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?:c\.rows|c\.read|str)\("([a-z_.]+)"`).FindAllStringSubmatch(string(src), -1) {
		read[m[1]] = true
		if !slices.Contains(Facts, m[1]) {
			t.Errorf("a rule reads %s, which is not in Facts", m[1])
		}
	}
	for _, k := range Facts {
		if !read[k] {
			t.Errorf("%s is in Facts and no rule reads it", k)
		}
	}
}

// A reading that goes up and down at its limit is one fault, which ends when it is well under it.
func TestAFaultEndsUnderItsLimit(t *testing.T) {
	inlet := func(v string, was string) Input {
		i := in("bmc.inlet_temp_c", v)
		if was != "" {
			i.Open = map[string]string{Issue{Code: Inlet}.Key(): was}
		}
		return i
	}
	disk := func(used, free, was string) Input {
		i := in("storage.filesystems", `[{"mount":"/data","fstype":"xfs","used_bytes":`+used+`,"available_bytes":`+free+`}]`)
		if was != "" {
			i.Open = map[string]string{Issue{Code: Filesystem, Subject: "/data"}.Key(): was}
		}
		return i
	}
	none := inlet("31.9", Warning)
	none.Limits.RecoverC = 0
	for _, c := range []struct {
		name string
		in   Input
		want string
	}{
		{"under it, and nothing before", inlet("31.9", ""), ""},
		{"at it", inlet("32", ""), "warning inlet 32"},
		{"a little under it, and open", inlet("30.1", Warning), "warning inlet 30"},
		{"well under it", inlet("30", Warning), ""},
		{"a little under the critical one", inlet("38.5", Critical), "critical inlet 38"},
		{"well under the critical one", inlet("37.5", Critical), "warning inlet 38"},
		{"a warning does not become critical early", inlet("39", Warning), "warning inlet 39"},
		{"with no way to go it is over at once", none, ""},
		{"a disk", disk("89", "11", Warning), "warning filesystem /data 89"},
		{"a disk with room again", disk("87", "13", Warning), ""},
	} {
		if got := say(Check(c.in)); got != c.want {
			t.Errorf("%s: %s\n  want %s", c.name, got, c.want)
		}
	}
	if l := Check(inlet("41", ""))[0].Limit; l == nil || *l != 40 {
		t.Errorf("the limit it is past: %v", l)
	}
}

// Every kind of issue is in one group, as a channel that is told of all groups is told of everything.
func TestEveryKindIsInOneGroup(t *testing.T) {
	in := map[string]string{}
	for _, g := range Groups {
		for _, c := range g.Codes {
			if other := in[c]; other != "" {
				t.Errorf("%s is in %s and in %s", c, other, g.Name)
			}
			if in[c] = g.Name; !Known(c) {
				t.Errorf("%s has %q, which is no kind of issue", g.Name, c)
			}
		}
	}
	for _, c := range Kinds() {
		if in[c] == "" {
			t.Errorf("%s is in no group", c)
		}
	}
}
