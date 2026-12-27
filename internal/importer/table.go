package importer

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/transform"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Table is a sheet of a spreadsheet: a row of column names, then the rows.
type Table struct {
	// Sheets are the sheets of a workbook, and Sheet the one read; empty for a CSV file.
	Sheets  []string `json:"sheets,omitempty" nullable:"false"`
	Sheet   string   `json:"sheet,omitempty"`
	Columns []string `json:"columns" nullable:"false"`
	// Rows are the rows under the names, each at most as long as Columns: the blank cells after
	// a row's last value are left out, and a blank row is empty. Padding every row out to the
	// last column took 16 bytes a cell, and a 200 KB file of short rows under 512 names, 800 MB.
	Rows [][]string `json:"rows" nullable:"false"`
	// FirstRow is the number the spreadsheet shows on the first of Rows, for saying where a
	// problem is.
	FirstRow int `json:"first_row"`
}

// The limits of a sheet. A file comes from anyone who may import, and what it holds is kept in
// memory until it is imported; these bound that memory, whatever the file.
const (
	// MaxRows is the most rows a sheet may have: past it the file is more likely the wrong file
	// than a device list. An import holds the one writer of the database for about half a
	// millisecond a row, so this is also how long everything else waits for one: 10 seconds, and
	// twice that where every row takes the place of the next one.
	MaxRows = 20000
	// MaxColumns is the most columns read. A device list has a few dozen; a value further right
	// is refused with its place, not dropped.
	MaxColumns = 512
	// maxCell is the most text one cell may hold: the 32,767 characters a spreadsheet cell
	// takes, at 4 bytes each at most. A field that takes less says so for its row.
	maxCell = 128 << 10
	// maxTableBytes is the most a sheet's text may take to keep, counting what Go keeps beside
	// each string and row. A list of 100,000 devices in 10 short columns fits, as CSV or XLSX.
	// An XLSX counts a shared string where it is read and again in each cell that names it:
	// what comes after takes each cell as its own text, and one long string named by a million
	// cells would be a million long texts there. A list in 15 columns then fits to about
	// 50,000 rows as XLSX.
	maxTableBytes = 64 << 20
	// stringCost and rowCost are what Go keeps beside a string and a row: the cost of an empty
	// cell, so that a file of nothing but separators is counted for what it takes. The text of a
	// string takes 8 bytes at least, the smallest piece of memory Go hands out.
	stringCost = 16
	rowCost    = 24
	minText    = 8
	// maxLineCells is the most cells a CSV line may split into, the columns a spreadsheet has:
	// the CSV reader makes every cell of a line before anything can look at it.
	maxLineCells = 16384
)

// ErrNoTable is a file with nothing that looks like a table in it.
var ErrNoTable = errors.New("the file has no rows with names over them")

// ReadTable reads a CSV or XLSX file. A CSV file may be UTF-8 (with or without the mark Excel
// puts first) or the Korean Windows encoding that Excel uses for "CSV" on a Korean Windows,
// and separated by commas, semicolons or tabs. A file past the limits above is refused with
// what it is past; ctx stops a read the caller no longer waits for.
func ReadTable(ctx context.Context, filename string, data []byte, sheet string) (*Table, error) {
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return readXLSX(ctx, data, sheet)
	}
	if strings.HasSuffix(strings.ToLower(filename), ".xls") {
		return nil, errors.New("the old .xls form is not read; save the sheet as .xlsx or .csv")
	}
	return readCSV(ctx, data)
}

// rows are the rows of a sheet as they are read, held to the limits.
type rows struct {
	ctx   context.Context
	all   [][]string
	bytes int
}

// charge counts n bytes against the text a sheet may hold.
func (r *rows) charge(n int) error {
	if r.bytes += n; r.bytes > maxTableBytes {
		return fmt.Errorf("the sheet holds more than %d MB of text, more than this server reads", maxTableBytes>>20)
	}
	return nil
}

// add keeps a copy of a row, up to its last cell that is not blank.
func (r *rows) add(cells []string) error {
	if len(r.all) >= MaxRows+1 {
		return fmt.Errorf("the sheet has more than %d rows", MaxRows)
	}
	// A long read is checked for a request that is gone now and then.
	if len(r.all)%1024 == 0 {
		if err := r.ctx.Err(); err != nil {
			return err
		}
	}
	n := len(cells)
	for n > 0 && strings.TrimSpace(cells[n-1]) == "" {
		n--
	}
	if n > MaxColumns {
		return fmt.Errorf("row %d holds a value past column %s, the last column this server reads", len(r.all)+1, colName(MaxColumns))
	}
	cost := rowCost
	for i, c := range cells[:n] {
		if len(c) > maxCell {
			return fmt.Errorf("cell %s%d holds more than %d KB of text", colName(i+1), len(r.all)+1, maxCell>>10)
		}
		cost += textCost(c)
	}
	if err := r.charge(cost); err != nil {
		return err
	}
	var kept []string
	if n > 0 {
		kept = make([]string, n)
		copy(kept, cells)
	}
	r.all = append(r.all, kept)
	return nil
}

// textCost is what keeping a string takes.
func textCost(s string) int {
	return stringCost + max(len(s), minText)
}

func readCSV(ctx context.Context, data []byte) (*Table, error) {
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
	sep := sniffSeparator(data)
	// Separators are counted per line before the CSV reader splits anything, quoted or not: a
	// quoted cell with thousands of commas in it is no device list either.
	line, cells := 1, 0
	for _, c := range data {
		switch c {
		case '\n':
			line, cells = line+1, 0
		case byte(sep):
			if cells++; cells >= maxLineCells {
				return nil, fmt.Errorf("line %d has more than %d cells, the columns a spreadsheet has", line, maxLineCells)
			}
		}
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = sep
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	all := &rows{ctx: ctx}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the file cannot be read as CSV: %w", err)
		}
		// The apostrophe writeCSV puts before text that looks like a formula is not part of it.
		for i, c := range rec {
			rec[i] = unguard(c)
		}
		if err := all.add(rec); err != nil {
			return nil, err
		}
	}
	return shape(&Table{}, all.all)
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
// blank rows at the end. Cells are trimmed in place, and cells under no name dropped.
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
	t.Rows = make([][]string, 0, len(all)-header-1)
	for _, row := range all[header+1:] {
		row = row[:min(len(row), len(t.Columns))]
		for i := range row {
			row[i] = strings.TrimSpace(row[i])
		}
		for len(row) > 0 && row[len(row)-1] == "" {
			row = row[:len(row)-1]
		}
		t.Rows = append(t.Rows, row)
	}
	// Blank rows at the end are not rows; blank rows between are kept as blank so that row
	// numbers stay those of the sheet, and skipped when read.
	for len(t.Rows) > 0 && blank(t.Rows[len(t.Rows)-1]) {
		t.Rows = t.Rows[:len(t.Rows)-1]
	}
	return t, nil
}

// nocase is a name as the store compares names: A to Z as a to z, and every other letter as it
// is.
func nocase(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// short quotes a cell for a message, cut to its first 60 characters: a problem says which value
// it is about, and a sheet of long values does not make an answer of megabytes.
func short(s string) string {
	if r := []rune(s); len(r) > 60 {
		return strconv.Quote(string(r[:60])) + "..."
	}
	return strconv.Quote(s)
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
	{"name", []string{"name", "device", "device name", "node", "node name", "server", "server name", "이름", "별명", "장비", "장비명", "장비 이름", "장비 별명", "서버명", "노드", "노드명"}},
	{"kind", []string{"kind", "type", "device type", "category", "종류", "유형", "장비 종류", "장비 유형"}},
	{"role", []string{"role", "function", "purpose", "역할", "용도"}},
	{"team", []string{"team", "owner", "owner team", "tenant", "department", "customer", "팀", "담당 팀", "담당팀", "소유 팀", "주인 팀", "부서", "고객", "고객사", "테넌트"}},
	{"status", []string{"status", "state", "상태"}},
	{"site", []string{"site", "building", "campus", "사이트", "건물", "센터"}},
	{"room", []string{"room", "hall", "server room", "data hall", "서버룸", "전산실", "서버실", "룸", "홀"}},
	{"rack", []string{"rack", "rack name", "cabinet", "랙", "랙 이름", "랙 번호", "랙번호", "캐비닛"}},
	{"position_u", []string{"position", "u", "unit", "rack unit", "u position", "start u", "lowest u", "start position", "lowest unit", "position (lowest unit)", "위치(u)", "시작 위치", "시작 위치(맨 아래 u)", "시작 유닛", "u 위치", "시작 u", "유닛", "실장 위치"}},
	{"height_u", []string{"height", "u height", "size", "size u", "units", "높이", "크기", "크기(u)", "u 수", "높이(u)"}},
	{"bay", []string{"bay", "slot", "node slot", "chassis slot", "칸", "가로 칸", "슬롯", "좌우"}},
	{"face", []string{"face", "side", "orientation", "mounted on", "방향", "면", "장착 면"}},
	{"stand_side", []string{"stand side", "rack side", "pdu side", "세로 위치", "랙 옆", "세울 쪽", "pdu 위치"}},
	{"weight_kg", []string{"weight", "weight kg", "mass", "무게", "무게(kg)", "중량", "중량(kg)", "장비 무게", "장비 중량"}},
	{"power_inlets", []string{"power inlets", "power supplies", "power supply count", "number of power supplies", "psus", "psu count", "power feeds", "전원 입력 수", "전원 수", "전원 공급 장치 수", "파워 수", "psu 수", "psu 개수"}},
	// A patch panel's pairs of front and rear ports. Not "ports" alone: a list of switches has the
	// number of their ports under it, and only a patch panel has pairs.
	{"panel_ports", []string{"panel ports", "paired ports", "pairs", "port pairs", "number of pairs", "patch ports", "front ports",
		"짝 포트 수", "짝 포트", "포트 쌍", "포트 쌍 수", "패널 포트", "패널 포트 수", "패치 포트", "패치 포트 수"}},
	{"host_ip", []string{"ip", "host ip", "ip address", "os ip", "address", "host address", "주소", "ip 주소", "호스트 ip", "호스트 주소"}},
	// Every name here is a BMC's and nothing else's; what is called only "관리 IP" is in managementNames.
	{"bmc_address", append([]string{"out of band"}, withAddress("bmc", "ipmi", "idrac", "drac", "ilo", "imm", "xcc", "cimc", "irmc", "oob")...)},
	{"snmp", []string{"snmp", "snmp ip", "snmp address", "snmp host", "snmp 주소", "snmp 수집"}},
	{"manufacturer", []string{"manufacturer", "vendor", "make", "brand", "제조사", "제조업체", "벤더"}},
	{"model", []string{"model", "product", "device model", "모델", "모델명"}},
	{"serial", []string{"serial", "serial number", "s/n", "sn", "service tag", "시리얼", "시리얼 번호", "일련번호", "제조번호"}},
	{"hostname", []string{"hostname", "host name", "fqdn", "호스트네임", "호스트명", "호스트 이름"}},
	{"asset_tag", []string{"asset", "asset tag", "asset number", "asset no", "자산번호", "자산 번호", "자산 태그", "자산태그"}},
	// The days and the support contract of a device (life.go).
	{"bought_on", []string{"bought", "bought on", "purchased", "purchase date", "date of purchase", "구매일", "구입일", "도입일", "취득일", "구매 일자", "구입 일자"}},
	{"warranty_ends", []string{"warranty", "warranty end", "warranty ends", "warranty until", "warranty expiry", "warranty expiration", "end of warranty",
		"보증", "보증 만료", "보증 만료일", "보증 종료", "보증 종료일", "무상 보증 만료일"}},
	{"support_contract", []string{"support", "support contract", "contract", "maintenance contract", "지원 계약", "유지보수 계약", "유지보수", "계약"}},
	{"support_number", []string{"contract number", "contract no", "contract id", "support number", "계약 번호", "계약번호"}},
	{"tags", []string{"tags", "labels", "태그"}},
	{"description", []string{"description", "notes", "note", "comment", "comments", "remarks", "비고", "메모", "설명"}},
}

// withAddress is each word by itself and with the ways people say that its address is under it.
func withAddress(words ...string) []string {
	var out []string
	for _, w := range words {
		for _, after := range []string{"", " ip", " address", " ip address", " host", " 주소", " ip 주소", " 아이피"} {
			out = append(out, w+after)
		}
	}
	return out
}

// managementNames are the names of a column that is the BMC's address in one list and the operating
// system's in the next. It is the BMC's unless another column says that it is, by a name that is
// nothing else's: a list with both 관리IP and iLO IP put the operating system's address where the
// BMC's credential is sent.
var managementNames = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range withAddress("관리", "management", "mgmt", "관리용") {
		// Not the word alone: 관리 over a column is as likely who looks after the machine.
		if n := fold(w); n != "관리" && n != "관리용" && n != "management" && n != "mgmt" {
			out[n] = true
		}
	}
	return out
}()

// Mapping is, for each field, the column (by its index) that fills it.
type Mapping map[string]int

// Has is whether a column fills the field.
func (m Mapping) Has(field string) bool { _, ok := m[field]; return ok }

// Unused are the columns of a table that no field takes with this mapping, in their order: what is
// in them does not come over, which whoever imports is told. A column with no name and nothing
// under it is no column of the list.
func (m Mapping) Unused(t *Table) []int {
	used := map[int]bool{}
	for _, c := range m {
		used[c] = true
	}
	out := []int{}
	for i, name := range t.Columns {
		if used[i] || name == "" && !slices.ContainsFunc(t.Rows, func(row []string) bool { return i < len(row) && row[i] != "" }) {
			continue
		}
		out = append(out, i)
	}
	return out
}

// onOffWords are the words a sheet says on or off with.
var onOffWords = map[string]bool{"on": true, "yes": true, "y": true, "true": true, "1": true, "o": true, "켬": true, "사용": true, "예": true,
	"off": false, "no": false, "n": false, "false": false, "0": false, "x": false, "끔": false, "미사용": false, "아니요": false}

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

// foldedAliases is, for each field, the column names taken to mean it, folded: worked out once,
// so that a guess folds each column once and compares by map. Folding every alias again for
// every column took seconds for a header of 100,000 names.
var foldedAliases = func() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, f := range TableFields {
		// Its own name too, as the exported list of devices writes it: position_u.
		out[f.Name] = map[string]bool{fold(f.Name): true}
		for _, a := range f.Aliases {
			out[f.Name][fold(a)] = true
		}
	}
	return out
}()

// GuessMapping maps each column whose name is a known name of a field to that field. A column
// fills one field at most, and a field takes the first column that names it.
func GuessMapping(columns []string, custom ...model.CustomField) Mapping {
	m := Mapping{}
	folded := make([]string, len(columns))
	for i, c := range columns {
		folded[i] = fold(c)
	}
	taken := map[int]bool{}
	guessCustom(columns, folded, custom, m, taken)
	for _, f := range TableFields {
		for i := range columns {
			if !taken[i] && foldedAliases[f.Name][folded[i]] {
				m[f.Name], taken[i] = i, true
				break
			}
		}
	}
	// The address a list calls that of management is the BMC's when nothing else is, and the host's
	// beside a column that is.
	for i := range columns {
		if taken[i] || !managementNames[folded[i]] {
			continue
		}
		for _, field := range []string{"bmc_address", "host_ip"} {
			if _, ok := m[field]; !ok {
				m[field], taken[i] = i, true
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

// Guess is the mapping of a table by the names of its columns, and by what is in them where a name can mean two things:
// "Mounted on" is the face in the form of a device here, and the day or the place in the lists of others.
func (t *Table) Guess(custom ...model.CustomField) Mapping {
	m := GuessMapping(t.Columns, custom...)
	c, ok := m["face"]
	if !ok || fold(t.Columns[c]) != "mountedon" {
		return m
	}
	filled := false
	for _, row := range t.Rows {
		if c >= len(row) || row[c] == "" {
			continue
		}
		if _, ok := faceWords[fold(row[c])]; ok {
			return m
		}
		filled = true
	}
	if !filled {
		return m
	}
	// Without that column, as one named Face may come after it.
	rest := &Table{Columns: slices.Clone(t.Columns), Rows: t.Rows}
	rest.Columns[c] = ""
	return rest.Guess(custom...)
}

// Words people write for a kind or a status, in English and Korean.
var (
	kindWords = map[string]string{
		"server": "server", "switch": "switch", "storage": "storage", "pdu": "pdu", "patchpanel": "patch_panel", "ups": "ups", "cooling": "cooling", "sensor": "sensor", "other": "other",
		"coolingunit": "cooling", "crac": "cooling", "crah": "cooling", "inrow": "cooling", "cdu": "cooling", "aircon": "cooling", "envmonitor": "sensor", "environmentsensor": "sensor", "netbotz": "sensor", "roomsensor": "sensor",
		"networkswitch": "switch", "router": "switch", "firewall": "other", "nas": "storage", "san": "storage",
		"서버": "server", "스위치": "switch", "스토리지": "storage", "저장장치": "storage", "패치패널": "patch_panel", "무정전전원장치": "ups", "환경센서": "sensor", "온습도센서": "sensor", "항온항습기": "cooling", "냉방기": "cooling", "기타": "other",
	}
	statusWords = map[string]string{
		"active": "active", "planned": "planned", "staged": "staged", "offline": "offline", "decommissioning": "decommissioning", "failed": "failed",
		"inservice": "active", "production": "active", "online": "active", "plan": "planned", "inventory": "staged", "off": "offline",
		"decommissioned": "decommissioning", "broken": "failed",
		// The Korean words the pages show come first, so that a sheet typed from the screen
		// reads back; the older words people still write follow.
		"정상": "active", "운영": "active", "운영중": "active", "사용": "active", "사용중": "active", "계획": "planned", "예정": "planned", "준비": "staged", "입고": "staged",
		"오프라인": "offline", "꺼둠": "offline", "중지": "offline", "해체": "decommissioning", "철수": "decommissioning", "철수중": "decommissioning",
		"철거": "decommissioning", "철거중": "decommissioning",
		"실패": "failed", "고장": "failed", "장애": "failed",
	}
	standWords = map[string]string{"left": "left", "l": "left", "right": "right", "r": "right", "auto": "auto", "왼쪽": "left", "좌": "left", "좌측": "left", "오른쪽": "right", "우": "right", "우측": "right", "자동": "auto"}
	faceWords  = map[string]string{"front": "front", "rear": "rear", "back": "rear", "앞": "front", "앞면": "front", "전면": "front", "뒤": "rear", "뒷면": "rear", "후면": "rear"}
)

// bayWords are the words for the bays most gear is in: as wide as the rack, or half of it.
var bayWords = map[string][2]int64{
	"full": {1, 1}, "fullwidth": {1, 1}, "전체": {1, 1}, "온폭": {1, 1},
	"left": {2, 1}, "왼쪽": {2, 1}, "좌": {2, 1}, "좌측": {2, 1},
	"right": {2, 2}, "오른쪽": {2, 2}, "우": {2, 2}, "우측": {2, 2},
}

// bayOf reads a bay: a word for it, or which one and of how many, written 2/4 or 2 of 4. (A
// spreadsheet turns 2/4 into a date unless the cell is text, which is why there are two ways.)
func bayOf(s string) (bays, bay int64, ok bool) {
	if w, ok := bayWords[fold(s)]; ok {
		return w[0], w[1], true
	}
	which, of, ok := strings.Cut(strings.ToLower(s), "/")
	if !ok {
		which, of, ok = strings.Cut(strings.ToLower(s), "of")
	}
	if !ok {
		return 0, 0, false
	}
	bay, err := strconv.ParseInt(strings.TrimSpace(which), 10, 64)
	bays, err2 := strconv.ParseInt(strings.TrimSpace(of), 10, 64)
	return bays, bay, err == nil && err2 == nil && bay >= 1 && bay <= bays
}

// number reads a count of units written as 12, U12 or 12U.
func number(s string) (int64, bool) {
	s = strings.TrimSpace(strings.Trim(strings.ToUpper(s), "U "))
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// unitSplit are the marks between the units a device takes: the hyphen, the dashes and the tildes a
// Korean or Japanese keyboard writes, and a comma or a slash between units written one by one.
const unitSplit = "-\u2010\u2011\u2012\u2013\u2014\u2212~\u223c\u301c\uff5e,/"

// unitsOf reads where a device is: its lowest unit, written as 12, U12 or 12U, or all of them, as
// 14-15, U14~15 and 14,15, from either end. count is how many units those are, which is its height,
// and 0 for one unit alone, which says nothing of it.
func unitsOf(s string) (low, count int64, ok bool) {
	if n, ok := number(s); ok {
		// A spreadsheet takes 3-4 for the fourth of March, and keeps the number of that day: no
		// rack has a unit of that number, and the day is what was typed.
		if n >= firstDay && n <= lastDay {
			day := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(n))
			return span(int64(day.Month()), int64(day.Day()))
		}
		return n, 0, true
	}
	// The same in a CSV file, in the words the spreadsheet showed the day with.
	for _, form := range []string{"1월 2일", "01월 02일", "2-Jan", "02-Jan", "Jan-2", "Jan-02"} {
		if day, err := time.Parse(form, s); err == nil {
			return span(int64(day.Month()), int64(day.Day()))
		}
	}
	var units []int64
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(unitSplit, r) }) {
		n, ok := number(part)
		if !ok {
			return 0, 0, false
		}
		units = append(units, n)
	}
	list := strings.ContainsAny(s, ",/")
	slices.Sort(units)
	switch {
	case len(units) < 2:
		return 0, 0, false
	case !list && len(units) == 2:
		return span(units[0], units[1])
	}
	// One by one, they have to be next to each other: 14 and 17 are two places.
	for i := 1; i < len(units); i++ {
		if units[i] != units[i-1]+1 {
			return 0, 0, false
		}
	}
	return span(units[0], units[len(units)-1])
}

// firstDay and lastDay are the numbers of the days of this century, as a spreadsheet counts them
// from the end of 1899: 2000-01-01 and 2099-12-31.
const (
	firstDay = 36526
	lastDay  = 73050
)

// span is the units from one to another, whichever is lower.
func span(a, b int64) (low, count int64, ok bool) {
	low = min(a, b)
	return low, max(a, b) - low + 1, low >= 1
}

// grams is what one of each unit of weight is in grams, as NetBox counts them too
// (netbox/utilities/conversion.py).
var grams = map[string]float64{"kg": 1000, "g": 1, "lb": 453.592, "oz": 28.3495}

// unitWords are the ways a sheet writes a unit of weight.
var unitWords = map[string]string{"": "kg", "kg": "kg", "kgs": "kg", "킬로그램": "kg", "g": "g", "lb": "lb", "lbs": "lb", "oz": "oz"}

// kilograms reads a weight: a number, with a unit after it when it is not in kilograms. A comma is
// either between thousands or, as some countries write it, before the part after the point.
func kilograms(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	at := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' && r != ',' })
	if at < 0 {
		at = len(s)
	}
	unit, ok := unitWords[strings.ToLower(strings.Trim(s[at:], " ."))]
	if !ok {
		return 0, false
	}
	n := s[:at]
	if whole, part, one := strings.Cut(n, ","); one && !strings.ContainsAny(part, ",.") && len(part) != 3 {
		n = whole + "." + part
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(n, ",", ""), 64)
	return model.Kilos(v * grams[unit] / 1000), err == nil
}

// Place is the site and room for the racks of rows that do not name them.
type Place struct {
	Site string `json:"site,omitempty" doc:"The site of the racks the rows name, for rows with no site; may be left out when there is one."`
	Room string `json:"room,omitempty" doc:"The room of the racks the rows name, for rows with no room; may be left out when there is one."`
}

// nameRows gives the problems of devices that came from a sheet the rows they are on. Each name is on one row by then.
func (d *Document) nameRows(problems []Problem) {
	rows := map[string]int{}
	for _, v := range d.Devices {
		if v.row > 0 {
			rows[v.Name] = v.row
		}
	}
	for i := range problems {
		if p := &problems[i]; p.Entity == "device" && p.Row == 0 {
			p.Row = rows[p.Key]
		}
	}
}

// FromTable turns the rows of a table into devices with the mapping. An empty cell leaves the
// field as it is (or as the default, for a new device): a sheet with gaps does not wipe what is
// stored. A row that cannot be read is a problem with the sheet's row number; a blank row is
// skipped. A row with a rack and no room or site takes them from at.
func FromTable(t *Table, m Mapping, at Place, custom ...model.CustomField) (*Document, []Problem) {
	d := &Document{Format: Format, Version: Version}
	var problems []Problem
	col, ok := m["name"]
	if !ok || col < 0 || col >= len(t.Columns) {
		return d, []Problem{{Entity: "device", Key: "", Field: "name", Code: "invalid", Message: "choose the column with the device names"}}
	}
	// The sheet rows of each name, to find a name given twice.
	rows := map[string][]int{}
	for i, row := range t.Rows {
		if blank(row) {
			continue
		}
		key := fmt.Sprintf("row %d", t.FirstRow+i)
		// unread is a cell that cannot be read, with a code of its own where "not allowed here" says
		// less than what is wrong with it; bad is one whose value is not among those of its field.
		unread := func(field, code, value, message string) {
			problems = append(problems, Problem{Entity: "device", Key: key, Row: t.FirstRow + i, Field: field, Code: code, Message: message, Value: valueText(value)})
		}
		bad := func(field, value, message string) { unread(field, "invalid", value, message) }
		v := Device{Has: map[string]bool{"name": true}}
		cell := func(field string) string {
			c, ok := m[field]
			if !ok || c < 0 || c >= len(row) {
				return ""
			}
			return row[c]
		}
		if v.Name = cell("name"); v.Name == "" {
			bad("name", "", "the row has no name")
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
			bad("kind", s, fmt.Sprintf("%s is not a kind: server, switch, storage, pdu, patch_panel, ups, cooling, sensor or other", short(s)))
			return false
		})
		set("status", func(s string) bool {
			if k, ok := statusWords[fold(s)]; ok {
				v.Status = k
				return true
			}
			bad("status", s, fmt.Sprintf("%s is not a status: active, planned, staged, offline, decommissioning or failed", short(s)))
			return false
		})
		set("face", func(s string) bool {
			if k, ok := faceWords[fold(s)]; ok {
				v.Face = k
				return true
			}
			bad("face", s, fmt.Sprintf("%s is not a face: front or rear", short(s)))
			return false
		})
		set("stand_side", func(s string) bool {
			if k, ok := standWords[fold(s)]; ok {
				v.StandSide = k
				return true
			}
			bad("stand_side", s, fmt.Sprintf("%s is not a side of the rack: left or right, seen from the rear", short(s)))
			return false
		})
		set("bay", func(s string) bool {
			bays, bay, ok := bayOf(s)
			if !ok {
				bad("bay", s, fmt.Sprintf("%s is not a bay: full, left or right, or which one of how many, as 2 of 4", short(s)))
				return false
			}
			v.Bays, v.Bay = bays, bay
			return true
		})
		set("height_u", func(s string) bool {
			n, ok := number(s)
			if !ok {
				unread("height_u", "not_number", s, fmt.Sprintf("%s is not a number of units", short(s)))
				return false
			}
			v.HeightU = &n
			return true
		})
		set("position_u", func(s string) bool {
			n, count, ok := unitsOf(s)
			switch {
			case !ok:
				unread("position_u", "not_units", s, fmt.Sprintf("%s is not a unit number: the lowest unit, as 14, or all of them, as 14-15", short(s)))
				return false
			case count > 0 && v.HeightU == nil:
				// The units it takes say how high it is, in a list that has no column for that.
				v.HeightU, v.Has["height_u"] = &count, true
			case count > 0 && v.HeightU != nil && *v.HeightU != count:
				unread("position_u", "units_height", s, fmt.Sprintf("%s are %d units, and the height is %d", short(s), count, *v.HeightU))
				return false
			}
			v.PositionU = &n
			return true
		})
		set("panel_ports", func(s string) bool {
			n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
			if err != nil || n < 0 {
				unread("panel_ports", "not_number", s, fmt.Sprintf("%s is not a number of paired ports", short(s)))
				return false
			}
			// A list that has the column for every device writes 0 for those that are no panels.
			if n == 0 {
				return false
			}
			v.PanelPorts = &n
			return true
		})
		set("power_inlets", func(s string) bool {
			n, ok := number(s)
			if !ok || n < 0 {
				unread("power_inlets", "not_number", s, fmt.Sprintf("%s is not a number of power inlets", short(s)))
				return false
			}
			// A list that has the column for every device writes 0 for those with no power.
			if n == 0 {
				return false
			}
			v.PowerInlets = &n
			return true
		})
		set("weight_kg", func(s string) bool {
			kg, ok := kilograms(s)
			if !ok {
				unread("weight_kg", "not_number", s, fmt.Sprintf("%s is not a weight: a number of kilograms, or with its unit as 70 lb", short(s)))
				return false
			}
			// Nothing weighs nothing: a sheet has 0 where nobody knows.
			if kg == 0 {
				return false
			}
			v.WeightKG = &kg
			return true
		})
		// On or off, or where it answers when that is not the host's address.
		set("snmp", func(s string) bool {
			on, said := onOffWords[fold(s)]
			on = on || !said
			v.SNMPEnabled = &on
			v.Has["snmp_enabled"] = true
			if !said {
				v.SNMPAddress, v.Has["snmp_address"] = s, true
			}
			return false
		})
		set("tags", func(s string) bool {
			for _, tag := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '|' }) {
				if tag = strings.TrimSpace(tag); tag != "" {
					v.Tags = append(v.Tags, tag)
				}
			}
			return true
		})
		for field, dst := range map[string]*string{"role": &v.Role, "team": &v.Team, "site": &v.Site, "room": &v.Room, "rack": &v.Rack, "host_ip": &v.HostIP,
			"bmc_address": &v.BMCAddress, "manufacturer": &v.Manufacturer, "model": &v.Model, "serial": &v.Serial, "hostname": &v.Hostname,
			"asset_tag": &v.AssetTag, "description": &v.Description} {
			set(field, func(s string) bool { *dst = s; return true })
		}
		tableLife(&v, set, bad)
		tableFields(&v, custom, set, unread)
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
		v.row = t.FirstRow + i
		d.Devices = append(d.Devices, v)
		rows[nocase(v.Name)] = append(rows[nocase(v.Name)], t.FirstRow+i)
	}
	// Rows of one name: each is a problem, naming the others, so that the sheet is put right
	// before anything goes in. The second was dropped, or took the place of the first, without
	// a word. Names are compared as the store compares them, without case. The rows are left
	// out of the devices, as they are said here.
	kept := make([]Device, 0, len(d.Devices))
	said := map[string]bool{}
	for _, v := range d.Devices {
		at := rows[nocase(v.Name)]
		if len(at) < 2 {
			kept = append(kept, v)
			continue
		}
		// Said once for all the rows of the name.
		if said[nocase(v.Name)] {
			continue
		}
		said[nocase(v.Name)] = true
		for _, n := range at {
			// The first three are enough to find them by. All of them, 10,000 rows of one name
			// made an answer of 600 MB.
			var others []string
			for _, m := range at {
				if m != n && len(others) < 3 {
					others = append(others, strconv.Itoa(m))
				}
			}
			where := strings.Join(others, ", ")
			if more := len(at) - 1 - len(others); more > 0 {
				where += fmt.Sprintf(" and %d more", more)
			}
			problems = append(problems, Problem{Entity: "device", Key: fmt.Sprintf("row %d", n), Row: n, Field: "name", Code: "duplicate",
				Message: fmt.Sprintf("%s is also the name on row %s", short(v.Name), where), Value: v.Name})
		}
	}
	d.Devices = kept
	// In the order of the sheet, as a person goes down it to put them right: the names given
	// twice came in the order of the names, rows 3, 2 and 4.
	slices.SortStableFunc(problems, func(a, b Problem) int { return a.Row - b.Row })
	return d, problems
}

// WithoutRows leaves out the devices of the rows that problems are about, for an import that takes in
// the rest of a sheet: a row with a cell that could not be read would go in without that value.
func (d *Document) WithoutRows(problems []Problem) {
	wrong := map[int]bool{}
	for _, p := range problems {
		wrong[p.Row] = true
	}
	d.Devices = slices.DeleteFunc(d.Devices, func(v Device) bool { return wrong[v.row] })
}
