package importer

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/transform"
)

// Table is a sheet of a spreadsheet: a row of column names, then the rows.
type Table struct {
	// Sheets are the sheets of a workbook, and Sheet the one read; empty for a CSV file.
	Sheets  []string `json:"sheets,omitempty" nullable:"false"`
	Sheet   string   `json:"sheet,omitempty"`
	Columns []string `json:"columns" nullable:"false"`
	// Rows are the rows under the names, with blank rows left out, each as long as Columns.
	Rows [][]string `json:"rows" nullable:"false"`
	// FirstRow is the number the spreadsheet shows on the first of Rows, for saying where a
	// problem is.
	FirstRow int `json:"first_row"`
}

// MaxRows is the most rows a sheet may have: past it the file is more likely the wrong file
// than a device list, and reading on would only use memory.
const MaxRows = 100000

// ErrNoTable is a file with nothing that looks like a table in it.
var ErrNoTable = errors.New("the file has no rows with names over them")

// ReadTable reads a CSV or XLSX file. A CSV file may be UTF-8 (with or without the mark Excel
// puts first) or the Korean Windows encoding that Excel uses for "CSV" on a Korean Windows,
// and separated by commas, semicolons or tabs.
func ReadTable(filename string, data []byte, sheet string) (*Table, error) {
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return readXLSX(data, sheet)
	}
	if strings.HasSuffix(strings.ToLower(filename), ".xls") {
		return nil, errors.New("the old .xls form is not read; save the sheet as .xlsx or .csv")
	}
	return readCSV(data)
}

func readXLSX(data []byte, sheet string) (*Table, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("the file is not a workbook that can be read: %w", err)
	}
	defer f.Close()
	t := &Table{Sheets: f.GetSheetList()}
	if len(t.Sheets) == 0 {
		return nil, ErrNoTable
	}
	t.Sheet = t.Sheets[0]
	if sheet != "" {
		found := false
		for _, s := range t.Sheets {
			found = found || s == sheet
		}
		if !found {
			return nil, fmt.Errorf("the workbook has no sheet %q", sheet)
		}
		t.Sheet = sheet
	}
	rows, err := f.Rows(t.Sheet)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all [][]string
	for rows.Next() {
		cols, err := rows.Columns()
		if err != nil {
			return nil, err
		}
		all = append(all, cols)
		if len(all) > MaxRows+1 {
			return nil, fmt.Errorf("the sheet has more than %d rows", MaxRows)
		}
	}
	if err := rows.Error(); err != nil {
		return nil, err
	}
	return shape(t, all)
}

func readCSV(data []byte) (*Table, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	notText := errors.New("the file is neither UTF-8 nor Korean Windows text; save it as CSV UTF-8")
	// A NUL is in no text a spreadsheet writes: this is some other file, or UTF-16.
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, notText
	}
	if !utf8.Valid(data) {
		// Not UTF-8: on a Korean Windows, Excel writes CSV in code page 949, which this reads.
		// The decoder puts a replacement mark where a byte is not of that code page either.
		decoded, _, err := transform.Bytes(korean.EUCKR.NewDecoder(), data)
		if err != nil || bytes.ContainsRune(decoded, utf8.RuneError) {
			return nil, notText
		}
		data = decoded
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = sniffSeparator(data)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var all [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the file cannot be read as CSV: %w", err)
		}
		all = append(all, rec)
		if len(all) > MaxRows+1 {
			return nil, fmt.Errorf("the file has more than %d rows", MaxRows)
		}
	}
	return shape(&Table{}, all)
}

// sniffSeparator picks the separator that the first line has most of, outside quotes.
func sniffSeparator(data []byte) rune {
	line := data
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		line = data[:i]
	}
	counts := map[rune]int{}
	quoted := false
	for _, c := range string(line) {
		switch {
		case c == '"':
			quoted = !quoted
		case !quoted && (c == ',' || c == ';' || c == '\t'):
			counts[c]++
		}
	}
	best := ','
	for _, c := range []rune{';', '\t'} {
		if counts[c] > counts[best] {
			best = c
		}
	}
	return best
}

// shape takes the first row that is not blank as the names and the rest as rows, without
// blank rows, every row as long as the names.
func shape(t *Table, all [][]string) (*Table, error) {
	header := -1
	for i, row := range all {
		if !blank(row) {
			header = i
			break
		}
	}
	if header < 0 {
		return nil, ErrNoTable
	}
	for _, c := range all[header] {
		t.Columns = append(t.Columns, strings.TrimSpace(c))
	}
	// Names past the last one are not columns; cells under no name are dropped.
	for len(t.Columns) > 0 && t.Columns[len(t.Columns)-1] == "" {
		t.Columns = t.Columns[:len(t.Columns)-1]
	}
	t.FirstRow = header + 2
	t.Rows = [][]string{}
	for _, row := range all[header+1:] {
		cells := make([]string, len(t.Columns))
		for i := range cells {
			if i < len(row) {
				cells[i] = strings.TrimSpace(row[i])
			}
		}
		t.Rows = append(t.Rows, cells)
	}
	// Blank rows at the end are not rows; blank rows between are kept as blank so that row
	// numbers stay those of the sheet, and skipped when read.
	for len(t.Rows) > 0 && blank(t.Rows[len(t.Rows)-1]) {
		t.Rows = t.Rows[:len(t.Rows)-1]
	}
	return t, nil
}

func blank(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// Field is a field of a device that a column can fill.
type Field struct {
	Name string `json:"name" doc:"The field, as in the dcimsum file: name, rack, serial and so on."`
	// Aliases are column names taken to mean this field, in English and Korean.
	Aliases []string `json:"-"`
}

// TableFields are the fields a column can be mapped to, in the order a form shows them.
var TableFields = []Field{
	{"name", []string{"name", "device", "device name", "node", "node name", "server", "server name", "이름", "장비", "장비명", "장비 이름", "서버명", "노드", "노드명"}},
	{"kind", []string{"kind", "type", "device type", "category", "종류", "유형", "장비 종류", "장비 유형"}},
	{"role", []string{"role", "function", "purpose", "역할", "용도"}},
	{"status", []string{"status", "state", "상태"}},
	{"site", []string{"site", "building", "campus", "사이트", "건물", "센터"}},
	{"room", []string{"room", "hall", "server room", "data hall", "전산실", "서버실", "룸", "홀"}},
	{"rack", []string{"rack", "rack name", "cabinet", "랙", "랙 이름", "랙 번호", "랙번호", "캐비닛"}},
	{"position_u", []string{"position", "u", "unit", "rack unit", "u position", "start u", "lowest u", "위치(u)", "u 위치", "시작 u", "유닛", "실장 위치"}},
	{"height_u", []string{"height", "u height", "size", "size u", "units", "높이", "크기", "크기(u)", "u 수", "높이(u)"}},
	{"face", []string{"face", "side", "orientation", "방향", "면", "장착 면"}},
	{"host_ip", []string{"ip", "host ip", "ip address", "os ip", "address", "host address", "주소", "ip 주소", "호스트 ip", "호스트 주소"}},
	{"bmc_address", []string{"bmc", "bmc ip", "bmc address", "ipmi", "ipmi ip", "idrac", "idrac ip", "ilo", "ilo ip", "imm", "xcc", "oob", "oob ip", "out of band", "bmc 주소", "관리 ip"}},
	{"manufacturer", []string{"manufacturer", "vendor", "make", "brand", "제조사", "제조업체", "벤더"}},
	{"model", []string{"model", "product", "device model", "모델", "모델명"}},
	{"serial", []string{"serial", "serial number", "s/n", "sn", "service tag", "시리얼", "시리얼 번호", "일련번호", "제조번호"}},
	{"hostname", []string{"hostname", "host name", "fqdn", "호스트명", "호스트 이름"}},
	{"asset_tag", []string{"asset", "asset tag", "asset number", "asset no", "자산번호", "자산 번호", "자산 태그", "자산태그"}},
	{"tags", []string{"tags", "labels", "태그"}},
	{"description", []string{"description", "notes", "note", "comment", "comments", "remarks", "비고", "메모", "설명"}},
}

// Mapping is, for each field, the column (by its index) that fills it.
type Mapping map[string]int

// fold is a column name reduced for comparing: case, spaces and punctuation do not count.
func fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// GuessMapping maps each column whose name is a known name of a field to that field. A column
// fills one field at most, and a field takes the first column that names it.
func GuessMapping(columns []string) Mapping {
	m := Mapping{}
	taken := map[int]bool{}
	for _, f := range TableFields {
		for i, c := range columns {
			if taken[i] {
				continue
			}
			found := false
			for _, alias := range f.Aliases {
				if fold(c) == fold(alias) {
					found = true
					break
				}
			}
			if found {
				m[f.Name], taken[i] = i, true
				break
			}
		}
	}
	// A list kept by host name alone names its devices by it: with no name column, the host
	// name column is the name. (A sheet with both keeps them apart.)
	if _, ok := m["name"]; !ok {
		if c, ok := m["hostname"]; ok {
			m["name"] = c
			delete(m, "hostname")
		}
	}
	return m
}

// Words people write for a kind or a status, in English and Korean.
var (
	kindWords = map[string]string{
		"server": "server", "switch": "switch", "storage": "storage", "pdu": "pdu", "patchpanel": "patch_panel", "other": "other",
		"networkswitch": "switch", "router": "switch", "firewall": "other", "nas": "storage", "san": "storage",
		"서버": "server", "스위치": "switch", "스토리지": "storage", "저장장치": "storage", "패치패널": "patch_panel", "기타": "other",
	}
	statusWords = map[string]string{
		"active": "active", "planned": "planned", "staged": "staged", "offline": "offline", "decommissioning": "decommissioning", "failed": "failed",
		"inservice": "active", "production": "active", "online": "active", "plan": "planned", "inventory": "staged", "off": "offline",
		"decommissioned": "decommissioning", "broken": "failed",
		"운영": "active", "운영중": "active", "사용": "active", "사용중": "active", "계획": "planned", "준비": "staged", "입고": "staged",
		"꺼둠": "offline", "중지": "offline", "철수": "decommissioning", "철수중": "decommissioning", "고장": "failed", "장애": "failed",
	}
	faceWords = map[string]string{"front": "front", "rear": "rear", "back": "rear", "앞": "front", "앞면": "front", "전면": "front", "뒤": "rear", "뒷면": "rear", "후면": "rear"}
)

// number reads a count of units written as 12, U12 or 12U.
func number(s string) (int64, bool) {
	s = strings.TrimSpace(strings.Trim(strings.ToUpper(s), "U "))
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// Place is the site and room for the racks of rows that do not name them.
type Place struct {
	Site string `json:"site,omitempty" doc:"The site of the racks the rows name, for rows with no site; may be left out when there is one."`
	Room string `json:"room,omitempty" doc:"The room of the racks the rows name, for rows with no room; may be left out when there is one."`
}

// FromTable turns the rows of a table into devices with the mapping. An empty cell leaves the
// field as it is (or as the default, for a new device): a sheet with gaps does not wipe what is
// stored. A row that cannot be read is a problem with the sheet's row number; a blank row is
// skipped. A row with a rack and no room or site takes them from at.
func FromTable(t *Table, m Mapping, at Place) (*Document, []Problem) {
	d := &Document{Format: Format, Version: Version}
	var problems []Problem
	col, ok := m["name"]
	if !ok || col < 0 || col >= len(t.Columns) {
		return d, []Problem{{Entity: "device", Key: "", Field: "name", Code: "invalid", Message: "choose the column with the device names"}}
	}
	for i, row := range t.Rows {
		if blank(row) {
			continue
		}
		key := fmt.Sprintf("row %d", t.FirstRow+i)
		bad := func(field, message string) {
			problems = append(problems, Problem{Entity: "device", Key: key, Field: field, Code: "invalid", Message: message})
		}
		v := Device{Has: map[string]bool{"name": true}}
		cell := func(field string) string {
			c, ok := m[field]
			if !ok || c < 0 || c >= len(row) {
				return ""
			}
			return row[c]
		}
		if v.Name = cell("name"); v.Name == "" {
			bad("name", "the row has no name")
			continue
		}
		set := func(field string, apply func(string) bool) {
			if s := cell(field); s != "" {
				if apply(s) {
					v.Has[field] = true
				}
			}
		}
		set("kind", func(s string) bool {
			if k, ok := kindWords[fold(s)]; ok {
				v.Kind = k
				return true
			}
			bad("kind", fmt.Sprintf("%q is not a kind: server, switch, storage, pdu, patch_panel or other", s))
			return false
		})
		set("status", func(s string) bool {
			if k, ok := statusWords[fold(s)]; ok {
				v.Status = k
				return true
			}
			bad("status", fmt.Sprintf("%q is not a status: active, planned, staged, offline, decommissioning or failed", s))
			return false
		})
		set("face", func(s string) bool {
			if k, ok := faceWords[fold(s)]; ok {
				v.Face = k
				return true
			}
			bad("face", fmt.Sprintf("%q is not a face: front or rear", s))
			return false
		})
		set("position_u", func(s string) bool {
			n, ok := number(s)
			if !ok {
				bad("position_u", fmt.Sprintf("%q is not a unit number", s))
				return false
			}
			v.PositionU = &n
			return true
		})
		set("height_u", func(s string) bool {
			n, ok := number(s)
			if !ok {
				bad("height_u", fmt.Sprintf("%q is not a number of units", s))
				return false
			}
			v.HeightU = &n
			return true
		})
		set("tags", func(s string) bool {
			for _, tag := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '|' }) {
				if tag = strings.TrimSpace(tag); tag != "" {
					v.Tags = append(v.Tags, tag)
				}
			}
			return true
		})
		for field, dst := range map[string]*string{"role": &v.Role, "site": &v.Site, "room": &v.Room, "rack": &v.Rack, "host_ip": &v.HostIP,
			"bmc_address": &v.BMCAddress, "manufacturer": &v.Manufacturer, "model": &v.Model, "serial": &v.Serial, "hostname": &v.Hostname,
			"asset_tag": &v.AssetTag, "description": &v.Description} {
			set(field, func(s string) bool { *dst = s; return true })
		}
		// A site or room without a rack names where the rack is, and moves nothing on its own:
		// the applier changes the place only when the rack is given.
		if !v.Has["rack"] {
			delete(v.Has, "site")
			delete(v.Has, "room")
		} else {
			if v.Site == "" && !v.Has["room"] {
				v.Site = at.Site
			}
			if v.Room == "" {
				v.Room = at.Room
			}
		}
		d.Devices = append(d.Devices, v)
	}
	return d, problems
}
