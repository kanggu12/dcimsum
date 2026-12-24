package parse

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// counted makes a status output of the sections of the hardware's own counters. The forms are those of the
// kernel's documents: Documentation/ABI/testing/sysfs-devices-edac, sysfs-bus-pci-devices-aer_stats and
// sysfs-devices-system-cpu, and Documentation/accounting/psi.rst.
func counted(uptime int, sections map[string]string) *probe.Output {
	var b strings.Builder
	b.WriteString("@@dcimsum probe 0 n@@\nroot=none\n")
	one := func(add string) string {
		return fmt.Sprintf("@uptime\n%d.00 10.00\n@cpu\ncpu 10 0 10 1000 0 0 0 0 0 0\n@net\n@disk\n%s", uptime, add)
	}
	fmt.Fprintf(&b, "@@dcimsum rates 0 n@@\n%s\n@again\n%s\n", one("@stall\n"), strings.Replace(one(sections["rates"]), fmt.Sprintf("%d.00", uptime), fmt.Sprintf("%d.00", uptime+1), 1))
	for _, k := range []string{"edac", "throttle", "aer", "power-meter"} {
		fmt.Fprintf(&b, "@@dcimsum %s 0 n@@\n%s\n", k, sections[k])
	}
	b.WriteString("@@dcimsum end 0 n@@\n")
	return probe.Split([]byte(b.String()), "n")
}

const edacTwo = `mc0/ce_count:7
mc0/ue_count:0
mc1/ce_count:3
mc1/ue_count:1
mc0/dimm0/dimm_label:CPU_SrcID#0_MC#0_Chan#0_DIMM#0
mc0/dimm0/dimm_ce_count:5
mc0/dimm0/dimm_ue_count:0
mc1/dimm3/dimm_label:P1/A3
mc1/dimm3/dimm_ce_count:3
mc1/dimm3/dimm_ue_count:1`

// TestMemoryErrorsByModule: each module has its own errors under the name the kernel has for it, and what a
// controller counted that it can blame on no module stands under the controller.
func TestMemoryErrorsByModule(t *testing.T) {
	r := ParseStatus(counted(1000, map[string]string{"edac": edacTwo}), nil)
	want := []any{
		map[string]any{"module": "CPU_SrcID#0_MC#0_Chan#0_DIMM#0", "corrected": int64(5), "uncorrected": int64(0), "new_corrected": int64(0), "new_uncorrected": int64(0)},
		map[string]any{"module": "P1/A3", "corrected": int64(3), "uncorrected": int64(1), "new_corrected": int64(0), "new_uncorrected": int64(0)},
		map[string]any{"module": "mc0", "corrected": int64(2), "uncorrected": int64(0), "new_corrected": int64(0), "new_uncorrected": int64(0)},
	}
	if got := r.Facts["memory.errors"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	// Two modules that nobody gave a name, and a machine whose memory controller has no driver.
	r = ParseStatus(counted(1000, map[string]string{"edac": "mc0/dimm0/dimm_ce_count:0\nmc0/dimm1/dimm_ce_count:0"}), nil)
	if got := fmt.Sprint(r.Facts["memory.errors"]); !strings.Contains(got, "mc0 dimm0") || !strings.Contains(got, "mc0 dimm1") {
		t.Fatalf("modules without a name: %s", got)
	}
	r = ParseStatus(counted(1000, nil), nil)
	if _, ok := r.Facts["memory.errors"]; ok || r.Missing["memory.errors"] != Unsupported {
		t.Fatalf("no counters: %v, missing %q", r.Facts["memory.errors"], r.Missing["memory.errors"])
	}
}

// TestCountsSinceTheRunBefore: what is new is worked out against the run before, also when that was hours ago,
// and is none for a machine that started again or was not read before.
func TestCountsSinceTheRunBefore(t *testing.T) {
	at := func(uptime int, s map[string]string) *collect.Counters {
		return ParseStatus(counted(uptime, s), nil).Counters
	}
	first := at(1000, map[string]string{"edac": edacTwo, "throttle": "cpu0/thermal_throttle/package_throttle_count:4\ncpu0/topology/physical_package_id:0\ncpu1/thermal_throttle/package_throttle_count:9\ncpu1/topology/physical_package_id:0", "rates": "@oom\noom_kill 2\n"})
	second := at(50000, map[string]string{"edac": strings.ReplaceAll(edacTwo, "ce_count:5", "ce_count:12"), "throttle": "cpu0/thermal_throttle/package_throttle_count:11\ncpu0/topology/physical_package_id:0",
		"aer": "0000:3b:00.0/aer_dev_nonfatal:TOTAL_ERR_NONFATAL 1\n0000:3b:00.0/aer_dev_correctable:TOTAL_ERR_COR 40", "rates": "@oom\noom_kill 5\n"})
	got := collect.Rates(first, second)
	for key, want := range map[string]string{
		"memory.errors":        "new_corrected:7",
		"cpu.throttling":       "new_times:2",
		"pci.errors":           "new_uncorrected:1",
		"memory.new_oom_kills": "3",
	} {
		if s := fmt.Sprint(got[key]); !strings.Contains(s, want) {
			t.Errorf("%s: %s has no %s", key, s, want)
		}
	}
	if got := collect.Rates(second, at(10, nil)); got != nil {
		t.Errorf("after a restart: %v", got)
	}
}

// TestPressure: the share of the time in which something waited, of the time between two readings.
func TestPressure(t *testing.T) {
	read := func(uptime int, mem string) *collect.Counters {
		return ParseStatus(counted(uptime, map[string]string{"rates": "@stall\n/proc/pressure/memory:some avg10=0.00 avg60=0.00 avg300=0.00 total=" + mem + "\n/proc/pressure/cpu:some avg10=1.00 avg60=0.00 avg300=0.00 total=0\n"}), nil).Counters
	}
	got := collect.Rates(read(1000, "1000000"), read(1100, "26000000"))
	if got["pressure.memory_percent"] != 25.0 || got["pressure.cpu_percent"] != 0.0 {
		t.Fatalf("memory %v, cpu %v", got["pressure.memory_percent"], got["pressure.cpu_percent"])
	}
}

// TestPowerMeter: in watts, of all the meters of the machine, and not of what one card in it says.
func TestPowerMeter(t *testing.T) {
	const meters = "/sys/class/hwmon/hwmon0/name:coretemp\n/sys/class/hwmon/hwmon2/name:power_meter\n/sys/class/hwmon/hwmon2/device/power1_average:412000000\n" +
		"/sys/class/hwmon/hwmon3/name:power_meter\n/sys/class/hwmon/hwmon3/power1_average:198500000\n/sys/class/hwmon/hwmon4/name:amdgpu\n/sys/class/hwmon/hwmon4/power1_average:90000000"
	if r := ParseStatus(counted(1, map[string]string{"power-meter": meters}), nil); r.Facts["system.power_watts"] != 610.5 {
		t.Fatalf("%v", r.Facts["system.power_watts"])
	}
	if r := ParseStatus(counted(1, nil), nil); r.Missing["system.power_watts"] != Unsupported {
		t.Fatalf("no meter: %q", r.Missing["system.power_watts"])
	}
	// The firmware of some machines writes errors into the kernel's log each time, and gives no number.
	if r := ParseStatus(counted(1, map[string]string{"power-meter": "/sys/class/hwmon/hwmon2/name:power_meter"}), nil); r.Missing["system.power_watts"] != Failed {
		t.Fatalf("a meter that could not say: %q", r.Missing["system.power_watts"])
	}
}

// TestLinksOfPCIDevices: a link is as wide as the card and the slot can be; one of eight lanes in a slot of
// eight is whole, whatever the card could do elsewhere.
func TestLinksOfPCIDevices(t *testing.T) {
	out := `@@dcimsum probe 0 n@@
root=none
@@dcimsum pci-links 0 n@@
0000:3a:00.0/max_link_width:8
0000:3b:00.0/current_link_width:8
0000:3b:00.0/max_link_width:16
0000:3b:00.0/current_link_speed:16.0 GT/s PCIe
0000:3b:00.0/max_link_speed:16.0 GT/s PCIe
0000:5d:02.0/max_link_width:4
0000:5e:00.0/current_link_width:2
0000:5e:00.0/max_link_width:4
0000:5e:00.0/current_link_speed:8.0 GT/s PCIe
0000:5e:00.0/max_link_speed:32.0 GT/s PCIe
lrwxrwxrwx 1 root root 0 Dec 24 03:00 ./0000:3b:00.0 -> ../../../devices/pci0000:3a/0000:3a:00.0/0000:3b:00.0
lrwxrwxrwx 1 root root 0 Dec 24 03:00 ./0000:5e:00.0 -> ../../../devices/pci0000:5d/0000:5d:02.0/0000:5e:00.0
@@dcimsum end 0 n@@
`
	links := map[string]string{}
	for _, x := range Parse([]byte(out)).Facts["pci.links"].([]any) {
		m := x.(map[string]any)
		links[m["slot"].(string)] = fmt.Sprint(m["width"], " of ", m["width_max"], ", ", m["speed"], " of ", m["speed_max"])
	}
	want := map[string]string{"0000:3b:00.0": "8 of 8, 16 GT/s of 16 GT/s", "0000:5e:00.0": "2 of 4, 8 GT/s of 32 GT/s"}
	if !reflect.DeepEqual(links, want) {
		t.Fatalf("got %v", links)
	}
}

// TestBMCFromInside: the address and the MAC of the machine's BMC, and its log in the form of either version
// of ipmitool.
func TestBMCFromInside(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("testdata/sections/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var logs []string
	for _, v := range []string{"1.8.18", "1.8.19"} {
		r := Parse([]byte("@@dcimsum probe 0 n@@\nroot=root\n@@dcimsum ipmi-sys 0 n@@\n/sys/class/ipmi/ipmi0/device/bmc/firmware_revision:2.88\n@@dcimsum ipmi-lan 0 n@@\n" + read("ipmi-lan.txt") + "@@dcimsum ipmi-sel 0 n@@\n" + read("ipmi-sel-"+v+".txt") + "@@dcimsum end 0 n@@\n"))
		if r.Facts["system.bmc_ip"] != "10.20.0.11" || r.Facts["system.bmc_mac"] != "02:00:00:00:20:11" || r.Facts["system.bmc_firmware"] != "2.88" {
			t.Fatalf("%s: %v %v %v", v, r.Facts["system.bmc_ip"], r.Facts["system.bmc_mac"], r.Facts["system.bmc_firmware"])
		}
		if len(r.BMCEvents) != 7 {
			t.Fatalf("%s: %d entries", v, len(r.BMCEvents))
		}
		e := r.BMCEvents[1]
		logs = append(logs, fmt.Sprint(e.ID, e.At.Format("2006-01-02 15:04:05"), e.Sensor, e.Message))
	}
	if logs[0] != logs[1] || logs[0] != "62026-12-10 06:30:12Power Supply #0x0bFailure detected" {
		t.Fatalf("%q", logs)
	}
	// Without root there is a BMC, and why nothing more is known of it.
	r := Parse([]byte("@@dcimsum probe 0 n@@\nroot=none\n@@dcimsum ipmi-sys 0 n@@\n/sys/class/ipmi/ipmi0/device/bmc/firmware_revision:2.88\n@@dcimsum end 0 n@@\n"))
	if r.Missing["system.bmc_ip"] != NeedsRoot {
		t.Fatalf("without root: %q", r.Missing["system.bmc_ip"])
	}
}
