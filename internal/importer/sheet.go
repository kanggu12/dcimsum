package importer

import (
	"archive/zip"
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A list of devices as a spreadsheet: one row each, the record under the names ReadTable takes
// back, then what collection saw.

// deviceColumn is a column of that sheet. get gives text, an int64 or a float64, or nil for an
// empty cell; place is where the device's rack is.
type deviceColumn struct {
	name string
	// width is the column's width in a workbook, in characters.
	width int
	get   func(d *model.Device, site string) any
}

func textOf(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func timeOf(t *model.Millis) any {
	if t == nil {
		return nil
	}
	// A sheet has no time zone, so the zone is in the text.
	return time.UnixMilli(int64(*t)).UTC().Format(time.RFC3339)
}

func floatOf(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

var deviceColumns = []deviceColumn{
	{"name", 22, func(d *model.Device, _ string) any { return d.Name }},
	{"kind", 12, func(d *model.Device, _ string) any { return d.Kind }},
	{"role", 14, func(d *model.Device, _ string) any { return d.RoleName }},
	// Its own or its rack's: an import leaves the one of the rack where it is.
	{"team", 14, func(d *model.Device, _ string) any {
		if d.Team == nil {
			return nil
		}
		return d.Team.Name
	}},
	{"status", 14, func(d *model.Device, _ string) any { return d.Status }},
	{"site", 14, func(_ *model.Device, site string) any { return site }},
	{"room", 14, func(d *model.Device, _ string) any { return d.RoomName }},
	{"rack", 10, func(d *model.Device, _ string) any { return d.RackName }},
	{"position_u", 10, func(d *model.Device, _ string) any {
		if d.PositionU == nil {
			return nil
		}
		return *d.PositionU
	}},
	{"height_u", 9, func(d *model.Device, _ string) any { return d.HeightU }},
	{"face", 8, func(d *model.Device, _ string) any { return d.Face }},
	// Only of one that stands along the rack, and where somebody has said: the name says it else.
	{"stand_side", 11, func(d *model.Device, _ string) any {
		if d.HeightU != 0 || d.StandSide == "auto" {
			return nil
		}
		return d.StandSide
	}},
	// Of those side by side, 2 of 4: a spreadsheet would make a date of 2/4.
	{"bay", 9, func(d *model.Device, _ string) any {
		if d.Bays <= 1 {
			return "full"
		}
		return fmt.Sprintf("%d of %d", d.Bay, d.Bays)
	}},
	{"weight_kg", 10, func(d *model.Device, _ string) any { return floatOf(d.WeightKG) }},
	// How many pairs of front and rear ports a patch panel has; nothing for every other device.
	{"power_inlets", 12, func(d *model.Device, _ string) any { return intOf(d.PowerInlets) }},
	{"panel_ports", 11, func(d *model.Device, _ string) any {
		if d.PanelPorts == nil {
			return nil
		}
		return *d.PanelPorts
	}},
	{"host_ip", 18, func(d *model.Device, _ string) any { return textOf(d.HostIP) }},
	{"bmc_address", 18, func(d *model.Device, _ string) any { return textOf(d.BMCAddress) }},
	// On is SNMP at the host's address; nothing is SNMP turned off.
	{"snmp", 18, func(d *model.Device, _ string) any {
		switch {
		case !d.SNMPEnabled:
			return nil
		case d.SNMPAddress != nil && *d.SNMPAddress != "":
			return *d.SNMPAddress
		}
		return "on"
	}},
	{"manufacturer", 16, func(d *model.Device, _ string) any { return d.RecordedManufacturer }},
	{"model", 22, func(d *model.Device, _ string) any { return d.RecordedModel }},
	{"serial", 18, func(d *model.Device, _ string) any { return d.RecordedSerial }},
	{"hostname", 22, func(d *model.Device, _ string) any { return d.RecordedHostname }},
	{"asset_tag", 14, func(d *model.Device, _ string) any { return d.AssetTag }},
	// Days as 2027-03-31, which a spreadsheet reads as a day and an import reads back.
	{"bought_on", 12, func(d *model.Device, _ string) any { return textOf(d.BoughtOn) }},
	{"warranty_ends", 14, func(d *model.Device, _ string) any { return textOf(d.WarrantyEnds) }},
	{"support_contract", 22, func(d *model.Device, _ string) any { return d.SupportContract }},
	{"support_number", 16, func(d *model.Device, _ string) any { return d.SupportNumber }},
	// The model's days, kept once for all its devices: no import of a device list takes them.
	{"end_of_sale", 12, func(d *model.Device, _ string) any { return textOf(d.EndOfSale) }},
	{"end_of_support", 14, func(d *model.Device, _ string) any { return textOf(d.EndOfSupport) }},
	{"tags", 20, func(d *model.Device, _ string) any { return strings.Join(d.Tags, ", ") }},
	{"description", 30, func(d *model.Device, _ string) any { return d.Description }},
	// What collection saw has names of its own, which no import takes for the record.
	{"seen_hostname", 22, func(d *model.Device, _ string) any { return d.Observed.Hostname }},
	{"seen_manufacturer", 16, func(d *model.Device, _ string) any { return d.Observed.Manufacturer }},
	{"seen_model", 22, func(d *model.Device, _ string) any { return d.Observed.Model }},
	{"seen_serial", 18, func(d *model.Device, _ string) any { return d.Observed.Serial }},
	{"seen_os", 26, func(d *model.Device, _ string) any { return d.Observed.OS }},
	{"seen_cpu", 34, func(d *model.Device, _ string) any { return d.Observed.CPU }},
	{"seen_memory_gib", 12, func(d *model.Device, _ string) any {
		if d.Observed.MemoryBytes == 0 {
			return nil
		}
		return float64((d.Observed.MemoryBytes + 1<<29) >> 30)
	}},
	{"power", 8, func(d *model.Device, _ string) any { return d.Observed.PowerState }},
	{"power_watts", 12, func(d *model.Device, _ string) any { return floatOf(d.Observed.PowerWatts) }},
	{"inlet_c", 9, func(d *model.Device, _ string) any { return floatOf(d.Observed.InletC) }},
	{"last_ssh", 10, func(d *model.Device, _ string) any { return d.Observed.LastSSH }},
	{"last_ssh_at", 22, func(d *model.Device, _ string) any { return timeOf(d.Observed.LastSSHAt) }},
	{"last_bmc", 10, func(d *model.Device, _ string) any { return d.Observed.LastBMC }},
	{"last_bmc_at", 22, func(d *model.Device, _ string) any { return timeOf(d.Observed.LastBMCAt) }},
	{"differences", 12, func(d *model.Device, _ string) any { return d.DriftCount }},
}

// WriteDevices writes devices as a sheet, "csv" or "xlsx". sites names the site of each room.
func WriteDevices(w io.Writer, format string, devs []model.Device, sites map[int64]string, custom ...model.CustomField) error {
	// The custom fields are the record's, and stand before what collection saw.
	columns := deviceColumns
	if at := slices.IndexFunc(columns, func(c deviceColumn) bool { return strings.HasPrefix(c.name, "seen_") }); len(custom) > 0 {
		columns = slices.Clone(columns[:at])
		for _, f := range custom {
			if f.Of(model.OfDevice) {
				columns = append(columns, deviceColumn{fieldPrefix + f.Key, 18, func(d *model.Device, _ string) any { return customCell(d.Fields[f.Key]) }})
			}
		}
		columns = append(columns, deviceColumns[at:]...)
	}
	names, widths := make([]string, len(columns)), make([]int, len(columns))
	for i, c := range columns {
		names[i], widths[i] = c.name, c.width
	}
	row := func(i int) []any {
		d := &devs[i]
		site := ""
		if d.RoomID != nil {
			site = sites[*d.RoomID]
		}
		out := make([]any, len(columns))
		for j, c := range columns {
			out[j] = c.get(d, site)
		}
		return out
	}
	if format == "xlsx" {
		return writeXLSX(w, "Devices", names, widths, len(devs), row)
	}
	return writeCSV(w, names, len(devs), row)
}

func intOf(n *int64) any {
	if n == nil {
		return nil
	}
	return *n
}

// modelColumns are the columns of a list of models: what each is, what is known of it, and what its devices
// lack.
var modelColumns = []struct {
	name  string
	width int
	get   func(m *model.DeviceModel) any
}{
	{"manufacturer", 20, func(m *model.DeviceModel) any { return m.Manufacturer }},
	{"model", 28, func(m *model.DeviceModel) any { return m.Model }},
	{"part_number", 18, func(m *model.DeviceModel) any { return m.PartNumber }},
	{"kind", 12, func(m *model.DeviceModel) any { return m.Kind }},
	{"devices", 9, func(m *model.DeviceModel) any { return m.Devices }},
	{"height_u", 9, func(m *model.DeviceModel) any {
		// One unit is what stands in the list for a height that nobody knows.
		if m.From["height_u"] == "" {
			return nil
		}
		return m.HeightU
	}},
	{"weight_kg", 10, func(m *model.DeviceModel) any { return floatOf(m.WeightKG) }},
	{"max_watts", 10, func(m *model.DeviceModel) any { return intOf(m.MaxWatts) }},
	{"seen_watts", 11, func(m *model.DeviceModel) any { return intOf(m.SeenWatts) }},
	{"power_inlets", 12, func(m *model.DeviceModel) any { return intOf(m.PowerInlets) }},
	{"airflow", 14, func(m *model.DeviceModel) any { return m.Airflow }},
	{"end_of_sale", 12, func(m *model.DeviceModel) any { return textOf(m.EndOfSale) }},
	{"end_of_support", 14, func(m *model.DeviceModel) any { return textOf(m.EndOfSupport) }},
	{"unweighed", 11, func(m *model.DeviceModel) any { return m.Unweighed }},
	{"other_weight", 12, func(m *model.DeviceModel) any { return m.OtherWeight }},
	{"other_height", 12, func(m *model.DeviceModel) any { return m.OtherHeight }},
	{"library", 28, func(m *model.DeviceModel) any {
		if m.Library == nil {
			return nil
		}
		return m.Library.Manufacturer + " " + m.Library.Model
	}},
}

// WriteModels writes a list of models as a sheet, "csv" or "xlsx".
func WriteModels(w io.Writer, format string, list []model.DeviceModel) error {
	names, widths := make([]string, len(modelColumns)), make([]int, len(modelColumns))
	for i, c := range modelColumns {
		names[i], widths[i] = c.name, c.width
	}
	row := func(i int) []any {
		out := make([]any, len(modelColumns))
		for j, c := range modelColumns {
			out[j] = c.get(&list[i])
		}
		return out
	}
	if format == "xlsx" {
		return writeXLSX(w, "Models", names, widths, len(list), row)
	}
	return writeCSV(w, names, len(list), row)
}

// sheetColumn is one column of a sheet of things of one type.
type sheetColumn[T any] struct {
	name  string
	width int
	get   func(v *T) any
}

// writeColumns writes a list as a sheet with these columns, "csv" or "xlsx".
func writeColumns[T any](w io.Writer, format, title string, columns []sheetColumn[T], list []T) error {
	names, widths := make([]string, len(columns)), make([]int, len(columns))
	for i, c := range columns {
		names[i], widths[i] = c.name, c.width
	}
	row := func(i int) []any {
		out := make([]any, len(columns))
		for j, c := range columns {
			out[j] = c.get(&list[i])
		}
		return out
	}
	if format == "xlsx" {
		return writeXLSX(w, title, names, widths, len(list), row)
	}
	return writeCSV(w, names, len(list), row)
}

// firmwareRow is one version of a model, which has one row for each of its versions.
type firmwareRow struct {
	*model.FirmwareModel
	*model.FirmwareVersion
}

// yes is a mark in a column that is empty otherwise.
func yes(v bool) any {
	if v {
		return "yes"
	}
	return nil
}

// WriteFirmware writes the versions there are of each model as a sheet, "csv" or "xlsx", a row for each version.
func WriteFirmware(w io.Writer, format string, list []model.FirmwareModel) error {
	var rows []firmwareRow
	for i := range list {
		for j := range list[i].Versions {
			rows = append(rows, firmwareRow{&list[i], &list[i].Versions[j]})
		}
	}
	want := func(get func(w *model.FirmwareWant) any) func(r *firmwareRow) any {
		return func(r *firmwareRow) any {
			if r.Want == nil {
				return nil
			}
			return get(r.Want)
		}
	}
	return writeColumns(w, format, "Firmware", []sheetColumn[firmwareRow]{
		{"part", 9, func(r *firmwareRow) any { return r.Part }},
		{"manufacturer", 20, func(r *firmwareRow) any { return r.Manufacturer }},
		{"model", 28, func(r *firmwareRow) any { return r.Model }},
		{"version", 28, func(r *firmwareRow) any { return r.Version }},
		{"devices", 9, func(r *firmwareRow) any { return r.FirmwareVersion.Devices }},
		{"parts", 9, func(r *firmwareRow) any { return r.FirmwareVersion.Parts }},
		{"differs", 9, func(r *firmwareRow) any { return yes(r.Differs) }},
		{"baseline", 28, want(func(w *model.FirmwareWant) any { return w.Firmware })},
		{"rule", 9, want(func(w *model.FirmwareWant) any { return w.Rule })},
		{"note", 30, want(func(w *model.FirmwareWant) any { return w.Note })},
		{"url", 40, want(func(w *model.FirmwareWant) any { return w.URL })},
	}, rows)
}

// WriteFirmwareDevices writes the devices that have some firmware as a sheet, "csv" or "xlsx".
func WriteFirmwareDevices(w io.Writer, format string, list []model.FirmwareDevice) error {
	return writeColumns(w, format, "Firmware", []sheetColumn[model.FirmwareDevice]{
		{"device", 24, func(d *model.FirmwareDevice) any { return d.DeviceName }},
		{"room", 18, func(d *model.FirmwareDevice) any { return d.RoomName }},
		{"rack", 12, func(d *model.FirmwareDevice) any { return d.RackName }},
		{"position_u", 10, func(d *model.FirmwareDevice) any { return intOf(d.PositionU) }},
		{"part", 9, func(d *model.FirmwareDevice) any { return d.Part }},
		{"manufacturer", 20, func(d *model.FirmwareDevice) any { return d.Manufacturer }},
		{"model", 28, func(d *model.FirmwareDevice) any { return d.Model }},
		{"slots", 20, func(d *model.FirmwareDevice) any { return strings.Join(d.Slots, " ") }},
		{"version", 28, func(d *model.FirmwareDevice) any { return d.Version }},
		{"differs", 9, func(d *model.FirmwareDevice) any { return yes(d.Differs) }},
		{"baseline", 28, func(d *model.FirmwareDevice) any { return d.Wanted }},
		{"rule", 9, func(d *model.FirmwareDevice) any { return d.Rule }},
	}, list)
}

// cellText is a value as text.
func cellText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// formulaStart are the first characters a spreadsheet takes a cell of a CSV file for a formula by,
// or skips on its way to one. Text that starts with one of them gets an apostrophe in front, the
// spreadsheets' own mark for "this is text": a device named =HYPERLINK(...) would otherwise run in
// the sheet of whoever opens the file. readCSV takes the apostrophe off again.
const formulaStart = "=+-@\t\r\n"

// Guard is the same for the CSV files the command line writes.
func Guard(s string) string { return guard(s) }

func guard(s string) string {
	if risky(s) {
		s = "'" + s
	}
	return inner.ReplaceAllString(s, "$1'$2")
}

// inner is the start of a formula after a semicolon. A spreadsheet set to a country that writes
// 1,5 for one and a half parts the cells of a CSV file there, so that x;=1+1 is two of them.
var (
	inner   = regexp.MustCompile(`(;[ \t]*)('*[=+\-@])`)
	innerUn = regexp.MustCompile(`(;[ \t]*)'('*[=+\-@])`)
)

// unguard is guard undone, for a file this server wrote and reads back.
func unguard(s string) string {
	if strings.HasPrefix(s, "'") && risky(s) {
		s = s[1:]
	}
	return innerUn.ReplaceAllString(s, "$1$2")
}

// risky is whether text begins as a formula does, after any apostrophes of its own. A name that
// is '-1 is guarded too: written as it is, it was taken for a guarded -1 and lost its apostrophe.
func risky(s string) bool {
	s = strings.TrimLeft(s, "'")
	return s != "" && strings.IndexByte(formulaStart, s[0]) >= 0
}

// writeCSV writes a sheet as UTF-8 text with the mark that has Excel read it as such; without it
// Korean names came out as noise. Lines end in CR LF, as the CSV format says.
func writeCSV(w io.Writer, names []string, rows int, row func(i int) []any) error {
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	c := csv.NewWriter(w)
	c.UseCRLF = true
	if err := c.Write(names); err != nil {
		return err
	}
	rec := make([]string, len(names))
	for i := range rows {
		for j, v := range row(i) {
			// A number below zero is a number: only text is guarded.
			if s, ok := v.(string); ok {
				rec[j] = guard(s)
			} else {
				rec[j] = cellText(v)
			}
		}
		if err := c.Write(rec); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

// The parts of a workbook that say the same in every file.
const (
	// SHEETS is where those of each sheet go (writeBook).
	xlsxTypes = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>SHEETS<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`
	xlsxRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`
	xlsxBookRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">SHEETS<Relationship Id="styles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`
	// Two styles: 0 for the rows and 1, bold, for the names over them.
	xlsxStyles = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`
)

// xlsxText is text as XML takes it: the characters XML has a meaning for written out, and the ones
// it has no place for (control characters) left out, since Excel refuses the whole file for one.
// A workbook reads _x0041_ in a text as the character of that number, so an underscore that starts
// one is written as its own number: a device named rack_x0041_b came back as rackAb.
func xlsxText(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '_' && numbered(s[i:]):
			b.WriteString("_x005F_")
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case r == '\r':
			b.WriteString("&#13;")
		case r < 0x20 && r != '\t' && r != '\n', r == 0xFFFE, r == 0xFFFF, r == utf8.RuneError:
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// numbered is whether s starts with a character by its number, _xHHHH_.
func numbered(s string) bool {
	if len(s) < 7 || s[1] != 'x' || s[6] != '_' {
		return false
	}
	_, err := strconv.ParseUint(s[2:6], 16, 16)
	return err == nil
}

// maxXLSXCell is the most characters Excel takes in a cell; it offers to repair a file with more.
const maxXLSXCell = 32767

// bookSheet is a sheet of a workbook: its first row is bold, kept in sight and has the filter arrows on.
type bookSheet struct {
	title  string
	names  []string
	widths []int
	rows   int
	row    func(i int) []any
}

// writeXLSX writes a workbook of one sheet.
func writeXLSX(w io.Writer, sheet string, names []string, widths []int, rows int, row func(i int) []any) error {
	return writeBook(w, []bookSheet{{sheet, names, widths, rows, row}})
}

// writeBook writes a workbook. Text is text whatever it starts with, so nothing in it is taken for a formula.
func writeBook(w io.Writer, sheets []bookSheet) error {
	z := zip.NewWriter(w)
	part := func(name, body string) error {
		f, err := z.Create(name)
		if err == nil {
			_, err = io.WriteString(f, body)
		}
		return err
	}
	var types, rels, list, filters strings.Builder
	for i, s := range sheets {
		n := strconv.Itoa(i + 1)
		types.WriteString(`<Override PartName="/xl/worksheets/sheet` + n + `.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`)
		rels.WriteString(`<Relationship Id="rId` + n + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet` + n + `.xml"/>`)
		list.WriteString(`<sheet name="` + xlsxText(s.title) + `" sheetId="` + n + `" r:id="rId` + n + `"/>`)
		filters.WriteString(`<definedName name="_xlnm._FilterDatabase" localSheetId="` + strconv.Itoa(i) + `" hidden="1">` + xlsxText(s.title) + `!$A$1:$` + colName(len(s.names)) + `$` + strconv.Itoa(s.rows+1) + `</definedName>`)
	}
	for _, p := range [][2]string{
		{"[Content_Types].xml", strings.Replace(xlsxTypes, "SHEETS", types.String(), 1)},
		{"_rels/.rels", xlsxRels},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` + list.String() + `</sheets><definedNames>` + filters.String() + `</definedNames></workbook>`},
		{"xl/_rels/workbook.xml.rels", strings.Replace(xlsxBookRels, "SHEETS", rels.String(), 1)},
		{"xl/styles.xml", xlsxStyles},
	} {
		if err := part(p[0], p[1]); err != nil {
			return err
		}
	}
	for i, s := range sheets {
		f, err := z.Create("xl/worksheets/sheet" + strconv.Itoa(i+1) + ".xml")
		if err != nil {
			return err
		}
		if err := s.write(f, i == 0); err != nil {
			return err
		}
	}
	return z.Close()
}

// write writes the sheet. shown is that the workbook opens with it.
func (s *bookSheet) write(f io.Writer, shown bool) error {
	last := colName(len(s.names)) + strconv.Itoa(s.rows+1)
	view := `<sheetView workbookViewId="0">`
	if shown {
		view = `<sheetView tabSelected="1" workbookViewId="0">`
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><dimension ref="A1:` + last + `"/><sheetViews>` + view + `<pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><sheetFormatPr defaultRowHeight="15"/><cols>`)
	for i, n := range s.widths {
		fmt.Fprintf(&b, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, n)
	}
	b.WriteString("</cols><sheetData>")
	write := func(n int, style string, cells []any) {
		fmt.Fprintf(&b, `<row r="%d">`, n)
		for i, v := range cells {
			at := colName(i+1) + strconv.Itoa(n)
			switch v := v.(type) {
			case nil:
			case string:
				// An empty cell is left out: written as empty text it would count as filled.
				if v == "" {
					continue
				}
				if utf8.RuneCountInString(v) > maxXLSXCell {
					v = string([]rune(v)[:maxXLSXCell])
				}
				b.WriteString(`<c r="` + at + `" t="inlineStr"` + style + `><is><t xml:space="preserve">` + xlsxText(v) + `</t></is></c>`)
			default:
				b.WriteString(`<c r="` + at + `"` + style + `><v>` + cellText(v) + `</v></c>`)
			}
		}
		b.WriteString("</row>")
	}
	head := make([]any, len(s.names))
	for i, n := range s.names {
		head[i] = n
	}
	write(1, ` s="1"`, head)
	for i := range s.rows {
		write(i+2, "", s.row(i))
		// Written on in pieces, so that a long list is not held whole.
		if b.Len() > 1<<16 {
			if _, err := io.WriteString(f, b.String()); err != nil {
				return err
			}
			b.Reset()
		}
	}
	b.WriteString(`</sheetData><autoFilter ref="A1:` + last + `"/></worksheet>`)
	_, err := io.WriteString(f, b.String())
	return err
}
