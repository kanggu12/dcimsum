package parse

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// raidKeys are the facts about hardware RAID.
var raidKeys = []string{"storage.raid_controllers", "storage.raid_arrays", "storage.raid_disks"}

// raidMakers are the PCI vendors of controllers with RAID of their own: Broadcom (LSI, also as Dell
// and Lenovo sell them), Microchip (Adaptec, also in HPE's Gen10 and later) and HP. Intel's "RAID
// bus controller" is a mode of the chipset, with the arrays made in software.
var raidMakers = []string{"1000", "9005", "103c"}

// raid gathers what the tools say, with the disks by name to add what a second command knows.
type raid struct {
	controllers, arrays, disks table
	disk, array                map[string]row
}

// parseRAID reads the controller makers' own tools. Without one, the PCI bus tells a machine with no
// such controller (none to list) from one whose tool is not installed.
func parseRAID(r *run) {
	out := &raid{controllers: table{}, arrays: table{}, disks: table{}, disk: map[string]row{}, array: map[string]row{}}
	read, partial := false, false
	for _, tool := range []string{"storcli", "perccli"} {
		s, found := r.out.Get(tool)
		if !found {
			continue
		}
		// The tool exits with an error when one controller of several did not answer, and says so in
		// its output beside the others.
		answers, ok := storcliAnswers(s.Out)
		if !ok {
			partial = partial || s.Code == probe.Cut || !strings.Contains(string(s.Out), "No Controller")
			continue
		}
		read = read || out.storcliControllers(answers)
		for _, more := range []struct {
			name string
			take func([]storcliAnswer)
		}{{"-arrays", out.storcliArrays}, {"-disks", out.storcliDisks}, {"-disks-direct", out.storcliDisks}, {"-rebuild", out.storcliRebuild}} {
			if m, found := r.out.Get(tool + more.name); found {
				if a, ok := storcliAnswers(m.Out); ok {
					more.take(a)
				}
			}
		}
	}
	if s, found := r.out.Get("ssacli"); found {
		if out.ssacli(lines(s.Out)) {
			read = true
		} else if !strings.Contains(string(s.Out), "No controllers detected") {
			partial = true
		}
	}
	if read {
		out.finish(r.res.Facts["storage.disks"])
		r.set(raidKeys[0], []any(out.controllers))
		r.set(raidKeys[1], []any(out.arrays))
		r.set(raidKeys[2], []any(out.disks))
		return
	}
	if partial {
		r.miss(Failed, true, raidKeys...)
		return
	}
	if pci, ok := r.res.Facts["pci.devices"].([]any); ok && !slices.ContainsFunc(pci, hasRAID) {
		for _, k := range raidKeys {
			r.set(k, []any{})
		}
		return
	}
	r.fail(raidKeys, "raid")
}

// hasRAID tells whether a row of the PCI devices is a RAID controller (class 0104).
func hasRAID(d any) bool {
	m, _ := d.(row)
	class, _ := m["class_id"].(string)
	vendor, _ := m["vendor_id"].(string)
	return strings.HasPrefix(class, "0104") && slices.Contains(raidMakers, vendor)
}

// addDisk adds a disk, or gives the one that is there.
func (o *raid) addDisk(name string) row {
	if d := o.disk[name]; d != nil {
		return d
	}
	d := row{"name": name, "health": "ok", "state": "", "array": "", "model": "", "serial": "", "size_bytes": int64(0),
		"media": "", "protocol": "", "media_errors": int64(0), "temperature_c": int64(0)}
	o.disk[name] = d
	o.disks = append(o.disks, d)
	return d
}

// addArray adds an array, or gives the one that is there.
func (o *raid) addArray(name string) row {
	if a := o.array[name]; a != nil {
		return a
	}
	a := row{"name": name, "state": "", "level": "", "label": "", "device": "", "size_bytes": int64(0), "disks": int64(0), "rebuild_percent": 0.0}
	o.array[name] = a
	o.arrays = append(o.arrays, a)
	return a
}

// finish works out what the parts say together, and puts the rows in order. seen are the disks the
// operating system lists.
func (o *raid) finish(seen any) {
	direct := map[string]bool{}
	all, _ := seen.([]any)
	for _, d := range all {
		m, _ := d.(row)
		if sn, _ := m["serial"].(string); sn != "" {
			direct[strings.ToLower(sn)] = true
		}
	}
	for _, v := range o.disks {
		d := v.(row)
		// A controller that only passes its disks on calls them unused, and they are the ones the
		// operating system works with.
		if d["state"] == "unused" && direct[strings.ToLower(d["serial"].(string))] {
			d["state"] = "jbod"
		}
		if a := o.array[d["array"].(string)]; a != nil && d["state"] == "rebuilding" && a["state"] == "degraded" {
			// Short of a disk and being put right, as a software array is called then.
			a["state"] = "rebuilding"
		}
	}
	sortRows(o.controllers, "name")
	sortRows(o.arrays, "name")
	sortRows(o.disks, "name")
}

// StorCLI and PercCLI

// storcliAnswer is what the tool says for one controller.
type storcliAnswer struct {
	Status struct {
		Controller json.Number `json:"Controller"`
		Status     string      `json:"Status"`
	} `json:"Command Status"`
	// Data is an object for most commands and a list for those about progress.
	Data json.RawMessage `json:"Response Data"`
}

// storcliAnswers reads the tool's JSON, false when there is no answer about a controller in it.
func storcliAnswers(out []byte) ([]storcliAnswer, bool) {
	// What the shell or the driver had to say comes in front.
	i := strings.IndexByte(string(out), '{')
	if i < 0 {
		return nil, false
	}
	var all struct {
		Controllers []storcliAnswer
	}
	if json.Unmarshal(out[i:], &all) != nil {
		return nil, false
	}
	answers := slices.DeleteFunc(all.Controllers, func(a storcliAnswer) bool { return len(a.Data) == 0 || a.Status.Controller == "" })
	return answers, len(answers) > 0
}

// object reads an answer's data by key.
func (a storcliAnswer) object() map[string]json.RawMessage {
	m := map[string]json.RawMessage{}
	_ = json.Unmarshal(a.Data, &m)
	return m
}

// fields reads a JSON object's values as text, nil when it is none.
func fields(raw json.RawMessage) map[string]string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return jsonFields(m)
}

// fieldRows reads a list of JSON objects as text.
func fieldRows(raw json.RawMessage) []map[string]string {
	var l []map[string]any
	if json.Unmarshal(raw, &l) != nil {
		return nil
	}
	var rows []map[string]string
	for _, m := range l {
		rows = append(rows, jsonFields(m))
	}
	return rows
}

// storcliControllers reads /cALL show all: each controller, its arrays and its disks in short.
func (o *raid) storcliControllers(answers []storcliAnswer) bool {
	for _, a := range answers {
		data := a.object()
		name := "c" + a.Status.Controller.String()
		// The controllers without RAID answer with the same names at the top level.
		flat := fields(a.Data)
		basics, version, status, hw := fields(data["Basics"]), fields(data["Version"]), fields(data["Status"]), fields(data["HwCfg"])
		first := func(vs ...string) string {
			for _, v := range vs {
				if v = strings.TrimSpace(v); v != "" {
					return v
				}
			}
			return ""
		}
		c := row{"name": name, "health": storcliHealth(status["Controller Status"]), "battery": "",
			"model": first(basics["Model"], flat["Product Name"]), "serial": first(basics["Serial Number"], flat["Serial Number"]),
			"firmware": first(version["Firmware Package Build"], flat["FW Package Build"], version["Firmware Version"], flat["FW Version"]),
			"pci_slot": storcliSlot(first(basics["PCI Address"], flat["PCI Address"])), "temperature_c": atoi(hw["ROC temperature(Degree Celsius)"])}
		for _, k := range []string{"Cachevault_Info", "BBU_Info"} {
			for _, b := range fieldRows(data[k]) {
				c["battery"] = batteryState(b["State"])
			}
		}
		o.controllers = append(o.controllers, c)
		for _, v := range fieldRows(data["VD LIST"]) {
			o.storcliArray(name, v)
		}
		for _, p := range fieldRows(data["PD LIST"]) {
			o.storcliDisk(name, p)
		}
	}
	return len(answers) > 0
}

// storcliHealth is the controller's word for itself.
func storcliHealth(s string) string {
	switch s {
	case "Critical", "Failed":
		return "critical"
	case "Needs Attention", "Degraded", "Non-Critical", "Partially Degraded":
		return "warning"
	case "", "Unknown":
		return ""
	}
	return "ok"
}

// batteryState is the state of what keeps a write cache, as both families of tools put it.
func batteryState(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.HasPrefix(s, "opt"), s == "ok":
		return "ok"
	case strings.HasPrefix(s, "fail"), s == "fld":
		return "failed"
	case strings.HasPrefix(s, "d"):
		// Dgd, Degraded.
		return "degraded"
	case strings.Contains(s, "charg"), strings.HasPrefix(s, "learn"):
		return "charging"
	}
	return ""
}

// storcliSlot writes "00:02:00:00" (domain, bus, device, function) as lspci does: 0000:02:00.0.
func storcliSlot(s string) string {
	p := strings.Split(strings.ToLower(s), ":")
	if len(p) != 4 || len(p[0]) > 4 {
		return ""
	}
	return strings.Repeat("0", 4-len(p[0])) + p[0] + ":" + p[1] + ":" + p[2] + "." + strings.TrimLeft(p[3][:max(len(p[3])-1, 0)], "0") + p[3][max(len(p[3])-1, 0):]
}

// storcliStates are the tool's short words for an array's state, with ours.
var storcliStates = map[string]string{
	"optl": "ok", "optimal": "ok", "pdgd": "degraded", "partially degraded": "degraded", "dgrd": "degraded", "degraded": "degraded",
	"ofln": "failed", "offln": "failed", "offline": "failed", "failed": "failed", "rec": "rebuilding", "recovery": "rebuilding",
}

// storcliArray reads a row of a list of arrays. "DG/VD" is the group of disks and the array's number.
func (o *raid) storcliArray(controller string, v map[string]string) row {
	group, id, ok := strings.Cut(v["DG/VD"], "/")
	if !ok || !isInt(id) {
		return nil
	}
	a := o.addArray(controller + "/v" + id)
	state := strings.ToLower(v["State"])
	if s, known := storcliStates[state]; known {
		state = s
	}
	a["state"], a["level"], a["label"], a["size_bytes"] = state, strings.ToLower(v["TYPE"]), v["Name"], binarySize(v["Size"])
	// Several arrays may share a group of disks; the first stands for them.
	if o.array[controller+"/dg"+group] == nil {
		o.array[controller+"/dg"+group] = a
	}
	return a
}

// storcliPlaces are the tool's short words for what a disk does, with ours.
var storcliPlaces = map[string]string{
	"onln": "online", "ugood": "unused", "ubad": "failed", "ugunsp": "unused", "offln": "offline", "rbld": "rebuilding", "failed": "failed",
	"ghs": "spare", "dhs": "spare", "jbod": "jbod", "cpybck": "copying", "msng": "missing", "ubunsp": "failed", "ugshld": "unused",
}

// storcliDisk reads a row of a list of disks. "EID:Slt" is the enclosure and the slot in it.
func (o *raid) storcliDisk(controller string, p map[string]string) row {
	enclosure, slot, ok := strings.Cut(p["EID:Slt"], ":")
	enclosure, slot = strings.TrimSpace(enclosure), strings.TrimSpace(slot)
	if !ok || !isInt(slot) {
		return nil
	}
	name := controller + "/" + slot
	if enclosure != "" {
		name = controller + "/" + enclosure + ":" + slot
	}
	d := o.addDisk(name)
	state := strings.ToLower(p["State"])
	if s, known := storcliPlaces[state]; known {
		state = s
	}
	d["state"], d["model"], d["size_bytes"] = state, strings.TrimSpace(p["Model"]), binarySize(p["Size"])
	d["media"], d["protocol"] = strings.ToLower(p["Med"]), p["Intf"]
	if state == "failed" || state == "offline" || state == "missing" {
		d["health"] = "critical"
	}
	if a := o.array[controller+"/dg"+p["DG"]]; a != nil {
		d["array"] = a["name"]
	}
	return d
}

// reStorcliArray is a heading of /cALL/vALL show all that says which array follows.
var reStorcliArray = regexp.MustCompile(`^/c\d+/v(\d+)$`)

// storcliArrays reads /cALL/vALL show all, for what the short list leaves out: the disks of each and
// the name the operating system has for it.
func (o *raid) storcliArrays(answers []storcliAnswer) {
	for _, a := range answers {
		data := a.object()
		for k := range data {
			m := reStorcliArray.FindStringSubmatch(k)
			if m == nil {
				continue
			}
			d := o.array["c"+a.Status.Controller.String()+"/v"+m[1]]
			if d == nil {
				continue
			}
			d["disks"] = int64(len(fieldRows(data["PDs for VD "+m[1]])))
			d["device"] = strings.TrimPrefix(fields(data["VD"+m[1]+" Properties"])["OS Drive Name"], "/dev/")
		}
	}
}

// reStorcliDisk is a heading of show all about disks: "Drive /c0/e252/s1", without e of a disk in
// no enclosure.
var reStorcliDisk = regexp.MustCompile(`^Drive (/c\d+(?:/e\d+)?/s\d+)$`)

// storcliDisks reads the details of each disk: which one it is, and what it counted.
func (o *raid) storcliDisks(answers []storcliAnswer) {
	for _, a := range answers {
		data := a.object()
		for k, v := range data {
			m := reStorcliDisk.FindStringSubmatch(k)
			if m == nil {
				continue
			}
			rows := fieldRows(v)
			if len(rows) != 1 {
				continue
			}
			d := o.storcliDisk("c"+a.Status.Controller.String(), rows[0])
			if d == nil {
				continue
			}
			var more map[string]json.RawMessage
			_ = json.Unmarshal(data[k+" - Detailed Information"], &more)
			state, about := fields(more[k+" State"]), fields(more[k+" Device attributes"])
			d["serial"], d["media_errors"] = strings.TrimSpace(about["SN"]), atoi(state["Media Error Count"])
			// " 21C (69.80 F)"
			t, _, _ := strings.Cut(strings.TrimSpace(state["Drive Temperature"]), "C")
			d["temperature_c"] = atoi(t)
			if d["health"] == "ok" && (atoi(state["Predictive Failure Count"]) > 0 || state["S.M.A.R.T alert flagged by drive"] == "Yes") {
				// The disk says of itself that it will fail.
				d["health"] = "warning"
			}
		}
	}
}

// reStorcliDrive is a disk as a progress names it.
var reStorcliDrive = regexp.MustCompile(`^/c(\d+)(?:/e(\d+))?/s(\d+)$`)

// storcliRebuild reads how far each rebuild is. An array's is that of its slowest disk.
func (o *raid) storcliRebuild(answers []storcliAnswer) {
	for _, a := range answers {
		for _, p := range fieldRows(a.Data) {
			m := reStorcliDrive.FindStringSubmatch(p["Drive-ID"])
			if m == nil || !isNum(p["Progress%"]) {
				continue
			}
			name := "c" + m[1] + "/" + m[3]
			if m[2] != "" {
				name = "c" + m[1] + "/" + m[2] + ":" + m[3]
			}
			d := o.disk[name]
			if d == nil {
				continue
			}
			if v := o.array[d["array"].(string)]; v != nil {
				if had := v["rebuild_percent"].(float64); had == 0 || atof(p["Progress%"]) < had {
					v["rebuild_percent"] = atof(p["Progress%"])
				}
			}
		}
	}
}

// sizes of the tools: "893.750 GB", "1.745 TB".
var reSize = regexp.MustCompile(`^([0-9.]+)\s*([KMGTP]?)B$`)

// sized reads a size with the given number of units in the next.
func sized(s string, step float64) int64 {
	m := reSize.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	v := atof(m[1])
	// The letter's place is how many steps it is, and no letter is found at the start: none.
	for range strings.Index(" KMGTP", m[2]) {
		v *= step
	}
	return int64(v)
}

// binarySize reads a size whose GB is 1024 MB, as StorCLI's are, and SSACLI's of arrays.
func binarySize(s string) int64 { return sized(s, 1024) }

// SSACLI

var (
	// "HPE Smart Array P816i-a SR Gen10 in Slot 0 (Embedded)", "Smart HBA H240 in Slot 1b".
	reSmartArray = regexp.MustCompile(`^(\S.*?) in Slot (\S+)`)
	// The lines that begin a part, at whatever depth: an array's group of disks, a logical drive, a
	// disk.
	reSmartGroup = regexp.MustCompile(`(?i)^\s+(array:? [a-z]+|unassigned(?: drives)?|hba drives)\s*$`)
	reSmartLD    = regexp.MustCompile(`^\s+Logical Drive: (\d+)\s*$`)
	reSmartPD    = regexp.MustCompile(`^\s+physicaldrive (\S+)\s*$`)
	reSmartKV    = regexp.MustCompile(`^(\s+)([A-Za-z].*?)\s*: (.*?)\s*$`)
	// Parts that are not kept.
	reSmartOther = regexp.MustCompile(`^\s+(Port Name: |SEP |Expander |Enclosure |.* Drive Cage at Port)`)
	// "Recovering, 23% complete"
	rePercent = regexp.MustCompile(`([0-9.]+)%`)
)

// ssacli reads "ctrl all show config detail": attributes by depth, with a line that begins each
// controller, group of disks, logical drive and disk. False when there is no controller in it.
func (o *raid) ssacli(out []string) bool {
	var controller row
	slot := ""
	// take is what an attribute that follows is for; nil for parts that are not kept (ports, cages,
	// the group itself). depth is that of the part's first attribute: a part of a part (a sensor, a
	// partition) is deeper and has attributes of the same names.
	var take func(k, v string)
	depth := 0
	begin := func(f func(k, v string)) { take, depth = f, 0 }
	// The logical drives of the group of disks being read. Its disks come after them.
	var drives []row
	for _, line := range out {
		if m := reSmartArray.FindStringSubmatch(line); m != nil {
			slot, drives = "slot"+strings.ToLower(m[2]), nil
			c := row{"name": slot, "health": "", "battery": "", "model": m[1], "serial": "", "firmware": "", "pci_slot": "", "temperature_c": int64(0)}
			controller, o.controllers = c, append(o.controllers, c)
			begin(func(k, v string) { ssacliController(c, k, v) })
			continue
		}
		if controller == nil {
			continue
		}
		if reSmartGroup.MatchString(line) {
			drives = nil
			begin(nil)
			continue
		}
		if m := reSmartLD.FindStringSubmatch(line); m != nil {
			a := o.addArray(slot + "/ld" + m[1])
			drives = append(drives, a)
			begin(func(k, v string) { ssacliArray(a, k, v) })
			continue
		}
		if m := reSmartPD.FindStringSubmatch(line); m != nil {
			d, over := o.addDisk(slot+"/"+m[1]), drives
			if len(over) > 0 {
				d["array"] = over[0]["name"]
			}
			begin(func(k, v string) {
				ssacliDisk(d, k, v)
				if k == "Drive Type" && v == "Data Drive" {
					for _, a := range over {
						a["disks"] = a["disks"].(int64) + 1
					}
				}
			})
			continue
		}
		if reSmartOther.MatchString(line) {
			begin(nil)
			continue
		}
		m := reSmartKV.FindStringSubmatch(line)
		if m == nil || take == nil {
			continue
		}
		if depth == 0 {
			depth = len(m[1])
		}
		if len(m[1]) == depth {
			take(m[2], m[3])
		}
	}
	return controller != nil
}

// ssacliController takes one attribute of a controller.
func ssacliController(c row, k, v string) {
	switch k {
	case "Serial Number":
		c["serial"] = v
	case "Firmware Version":
		c["firmware"] = v
	case "Controller Status":
		c["health"] = "critical"
		if v == "OK" {
			c["health"] = "ok"
		}
	case "Battery/Capacitor Status":
		c["battery"] = batteryState(v)
	case "Controller Temperature (C)":
		c["temperature_c"] = atoi(v)
	case "PCI Address (Domain:Bus:Device.Function)":
		c["pci_slot"] = strings.ToLower(v)
	}
}

// ssacliArray takes one attribute of a logical drive.
func ssacliArray(a row, k, v string) {
	switch k {
	case "Size":
		a["size_bytes"] = binarySize(v)
	case "Fault Tolerance":
		// "1", "1+0", "6 (ADG)", "RAID 5" on the oldest.
		a["level"] = "raid" + strings.ToLower(strings.ReplaceAll(strings.TrimSpace(strings.TrimPrefix(v, "RAID")), "+", ""))
	case "Status":
		a["state"] = ssacliState(v)
		if m := rePercent.FindStringSubmatch(v); m != nil && a["state"] == "rebuilding" {
			a["rebuild_percent"] = atof(m[1])
		}
	case "Disk Name":
		a["device"] = strings.TrimPrefix(v, "/dev/")
	case "Logical Drive Label":
		a["label"] = v
	}
}

// ssacliState is a logical drive's status in our words. Growing an array or changing its level is
// work on a whole one, and no fault.
func ssacliState(v string) string {
	switch l := strings.ToLower(v); {
	case l == "ok", strings.Contains(l, "expan"), strings.Contains(l, "transform"), strings.Contains(l, "erase"):
		return "ok"
	case strings.HasPrefix(l, "recovering"), strings.HasPrefix(l, "rebuilding"):
		return "rebuilding"
	case strings.Contains(l, "interim recovery"), strings.Contains(l, "ready for rebuild"), strings.Contains(l, "ready for recovery"), strings.Contains(l, "waiting for rebuild"):
		return "degraded"
	case strings.HasPrefix(l, "failed"), strings.Contains(l, "not properly connected"), strings.Contains(l, "wrong physical drive"):
		return "failed"
	default:
		return l
	}
}

// ssacliDisk takes one attribute of a disk.
func ssacliDisk(d row, k, v string) {
	switch k {
	case "Status":
		switch l := strings.ToLower(v); {
		case strings.HasPrefix(l, "fail"):
			d["health"], d["state"] = "critical", "failed"
		case strings.HasPrefix(l, "predictive fail"):
			d["health"] = "warning"
		case strings.HasPrefix(l, "rebuild"):
			d["state"] = "rebuilding"
		}
	case "Drive Type":
		// The status comes first, and says more where it is not OK.
		if d["state"] != "" {
			return
		}
		switch v {
		case "Data Drive", "Boot Drive":
			d["state"] = "online"
		case "Spare Drive":
			d["state"] = "spare"
		case "Unassigned Drive":
			d["state"] = "unused"
		default:
			if strings.HasPrefix(v, "HBA") {
				d["state"] = "jbod"
			}
		}
	case "Interface Type":
		// "Solid State SATA", "SAS", "Solid State NVMe".
		rest, solid := strings.CutPrefix(v, "Solid State ")
		d["protocol"], d["media"] = rest, "hdd"
		if solid || strings.Contains(rest, "NVMe") {
			d["media"] = "ssd"
		}
	case "Size":
		// Of a disk in thousands, as its label says it.
		d["size_bytes"] = sized(v, 1000)
	case "Serial Number":
		d["serial"] = v
	case "Model":
		// "ATA     MTFDDAK960TCB", "HPE     MB16000JYEVC": the interface or the maker in eight
		// places, then the model.
		d["model"] = strings.TrimSpace(strings.TrimPrefix(strings.Join(strings.Fields(v), " "), "ATA "))
	case "Current Temperature (C)":
		d["temperature_c"] = atoi(v)
	}
}
