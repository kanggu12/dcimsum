package parse

import (
	"cmp"
	"encoding/json"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// statusParsers read the status probe's output: how the machine is doing, and nothing else. A
// parser of a section that probe does not print would report its facts as missing.
var statusParsers = []func(*run){parseStuck, parseMeminfo, parseUptime, parseRates, parseCounts, parseHwmon, parsePowerMeter, parseGPUState, parseFailedServices, parseArrays, parseFilesystems, parseSessions, parseOffset}

// ParseStatus reads the status probe's output, cut into sections.
func ParseStatus(out *probe.Output, raw []byte) *collect.Result {
	splitFiles(out)
	r := newRun(out)
	r.res.Raw = raw
	for _, p := range statusParsers {
		p(r)
	}
	if !r.out.Complete {
		r.res.Partial = true
	}
	return r.res
}

// Network ports worth a line of traffic: not the loopback, and not the ends of containers'
// networks, of which a busy host has hundreds that come and go by the minute.
var reVirtualPort = regexp.MustCompile(`^(lo|veth.*|docker\d+|br-[0-9a-f]{12}|cali.*|cni\d+|flannel.*|tunl\d+|kube-.*|nodelocaldns|virbr.*|vnet\d+|tap.*|lxc.*|cilium.*|ifb\d+|dummy\d+|podman\d+|nerdctl\d+)$`)

// Whole disks of /proc/diskstats: not their partitions, loop devices or mapped volumes, whose
// work is the same work counted again.
var reWholeDisk = regexp.MustCompile(`^(sd[a-z]+|hd[a-z]+|vd[a-z]+|xvd[a-z]+|nvme\d+n\d+|mmcblk\d+|dasd[a-z]+)$`)

// maxPorts is the most ports and disks of a machine whose traffic is kept.
const maxPorts = 64

// countersOf reads one reading of the rates section.
func countersOf(text string) *collect.Counters {
	c := &collect.Counters{Net: map[string]collect.NetCount{}, Disk: map[string]collect.DiskCount{}}
	part := ""
	for _, line := range lines([]byte(text)) {
		if strings.HasPrefix(line, "@") {
			part = line
			continue
		}
		f := strings.Fields(line)
		switch part {
		case "@uptime":
			if len(f) > 0 {
				c.Uptime = atof(f[0])
			}
		case "@cpu":
			// cpu user nice system idle iowait irq softirq steal guest guest_nice. The guests'
			// time is in user and nice already.
			if len(f) < 5 || f[0] != "cpu" {
				continue
			}
			for i, v := range f[1:min(len(f), 9)] {
				n := atof(v)
				c.CPU.Total += n
				switch i {
				case 3:
					c.CPU.Idle = n
				case 4:
					c.CPU.IOWait = n
				}
			}
		case "@net":
			// "  eth0: 1234 5 ...": a long counter touches the colon.
			name, rest, ok := strings.Cut(line, ":")
			name = strings.TrimSpace(name)
			n := strings.Fields(rest)
			if !ok || len(n) < 16 || reVirtualPort.MatchString(name) || len(c.Net) >= maxPorts {
				continue
			}
			c.Net[name] = collect.NetCount{RxBytes: atof(n[0]), RxErrors: atof(n[2]), RxDropped: atof(n[3]),
				TxBytes: atof(n[8]), TxErrors: atof(n[10]), TxDropped: atof(n[11])}
		case "@disk":
			// major minor name reads merged sectors ms writes merged sectors ms now ms_busy ...
			if len(f) < 13 || !reWholeDisk.MatchString(f[2]) || len(c.Disk) >= maxPorts {
				continue
			}
			// The kernel counts in sectors of 512 bytes here, whatever the disk's own are.
			c.Disk[f[2]] = collect.DiskCount{ReadBytes: atof(f[5]) * 512, WriteBytes: atof(f[9]) * 512, BusyMS: atof(f[12])}
		case "@stall":
			// /proc/pressure/memory:some avg10=0.00 avg60=0.00 avg300=0.00 total=1234
			file, rest, ok := strings.Cut(line, ":")
			_, total, ok2 := strings.Cut(rest, " total=")
			if ok && ok2 && isInt(total) {
				if c.Stall == nil {
					c.Stall = map[string]float64{}
				}
				c.Stall[path.Base(file)] = atof(total)
			}
		case "@oom":
			if len(f) == 2 && isInt(f[1]) {
				n := atof(f[1])
				c.OOM = &n
			}
		}
	}
	return c
}

// parseRates reads the counters, read twice a second apart. The facts come from that second; the
// manager works them out again from the run before this one when it has it, over minutes.
func parseRates(r *run) {
	s, ok := r.ok("rates")
	if !ok {
		r.fail(collect.RateKeys, "rates")
		return
	}
	first, second, two := strings.Cut(string(s.Out), "\n@again\n")
	if !two {
		// Read once: the manager has the reading before this one, and says what there is to say.
		r.res.Counters = countersOf(string(s.Out))
		return
	}
	a, b := countersOf(first), countersOf(second)
	for k, v := range collect.Rates(a, b) {
		r.set(k, v)
	}
	r.res.Counters = b
	r.miss(Unsupported, false, collect.RateKeys...)
}

// parseHwmon reads the processor's temperature: the hottest of its sensors, as that is the one
// that slows it down.
func parseHwmon(r *run) {
	s, ok := r.ok("hwmon")
	if !ok {
		r.fail([]string{"cpu.temperature_c"}, "hwmon")
		return
	}
	hot := 0.0
	for _, line := range hwmonLines(s.Out, "coretemp", "k10temp", "zenpower", "cpu_thermal") {
		if _, v, ok := strings.Cut(line, " "); ok && isInt(v) {
			// 0 and below, or 150 and above, is a sensor that is not there.
			if c := atof(v) / 1000; c > 0 && c < 150 {
				hot = max(hot, c)
			}
		}
	}
	if hot > 0 {
		r.set("cpu.temperature_c", hot)
		return
	}
	r.miss(Unsupported, false, "cpu.temperature_c")
}

// parseGPUState reads what each GPU is doing.
func parseGPUState(r *run) {
	s, ok := r.ok("nvidia-state")
	if !ok {
		// No nvidia-smi is a machine without NVIDIA GPUs, or without their driver, which the
		// list of GPUs tells apart (parseGPU).
		r.fail([]string{"gpu.state"}, "nvidia-state")
		return
	}
	rows := table{}
	err := eachGPU(s.Out, func(get func(string) string) {
		rows = append(rows, row{
			"index": atoi(get("index")), "uuid": get("uuid"), "name": get("name"),
			"busy_percent": atof(get("utilization.gpu")), "memory_used_bytes": atoi(get("memory.used")) << 20,
			"memory_total_bytes": atoi(get("memory.total")) << 20, "temperature_c": atof(get("temperature.gpu")),
			"power_watts": atof(get("power.draw")), "pcie_gen": atoi(get("pcie.link.gen.current")),
			"pcie_width": atoi(get("pcie.link.width.current")), "pcie_width_max": atoi(get("pcie.link.width.max")),
			"ecc_errors": atoi(get("ecc.errors.uncorrected.volatile.total")), "power_limit_watts": atof(get("power.limit")),
			"clock_mhz": atoi(get("clocks.current.sm")), "clock_max_mhz": atoi(get("clocks.max.sm")),
			// Under the name the driver has for it: a new one names the column by the new word, whichever
			// it was asked by.
			"limited_by": limitedBy(cmp.Or(get("clocks_event_reasons.active"), get("clocks_throttle_reasons.active"))),
		})
	})
	if err != nil {
		r.miss(Failed, true, "gpu.state")
		return
	}
	r.set("gpu.state", []any(rows))
}

// clockReasons are the bits of what holds a GPU's clock down (nvmlClocksEventReasons in nvml.h),
// each by the word for it here. Bit 0x1 says that the card rests, which holds nothing down.
var clockReasons = []struct {
	bits uint64
	word string
}{
	// Its own power limit.
	{0x4, "power"},
	// Too hot, as the driver or the card itself judges it.
	{0x20 | 0x40, "heat"},
	// A brake from outside.
	{0x80, "hardware"},
	{0x10, "sync"},
	{0x2 | 0x100, "setting"},
}

// slowdown says that the card itself halved its clock, for heat or for a brake: a driver that does
// not say which gives this bit alone.
const slowdown, slowdownWhy = 0x8, 0x40 | 0x80

// limitedBy reads the bits as nvidia-smi writes them, 0x0000000000000004. It is empty for a card that
// nothing holds back, and for one that does not say: that one has no clock either.
func limitedBy(s string) []any {
	bits, _ := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(s), "0x"), 16, 64)
	out := []any{}
	for _, r := range clockReasons {
		if bits&r.bits != 0 {
			out = append(out, r.word)
		}
	}
	if bits&slowdown != 0 && bits&slowdownWhy == 0 {
		out = append(out, "hardware")
	}
	return out
}

// parseFailedServices reads the services systemd gave up on.
func parseFailedServices(r *run) {
	s, ok := r.ok("services-failed")
	if !ok {
		r.fail([]string{"services.failed"}, "services-failed")
		return
	}
	r.set("services.failed", []any(serviceRows(s.Out)))
}

// maxSessions is the most people signed in that are listed.
const maxSessions = 200

// parseSessions reads who is signed in, from logind or, without it, from who.
func parseSessions(r *run) {
	rows := table{}
	if s, ok := r.ok("sessions"); ok {
		// One block of "Key=value" lines for each session.
		for _, block := range strings.Split(strings.ReplaceAll(string(s.Out), "\r\n", "\n"), "\n\n") {
			f := keyValues([]byte(block), "=")
			// The screen that asks for a password is a session too, and so is one that ended with
			// something left running: nobody is at either.
			if f["Id"] == "" || !strings.HasPrefix(f["Class"], "user") || f["State"] == "closing" || len(rows) >= maxSessions {
				continue
			}
			terminal := f["TTY"]
			if terminal == "" {
				terminal = f["Display"]
			}
			since := ""
			if t, err := time.Parse("Mon 2006-01-02 15:04:05 MST", f["Timestamp"]); err == nil {
				since = t.UTC().Format(time.RFC3339)
			}
			rows = append(rows, row{"session": f["Id"], "user": f["Name"], "terminal": terminal, "from": f["RemoteHost"], "since": since, "service": f["Service"]})
		}
	} else if s, ok := r.ok("who"); ok {
		now := time.Now().UTC()
		if t := atoi(r.meta["time"]); t > 0 {
			now = time.Unix(t, 0).UTC()
		}
		seen := map[string]int{}
		for _, line := range lines(s.Out) {
			m := reWho.FindStringSubmatch(line)
			if m == nil || len(rows) >= maxSessions {
				continue
			}
			since := ""
			// The year is left out: it is the last one in which that time had come, a day on for
			// clocks that differ.
			if t, err := time.Parse("2006 Jan _2 15:04", itoa(int64(now.Year()))+" "+m[3]); err == nil {
				if t.After(now.Add(24 * time.Hour)) {
					t = t.AddDate(-1, 0, 0)
				}
				since = t.Format(time.RFC3339)
			}
			rows = append(rows, row{"session": uniq(seen, m[2]), "user": m[1], "terminal": m[2], "from": whoFrom(m[4]), "since": since, "service": ""})
		}
	} else {
		r.fail([]string{"sessions.signed_in"}, "sessions", "who")
		return
	}
	sortRows(rows, "session")
	r.set("sessions.signed_in", []any(rows))
}

// reWho is a line of who: "kim      pts/0        Dec 20 17:11 (198.51.100.7)". busybox puts the time
// somebody last typed in between, has a heading line, and leaves out the brackets.
var reWho = regexp.MustCompile(`^(\S+)\s+(\S+)\s+(?:[0-9:.?]+m?\s+|old\s+)?([A-Z][a-z]{2} [ 0-9]\d \d\d:\d\d)(?:\s+(\S.*?))?\s*$`)

// whoFrom is where somebody signed in from, of the end of a line of who. What stands in the brackets can
// have words and brackets of its own: "(198.51.100.7 via mosh [1234])", "(tmux(3210).%0)".
func whoFrom(s string) string {
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = s[1 : len(s)-1]
	}
	s, _, _ = strings.Cut(strings.TrimSpace(s), " ")
	return s
}

// Lines of /proc/mdstat:
//
//	md0 : active raid1 sdb1[1] sda1[0]
//	      976630336 blocks super 1.2 [2/2] [UU]
//	      [==>..................]  recovery = 12.6% (37043392/292945152) finish=127.5min speed=33440K/sec
var (
	reArray    = regexp.MustCompile(`^(md\S*) : (active|inactive)(?: \(([^)]*)\))?(?: ((?:raid|linear|multipath|faulty|container)\S*))?(.*)$`)
	reMembers  = regexp.MustCompile(`\[(\d+)/(\d+)\]`)
	reRecovery = regexp.MustCompile(`(recovery|resync|reshape|check|repair)\s*=\s*([0-9.]+)%`)
)

// parseArrays reads /proc/mdstat.
func parseArrays(r *run) {
	s, ok := r.ok("mdstat")
	if !ok {
		if p, found := r.out.Get("mdstat"); found && strings.Contains(string(p.Out), "No such file") {
			// The kernel has no software RAID at all: none to list.
			r.set("storage.arrays", []any{})
			return
		}
		r.fail([]string{"storage.arrays"}, "mdstat")
		return
	}
	rows := table{}
	var cur row
	for _, line := range lines(s.Out) {
		if m := reArray.FindStringSubmatch(line); m != nil {
			cur = row{"name": m[1], "level": m[4], "state": "ok", "disks": int64(0), "disks_working": int64(0),
				"rebuild_percent": 0.0, "members": strings.Join(strings.Fields(m[5]), " ")}
			if m[2] == "inactive" {
				cur["state"] = "inactive"
			}
			rows = append(rows, cur)
			continue
		}
		if cur == nil {
			continue
		}
		if m := reMembers.FindStringSubmatch(line); m != nil && cur["disks"] == int64(0) {
			want, have := atoi(m[1]), atoi(m[2])
			cur["disks"], cur["disks_working"] = want, have
			if have < want {
				cur["state"] = "degraded"
			}
		}
		if m := reRecovery.FindStringSubmatch(line); m != nil {
			cur["rebuild_percent"] = atof(m[2])
			// A monthly check of a whole array is not a repair.
			if m[1] == "recovery" || m[1] == "reshape" {
				cur["state"] = "rebuilding"
			}
		}
	}
	sortRows(rows, "name")
	r.set("storage.arrays", []any(rows))
}

// files cuts output made of "==> name <==" headings into the text under each.
func files(out []byte) (names []string, text map[string][]string) {
	text = map[string][]string{}
	cur := ""
	for _, line := range lines(out) {
		if strings.HasPrefix(line, "==> ") && strings.HasSuffix(line, " <==") {
			cur = strings.TrimSuffix(strings.TrimPrefix(line, "==> "), " <==")
			if _, dup := text[cur]; !dup {
				names = append(names, cur)
				text[cur] = []string{}
			}
			continue
		}
		if cur != "" {
			text[cur] = append(text[cur], line)
		}
	}
	return names, text
}

// Lines of smartctl -H -A, for ATA, NVMe and SCSI disks.
var (
	reSmartHealth = regexp.MustCompile(`^(?:SMART overall-health self-assessment test result|SMART Health Status):\s*(.+?)\s*$`)
	reSmartNVMe   = regexp.MustCompile(`^(Temperature|Percentage Used|Available Spare|Power On Hours|Media and Data Integrity Errors):\s+([0-9,]+)`)
	// ID# ATTRIBUTE_NAME FLAG VALUE WORST THRESH TYPE UPDATED WHEN_FAILED RAW_VALUE
	reSmartATA  = regexp.MustCompile(`^\s*(\d+)\s+\S+\s+0x[0-9a-f]+\s+(\d+)\s+\d+\s+\S+\s+\S+\s+\S+\s+\S+\s+(\d+)`)
	reSmartSCSI = regexp.MustCompile(`^(Current Drive Temperature|Elements in grown defect list):\s+(\d+)`)
)

// parseSMART reads what each disk says of its own health.
func parseSMART(r *run) {
	s, ok := r.ok("smart")
	if !ok {
		r.fail([]string{"storage.smart"}, "smart")
		return
	}
	rows := table{}
	names, text := files(s.Out)
	for _, n := range names {
		d := row{"name": n, "health": "", "temperature_c": int64(0), "wear_percent": int64(0), "reallocated": int64(0),
			"pending": int64(0), "media_errors": int64(0), "power_on_hours": int64(0)}
		for _, line := range text[n] {
			if m := reSmartHealth.FindStringSubmatch(line); m != nil {
				switch {
				case m[1] == "PASSED" || m[1] == "OK":
					d["health"] = "ok"
				default:
					d["health"] = "critical"
				}
			}
			if m := reSmartNVMe.FindStringSubmatch(line); m != nil {
				v := atoi(strings.ReplaceAll(m[2], ",", ""))
				switch m[1] {
				case "Temperature":
					d["temperature_c"] = v
				case "Percentage Used":
					d["wear_percent"] = v
				case "Power On Hours":
					d["power_on_hours"] = v
				case "Media and Data Integrity Errors":
					d["media_errors"] = v
				}
			}
			if m := reSmartATA.FindStringSubmatch(line); m != nil {
				value, raw := atoi(m[2]), atoi(m[3])
				switch m[1] {
				case "5":
					d["reallocated"] = raw
				case "9":
					d["power_on_hours"] = raw
				case "194", "190":
					// Some disks pack the lowest and highest into the same number; the
					// first is the one now.
					if d["temperature_c"] == int64(0) {
						d["temperature_c"] = raw
					}
				case "197":
					d["pending"] = raw
				case "198", "187":
					d["media_errors"] = max(d["media_errors"].(int64), raw)
				case "231", "233", "177", "173", "202":
					// How much of an SSD's life is left, as a value that counts down from
					// 100.
					if value <= 100 && d["wear_percent"] == int64(0) {
						d["wear_percent"] = 100 - value
					}
				}
			}
			if m := reSmartSCSI.FindStringSubmatch(line); m != nil {
				if m[1] == "Current Drive Temperature" {
					d["temperature_c"] = atoi(m[2])
				} else {
					d["reallocated"] = atoi(m[2])
				}
			}
		}
		// A disk that said nothing (a virtual one, or one asleep) has nothing to show.
		if d["health"] != "" {
			rows = append(rows, d)
		}
	}
	sortRows(rows, "name")
	r.set("storage.smart", []any(rows))
}

// reKernelLine is a line of journalctl -o short-iso: time, host, "kernel:", message.
var reKernelLine = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\S+) \S+ kernel: (.*)$`)

// reDmesgLine is a line of dmesg: seconds since the start, message.
var reDmesgLine = regexp.MustCompile(`^\[\s*([0-9.]+)\] (.*)$`)

// parseKernelErrors reads the errors the kernel logged.
func parseKernelErrors(r *run) {
	s, ok := r.ok("kernel-errors", "kernel-errors-dmesg")
	if !ok {
		r.fail([]string{"kernel.errors"}, "kernel-errors", "kernel-errors-dmesg")
		return
	}
	rows := table{}
	seen := map[string]int{}
	all := lines(s.Out)
	// Newest first, at most 50 of them.
	for i := len(all) - 1; i >= 0 && len(rows) < 50; i-- {
		at, msg := "", ""
		if m := reKernelLine.FindStringSubmatch(all[i]); m != nil {
			at, msg = m[1], m[2]
		} else if m := reDmesgLine.FindStringSubmatch(all[i]); m != nil {
			at, msg = m[1]+" s", m[2]
		} else {
			continue
		}
		rows = append(rows, row{"entry": uniq(seen, at+" "+msg), "time": at, "message": msg})
	}
	r.set("kernel.errors", []any(rows))
}

// criJSON is crictl ps -o json.
type criJSON struct {
	Containers []struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Image struct {
			// containerd gives the image's id here, a hash, and what the pod asked for beside it
			// (since Kubernetes 1.28).
			Image     string `json:"image"`
			Specified string `json:"userSpecifiedImage"`
		} `json:"image"`
		ImageRef string            `json:"imageRef"`
		State    string            `json:"state"`
		Labels   map[string]string `json:"labels"`
	} `json:"containers"`
}

// imageName is the first of these that names an image. An id alone, sha256 and a hash, says nothing to a
// reader, and is given only when there is nothing else.
func imageName(of ...string) string {
	id := ""
	for _, v := range of {
		if v != "" && !strings.HasPrefix(v, "sha256:") {
			return v
		}
		id = cmp.Or(id, v)
	}
	return id
}

// parseContainers reads the running containers of docker, podman and the Kubernetes runtimes.
func parseContainers(r *run) {
	rows := table{}
	seen := map[string]int{}
	read := false
	if s, found := r.out.Get("containers"); found && s.Code != probe.Absent {
		names, text := files(s.Out)
		for _, tool := range names {
			for _, line := range text[tool] {
				f := strings.Split(line, "\t")
				if len(f) < 4 {
					continue
				}
				read = true
				rows = append(rows, row{"name": uniq(seen, f[0]), "image": f[1], "runtime": tool, "state": f[2], "ports": f[3]})
			}
			// A tool with nothing to list printed nothing, and that is an answer too.
			read = read || s.OK() && len(text[tool]) == 0
		}
	}
	if s, ok := r.ok("containers-cri"); ok {
		var l criJSON
		if json.Unmarshal(s.Out, &l) == nil {
			read = true
			for _, c := range l.Containers {
				name := c.Metadata.Name
				if pod := c.Labels["io.kubernetes.pod.name"]; pod != "" {
					name = c.Labels["io.kubernetes.pod.namespace"] + "/" + pod + "/" + name
				}
				rows = append(rows, row{"name": uniq(seen, name), "image": imageName(c.Image.Specified, c.Image.Image, c.ImageRef), "runtime": "cri",
					"state": strings.ToLower(strings.TrimPrefix(c.State, "CONTAINER_")), "ports": ""})
			}
		}
	}
	if !read {
		// Neither kind is there: no containers, rather than a gap that asks for a tool.
		a, _ := r.out.Get("containers")
		b, _ := r.out.Get("containers-cri")
		if a.Code == probe.Absent && b.Code == probe.Absent {
			r.set("containers.running", []any{})
			return
		}
		r.fail([]string{"containers.running"}, "containers", "containers-cri")
		return
	}
	sortRows(rows, "name")
	r.set("containers.running", []any(rows))
}

// parseRoutes reads ip route show: "default via 192.0.2.1 dev eth0 proto static metric 100".
func parseRoutes(r *run) {
	s, ok := r.ok("routes")
	if !ok {
		r.fail([]string{"net.routes"}, "routes")
		return
	}
	rows := table{}
	seen := map[string]int{}
	for _, line := range lines(s.Out) {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		// "blackhole 10.0.0.0/8": the kind comes before the destination.
		kind := ""
		switch f[0] {
		case "blackhole", "unreachable", "prohibit", "throw", "local", "broadcast":
			kind, f = f[0], f[1:]
		}
		if len(f) == 0 {
			continue
		}
		at := func(word string) string {
			for i := 1; i+1 < len(f); i++ {
				if f[i] == word {
					return f[i+1]
				}
			}
			return ""
		}
		port := at("dev")
		// The networks of containers come and go with them.
		if port != "lo" && reVirtualPort.MatchString(port) {
			continue
		}
		rows = append(rows, row{"route": uniq(seen, strings.Join(f, " ")), "destination": f[0], "gateway": at("via"),
			"interface": port, "kind": kind, "metric": atoi(at("metric"))})
	}
	sortRows(rows, "route")
	r.set("net.routes", []any(rows))
}

var (
	// reSecret is a setting whose name says that its value is a secret. The value goes: a
	// CIFS line of /etc/fstab may carry a password. The short names only with an equals sign:
	// "passwd: files systemd" of nsswitch.conf is no password.
	reSecret = regexp.MustCompile(`(?i)\b((?:[\w-]*(?:password|passphrase|secret|token|credential|api[_-]?key)\s*[=:]|(?:[\w-]*passwd|pass|pwd)\s*=)\s*)("[^"]*"|'[^']*'|[^\s,;]+)`)
	// reRuleCount is nft's count of what a rule matched, which moves all the time.
	reRuleCount = regexp.MustCompile(` ?counter packets \d+ bytes \d+`)
	// reTableCount is iptables-save's, in front of rules and behind chains.
	reTableCount = regexp.MustCompile(`\s*\[\d+:\d+\]\s*`)
)

// hideSecrets takes out what looks like a password.
func hideSecrets(s string) string { return reSecret.ReplaceAllString(s, "${1}[hidden]") }

// maxConfig is the most of one file that is kept.
const maxConfig = 64 << 10

// parseConfig reads the settings files and the firewall's rules.
func parseConfig(r *run) {
	rows := table{}
	add := func(name string, l []string) {
		// The heading's own line break leaves an empty last line.
		text := strings.TrimRight(strings.Join(l, "\n"), "\n")
		if len(text) > maxConfig {
			text = strings.ToValidUTF8(text[:maxConfig], "")
		}
		rows = append(rows, row{"path": name, "lines": int64(len(l)), "content": hideSecrets(text)})
	}
	s, ok := r.ok("config")
	if ok {
		names, text := files(s.Out)
		for _, n := range names {
			add(n, text[n])
		}
	}
	for name, clean := range map[string]*regexp.Regexp{"firewall-nft": reRuleCount, "firewall-iptables": reTableCount} {
		f, found := r.ok(name)
		if !found {
			continue
		}
		var l []string
		for _, line := range lines(f.Out) {
			// iptables-save writes the time it ran in its comments.
			if name == "firewall-iptables" && strings.HasPrefix(line, "#") {
				continue
			}
			l = append(l, strings.TrimRight(clean.ReplaceAllString(line, " "), " "))
		}
		if len(l) > 0 {
			add("firewall", l)
		}
	}
	if !ok && len(rows) == 0 {
		r.fail([]string{"config.files"}, "config")
		return
	}
	sortRows(rows, "path")
	r.set("config.files", []any(rows))
}
