package parse

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// reNameID is "Red Hat, Inc. [1af4]": a name and its id in brackets at the end.
var reNameID = regexp.MustCompile(`^(.*?)\s*\[([0-9a-fA-F]{4,6})\]$`)

// nameID splits a field of lspci -nn into name and id.
func nameID(v string) (string, string) {
	v = strings.TrimSpace(v)
	if m := reNameID.FindStringSubmatch(v); m != nil {
		return m[1], strings.ToLower(m[2])
	}
	return v, ""
}

// pciRow makes a row of pci.devices from lspci's fields.
func pciRow(slot, class, vendor, device, svendor, sdevice, rev, driver string) row {
	cn, cid := nameID(class)
	vn, vid := nameID(vendor)
	dn, did := nameID(device)
	svn, _ := nameID(svendor)
	sdn, _ := nameID(sdevice)
	return row{
		"slot": strings.ToLower(slot), "class": cn, "class_id": cid, "vendor": vn, "vendor_id": vid,
		"device": dn, "device_id": did, "subsystem_vendor": svn, "subsystem_device": sdn,
		"revision": rev, "driver": driver,
	}
}

// pciDevices reads lspci -D -vmm -nn -k: records of "Key:\tvalue" lines with a blank line
// between them. Lines that are not a field (a warning that libkmod is missing) are skipped.
func pciDevices(out []byte) table {
	rows := table{}
	f := map[string]string{}
	flush := func() {
		if f["Slot"] != "" {
			rows = append(rows, pciRow(f["Slot"], f["Class"], f["Vendor"], f["Device"], f["SVendor"], f["SDevice"], f["Rev"], f["Driver"]))
		}
		f = map[string]string{}
	}
	for _, line := range lines(out) {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		k, v, ok := strings.Cut(line, ":\t")
		if !ok || strings.ContainsAny(k, " \t") {
			continue
		}
		f[k] = strings.TrimSpace(v)
	}
	flush()
	return rows
}

// pciMachine reads lspci -mm -nn: one line per function, fields in double quotes, options such
// as -r04 between them.
func pciMachine(out []byte) table {
	rows := table{}
	for _, line := range lines(out) {
		var fields, opts []string
		rest := strings.TrimSpace(line)
		slot, rest, _ := strings.Cut(rest, " ")
		for rest = strings.TrimSpace(rest); rest != ""; rest = strings.TrimSpace(rest) {
			if rest[0] == '"' {
				end := strings.IndexByte(rest[1:], '"')
				if end < 0 {
					break
				}
				fields = append(fields, rest[1:end+1])
				rest = rest[end+2:]
				continue
			}
			var o string
			o, rest, _ = strings.Cut(rest, " ")
			opts = append(opts, o)
		}
		if len(fields) < 3 || !strings.Contains(slot, ":") {
			continue
		}
		for len(fields) < 5 {
			fields = append(fields, "")
		}
		rev := ""
		for _, o := range opts {
			if strings.HasPrefix(o, "-r") {
				rev = strings.TrimPrefix(o, "-r")
			}
		}
		// Without -D the domain is left out; it is 0000 on all but the largest machines.
		if strings.Count(slot, ":") == 1 {
			slot = "0000:" + slot
		}
		rows = append(rows, pciRow(slot, fields[0], fields[1], fields[2], fields[3], fields[4], rev, ""))
	}
	return rows
}

// parsePCI reads lspci.
func parsePCI(r *run) {
	var rows table
	if s, ok := r.ok("lspci"); ok {
		rows = pciDevices(s.Out)
	} else if s, ok := r.ok("lspci-mm"); ok {
		rows = pciMachine(s.Out)
	} else {
		r.fail([]string{"pci.devices"}, "lspci", "lspci-mm")
		return
	}
	sortRows(rows, "slot")
	r.set("pci.devices", []any(rows))
}

// GPUs

// nvidiaValue is a field of nvidia-smi's CSV, empty when the GPU does not say.
func nvidiaValue(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		// "[N/A]", "[Not Supported]", "[Unknown Error]".
		return ""
	}
	return v
}

// pciBusID writes nvidia-smi's "00000000:3B:00.0" the way lspci -D does: "0000:3b:00.0".
func pciBusID(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	dom, rest, ok := strings.Cut(v, ":")
	if ok && len(dom) == 8 && strings.HasPrefix(dom, "0000") {
		return dom[4:] + ":" + rest
	}
	return v
}

// gpuRows reads nvidia-smi --query-gpu=... --format=csv,nounits. The header names the columns
// ("memory.total [MiB]"), so they are found by name, not by place.
func gpuRows(out []byte) (table, error) {
	rows := table{}
	err := eachGPU(out, func(get func(string) string) {
		rows = append(rows, row{
			"index": atoi(get("index")), "name": get("name"), "uuid": get("uuid"), "serial": get("serial"),
			"pci_slot": pciBusID(get("pci.bus_id")), "memory_bytes": atoi(get("memory.total")) << 20,
			"driver_version": get("driver_version"), "vbios_version": get("vbios_version"),
			"power_limit_watts": atof(get("power.limit")), "persistence_mode": get("persistence_mode"),
			"pcie_gen_max": atoi(get("pcie.link.gen.max")), "pcie_width_max": atoi(get("pcie.link.width.max")),
		})
	})
	return rows, err
}

// eachGPU calls row for each GPU of nvidia-smi's CSV, with a way to read a field by its name.
func eachGPU(out []byte, row func(get func(string) string)) error {
	rd := csv.NewReader(strings.NewReader(string(out)))
	rd.TrimLeadingSpace = true
	rd.FieldsPerRecord = -1
	head, err := rd.Read()
	if err != nil {
		return err
	}
	col := map[string]int{}
	for i, h := range head {
		// "memory.total [MiB]" is memory.total; the unit is known from the query.
		name, _, _ := strings.Cut(strings.TrimSpace(h), " ")
		col[name] = i
	}
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return nvidiaValue(rec[i])
			}
			return ""
		}
		// A line without a GPU's own id is a message, not a GPU.
		if get("uuid") != "" {
			row(get)
		}
	}
}

// parseGPU reads nvidia-smi. Without it, lspci tells a machine without NVIDIA GPUs (none to
// list) from one whose driver is not installed (the GPUs are there, nvidia-smi is not).
func parseGPU(r *run) {
	keys := []string{"gpu.devices", "gpu.count", "gpu.driver_version"}
	if s, ok := r.ok("nvidia"); ok {
		rows, err := gpuRows(s.Out)
		if err != nil {
			r.miss(Failed, true, keys...)
			return
		}
		r.set("gpu.devices", []any(rows))
		r.set("gpu.count", int64(len(rows)))
		if len(rows) > 0 {
			r.set("gpu.driver_version", rows[0].(row)["driver_version"])
		}
		r.miss(Unsupported, false, keys...)
		return
	}
	if s, found := r.out.Get("nvidia"); found && s.Code == "absent" {
		if pci, ok := r.res.Facts["pci.devices"].([]any); ok {
			nvidia := false
			for _, d := range pci {
				d := d.(row)
				// NVIDIA's vendor id, and a display or 3D controller class (03xx).
				if d["vendor_id"] == "10de" && strings.HasPrefix(d["class_id"].(string), "03") {
					nvidia = true
				}
			}
			if !nvidia {
				r.set("gpu.devices", []any{})
				r.set("gpu.count", int64(0))
				r.miss(Unsupported, false, keys...)
				return
			}
		}
	}
	r.fail(keys, "nvidia")
}

// Forms of the CUDA version of the driver. nvidia-smi --version says "CUDA Version        : 13.1"; from
// the 600 drivers on that line says it is deprecated and "CUDA UMD version    : 13.3" has the number.
// The heading of the plain form says "CUDA Version: 12.2".
var (
	reCUDA    = regexp.MustCompile(`(?i)CUDA version\s*: *([0-9]+\.[0-9]+)\b`)
	reCUDAUMD = regexp.MustCompile(`(?i)CUDA UMD version\s*: *([0-9]+\.[0-9]+)\b`)
	// version.txt of a toolkit before 11: "CUDA Version 10.1.243".
	reToolkitText = regexp.MustCompile(`^CUDA Version ([0-9][0-9.]*)`)
	// "Cuda compilation tools, release 12.2, V12.2.140"
	reNVCC = regexp.MustCompile(`release [0-9.]+, V([0-9][0-9.]*)`)
)

// parseCUDA reads what CUDA a machine with NVIDIA GPUs has: the driver's and the toolkits'.
func parseCUDA(r *run) {
	if n, _ := r.res.Facts["gpu.count"].(int64); n == 0 {
		// None, or none to be seen, which the list of GPUs tells why.
		r.miss(Unsupported, false, "gpu.cuda_version", "gpu.cuda_toolkits")
		return
	}
	for _, name := range []string{"cuda", "cuda-smi"} {
		s, ok := r.ok(name)
		if !ok {
			continue
		}
		m := reCUDAUMD.FindSubmatch(s.Out)
		if m == nil {
			m = reCUDA.FindSubmatch(s.Out)
		}
		if m != nil {
			r.set("gpu.cuda_version", string(m[1]))
		}
	}
	r.fail([]string{"gpu.cuda_version"}, "cuda", "cuda-smi")
	s, ok := r.ok("cuda-toolkit")
	if !ok {
		r.fail([]string{"gpu.cuda_toolkits"}, "cuda-toolkit")
		return
	}
	found := []string{}
	add := func(v string) {
		if v != "" && !slices.Contains(found, v) {
			found = append(found, v)
		}
	}
	names, text := files(s.Out)
	for _, n := range names {
		body := strings.Join(text[n], "\n")
		switch {
		case strings.HasSuffix(n, ".json"):
			var v struct {
				CUDA struct{ Version string }
			}
			if json.Unmarshal([]byte(body), &v) == nil {
				add(v.CUDA.Version)
			}
		case strings.HasSuffix(n, ".txt"):
			if m := reToolkitText.FindStringSubmatch(body); m != nil {
				add(m[1])
			}
		case n == "nvcc":
			// The compiler's own number is near the toolkit's and not the same (12.2.140 in
			// 12.2.2): it counts only where no folder has told of that release.
			m := reNVCC.FindStringSubmatch(body)
			if m != nil && !slices.ContainsFunc(found, func(v string) bool { return release(v) == release(m[1]) }) {
				add(release(m[1]))
			}
		}
	}
	slices.SortFunc(found, func(a, b string) int { return slices.Compare(numbers(a), numbers(b)) })
	list := []any{}
	for _, v := range found {
		list = append(list, v)
	}
	r.set("gpu.cuda_toolkits", list)
}

// release is the first two numbers of a version.
func release(v string) string {
	p := strings.SplitN(v, ".", 3)
	return strings.Join(p[:min(len(p), 2)], ".")
}

// numbers is a version as numbers, to put 9.2 before 12.2.
func numbers(v string) []int64 {
	var n []int64
	for _, p := range strings.Split(v, ".") {
		n = append(n, atoi(p))
	}
	return n
}

// InfiniBand

// guid writes a GUID as ibstat does: 0x and 16 hex digits.
func guid(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimPrefix(v, "0x")
	v = strings.ReplaceAll(v, ":", "")
	if v == "" {
		return ""
	}
	return "0x" + v
}

// Lines of ibstat.
var (
	reIBCA   = regexp.MustCompile(`^CA '([^']+)'$`)
	reIBPort = regexp.MustCompile(`^\tPort (\d+):$`)
	reIBKV   = regexp.MustCompile(`^\t{1,2}([A-Za-z][A-Za-z ]*): (.*)$`)
)

// ibstatPorts reads ibstat: an adapter's lines at one tab, each port's at two.
func ibstatPorts(out []byte) table {
	rows := table{}
	var ca string
	caf := map[string]string{}
	var pf map[string]string
	port := ""
	flush := func() {
		if pf == nil {
			return
		}
		rows = append(rows, row{
			"port": ca + "/" + port, "ca": ca, "ca_type": caf["CA type"], "firmware": caf["Firmware version"],
			"node_guid": guid(caf["Node GUID"]), "port_guid": guid(pf["Port GUID"]), "state": pf["State"],
			"physical_state": pf["Physical state"], "rate_gbps": atof(pf["Rate"]), "lid": atoi(pf["Base lid"]),
			"sm_lid": atoi(pf["SM lid"]), "link_layer": pf["Link layer"],
		})
		pf = nil
	}
	for _, line := range lines(out) {
		if m := reIBCA.FindStringSubmatch(line); m != nil {
			flush()
			ca, caf = m[1], map[string]string{}
			continue
		}
		if m := reIBPort.FindStringSubmatch(line); m != nil {
			flush()
			port, pf = m[1], map[string]string{}
			continue
		}
		if m := reIBKV.FindStringSubmatch(line); m != nil {
			if strings.HasPrefix(line, "\t\t") && pf != nil {
				pf[m[1]] = strings.TrimSpace(m[2])
			} else if !strings.HasPrefix(line, "\t\t") {
				caf[m[1]] = strings.TrimSpace(m[2])
			}
		}
	}
	flush()
	return rows
}

// ibState writes sysfs's "4: ACTIVE" as ibstat does: "Active".
func ibState(v string) string {
	if _, after, ok := strings.Cut(v, ": "); ok {
		v = after
	}
	v = strings.TrimSpace(v)
	if v == strings.ToUpper(v) && len(v) > 1 {
		return v[:1] + strings.ToLower(v[1:])
	}
	return v
}

// ibSysPorts reads the "file:value" lines of /sys/class/infiniband.
func ibSysPorts(out []byte) table {
	cas := map[string]map[string]string{}
	ports := map[string]map[string]string{}
	var order []string
	for _, line := range lines(out) {
		file, v, ok := strings.Cut(line, ":")
		if !ok || !strings.HasPrefix(file, "/sys/class/infiniband/") {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(file, "/sys/class/infiniband/"), "/")
		v = strings.TrimSpace(v)
		switch {
		case len(parts) == 2:
			if cas[parts[0]] == nil {
				cas[parts[0]] = map[string]string{}
			}
			cas[parts[0]][parts[1]] = v
		case len(parts) >= 4 && parts[1] == "ports":
			id := parts[0] + "/" + parts[2]
			if ports[id] == nil {
				ports[id] = map[string]string{}
				order = append(order, id)
			}
			ports[id][path.Join(parts[3:]...)] = v
		}
	}
	rows := table{}
	for _, id := range order {
		ca, _, _ := strings.Cut(id, "/")
		p, c := ports[id], cas[ca]
		if c == nil {
			c = map[string]string{}
		}
		// The port GUID is the low half of GID 0.
		pg := ""
		if g := strings.Split(p["gids/0"], ":"); len(g) == 8 {
			pg = guid(strings.Join(g[4:], ""))
		}
		rate := ""
		if f := strings.Fields(p["rate"]); len(f) > 0 {
			rate = f[0]
		}
		lid := func(v string) int64 {
			n, ok := parseHex(v)
			if !ok {
				return 0
			}
			return n
		}
		rows = append(rows, row{
			"port": id, "ca": ca, "ca_type": c["hca_type"], "firmware": c["fw_ver"], "node_guid": guid(c["node_guid"]),
			"port_guid": pg, "state": ibState(p["state"]), "physical_state": ibState(p["phys_state"]),
			"rate_gbps": atof(rate), "lid": lid(p["lid"]), "sm_lid": lid(p["sm_lid"]), "link_layer": p["link_layer"],
		})
	}
	return rows
}

// parseHex reads "0x1c".
func parseHex(v string) (int64, bool) {
	v = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(v)), "0x")
	if v == "" {
		return 0, false
	}
	var n int64
	for _, c := range v {
		switch {
		case c >= '0' && c <= '9':
			n = n*16 + int64(c-'0')
		case c >= 'a' && c <= 'f':
			n = n*16 + int64(c-'a'+10)
		default:
			return 0, false
		}
	}
	return n, true
}

// parseIB reads ibstat, or sysfs where infiniband-diags is not installed. A machine with
// neither an adapter nor the tools has no ports to list.
func parseIB(r *run) {
	var rows table
	if s, ok := r.ok("ibstat"); ok {
		rows = ibstatPorts(s.Out)
	} else if s, found := r.out.Get("ib-sys"); found && (s.OK() || s.Code == "2") {
		// grep exits 2 when no file matched: no adapter.
		rows = ibSysPorts(s.Out)
	} else {
		r.fail([]string{"ib.ports", "ib.ofed_version", "ib.sm_guid", "ib.sm_lid", "ib.sm_priority"}, "ibstat", "ib-sys")
		return
	}
	sortRows(rows, "port")
	r.set("ib.ports", []any(rows))
	parseFabric(r, rows)
}

// reSM is the line sminfo prints: "sminfo: sm lid 1 sm guid 0x9803..., activity count 3862
// priority 14 state 3 SMINFO_MASTER".
var reSM = regexp.MustCompile(`sm lid (\d+) sm guid (0x[0-9a-fA-F]+), activity count \d+ priority (\d+)`)

// parseFabric reads the driver package and the subnet manager of a machine that has InfiniBand
// ports. To others it does not apply: an adapter that runs Ethernet has no fabric.
func parseFabric(r *run, ports table) {
	if s, ok := r.ok("ofed"); ok {
		// "MLNX_OFED_LINUX-5.8-1.1.2.1:", with the colon its longer form lists packages after.
		first, _, _ := strings.Cut(strings.TrimSpace(string(s.Out)), "\n")
		r.set("ib.ofed_version", strings.TrimSuffix(strings.TrimSpace(first), ":"))
	}
	// Without the package the kernel's own driver runs the card, which is no gap.
	r.miss(Unsupported, false, "ib.ofed_version")
	keys := []string{"ib.sm_guid", "ib.sm_lid", "ib.sm_priority"}
	fabric := slices.ContainsFunc(ports, func(p any) bool {
		m, ok := p.(row)
		return ok && m["link_layer"] == "InfiniBand"
	})
	if !fabric {
		r.miss(Unsupported, false, keys...)
		return
	}
	if s, ok := r.ok("sminfo"); ok {
		if m := reSM.FindStringSubmatch(string(s.Out)); m != nil {
			r.set(keys[0], guid(m[2]))
			r.set(keys[1], atoi(m[1]))
			r.set(keys[2], atoi(m[3]))
		}
	}
	// The ports are what matters, so a fabric that does not answer does not make the run a
	// partial one.
	reason, _ := r.why("sminfo")
	r.miss(reason, false, keys...)
}

// What InfiniBand nodes call themselves.
var (
	// "MF0;ib-sw1:MQM8700/U1" is a managed switch: its hostname, its model and its chip. A director
	// has the module in between: "MF0;ib-core:CS8500/L04/U1".
	reIBSwitch = regexp.MustCompile(`^[A-Z0-9]+;([^:;]+):[^/]*(?:/([A-Za-z]+\d+))?/U\d+$`)
	// "gpu01 mlx5_0", "gpu01 HCA-1": a machine's hostname and which of its adapters.
	reIBHost = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9.-]*) ((?:mlx|hfi|qib|ibs|bnxt|irdma)\w*|HCA-\d+)$`)
	// "Quantum Mellanox Technologies": what one says that nobody named.
	reIBMaker = regexp.MustCompile(`(?i)mellanox technologies|nvidia|infiniscale|infiniband|^\s*$`)
	// "LocalPort:.......................1"
	reIBNode = regexp.MustCompile(`^([A-Z][A-Za-z ]*):\.+(.*)$`)
)

// parseIBNeighbors reads what each InfiniBand port is plugged into, as the node there answers.
func parseIBNeighbors(r *run) {
	ports, known := r.res.Facts["ib.ports"].([]any)
	if known && !slices.ContainsFunc(ports, func(p any) bool { return p.(row)["link_layer"] != "Ethernet" }) {
		// No port to be plugged in anywhere: what was seen before is gone with it.
		r.set("ib.neighbors", []any{})
		r.res.IBNeighbors = []model.ObservedNeighbor{}
		return
	}
	s, ok := r.ok("ib-neighbors")
	if !ok {
		r.fail([]string{"ib.neighbors"}, "ib-neighbors")
		return
	}
	rows := table{}
	seen := []model.ObservedNeighbor{}
	names, text := files(s.Out)
	for _, port := range names {
		f := map[string]string{}
		for _, line := range text[port] {
			if m := reIBNode.FindStringSubmatch(line); m != nil {
				f[m[1]] = strings.TrimSpace(m[2])
			}
		}
		if f["NodeType"] == "" {
			// Plugged into something that did not answer.
			continue
		}
		kind, system, at := "adapter", "", f["LocalPort"]
		chassis := guid(f["Guid"])
		switch f["NodeType"] {
		case "Switch":
			kind = "switch"
			// The chips of a director have a number each and one for the whole.
			if g := guid(f["SystemGuid"]); strings.Trim(g, "0x") != "" {
				chassis = g
			}
		case "Router":
			kind = "router"
		}
		descr := f["Node Description"]
		if m := reIBSwitch.FindStringSubmatch(descr); m != nil {
			system = m[1]
			if m[2] != "" {
				at = m[2] + "/" + at
			}
		} else if m := reIBHost.FindStringSubmatch(descr); m != nil {
			system, at = m[1], m[2]+"/"+at
		} else if reIBMaker.MatchString(descr) {
			system = chassis
		} else {
			system = descr
		}
		rows = append(rows, row{"local_port": port, "system_name": system, "port_id": at, "node_type": kind, "node_guid": guid(f["Guid"]), "description": descr})
		seen = append(seen, model.ObservedNeighbor{LocalPort: port, ChassisID: chassis, SystemName: system, PortID: at, Medium: model.InfiniBand})
	}
	sortRows(rows, "local_port")
	r.set("ib.neighbors", []any(rows))
	// An address plan and a cable go by the name the system has for the port (ib0), and the adapter's
	// name for it is kept beside.
	for i := range seen {
		if name := r.ipoib(ports, seen[i].LocalPort); name != "" {
			seen[i].LocalPort, seen[i].LocalAlias = name, seen[i].LocalPort
		}
	}
	r.res.IBNeighbors = seen
}

// ipoib is the network interface on an InfiniBand port: its hardware address ends in the port's
// GUID. Empty without one.
func (r *run) ipoib(ports []any, port string) string {
	id := ""
	for _, p := range ports {
		if m := p.(row); m["port"] == port {
			id, _ = m["port_guid"].(string)
		}
	}
	id = strings.TrimPrefix(id, "0x")
	if len(id) != 16 {
		return ""
	}
	ifs, _ := r.res.Facts["net.interfaces"].([]any)
	for _, v := range ifs {
		m := v.(row)
		mac, _ := m["mac"].(string)
		name, _ := m["name"].(string)
		// Others on the same port (a partition's, ib0.8001) have a dot in their name.
		if hw := strings.ReplaceAll(strings.ToLower(mac), ":", ""); len(hw) == 40 && strings.HasSuffix(hw, id) && !strings.Contains(name, ".") {
			return name
		}
	}
	return ""
}
