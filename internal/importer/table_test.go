package importer

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/korean"
)

// A Korean sheet as Excel on a Korean Windows saves it ("CSV", code page 949), with a blank
// row in the middle and blank rows at the end.
func TestReadKoreanCSV(t *testing.T) {
	text := "장비명,랙 번호,위치(U),시리얼 번호,상태,비고\r\ncn01,A01,U12,S1,운영,\r\n,,,,,\r\ncn02,A01,14,S2,고장,팬 교체\r\n,,,,,\r\n"
	encoded, err := korean.EUCKR.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := ReadTable(context.Background(), "목록.csv", encoded, "")
	if err != nil {
		t.Fatal(err)
	}
	if tbl.Columns[0] != "장비명" || len(tbl.Rows) != 3 || tbl.FirstRow != 2 {
		t.Fatalf("%+v", tbl)
	}
	m := GuessMapping(tbl.Columns)
	want := Mapping{"name": 0, "rack": 1, "position_u": 2, "serial": 3, "status": 4, "description": 5}
	for f, c := range want {
		if m[f] != c {
			t.Fatalf("mapping %v, want %v", m, want)
		}
	}
	d, problems := FromTable(tbl, m, Place{})
	if len(problems) != 0 || len(d.Devices) != 2 {
		t.Fatalf("%+v %+v", d.Devices, problems)
	}
	a, b := d.Devices[0], d.Devices[1]
	if *a.PositionU != 12 || a.Status != "active" || a.Has["description"] || !a.Has["rack"] {
		t.Fatalf("%+v", a)
	}
	if b.Status != "failed" || b.Description != "팬 교체" {
		t.Fatalf("%+v", b)
	}
}

// A sheet typed from the Korean pages: their column names and status words read back as the
// fields and statuses they show.
func TestReadTheKoreanPagesWords(t *testing.T) {
	tbl := &Table{Columns: []string{"별명", "서버룸", "호스트네임", "상태"}, FirstRow: 2, Rows: [][]string{
		{"a", "A 서버룸", "a.example", "정상"}, {"b", "A 서버룸", "", "오프라인"}, {"c", "", "", "해체"}, {"d", "", "", "실패"}, {"e", "", "", "계획"}, {"f", "", "", "준비"},
		// Other words people write for the same.
		{"g", "", "", "예정"}, {"h", "", "", "철거 중"}, {"i", "", "", "운영 중"}, {"j", "", "", "고장"},
	}}
	m := GuessMapping(tbl.Columns)
	if m["name"] != 0 || m["room"] != 1 || m["hostname"] != 2 || m["status"] != 3 {
		t.Fatalf("%v", m)
	}
	d, problems := FromTable(tbl, m, Place{})
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	var got []string
	for _, v := range d.Devices {
		got = append(got, v.Status)
	}
	if strings.Join(got, ",") != "active,offline,decommissioning,failed,planned,staged,planned,decommissioning,active,failed" || d.Devices[0].Hostname != "a.example" {
		t.Fatalf("%v %+v", got, d.Devices[0])
	}
}

// What is wrong in a sheet is told in the order of its rows, with the value that is wrong.
func TestTableProblemsInRowOrder(t *testing.T) {
	tbl := &Table{Columns: []string{"name", "status"}, FirstRow: 2, Rows: [][]string{
		{"gpu-01", ""}, {"gpu-02", ""}, {"gpu-03", "asleep"}, {"gpu-02", ""}, {"gpu-01", ""},
	}}
	_, problems := FromTable(tbl, GuessMapping(tbl.Columns), Place{})
	var got []string
	for _, p := range problems {
		got = append(got, p.Key+" "+p.Code+" "+p.Value)
	}
	want := "row 2 duplicate gpu-01; row 3 duplicate gpu-02; row 4 invalid asleep; row 5 duplicate gpu-02; row 6 duplicate gpu-01"
	if strings.Join(got, "; ") != want {
		t.Fatalf("%v", got)
	}
}

// A list kept by host name alone: the host name column names the devices. With a name column
// as well, the two stay apart.
func TestGuessHostNameAsName(t *testing.T) {
	m := GuessMapping([]string{"호스트명", "랙", "관리 IP"})
	if c, ok := m["name"]; !ok || c != 0 {
		t.Fatalf("%v", m)
	}
	if _, ok := m["hostname"]; ok {
		t.Fatalf("%v", m)
	}
	m = GuessMapping([]string{"장비명", "호스트명"})
	if m["name"] != 0 || m["hostname"] != 1 {
		t.Fatalf("%v", m)
	}
}

// "관리 IP" is the BMC's address in a list that has no other column for it. Beside one that is a BMC's by
// name it is the operating system's: both went to the BMC, which is where the BMC's credential is sent.
// The columns that nothing is read from are known, as what is in them does not come over.
func TestGuessManagementAddress(t *testing.T) {
	for _, c := range []struct {
		columns   string
		host, bmc int
		unused    []int
	}{
		{"장비명,관리IP,iLO IP,PDU-A,담당자", 1, 2, []int{3, 4}},
		{"장비명,iDRAC 주소,관리 IP", 2, 1, []int{}},
		{"name,IPMI Address,Management IP", 2, 1, []int{}},
		{"장비명,관리IP,시리얼", -1, 1, []int{}},
		{"장비명,IP,관리IP", 1, 2, []int{}},
		// With an address of each already, a third one is nobody's, and is said to be left out.
		{"장비명,IP,관리IP,BMC", 1, 3, []int{2}},
	} {
		tbl := &Table{Columns: strings.Split(c.columns, ","), FirstRow: 2, Rows: [][]string{{"a", "b", "c", "d", "e"}}}
		m := GuessMapping(tbl.Columns)
		at := func(field string) int {
			if i, ok := m[field]; ok {
				return i
			}
			return -1
		}
		if at("host_ip") != c.host || at("bmc_address") != c.bmc || !slices.Equal(m.Unused(tbl), c.unused) {
			t.Errorf("%s: %v, unused %v", c.columns, m, m.Unused(tbl))
		}
	}
	// A column with no name counts only when there is something in it.
	tbl := &Table{Columns: []string{"name", "", "", "x"}, FirstRow: 2, Rows: [][]string{{"a", "", "b", "c"}}}
	if got := GuessMapping(tbl.Columns).Unused(tbl); !slices.Equal(got, []int{2, 3}) {
		t.Errorf("unused %v", got)
	}
}

// Where a device is, as people write it: its lowest unit, or all of the units it takes, from either end.
func TestUnitsOf(t *testing.T) {
	for s, want := range map[string][2]int64{
		"14": {14, 0}, "U14": {14, 0}, "14U": {14, 0},
		"14-15": {14, 2}, "U14~15": {14, 2}, "14,15": {14, 2}, "15-14": {14, 2}, "U14 - U17": {14, 4}, "14–15": {14, 2}, "14～16": {14, 3}, "14, 15, 16": {14, 3}, "14/15": {14, 2},
		// What a spreadsheet made of 3-4, as its own number of the day and as a CSV file has it.
		"46085": {3, 2}, "3월 4일": {3, 2}, "03월 04일": {3, 2}, "4-Mar": {3, 2}, "Mar-04": {3, 2},
	} {
		if low, count, ok := unitsOf(s); !ok || low != want[0] || count != want[1] {
			t.Errorf("%q: %d %d %v", s, low, count, ok)
		}
	}
	for _, s := range []string{"top", "14,17", "14-", "0-2", "a-b", ""} {
		if low, count, ok := unitsOf(s); ok {
			t.Errorf("%q: %d %d", s, low, count)
		}
	}
}

// The units give the height where the sheet has none, and are held to the one it has.
func TestTableUnits(t *testing.T) {
	tbl := &Table{Columns: []string{"name", "rack", "u", "height"}, FirstRow: 2, Rows: [][]string{
		{"a", "A01", "14-15"}, {"b", "A01", "16-17", "2"}, {"c", "A01", "20-21", "4"}, {"d", "A01", "맨 위"}, {"e", "A01", "30", "3"},
	}}
	d, problems := FromTable(tbl, GuessMapping(tbl.Columns), Place{})
	var got []string
	for _, p := range problems {
		got = append(got, p.Key+" "+p.Field+" "+p.Code+" "+p.Value)
	}
	if s := strings.Join(got, "; "); s != "row 4 position_u units_height 20-21; row 5 position_u not_units 맨 위" {
		t.Errorf("%s", s)
	}
	for i, want := range map[int][2]int64{0: {14, 2}, 1: {16, 2}, 4: {30, 3}} {
		if v := d.Devices[i]; v.PositionU == nil || v.HeightU == nil || *v.PositionU != want[0] || *v.HeightU != want[1] || !v.Has["height_u"] {
			t.Errorf("%s: %+v", v.Name, v)
		}
	}
	// Taken in without the rows that are wrong, those that are right stay whole.
	d.WithoutRows(problems)
	if len(d.Devices) != 3 || d.Devices[2].Name != "e" {
		t.Errorf("%+v", d.Devices)
	}
}

// UTF-8 with the mark Excel puts first, separated by semicolons the way a German Excel writes it.
func TestReadSemicolonCSVWithBOM(t *testing.T) {
	data := []byte("\xef\xbb\xbfName;IP Address;Tags\nweb1;\"198.51.100.7\";\"a; b, c\"\n")
	tbl, err := ReadTable(context.Background(), "x.csv", data, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(tbl.Columns, "|") != "Name|IP Address|Tags" {
		t.Fatalf("%q", tbl.Columns)
	}
	d, _ := FromTable(tbl, GuessMapping(tbl.Columns), Place{})
	if v := d.Devices[0]; v.HostIP != "198.51.100.7" || strings.Join(v.Tags, "|") != "a|b|c" {
		t.Fatalf("%+v", v)
	}
}

func TestReadXLSX(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	if _, err := f.NewSheet("Servers"); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{{}, {"Hostname", "Device", "Rack", "U", "Height", "Vendor", "Type"}, {"cn01.example", "cn01", "B02", 7, "2U", "Acme", "Server"}}
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow("Servers", cell, &r); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTable(context.Background(), "x.xlsx", buf.Bytes(), "Nope"); err == nil {
		t.Fatal("read a sheet that is not there")
	}
	tbl, err := ReadTable(context.Background(), "x.xlsx", buf.Bytes(), "Servers")
	if err != nil {
		t.Fatal(err)
	}
	// The names are on the second row, so the first device is on the third.
	if tbl.FirstRow != 3 || strings.Join(tbl.Sheets, ",") != "Sheet1,Servers" {
		t.Fatalf("%+v", tbl)
	}
	m := GuessMapping(tbl.Columns)
	// "Hostname" is the host name; "Device" is the name.
	if m["name"] != 1 || m["hostname"] != 0 || m["height_u"] != 4 || m["manufacturer"] != 5 || m["kind"] != 6 {
		t.Fatalf("%v", m)
	}
	d, problems := FromTable(tbl, m, Place{})
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	if v := d.Devices[0]; v.Name != "cn01" || *v.PositionU != 7 || *v.HeightU != 2 || v.Kind != "server" || v.Hostname != "cn01.example" {
		t.Fatalf("%+v", v)
	}
}

// The words a sheet has for a UPS and a cooling unit, in English and in Korean.
func TestTableKindsOfPlant(t *testing.T) {
	tbl := &Table{Columns: []string{"name", "kind"}, FirstRow: 2, Rows: [][]string{
		{"ups-a", "UPS"}, {"crah-1", "CRAH"}, {"ir-1", "In-row"}, {"ups-b", "무정전전원장치"}, {"cr-2", "항온항습기"},
	}}
	d, problems := FromTable(tbl, GuessMapping(tbl.Columns), Place{})
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	var kinds []string
	for _, v := range d.Devices {
		kinds = append(kinds, v.Kind)
	}
	if strings.Join(kinds, ",") != "ups,cooling,cooling,ups,cooling" {
		t.Fatalf("%v", kinds)
	}
}

// Each cell that cannot be read is a problem with its row, and the other rows still come through.
func TestTableProblems(t *testing.T) {
	tbl := &Table{Columns: []string{"name", "status", "u"}, FirstRow: 2, Rows: [][]string{
		{"a", "sleeping", "1"}, {"", "active", "2"}, {"c", "active", "top"}, {"d", "", ""},
	}}
	d, problems := FromTable(tbl, GuessMapping(tbl.Columns), Place{})
	if len(problems) != 3 || problems[0].Key != "row 2" || problems[1].Key != "row 3" || problems[2].Field != "position_u" {
		t.Fatalf("%+v", problems)
	}
	// The cell as the sheet had it comes with the problem: the page's own words say what kind
	// of value is wrong, and only this says which one.
	if problems[0].Value != "sleeping" || problems[2].Value != "top" || problems[1].Value != "" {
		t.Fatalf("the wrong values: %+v", problems)
	}
	if len(d.Devices) != 3 || d.Devices[2].Has["status"] {
		t.Fatalf("%+v", d.Devices)
	}
	if _, problems := FromTable(tbl, Mapping{"status": 1}, Place{}); len(problems) != 1 || problems[0].Field != "name" {
		t.Fatalf("%+v", problems)
	}
}

// A weight is in kilograms, or in the unit that is written after it. A cell with nought in it says
// as little as an empty one.
func TestTableWeight(t *testing.T) {
	for s, want := range map[string]float64{"31.5": 31.5, "31,5": 31.5, "31.5 kg": 31.5, "70 lb": 31.751, "70lbs.": 31.751, "1,250.5": 1250.5, "1,250": 1250, "850 g": 0.85, "12 oz": 0.34, "0": 0} {
		if kg, ok := kilograms(s); !ok || kg != want {
			t.Errorf("%q: %v %v, want %v", s, kg, ok, want)
		}
	}
	for _, s := range []string{"heavy", "kg", "-3", "3 stone", "1.2.3"} {
		if kg, ok := kilograms(s); ok {
			t.Errorf("%q is read as %v", s, kg)
		}
	}
	tbl := &Table{Columns: []string{"별명", "무게 (kg)"}, FirstRow: 2, Rows: [][]string{{"a", "21.4"}, {"b", "0"}, {"c", "two"}}}
	d, problems := FromTable(tbl, GuessMapping(tbl.Columns), Place{})
	if len(problems) != 1 || problems[0].Field != "weight_kg" || problems[0].Key != "row 4" {
		t.Errorf("%+v", problems)
	}
	if a := d.Devices[0]; a.WeightKG == nil || *a.WeightKG != 21.4 || !a.Has["weight_kg"] || d.Devices[1].Has["weight_kg"] {
		t.Errorf("%+v", d.Devices)
	}
}

// A column of SNMP says on or off, or where a device answers it; an empty cell says nothing.
func TestTableSNMP(t *testing.T) {
	tbl := &Table{Columns: []string{"별명", "SNMP 주소"}, FirstRow: 2, Rows: [][]string{{"a", "켬"}, {"b", "OFF"}, {"c", "198.51.100.7:1161"}, {"d", ""}}}
	d, problems := FromTable(tbl, GuessMapping(tbl.Columns), Place{})
	if len(problems) != 0 || len(d.Devices) != 4 {
		t.Fatalf("%+v %+v", d.Devices, problems)
	}
	var got []string
	for _, v := range d.Devices {
		said := "-"
		if v.SNMPEnabled != nil && v.Has["snmp_enabled"] {
			said = fmt.Sprint(*v.SNMPEnabled)
		}
		if v.Has["snmp_address"] {
			said += " " + v.SNMPAddress
		}
		got = append(got, said)
	}
	if strings.Join(got, ",") != "true,false,true 198.51.100.7:1161,-" {
		t.Errorf("%v", got)
	}
}

func TestReadRefusesOtherFiles(t *testing.T) {
	if _, err := ReadTable(context.Background(), "old.xls", []byte{0xd0, 0xcf, 0x11, 0xe0}, ""); err == nil || !strings.Contains(err.Error(), ".xlsx") {
		t.Fatal(err)
	}
	if _, err := ReadTable(context.Background(), "empty.csv", []byte("\n,,\n"), ""); err != ErrNoTable {
		t.Fatal(err)
	}
	if _, err := ReadTable(context.Background(), "bin.csv", []byte{0xff, 0xfe, 0x00, 0x01, 0x80, 0x81}, ""); err == nil {
		t.Fatal("read bytes that are no text")
	}
}

// Each row of a name given many times names the first few others, not all of them.
func TestManyRowsOfOneName(t *testing.T) {
	tab := &Table{Columns: []string{"name"}, FirstRow: 2}
	for range 5000 {
		tab.Rows = append(tab.Rows, []string{"db1"})
	}
	_, problems := FromTable(tab, Mapping{"name": 0}, Place{})
	if len(problems) != 5000 {
		t.Fatalf("%d problems", len(problems))
	}
	if m := problems[0].Message; !strings.HasSuffix(m, "on row 3, 4, 5 and 4996 more") {
		t.Error(m)
	}
}
