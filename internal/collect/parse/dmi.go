package parse

import (
	"regexp"
	"strconv"
	"strings"
)

// placeholders are what firmware puts in a field it was never given. They are not values: a
// page that showed "To Be Filled By O.E.M." as a serial number, and a drift check that compared
// it, would be worse than a blank.
var placeholders = map[string]bool{
	"":                                     true,
	"to be filled by o.e.m.":               true,
	"to be filled by oem":                  true,
	"not specified":                        true,
	"not available":                        true,
	"not applicable":                       true,
	"not present":                          true,
	"not settable":                         true,
	"default string":                       true,
	"none":                                 true,
	"n/a":                                  true,
	"na":                                   true,
	"unknown":                              true,
	"system serial number":                 true,
	"system product name":                  true,
	"system manufacturer":                  true,
	"system version":                       true,
	"chassis serial number":                true,
	"base board serial number":             true,
	"0123456789":                           true,
	"123456789":                            true,
	"0":                                    true,
	"00000000":                             true,
	"ffffffff":                             true,
	"03000200-0400-0500-0006-000700080009": true,
}

// clean is a firmware value, or empty for a placeholder.
func clean(v string) string {
	v = strings.TrimSpace(v)
	if placeholders[strings.ToLower(v)] {
		return ""
	}
	return v
}

// chassisTypes are the SMBIOS chassis types by number, as /sys/class/dmi/id/chassis_type gives
// them (dmidecode prints the name itself).
var chassisTypes = map[string]string{
	"1": "Other", "2": "Unknown", "3": "Desktop", "4": "Low Profile Desktop", "5": "Pizza Box",
	"6": "Mini Tower", "7": "Tower", "8": "Portable", "9": "Laptop", "10": "Notebook", "11": "Hand Held",
	"12": "Docking Station", "13": "All In One", "14": "Sub Notebook", "15": "Space-saving",
	"16": "Lunch Box", "17": "Main Server Chassis", "18": "Expansion Chassis", "19": "Sub Chassis",
	"20": "Bus Expansion Chassis", "21": "Peripheral Chassis", "22": "RAID Chassis",
	"23": "Rack Mount Chassis", "24": "Sealed-case PC", "25": "Multi-system", "26": "CompactPCI",
	"27": "AdvancedTCA", "28": "Blade", "29": "Blade Enclosure", "30": "Tablet", "31": "Convertible",
	"32": "Detachable", "33": "IoT Gateway", "34": "Embedded PC", "35": "Mini PC", "36": "Stick PC",
}

// The facts of the firmware tables: those the kernel shows every user, and those only root reads.
var (
	dmiUserKeys = []string{
		"system.manufacturer", "system.product", "system.version", "system.sku", "system.family",
		"baseboard.manufacturer", "baseboard.product", "baseboard.version",
		"chassis.type", "chassis.manufacturer", "chassis.asset_tag",
		"bios.vendor", "bios.version", "bios.date",
	}
	dmiRootKeys = []string{"system.serial", "system.uuid", "baseboard.serial", "chassis.serial"}
	// What only dmidecode gives.
	dmidecodeKeys = []string{
		"cpu.packages", "memory.dimms", "memory.installed_bytes", "memory.max_bytes",
		"memory.slots_total", "memory.slots_used",
	}
)

// sysfsDMI maps the files of /sys/class/dmi/id to facts.
var sysfsDMI = map[string]string{
	"sys_vendor": "system.manufacturer", "product_name": "system.product", "product_version": "system.version",
	"product_serial": "system.serial", "product_uuid": "system.uuid", "product_sku": "system.sku",
	"product_family": "system.family", "board_vendor": "baseboard.manufacturer", "board_name": "baseboard.product",
	"board_version": "baseboard.version", "board_serial": "baseboard.serial", "chassis_vendor": "chassis.manufacturer",
	"chassis_serial": "chassis.serial", "chassis_asset_tag": "chassis.asset_tag", "bios_vendor": "bios.vendor",
	"bios_version": "bios.version", "bios_date": "bios.date",
}

// parseDMI reads the firmware's tables: dmidecode as root, which has everything, and the
// kernel's copy in sysfs, which every user may read but without serial numbers.
func parseDMI(r *run) {
	// sysfs first; dmidecode below replaces what it also says.
	if s, found := r.out.Get("dmi-id"); found {
		// grep exits 2 when some files were not readable: what it printed is still good.
		for _, line := range lines(s.Out) {
			file, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			if file == "chassis_type" {
				r.set("chassis.type", chassisTypes[strings.TrimSpace(v)])
				continue
			}
			if key, ok := sysfsDMI[file]; ok {
				if key == "system.uuid" {
					v = strings.ToUpper(strings.TrimSpace(v))
				}
				r.set(key, clean(v))
			}
		}
	}
	if s, ok := r.ok("dmidecode"); ok {
		recs := dmiRecords(s.Out)
		if len(recs) > 0 {
			dmiSystem(r, recs)
			dmiProcessors(r, recs)
			dmiMemory(r, recs)
		}
	}
	// What is still not known: firmware fields that are blank on this machine are not shown
	// by sysfs either, so when dmidecode ran they simply are not there.
	reason, partial := r.why("dmidecode")
	r.miss(reason, partial, dmidecodeKeys...)
	r.miss(reason, partial, dmiRootKeys...)
	if _, ok := r.ok("dmidecode"); ok {
		reason, partial = Unsupported, false
	} else if reason == NeedsRoot || reason == NotInstalled {
		// Without dmidecode the fields every user may read are missing only when sysfs had
		// none (a machine without firmware tables, like most containers and ARM boards).
		reason, partial = Unsupported, false
	}
	r.miss(reason, partial, dmiUserKeys...)
}

// dmiRecord is one structure as dmidecode prints it.
type dmiRecord struct {
	typ    int
	fields map[string]string
}

// Lines of dmidecode's output. A field is one tab, a name, a colon; its list items are two
// tabs. Names are matched whole: "Volatile Size" is not "Size".
var (
	reDMIHandle = regexp.MustCompile(`^Handle 0x[0-9A-Fa-f]+, DMI type (\d+), \d+ bytes$`)
	reDMIField  = regexp.MustCompile(`^\t([^\t:][^:]*):(?: (.*))?$`)
)

// dmiRecords cuts dmidecode's output into records.
func dmiRecords(out []byte) []dmiRecord {
	var recs []dmiRecord
	var cur *dmiRecord
	for _, line := range lines(out) {
		if m := reDMIHandle.FindStringSubmatch(line); m != nil {
			t, _ := strconv.Atoi(m[1])
			recs = append(recs, dmiRecord{typ: t, fields: map[string]string{}})
			cur = &recs[len(recs)-1]
			continue
		}
		if cur == nil {
			continue
		}
		if m := reDMIField.FindStringSubmatch(line); m != nil {
			if _, dup := cur.fields[m[1]]; !dup {
				cur.fields[m[1]] = strings.TrimSpace(m[2])
			}
		}
	}
	return recs
}

// byType is the records of one type.
func byType(recs []dmiRecord, t int) []dmiRecord {
	var out []dmiRecord
	for _, r := range recs {
		if r.typ == t {
			out = append(out, r)
		}
	}
	return out
}

// dmiSystem reads types 0 to 3. dmidecode 3.6 calls type 0 "Platform Firmware" instead of
// "BIOS", so records are found by their type number, never by their title.
func dmiSystem(r *run, recs []dmiRecord) {
	if b := byType(recs, 0); len(b) > 0 {
		r.set("bios.vendor", clean(b[0].fields["Vendor"]))
		r.set("bios.version", clean(b[0].fields["Version"]))
		r.set("bios.date", clean(b[0].fields["Release Date"]))
	}
	if s := byType(recs, 1); len(s) > 0 {
		f := s[0].fields
		r.set("system.manufacturer", clean(f["Manufacturer"]))
		r.set("system.product", clean(f["Product Name"]))
		r.set("system.version", clean(f["Version"]))
		r.set("system.serial", clean(f["Serial Number"]))
		r.set("system.uuid", strings.ToUpper(clean(f["UUID"])))
		r.set("system.sku", clean(f["SKU Number"]))
		r.set("system.family", clean(f["Family"]))
	}
	// A blade or a chassis with several boards lists more than one; the motherboard is the
	// machine's own.
	boards := byType(recs, 2)
	for i, b := range boards {
		if b.fields["Type"] == "Motherboard" || i == len(boards)-1 {
			r.set("baseboard.manufacturer", clean(b.fields["Manufacturer"]))
			r.set("baseboard.product", clean(b.fields["Product Name"]))
			r.set("baseboard.version", clean(b.fields["Version"]))
			r.set("baseboard.serial", clean(b.fields["Serial Number"]))
			break
		}
	}
	if c := byType(recs, 3); len(c) > 0 {
		f := c[0].fields
		r.set("chassis.manufacturer", clean(f["Manufacturer"]))
		r.set("chassis.type", clean(f["Type"]))
		r.set("chassis.serial", clean(f["Serial Number"]))
		r.set("chassis.asset_tag", clean(f["Asset Tag"]))
	}
}

// reNumUnit is "2750 MHz", "4800 MT/s", "64 GiB", "16384 MB".
var reNumUnit = regexp.MustCompile(`^(\d+(?:\.\d+)?) ?([A-Za-z/]+)?$`)

// speed reads a speed in MHz or MT/s, 0 when unknown.
func speed(v string) int64 {
	m := reNumUnit.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return 0
	}
	return int64(atof(m[1]))
}

// size reads a size as dmidecode prints it. dmidecode has always counted in powers of 1024 and
// since 3.5 says so (GiB instead of GB); both are read the same.
func size(v string) int64 {
	m := reNumUnit.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return 0
	}
	n := atof(m[1])
	switch strings.ToUpper(strings.TrimSuffix(m[2], "iB")) {
	case "BYTES", "B":
	case "K", "KB":
		n *= 1 << 10
	case "M", "MB":
		n *= 1 << 20
	case "G", "GB":
		n *= 1 << 30
	case "T", "TB":
		n *= 1 << 40
	case "P", "PB":
		n *= 1 << 50
	default:
		return 0
	}
	return int64(n)
}

// dmiProcessors reads type 4, one row per socket, empty ones too.
func dmiProcessors(r *run, recs []dmiRecord) {
	var rows table
	seen := map[string]int{}
	for _, p := range byType(recs, 4) {
		f := p.fields
		rows = append(rows, row{
			"socket":        uniq(seen, f["Socket Designation"]),
			"manufacturer":  clean(f["Manufacturer"]),
			"model":         clean(f["Version"]),
			"cores":         atoi(f["Core Count"]),
			"threads":       atoi(f["Thread Count"]),
			"speed_mhz":     speed(f["Current Speed"]),
			"max_speed_mhz": speed(f["Max Speed"]),
			"status":        f["Status"],
		})
	}
	if rows != nil {
		r.set("cpu.packages", []any(rows))
	}
}

// dmiMemory reads types 16 (arrays) and 17 (slots).
func dmiMemory(r *run, recs []dmiRecord) {
	arrays := byType(recs, 16)
	slots := byType(recs, 17)
	if len(arrays) == 0 && len(slots) == 0 {
		return
	}
	var maxBytes int64
	for _, a := range arrays {
		maxBytes += size(a.fields["Maximum Capacity"])
	}
	if maxBytes > 0 {
		r.set("memory.max_bytes", maxBytes)
	}
	// The slot's name is its locator, or bank and locator when locators repeat (boards that
	// name a slot "DIMM 0" on every channel).
	count := map[string]int{}
	for _, s := range slots {
		count[s.fields["Locator"]]++
	}
	var rows table
	var installed, used int64
	seen := map[string]int{}
	for _, s := range slots {
		f := s.fields
		loc, bank := f["Locator"], clean(f["Bank Locator"])
		slot := loc
		if count[loc] > 1 && bank != "" {
			slot = bank + " / " + loc
		}
		// Only the line that is exactly "Size": DDR5 modules also print "Volatile Size",
		// "Non-Volatile Size", "Cache Size" and "Logical Size", the last often "None".
		sz := size(f["Size"])
		if sz > 0 {
			installed += sz
			used++
		}
		rank := f["Rank"]
		rows = append(rows, row{
			"slot":                 uniq(seen, slot),
			"locator":              loc,
			"bank":                 bank,
			"size_bytes":           sz,
			"type":                 clean(f["Type"]),
			"type_detail":          clean(f["Type Detail"]),
			"form_factor":          clean(f["Form Factor"]),
			"speed_mts":            speed(f["Speed"]),
			"configured_speed_mts": speed(firstNonEmpty(f["Configured Memory Speed"], f["Configured Clock Speed"])),
			"manufacturer":         clean(f["Manufacturer"]),
			"part_number":          clean(f["Part Number"]),
			"serial":               clean(f["Serial Number"]),
			"rank":                 atoi(rank),
		})
	}
	if rows == nil {
		rows = table{}
	}
	r.set("memory.dimms", []any(rows))
	r.set("memory.slots_total", int64(len(slots)))
	r.set("memory.slots_used", used)
	r.set("memory.installed_bytes", installed)
}

// firstNonEmpty is the first value that is not empty.
func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}
