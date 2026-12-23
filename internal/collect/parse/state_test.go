package parse

import (
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// The sections of this file are typed from the formats the kernel and the tools document
// (proc(5), Documentation/admin-guide/md.rst, smartctl(8), nvidia-smi --help-query-gpu,
// journalctl -o short-iso, crictl ps -o json), with made-up machines.

const rates1 = `@uptime
1000.00 31000.00
@cpu
cpu  10000 0 5000 80000 4000 500 500 0 0 0
@net
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 900 9 0 0 0 0 0 0 900 9 0 0 0 0 0 0
  eno1:1000000 100 1 2 0 0 0 0 2000000 100 3 4 0 0 0 0
vethab12cd: 5 5 0 0 0 0 0 0 5 5 0 0 0 0 0 0
@disk
 259       0 nvme0n1 100 0 2000 10 100 0 4000 10 0 500 20 0 0 0 0
 259       1 nvme0n1p1 100 0 2000 10 100 0 4000 10 0 500 20 0 0 0 0
   7       0 loop0 1 0 2 0 0 0 0 0 0 0 0 0 0 0 0
@again
@uptime
1002.00 31060.00
@cpu
cpu  10100 0 5050 80030 4020 500 500 0 0 0
@net
  eno1:3000000 300 1 2 0 0 0 0 2500000 200 3 4 0 0 0 0
@disk
 259       0 nvme0n1 300 0 6000 20 200 0 4000 20 0 1500 40 0 0 0 0
`

func TestRates(t *testing.T) {
	res := Parse(build("no", true, sec{"rates", "0", rates1}))
	// 200 ticks went by: 30 idle and 20 waiting for a disk.
	expect(t, "rates", res, map[string]any{"cpu.busy_percent": 75.0, "cpu.iowait_percent": 10.0})
	net := rows(t, res, "net.traffic")
	if len(net) != 1 || net[0]["name"] != "eno1" || net[0]["rx_bytes_per_sec"] != 1000000.0 || net[0]["tx_bytes_per_sec"] != 250000.0 || net[0]["rx_errors"] != int64(1) || net[0]["tx_dropped"] != int64(4) {
		t.Errorf("traffic %v", net)
	}
	io := rows(t, res, "storage.io")
	if len(io) != 1 || io[0]["name"] != "nvme0n1" || io[0]["read_bytes_per_sec"] != 4000.0*512/2 || io[0]["write_bytes_per_sec"] != 0.0 {
		t.Errorf("disks %v", io)
	}
	if res.Counters == nil || res.Counters.Uptime != 1002 {
		t.Errorf("counters %+v", res.Counters)
	}
	// Cut off after the first reading: no rates, and a reason.
	first, _, _ := strings.Cut(rates1, "@again")
	res = Parse(build("no", true, sec{"rates", "124", first}))
	if _, ok := res.Facts["cpu.busy_percent"]; ok || res.Missing["cpu.busy_percent"] == "" {
		t.Errorf("cut: %v, missing %v", res.Facts, res.Missing)
	}
}

// The machine started again between two runs: its counters begin anew, and there is no rate.
func TestRatesOverARestart(t *testing.T) {
	a := &collect.Counters{Uptime: 5000, CPU: collect.CPUTicks{Total: 100}}
	b := &collect.Counters{Uptime: 100, CPU: collect.CPUTicks{Total: 50}}
	if r := collect.Rates(a, b); r != nil {
		t.Fatalf("rates over a restart: %v", r)
	}
	// What was counted anew is told apart from the count, both ways of a port as one; a counter that
	// went back counted nothing anew.
	x := &collect.Counters{Uptime: 100, Net: map[string]collect.NetCount{"eno1": {RxErrors: 5, TxErrors: 1, RxDropped: 9}}}
	y := &collect.Counters{Uptime: 400, Net: map[string]collect.NetCount{"eno1": {RxErrors: 12, TxErrors: 3, RxDropped: 2}}}
	if p := collect.Rates(x, y)["net.traffic"].([]any)[0].(map[string]any); p["new_errors"] != int64(9) || p["new_dropped"] != int64(0) || p["rx_errors"] != int64(12) {
		t.Errorf("errors counted anew: %v", p)
	}
	// A port that was taken out and put in counts from zero: nothing is known of it, rather than a
	// negative, a flood or a quiet that was not there.
	a = &collect.Counters{Uptime: 100, Net: map[string]collect.NetCount{"eno1": {RxBytes: 1 << 40}, "eno2": {RxBytes: 1000}}}
	b = &collect.Counters{Uptime: 400, Net: map[string]collect.NetCount{"eno1": {RxBytes: 1000}, "eno2": {RxBytes: 301000}}}
	r := collect.Rates(a, b)
	ports := r["net.traffic"].([]any)
	if len(ports) != 1 || ports[0].(map[string]any)["name"] != "eno2" || ports[0].(map[string]any)["rx_bytes_per_sec"] != 1000.0 {
		t.Fatalf("a counter that went back: %v", ports)
	}
}

func TestState(t *testing.T) {
	res := Parse(build("root", true,
		sec{"hwmon", "0", "coretemp 45000\ncoretemp 61500\ncoretemp -5000\n"},
		sec{"nvidia-state", "0", `index, uuid, name, utilization.gpu [%], memory.used [MiB], memory.total [MiB], temperature.gpu, power.draw [W], pcie.link.gen.current, pcie.link.width.current, pcie.link.width.max, ecc.errors.uncorrected.volatile.total
0, GPU-00000000-0000-0000-0000-000000000001, NVIDIA H100 80GB HBM3, 97, 70000, 81559, 63, 612.34, 5, 16, 16, 0
1, GPU-00000000-0000-0000-0000-000000000002, NVIDIA H100 80GB HBM3, 0, 4, 81559, 34, 71.20, 1, 8, 16, 3
`},
		sec{"services-failed", "0", "nfs-server.service loaded failed failed NFS server and services\n"},
		sec{"mdstat", "0", `Personalities : [raid1] [raid6]
md1 : active raid6 sdc1[0] sdd1[1] sde1[2] sdf1[3](F)
      976630336 blocks super 1.2 [4/3] [UUU_]
      [==>..................]  recovery = 12.6% (37043392/292945152) finish=127.5min speed=33440K/sec
md0 : active raid1 sdb1[1] sda1[0]
      976630336 blocks super 1.2 [2/2] [UU]
      [=>...................]  check =  7.0% (7/100) finish=1.0min speed=1K/sec
md2 : inactive sdg1[0](S)
      976630336 blocks super 1.2

unused devices: <none>
`},
	))
	checkContract(t, "state", res)
	expect(t, "state", res, map[string]any{"cpu.temperature_c": 61.5})
	gpus := rows(t, res, "gpu.state")
	if len(gpus) != 2 || gpus[0]["busy_percent"] != 97.0 || gpus[0]["memory_used_bytes"] != int64(70000<<20) || gpus[1]["pcie_width"] != int64(8) || gpus[1]["ecc_errors"] != int64(3) {
		t.Errorf("gpus %v", gpus)
	}
	if s := rows(t, res, "services.failed"); len(s) != 1 || s[0]["name"] != "nfs-server.service" {
		t.Errorf("services %v", s)
	}
	md := rows(t, res, "storage.arrays")
	if len(md) != 3 || md[0]["state"] != "ok" || md[1]["state"] != "rebuilding" || md[1]["rebuild_percent"] != 12.6 || md[1]["disks_working"] != int64(3) || md[2]["state"] != "inactive" {
		t.Errorf("arrays %v", md)
	}
}

// The clocks and what holds them down, as nvidia-smi writes them: under the older name of the column
// and the newer, for a card that says nothing of them, and without them from a driver that has none.
func TestGPUClocks(t *testing.T) {
	const head = "index, uuid, name, utilization.gpu [%], memory.used [MiB], memory.total [MiB], temperature.gpu, power.draw [W], pcie.link.gen.current, pcie.link.width.current, pcie.link.width.max, ecc.errors.uncorrected.volatile.total, power.limit [W]"
	line := func(more string) string {
		return "0, GPU-00000000-0000-0000-0000-000000000001, NVIDIA H100 80GB HBM3, 97, 70000, 81559, 63, 612.34, 5, 16, 16, 0, 700.00" + more + "\n"
	}
	for _, c := range []struct {
		name, out string
		clock     int64
		by        []any
	}{
		{"its power limit", head + ", clocks.current.sm [MHz], clocks.max.sm [MHz], clocks_throttle_reasons.active\n" + line(", 1755, 1980, 0x0000000000000004"), 1755, []any{"power"}},
		{"the new name, too hot", head + ", clocks.current.sm [MHz], clocks.max.sm [MHz], clocks_event_reasons.active\n" + line(", 1200, 1980, 0x0000000000000048"), 1200, []any{"heat"}},
		{"a brake and its limit", head + ", clocks.current.sm [MHz], clocks.max.sm [MHz], clocks_event_reasons.active\n" + line(", 990, 1980, 0x0000000000000084"), 990, []any{"power", "hardware"}},
		{"halved, and it does not say why", head + ", clocks.current.sm [MHz], clocks.max.sm [MHz], clocks_throttle_reasons.active\n" + line(", 990, 1980, 0x0000000000000008"), 990, []any{"hardware"}},
		{"at rest", head + ", clocks.current.sm [MHz], clocks.max.sm [MHz], clocks_throttle_reasons.active\n" + line(", 345, 1980, 0x0000000000000001"), 345, []any{}},
		{"does not say", head + ", clocks.current.sm [MHz], clocks.max.sm [MHz], clocks_throttle_reasons.active\n" + line(", [N/A], [N/A], [Not Supported]"), 0, []any{}},
		{"a driver without them", head + "\n" + line(""), 0, []any{}},
	} {
		res := Parse(build("root", true, sec{"nvidia-state", "0", c.out}))
		checkContract(t, c.name, res)
		g := rows(t, res, "gpu.state")
		if len(g) != 1 || g[0]["clock_mhz"] != c.clock || g[0]["power_limit_watts"] != 700.0 {
			t.Errorf("%s: %v", c.name, g)
			continue
		}
		if by, _ := g[0]["limited_by"].([]any); !slices.Equal(by, c.by) {
			t.Errorf("%s: held back by %v, want %v", c.name, g[0]["limited_by"], c.by)
		}
	}
}

// A machine whose kernel has no software RAID has no arrays, which is an answer and not a gap.
func TestNoArrays(t *testing.T) {
	res := Parse(build("no", true, sec{"mdstat", "1", "cat: /proc/mdstat: No such file or directory\n"}))
	if a := rows(t, res, "storage.arrays"); len(a) != 0 || res.Missing["storage.arrays"] != "" {
		t.Errorf("arrays %v, missing %v", a, res.Missing)
	}
}

func TestSMART(t *testing.T) {
	res := Parse(build("root", true, sec{"smart", "0", `==> nvme0n1 <==
=== START OF SMART DATA SECTION ===
SMART overall-health self-assessment test result: PASSED

SMART/Health Information (NVMe Log 0x02)
Critical Warning:                   0x00
Temperature:                        38 Celsius
Available Spare:                    100%
Percentage Used:                    93%
Power On Hours:                     21,904
Media and Data Integrity Errors:    0
==> sda <==
=== START OF READ SMART DATA SECTION ===
SMART overall-health self-assessment test result: FAILED!
ID# ATTRIBUTE_NAME          FLAG     VALUE WORST THRESH TYPE      UPDATED  WHEN_FAILED RAW_VALUE
  5 Reallocated_Sector_Ct   0x0033   001   001   010    Pre-fail  Always   FAILING_NOW 1984
  9 Power_On_Hours          0x0032   060   060   000    Old_age   Always       -       35210
194 Temperature_Celsius     0x0022   031   045   000    Old_age   Always       -       31 (Min/Max 18/45)
197 Current_Pending_Sector  0x0012   100   100   000    Old_age   Always       -       8
==> sdb <==
=== START OF READ SMART DATA SECTION ===
SMART Health Status: OK
Current Drive Temperature:     29 C
Elements in grown defect list: 2
==> sdc <==
/dev/sdc: Unable to detect device type
`}))
	checkContract(t, "smart", res)
	d := rows(t, res, "storage.smart")
	if len(d) != 3 {
		t.Fatalf("disks %v", d)
	}
	if x := find(d, "name", "nvme0n1"); x["health"] != "ok" || x["wear_percent"] != int64(93) || x["power_on_hours"] != int64(21904) || x["temperature_c"] != int64(38) {
		t.Errorf("nvme %v", x)
	}
	if x := find(d, "name", "sda"); x["health"] != "critical" || x["reallocated"] != int64(1984) || x["pending"] != int64(8) || x["temperature_c"] != int64(31) {
		t.Errorf("ata %v", x)
	}
	if x := find(d, "name", "sdb"); x["health"] != "ok" || x["temperature_c"] != int64(29) || x["reallocated"] != int64(2) {
		t.Errorf("scsi %v", x)
	}
}

func TestKernelErrors(t *testing.T) {
	res := Parse(build("root", true, sec{"kernel-errors", "0", `2026-01-02T03:04:05+00:00 node-1 kernel: EDAC MC0: 1 CE memory read error on CPU_SrcID#0_Ha#0_Chan#1_DIMM#0
2026-01-02T04:04:05+00:00 node-1 kernel: I/O error, dev sda, sector 12345 op 0x0:(READ)
`}))
	checkContract(t, "journal", res)
	e := rows(t, res, "kernel.errors")
	if len(e) != 2 || e[0]["time"] != "2026-01-02T04:04:05+00:00" || !strings.HasPrefix(e[0]["message"].(string), "I/O error, dev sda") {
		t.Errorf("errors %v", e)
	}
	res = Parse(build("root", true, sec{"kernel-errors-dmesg", "0", "[   12.345678] mpt3sas_cm0: fault_state(0x5854)!\n"}))
	if e := rows(t, res, "kernel.errors"); len(e) != 1 || e[0]["time"] != "12.345678 s" {
		t.Errorf("dmesg %v", e)
	}
}

func TestContainers(t *testing.T) {
	res := Parse(build("root", true,
		sec{"containers", "0", "==> docker <==\nweb\tnginx:1.27\tUp 3 days\t0.0.0.0:80->80/tcp\n==> podman <==\n"},
		sec{"containers-cri", "0", `{"containers":[{"metadata":{"name":"coredns"},"image":{"image":"registry.k8s.io/coredns/coredns:v1.11.3"},"state":"CONTAINER_RUNNING","labels":{"io.kubernetes.pod.name":"coredns-1","io.kubernetes.pod.namespace":"kube-system"}}]}`},
	))
	checkContract(t, "containers", res)
	c := rows(t, res, "containers.running")
	if len(c) != 2 || c[0]["name"] != "kube-system/coredns-1/coredns" || c[0]["state"] != "running" || c[1]["runtime"] != "docker" {
		t.Errorf("containers %v", c)
	}
	// As containerd 2 under Kubernetes 1.37 gives them: the image is an id, and what the pod asked for is beside it.
	// An older one has only the id, or the name with a digest in imageRef.
	res = Parse(build("root", true, sec{"containers", "absent", ""}, sec{"containers-cri", "0", `{"containers":[
		{"metadata":{"name":"a"},"image":{"image":"sha256:873ed75102791e5b","userSpecifiedImage":"registry.k8s.io/pause:3.10"},"imageRef":"sha256:873ed75102791e5b","state":"CONTAINER_RUNNING"},
		{"metadata":{"name":"b"},"image":{"image":"sha256:873ed75102791e5b"},"imageRef":"registry.k8s.io/pause@sha256:ee6521f290b2168b","state":"CONTAINER_RUNNING"},
		{"metadata":{"name":"c"},"image":{"image":"sha256:873ed75102791e5b"},"imageRef":"sha256:873ed75102791e5b","state":"CONTAINER_RUNNING"}]}`}))
	c = rows(t, res, "containers.running")
	if len(c) != 3 || c[0]["image"] != "registry.k8s.io/pause:3.10" || c[1]["image"] != "registry.k8s.io/pause@sha256:ee6521f290b2168b" || c[2]["image"] != "sha256:873ed75102791e5b" {
		t.Errorf("images %v", c)
	}
	// Neither tool: no containers.
	res = Parse(build("root", true, sec{"containers", "absent", ""}, sec{"containers-cri", "absent", ""}))
	if c := rows(t, res, "containers.running"); len(c) != 0 {
		t.Errorf("containers %v", c)
	}
}

// The settings files are kept, what looks like a password in them is not, and the firewall's
// counts do not make it change at every read.
func TestConfig(t *testing.T) {
	out := `==> /etc/fstab <==
//nas.example/share /mnt cifs username=ops,password=hunter2,uid=0 0 0

==> /etc/nsswitch.conf <==
passwd:         files systemd

`
	raw := build("root", true, sec{"config", "0", out},
		sec{"firewall-iptables", "0", "# Generated by iptables-save v1.8.9 on Fri Jan  2 03:04:05 2026\n*filter\n:INPUT DROP [12:3456]\n[7:420] -A INPUT -i lo -j ACCEPT\nCOMMIT\n"})
	res := Parse(raw)
	checkContract(t, "config", res)
	f := rows(t, res, "config.files")
	if len(f) != 3 {
		t.Fatalf("files %v", f)
	}
	if c := find(f, "path", "/etc/fstab")["content"]; c != "//nas.example/share /mnt cifs username=ops,password=[hidden],uid=0 0 0" {
		t.Errorf("fstab %q", c)
	}
	if c := find(f, "path", "/etc/nsswitch.conf")["content"]; c != "passwd:         files systemd" {
		t.Errorf("nsswitch %q", c)
	}
	if c := find(f, "path", "firewall")["content"]; c != "*filter\n:INPUT DROP\n -A INPUT -i lo -j ACCEPT\nCOMMIT" {
		t.Errorf("firewall %q", c)
	}
	// Nor is it in the raw output, which operators can open.
	if strings.Contains(string(res.Raw), "hunter2") {
		t.Error("the raw output holds the password")
	}
}

func TestRoutes(t *testing.T) {
	res := Parse(build("no", true, sec{"routes", "0", `default via 192.0.2.1 dev eno1 proto static metric 100
198.51.100.0/24 dev ens5f0 proto kernel scope link src 198.51.100.7
10.244.0.0/24 dev cali12ab34 scope link
blackhole 203.0.113.0/24
`}))
	checkContract(t, "routes", res)
	r := rows(t, res, "net.routes")
	if len(r) != 3 {
		t.Fatalf("routes %v", r)
	}
	if d := find(r, "destination", "default"); d["gateway"] != "192.0.2.1" || d["interface"] != "eno1" || d["metric"] != int64(100) {
		t.Errorf("default %v", d)
	}
	if d := find(r, "destination", "203.0.113.0/24"); d["kind"] != "blackhole" {
		t.Errorf("blackhole %v", d)
	}
}

// The status probe's output gives the facts of its own sections and calls nothing else missing:
// what only the full read knows must stay as that left it.
func TestParseStatus(t *testing.T) {
	raw := build("no", true, sec{"uptime", "0", "1000.00 31000.00\n"}, sec{"rates", "0", rates1},
		sec{"chrony", "0", "Stratum         : 3\nSystem time     : 301.5 seconds fast of NTP time\nLeap status     : Not synchronised\n"})
	res := ParseStatus(probe.Split(raw, "t"), raw)
	if res.Facts["cpu.busy_percent"] != 75.0 || res.Partial {
		t.Fatalf("%+v", res)
	}
	// How far off the clock is, and not whether it is synchronized: timedatectl says that, and is not asked here.
	if _, ok := res.Facts["time.synchronized"]; ok || res.Facts["time.offset_seconds"] != 301.5 {
		t.Fatalf("the clock: %v", res.Facts)
	}
	for _, k := range []string{"time.synchronized", "time.stratum", "os.hostname", "gpu.devices", "storage.smart", "net.interfaces", "system.serial"} {
		if r, ok := res.Missing[k]; ok {
			t.Errorf("%s is called missing: %s", k, r)
		}
	}
}
