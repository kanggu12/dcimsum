package main

// The command of a device's page: its record, where the record and what was seen differ, and the
// facts collection saw.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// fact is one thing collection saw on a device.
type fact struct {
	Key        string          `json:"key"`
	Value      json.RawMessage `json:"value"`
	Source     string          `json:"source"`
	ObservedAt string          `json:"observed_at"`
}

// factKind is what the catalog says of a fact: its unit, and the columns of one that is a table.
type factKind struct {
	Key     string `json:"key"`
	Unit    string `json:"unit"`
	Columns []struct {
		Key  string `json:"key"`
		Unit string `json:"unit"`
	} `json:"columns"`
}

// factText writes a fact's value on one line. A table is told by how many rows it has.
func factText(raw json.RawMessage, unit string) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case float64:
		return withUnit(x, unit)
	case []any:
		if len(x) > 0 {
			if _, isRow := x[0].(map[string]any); isRow {
				return count(int64(len(x)), "row")
			}
		}
		words := make([]string, len(x))
		for i, w := range x {
			b, _ := json.Marshal(w)
			words[i] = factText(b, unit)
		}
		return strings.Join(words, ", ")
	}
	return string(raw)
}

// withUnit writes a number in the unit the catalog gives it, bytes in the largest that fits.
func withUnit(n float64, unit string) string {
	plain := strconv.FormatFloat(n, 'f', -1, 64)
	switch unit {
	case "":
		return plain
	case "bytes":
		names := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
		i := 0
		for n >= 1024 && i < len(names)-1 {
			n, i = n/1024, i+1
		}
		// One figure after the point, and none after a whole number.
		return strings.TrimSuffix(strconv.FormatFloat(n, 'f', 1, 64), ".0") + " " + names[i]
	case "percent":
		return plain + "%"
	}
	short := map[string]string{"mhz": "MHz", "mbps": "Mbps", "seconds": "s", "celsius": "C", "watts": "W", "volts": "V", "amps": "A"}
	if s := short[unit]; s != "" {
		unit = s
	}
	return plain + " " + unit
}

// deviceCmd shows one device: the record, the differences and the facts.
func deviceCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("device", stdout, stderr)
	only := l.String("fact", "", "only the facts whose name starts with this, as memory or storage.disks; a table named in full has its rows printed")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("give the name of one device")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	id, err := findDevice(c, names[0])
	if err != nil {
		return err
	}
	path := "/devices/" + strconv.FormatInt(id, 10)
	var record, seen json.RawMessage
	if _, err := c.do(http.MethodGet, path, nil, &record); err != nil {
		return err
	}
	if _, err := c.do(http.MethodGet, path+"/facts", nil, &seen); err != nil {
		return err
	}
	var d struct {
		Name         string   `json:"name"`
		Kind         string   `json:"kind"`
		Status       string   `json:"status"`
		RoleName     string   `json:"role_name"`
		RoomName     string   `json:"room_name"`
		RackName     string   `json:"rack_name"`
		Position     *int64   `json:"position_u"`
		HeightU      int64    `json:"height_u"`
		Face         string   `json:"face"`
		HostIP       string   `json:"host_ip"`
		SSHPort      int64    `json:"ssh_port"`
		Via          string   `json:"access_path_name"`
		BMC          string   `json:"bmc_address"`
		BMCVia       string   `json:"bmc_access_path_name"`
		SNMP         bool     `json:"snmp_enabled"`
		SNMPAddress  string   `json:"snmp_address"`
		Hostname     string   `json:"recorded_hostname"`
		Manufacturer string   `json:"recorded_manufacturer"`
		Model        string   `json:"recorded_model"`
		WeightKG     *float64 `json:"weight_kg"`
		Serial       string   `json:"recorded_serial"`
		AssetTag     string   `json:"asset_tag"`
		Tags         []string `json:"tags"`
		Description  string   `json:"description"`
		// How long it is looked after (life.go).
		lifeOfDevice
		Nodes []struct {
			Cluster string `json:"cluster"`
			clusterNode
			Node string `json:"node"`
		} `json:"nodes"`
		// Its custom fields (fields.go).
		Fields model.FieldValues `json:"fields"`
	}
	if err := json.Unmarshal(record, &d); err != nil {
		return err
	}
	var f struct {
		Facts []fact `json:"facts"`
		Drift []struct {
			Kind     string `json:"kind"`
			Field    string `json:"field"`
			Recorded string `json:"recorded"`
			Observed string `json:"observed"`
		} `json:"drift"`
	}
	if err := json.Unmarshal(seen, &f); err != nil {
		return err
	}
	if *only != "" {
		f.Facts = slices.DeleteFunc(f.Facts, func(x fact) bool { return !strings.HasPrefix(x.Key, *only) })
	}
	if *l.asJSON {
		if *only != "" {
			return l.json(f.Facts)
		}
		return l.json(map[string]json.RawMessage{"device": record, "seen": seen})
	}
	var all page
	if _, err := c.do(http.MethodGet, "/facts", nil, &all); err != nil {
		return err
	}
	catalog, err := readAs[factKind](all.Items)
	if err != nil {
		return err
	}
	kinds := map[string]factKind{}
	for _, k := range catalog {
		kinds[k.Key] = k
	}
	if *only == "" {
		via := func(address, through string) string {
			if address != "" && through != "" {
				return address + " through " + through
			}
			return address
		}
		where := place(d.RoomName, d.RackName, d.Position)
		if d.Position != nil {
			where += fmt.Sprintf(" (%dU, %s)", d.HeightU, d.Face)
		}
		if d.HostIP != "" && d.SSHPort != 0 && d.SSHPort != 22 {
			d.HostIP += ":" + strconv.FormatInt(d.SSHPort, 10)
		}
		snmp := ""
		if d.SNMP {
			if snmp = d.SNMPAddress; snmp == "" {
				snmp = "at the host address"
			}
		}
		weight := ""
		if d.WeightKG != nil {
			weight = kg(d.WeightKG) + " kg"
		}
		rows := [][]string{}
		for _, r := range [][]string{
			{"name", d.Name}, {"kind", d.Kind}, {"status", d.Status}, {"role", d.RoleName}, {"place", where},
			{"host", via(d.HostIP, d.Via)}, {"bmc", via(d.BMC, d.BMCVia)}, {"snmp", snmp}, {"hostname", d.Hostname},
			{"model", strings.TrimSpace(d.Manufacturer + " " + d.Model)}, {"serial", d.Serial}, {"asset tag", d.AssetTag},
			{"weight", weight}, {"tags", strings.Join(d.Tags, ", ")}, {"description", d.Description},
			{"bought", day(d.BoughtOn)}, {"warranty ends", day(d.WarrantyEnds)}, {"support", d.contract()},
			{"model sold until", day(d.EndOfSale)}, {"model supported until", day(d.EndOfSupport)},
		} {
			if r[1] != "" {
				rows = append(rows, r)
			}
		}
		custom, err := c.fieldLines(d.Fields)
		if err != nil {
			return err
		}
		rows = append(rows, custom...)
		if err := l.table([]string{"RECORD", ""}, rows); err != nil {
			return err
		}
		if len(d.Nodes) > 0 {
			rows = rows[:0]
			for _, n := range d.Nodes {
				said := n.State
				if n.Stale {
					// The cluster does not answer, so this is how it was.
					said += " (old)"
				}
				rows = append(rows, []string{n.Cluster, n.Node, said, when(n.Since), n.why()})
			}
			fmt.Fprintln(stdout)
			if err := l.table([]string{"CLUSTER", "NODE", "STATE", "SINCE", "WHY"}, rows); err != nil {
				return err
			}
		}
		if len(f.Drift) > 0 {
			rows = rows[:0]
			for _, x := range f.Drift {
				rows = append(rows, []string{strings.TrimSpace(x.Kind + " " + x.Field), x.Recorded, x.Observed})
			}
			fmt.Fprintln(stdout)
			if err := l.table([]string{"DIFFERS", "RECORD", "SEEN"}, rows); err != nil {
				return err
			}
		}
	}
	if len(f.Facts) == 0 {
		// Said beside the table, as the counts are: a script reads no fact as no line.
		if *only != "" {
			fmt.Fprintf(stderr, "No fact of %s starts with %q.\n", visible(d.Name), *only)
		} else {
			fmt.Fprintf(stderr, "Nothing was collected from %s yet.\n", visible(d.Name))
		}
		return nil
	}
	if *only == "" {
		fmt.Fprintln(stdout)
	}
	if k := kinds[*only]; len(f.Facts) == 1 && len(k.Columns) > 0 {
		return factRows(l, f.Facts[0], k)
	}
	rows := make([][]string, 0, len(f.Facts))
	for _, x := range f.Facts {
		value := factText(x.Value, kinds[x.Key].Unit)
		// Looked for, and there are none: an empty cell read as a value that was not read.
		if string(x.Value) == "[]" {
			value = "none"
		}
		rows = append(rows, []string{x.Key, x.Source, when(x.ObservedAt), value})
	}
	// The value last: a kernel's command line of 250 characters pushed what came after it out of every
	// row's sight.
	if err := l.table([]string{"FACT", "FROM", "SEEN", "VALUE"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "fact", "facts")
	return nil
}

// factRows prints a fact that is a table, with the columns the catalog gives it that are filled.
func factRows(l *look, f fact, k factKind) error {
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(f.Value, &list); err != nil {
		return err
	}
	heads, keys, units := []string{}, []string{}, []string{}
	for _, c := range k.Columns {
		if slices.ContainsFunc(list, func(r map[string]json.RawMessage) bool { return factText(r[c.Key], "") != "" }) {
			heads, keys = append(heads, strings.ToUpper(strings.ReplaceAll(c.Key, "_", " "))), append(keys, c.Key)
			units = append(units, c.Unit)
		}
	}
	rows := make([][]string, 0, len(list))
	for _, r := range list {
		cells := make([]string, len(keys))
		for i, key := range keys {
			cells[i] = factText(r[key], units[i])
		}
		rows = append(rows, cells)
	}
	if err := l.table(heads, rows); err != nil {
		return err
	}
	l.counted(len(rows), "row", "rows")
	return nil
}
