package importer

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// deviceWorkbook is a list of n devices in cols columns, written by a spreadsheet library the
// way Excel writes one: text in the shared strings, numbers as numbers.
func deviceWorkbook(t *testing.T, n, cols int) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	header := []any{"Name", "Rack", "U", "Height", "Serial", "IP", "BMC", "Vendor", "Model", "Status"}
	for len(header) < cols {
		header = append(header, fmt.Sprintf("Note %d", len(header)))
	}
	if err := f.SetSheetRow("Sheet1", "A1", &header); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		row := []any{fmt.Sprintf("cn%05d", i), fmt.Sprintf("R%02d", i%40), i%42 + 1, 1, fmt.Sprintf("SN%08d", i*7919),
			fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255), fmt.Sprintf("10.200.%d.%d", i>>8&255, i&255), "Acme", "X100", "active"}
		for len(row) < cols {
			row = append(row, fmt.Sprintf("note %d of %d", len(row), i))
		}
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := f.SetSheetRow("Sheet1", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// The reader shows what a spreadsheet program shows for the kinds of cells a device list has:
// text from the shared strings and inline, numbers, true and false, rich text, a formula with
// no value kept, gaps between rows and columns. The library's own reading of the same file is
// the answer.
func TestXLSXReadsWhatASpreadsheetProgramWrote(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetCellValue("Sheet1", "A1", "notes"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.NewSheet("Servers"); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"Name", "U", "Height", "Weight", "In service", "Note", "Big", "Sum"},
		{"cn01", 7, 2, 12.5, true, "fan swapped", int64(123456789012345678), 0.1 + 0.2},
		{},
		{"cn02", 9, 1, nil, false, "line one\nline two", -3, 1e21},
		{"  cn03  ", "U12", "2U", "", "", "_x0041_ stays as typed"},
	}
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow("Servers", cell, &r); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.SetCellRichText("Servers", "F6", []excelize.RichTextRun{{Text: "bold "}, {Text: "and plain"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellFormula("Servers", "G6", "B2*2"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Servers", "Z7", "far right"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Servers", "A9", "after a gap"); err != nil {
		t.Fatal(err)
	}
	// Serials kept as numbers with leading zeros by their format, and a number rounded by "0".
	padded, err := f.NewStyle(&excelize.Style{CustomNumFmt: ptr("00000")})
	if err != nil {
		t.Fatal(err)
	}
	whole, err := f.NewStyle(&excelize.Style{NumFmt: 1})
	if err != nil {
		t.Fatal(err)
	}
	for cell, v := range map[string]any{"B9": 123, "C9": -45, "D9": 2.5, "E9": 1234567} {
		if err := f.SetCellValue("Servers", cell, v); err != nil {
			t.Fatal(err)
		}
	}
	for cell, style := range map[string]int{"B9": padded, "C9": padded, "D9": whole, "E9": padded} {
		if err := f.SetCellStyle("Servers", cell, cell, style); err != nil {
			t.Fatal(err)
		}
	}
	// A sheet the library writes as a stream: its strings go inline, not to the shared ones.
	if _, err := f.NewSheet("Stream"); err != nil {
		t.Fatal(err)
	}
	sw, err := f.NewStreamWriter("Stream")
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range [][]any{{"Name", "Rack"}, {"sw01", "R1"}, {nil, "R2"}, {"sw03", 4}} {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := sw.SetRow(cell, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := sw.Flush(); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []string{"Servers", "Stream"} {
		got, err := ReadTable(context.Background(), "x.xlsx", buf.Bytes(), sheet)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got.Sheets, ",") != "Sheet1,Servers,Stream" || got.Sheet != sheet {
			t.Fatalf("%q %q", got.Sheets, got.Sheet)
		}
		lib, err := f.GetRows(sheet)
		if err != nil {
			t.Fatal(err)
		}
		want, err := shape(&Table{}, lib)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Columns, want.Columns) || got.FirstRow != want.FirstRow || !reflect.DeepEqual(got.Rows, want.Rows) {
			t.Fatalf("%s: read\n%q %d %q\nthe library reads\n%q %d %q", sheet, got.Columns, got.FirstRow, got.Rows, want.Columns, want.FirstRow, want.Rows)
		}
	}
}

// A list as large as lists get is read whole and right, and quickly.
func TestXLSXReadsALargeList(t *testing.T) {
	data := deviceWorkbook(t, 5000, 20)
	start := time.Now()
	tbl, err := ReadTable(context.Background(), "x.xlsx", data, "")
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	if len(tbl.Rows) != 5000 || len(tbl.Columns) != 20 || tbl.Rows[4999][0] != "cn04999" || tbl.Rows[4999][2] != strconv.Itoa(4999%42+1) {
		t.Fatalf("%d rows, %q, last %q", len(tbl.Rows), tbl.Columns, tbl.Rows[len(tbl.Rows)-1])
	}
	t.Logf("%d KB, 5,000 rows of 20 columns, read in %v", len(data)>>10, took)
}

// A stopped request stops the read.
func TestReadTableStopsWithTheRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadTable(ctx, "x.xlsx", deviceWorkbook(t, 3000, 5), ""); err == nil {
		t.Fatal("read on after the request was gone")
	}
	if _, err := ReadTable(ctx, "x.csv", []byte(strings.Repeat("a,b\n", 3000)), ""); err == nil {
		t.Fatal("read on after the request was gone")
	}
}

// A guess over a header of very many names takes no time: each name is folded once.
func TestGuessMappingOverAWideHeader(t *testing.T) {
	cols := make([]string, 400000)
	for i := range cols {
		cols[i] = "a"
	}
	cols[len(cols)-1] = "Serial Number"
	start := time.Now()
	m := GuessMapping(cols)
	took := time.Since(start)
	if m["serial"] != len(cols)-1 {
		t.Fatalf("%v", m)
	}
	// One that looks at each name once for each other one takes minutes.
	limit := 5 * time.Second
	if raceEnabled {
		limit = 10 * time.Second
	}
	if took > limit {
		t.Fatalf("a guess over %d names took %v", len(cols), took)
	}
}
