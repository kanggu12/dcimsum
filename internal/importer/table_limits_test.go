package importer

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// Files that are small to send and large to read: each is read in a process of its own, so that
// the memory it takes is its own, and that process is stopped when it takes more than a server
// can give. Every one must be refused or read within the limits, in memory, time and disk.

// The bounds the files are held to. A server reading one of them takes at most this much more
// memory from the system, takes at most this long, and writes nothing to disk.
const (
	// Measured: the heaviest takes about 110 MB.
	boundMemory = 256 << 20
	boundTime   = 20 * time.Second
	// The race detector makes the same work several times slower.
	boundTimeRace = 120 * time.Second
	// A process past this is stopped: the container the tests run in has 8 GiB, and a reader
	// without limits takes all of it with these files.
	stopAt = 3 << 30
)

// sheetHead and sheetTail are a worksheet's opening and closing; the rows go between.
const (
	sheetHead = `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`
	sheetTail = `</sheetData></worksheet>`
)

// workbook writes the parts every workbook has around one sheet, and the shared strings when
// sst is not empty.
func workbook(t *testing.T, z *zip.Writer, sst string) {
	t.Helper()
	put := func(name, body string) {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	put("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`)
	put("_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
	put("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	rels := `<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>`
	if sst != "" {
		rels += `<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/>`
		put("xl/sharedStrings.xml", `<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`+sst+`</sst>`)
	}
	put("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+rels+`</Relationships>`)
}

// repeated writes a deflated part that holds head, then n copies of chunk, then tail. The
// chunk is compressed once by a writer of its own, so its blocks refer to nothing before them
// and the same bytes stand for every copy: gigabytes take no time to make. claim, when not 0,
// is the size the zip says the part unpacks to, in place of the true one.
func repeated(t *testing.T, z *zip.Writer, name, head string, chunk []byte, n int, tail string, claim ...uint64) {
	t.Helper()
	deflate := func(b []byte, last bool) []byte {
		var buf bytes.Buffer
		w, _ := flate.NewWriter(&buf, flate.BestCompression)
		w.Write(b)
		// A flush ends on a whole byte without ending the stream; the last piece ends it.
		if last {
			w.Close()
		} else {
			w.Flush()
		}
		return buf.Bytes()
	}
	h, c, tl := deflate([]byte(head), false), deflate(chunk, false), deflate([]byte(tail), true)
	crc := crc32.ChecksumIEEE([]byte(head))
	for range n {
		crc = crc32.Update(crc, crc32.IEEETable, chunk)
	}
	crc = crc32.Update(crc, crc32.IEEETable, []byte(tail))
	size := uint64(len(head) + n*len(chunk) + len(tail))
	if len(claim) > 0 {
		size = claim[0]
	}
	w, err := z.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Deflate, CRC32: crc,
		CompressedSize64: uint64(len(h) + n*len(c) + len(tl)), UncompressedSize64: size})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(h)
	for range n {
		w.Write(c)
	}
	w.Write(tl)
}

// tableFile is one file of the test and what reading it must come to.
type tableFile struct {
	name string
	// make writes a workbook's parts, or file is the whole file.
	make func(t *testing.T, z *zip.Writer)
	file func(t *testing.T) []byte
	// refused is a word of the error when the file must be refused; rows otherwise.
	refused string
	rows    int
}

var tableFiles = []tableFile{
	{name: "2 GiB of zeros in a part nobody reads", rows: 1, make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		w, _ := z.Create("xl/worksheets/sheet1.xml")
		io.WriteString(w, sheetHead+`<row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>n1</t></is></c></row>`+sheetTail)
		repeated(t, z, "xl/media/image1.bin", "", make([]byte, 1<<20), 2048, "")
	}},
	{name: "3,000 rows of one cell in the last column", refused: "column", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		w, _ := z.Create("xl/worksheets/sheet1.xml")
		io.WriteString(w, sheetHead)
		for i := 1; i <= 3000; i++ {
			fmt.Fprintf(w, `<row r="%d"><c r="XFD%d" t="inlineStr"><is><t>a</t></is></c></row>`, i, i)
		}
		io.WriteString(w, sheetTail)
	}},
	{name: "a cell of 256 MiB", refused: "unpacks", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml",
			sheetHead+`<row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>`,
			bytes.Repeat([]byte("A"), 1<<20), 256, `</t></is></c></row>`+sheetTail)
	}},
	{name: "3 GiB of spaces between two rows", refused: "unpacks", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml",
			sheetHead+`<row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c></row>`,
			bytes.Repeat([]byte(" "), 1<<20), 3072, `<row r="2"><c r="A2" t="inlineStr"><is><t>n1</t></is></c></row>`+sheetTail)
	}},
	{name: "20,000 rows of 500 cells", refused: "unpacks", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml", sheetHead,
			[]byte("<row>"+strings.Repeat(`<c t="inlineStr"><is><t>a</t></is></c>`, 500)+"</row>"), 20000, sheetTail)
	}},
	// A cell that names a shared string is a few bytes; a reader that copies the string for every
	// such cell turns them into gigabytes.
	{name: "a long shared string named by 200,000 cells", refused: "MB of text", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "<si><t>name</t></si><si><t>"+strings.Repeat("B", 30000)+"</t></si>")
		repeated(t, z, "xl/worksheets/sheet1.xml", sheetHead+`<row><c t="s"><v>0</v></c></row>`,
			[]byte("<row>"+strings.Repeat(`<c t="s"><v>1</v></c>`, 10)+"</row>"), 20000, sheetTail)
	}},
	// Every part costs the zip reader its own record, whatever is in it.
	{name: "200,000 empty parts", refused: "parts", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		w, _ := z.Create("xl/worksheets/sheet1.xml")
		io.WriteString(w, sheetHead+`<row><c t="inlineStr"><is><t>name</t></is></c></row>`+sheetTail)
		for i := range 200000 {
			if _, err := z.CreateHeader(&zip.FileHeader{Name: "p" + strconv.Itoa(i), Method: zip.Store}); err != nil {
				t.Fatal(err)
			}
		}
	}},
	// The end record counts parts in 16 bits: 524,288 more parts than it says, about what a
	// request can carry, look like 5.
	{name: "524,288 parts more than the end record says", refused: "parts", file: func(t *testing.T) []byte {
		return withEmptyRecords(t, 8<<16)
	}},
	// The most a sheet may unpack to, all of it empty cells: the time a reader needs to go
	// through what it lets in.
	{name: "60 MiB of empty cells", rows: 0, make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml", sheetHead+`<row><c t="inlineStr"><is><t>name</t></is></c></row>`,
			[]byte("<row>"+strings.Repeat(`<c/>`, 1000)+"</row>"), 15000, sheetTail)
	}},
	// The same files made to fit under the size a workbook may unpack to: the limits of the read
	// itself must stop them.
	{name: "a cell of 40 MiB", refused: "without a tag", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml",
			sheetHead+`<row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>`,
			bytes.Repeat([]byte("A"), 1<<20), 40, `</t></is></c></row>`+sheetTail)
	}},
	{name: "40 MiB of spaces between two rows", refused: "without a tag", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml",
			sheetHead+`<row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c></row>`,
			bytes.Repeat([]byte(" "), 1<<20), 40, `<row r="2"><c r="A2" t="inlineStr"><is><t>n1</t></is></c></row>`+sheetTail)
	}},
	{name: "a cell of 1 MiB in pieces", refused: "KB of text", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml",
			sheetHead+`<row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>`,
			[]byte(strings.Repeat("A", 1000)+"<!---->"), 1024, `</t></is></c></row>`+sheetTail)
	}},
	{name: "4 million cells of one digit", refused: "MB of text", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml", sheetHead+`<row><c t="inlineStr"><is><t>name</t></is></c></row>`,
			[]byte("<row>"+strings.Repeat(`<c><v>1</v></c>`, 400)+"</row>"), 10000, sheetTail)
	}},
	// Shared strings are kept whether a cell names them or not: each is counted against the
	// text of the sheet as it is read. Three million empty ones unpack to 15 MB, well under what
	// a workbook may unpack to, and would take 72 MB to keep.
	{name: "3 million empty shared strings", refused: "MB of text", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "<si><t>name</t></si>"+strings.Repeat("<si/>", 3_000_000))
		w, _ := z.Create("xl/worksheets/sheet1.xml")
		io.WriteString(w, sheetHead+`<row><c t="s"><v>0</v></c></row>`+sheetTail)
	}},
	{name: "elements 100,000 deep", refused: "deep", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml", sheetHead, []byte("<x>"), 100000, sheetTail)
	}},
	{name: "a part that unpacks to far more than it says", refused: "not a workbook", make: func(t *testing.T, z *zip.Writer) {
		workbook(t, z, "")
		repeated(t, z, "xl/worksheets/sheet1.xml", sheetHead+`<row><c t="inlineStr"><is><t>name</t></is></c></row>`,
			bytes.Repeat([]byte(" "), 1<<20), 1024, sheetTail, 1<<10)
	}},
	// A list as a spreadsheet program writes it, as large as lists get: read whole.
	{name: "5,000 devices in 20 columns, as a spreadsheet program writes them", rows: 5000, file: func(t *testing.T) []byte {
		return deviceWorkbook(t, 5000, 20)
	}},
	// As many rows as are read, in 10 columns: the most rows reach the limit of rows, not of
	// the unpacked size or of the text.
	{name: "20,000 devices in 10 columns, as a spreadsheet program writes them", rows: MaxRows, file: func(t *testing.T) []byte {
		return deviceWorkbook(t, MaxRows, 10)
	}},
	// CSV: the reader splits a line into all its cells before anything can look at them, and a
	// row was made as long as the names.
	{name: "a CSV line of 12 million commas", refused: "cells", file: func(t *testing.T) []byte {
		return append([]byte("name"), bytes.Repeat([]byte(","), 12<<20)...)
	}},
	{name: "a CSV header of 400,000 names", refused: "cells", file: func(t *testing.T) []byte {
		return []byte(strings.Repeat("a,", 399999) + "a\nx\n")
	}},
	// A value further right than the columns read is refused with its place, not dropped.
	{name: "a CSV row with a value in column 513", refused: "past column", file: func(t *testing.T) []byte {
		return []byte("name\nn1" + strings.Repeat(",", MaxColumns) + "far\n")
	}},
	{name: "20,000 short CSV rows under 512 names", rows: MaxRows, file: func(t *testing.T) []byte {
		var b bytes.Buffer
		for i := range 512 {
			fmt.Fprintf(&b, "c%d,", i)
		}
		b.WriteString("\n")
		for i := range MaxRows {
			fmt.Fprintf(&b, "n%d\n", i)
		}
		return b.Bytes()
	}},
}

// zipped is a workbook made of the parts make writes.
func zipped(t *testing.T, make func(t *testing.T, z *zip.Writer)) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	make(t, z)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestTableFilesStayWithinBounds reads each file in a process of its own and holds it to the
// bounds. The process reports its own memory: what the Go runtime took from the system while
// reading, which the race detector does not add to.
func TestTableFilesStayWithinBounds(t *testing.T) {
	if os.Getenv("DCIMSUM_TABLE_FILE") != "" {
		t.Skip("in the process that reads one file")
	}
	if storetest.Server() {
		t.Skip("reads files and asks no database, and is timed, which a database beside it would change")
	}
	dir := t.TempDir()
	for i, f := range tableFiles {
		t.Run(f.name, func(t *testing.T) {
			var data []byte
			if f.file != nil {
				data = f.file(t)
			} else {
				data = zipped(t, f.make)
			}
			path := filepath.Join(dir, fmt.Sprintf("file%d", i))
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			res := readInChild(t, path)
			t.Logf("%d KB file: %s", len(data)>>10, res.line)
			if f.refused != "" {
				if !strings.Contains(res.err, f.refused) {
					t.Errorf("refused with %q, want an error about %q", res.err, f.refused)
				}
			} else if res.err != "" || res.rows != f.rows {
				t.Errorf("read %d rows with error %q, want %d rows", res.rows, res.err, f.rows)
			}
			if res.memory > boundMemory {
				t.Errorf("took %d MiB more memory, the bound is %d MiB", res.memory>>20, boundMemory>>20)
			}
			if limit := boundTimeFor(); res.took > limit {
				t.Errorf("took %v, the bound is %v", res.took, limit)
			}
			if res.disk > 0 {
				t.Errorf("wrote %d bytes to the temporary folder", res.disk)
			}
		})
	}
}

func boundTimeFor() time.Duration {
	if raceEnabled {
		return boundTimeRace
	}
	return boundTime
}

// childResult is what the reading process reported, and what was seen of it from outside.
type childResult struct {
	line   string
	err    string
	rows   int
	memory int64
	took   time.Duration
	disk   int64
}

// readInChild runs this test binary again to read one file, watches its memory and its
// temporary folder, and stops it when it takes too much.
func readInChild(t *testing.T, path string) childResult {
	t.Helper()
	tmp := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestTableFileChild$", "-test.v")
	cmd.Env = append(os.Environ(), "DCIMSUM_TABLE_FILE="+path, "TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var res childResult
	var stopped string
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	deadline := time.Now().Add(boundTimeFor() + 60*time.Second)
wait:
	for {
		select {
		case <-done:
			break wait
		case <-tick.C:
			res.disk = max(res.disk, folderBytes(tmp))
			if rss := residentBytes(cmd.Process.Pid); rss > stopAt && stopped == "" {
				stopped = fmt.Sprintf("stopped at %d MiB of memory", rss>>20)
				cmd.Process.Kill()
			}
			if time.Now().After(deadline) && stopped == "" {
				stopped = "stopped after " + time.Since(deadline.Add(-boundTimeFor()-60*time.Second)).Round(time.Second).String()
				cmd.Process.Kill()
			}
		}
	}
	res.disk = max(res.disk, folderBytes(tmp))
	if stopped != "" {
		t.Fatalf("the reading process was %s; its output: %s", stopped, out.String())
	}
	sc := bufio.NewScanner(&out)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "RESULT ") {
			continue
		}
		res.line = strings.TrimPrefix(line, "RESULT ")
		var mem, took int64
		var errText string
		for _, kv := range strings.Split(res.line, "\t") {
			k, v, _ := strings.Cut(kv, "=")
			switch k {
			case "memory":
				mem, _ = strconv.ParseInt(v, 10, 64)
			case "took_ms":
				took, _ = strconv.ParseInt(v, 10, 64)
			case "rows":
				res.rows, _ = strconv.Atoi(v)
			case "err":
				errText, _ = strconv.Unquote(v)
			}
		}
		res.memory, res.took, res.err = mem, time.Duration(took)*time.Millisecond, errText
		// Held to the time it worked when that is shorter: on a computer busy with other things
		// the clock also counts the wait for a processor, 22 s for a file that takes 5.
		if p := cmd.ProcessState; p != nil {
			res.took = min(res.took, p.UserTime()+p.SystemTime())
		}
		return res
	}
	t.Fatalf("the reading process gave no result: %s", out.String())
	return res
}

// TestTableFileChild is the reading process: it reads the file it is given and reports.
func TestTableFileChild(t *testing.T) {
	path := os.Getenv("DCIMSUM_TABLE_FILE")
	if path == "" {
		t.Skip("only run by TestTableFilesStayWithinBounds")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	hwm := highWater()
	start := time.Now()
	tbl, err := ReadTable(context.Background(), "x.xlsx", data, "")
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	rows, errText := 0, ""
	if tbl != nil {
		rows = len(tbl.Rows)
	}
	if err != nil {
		errText = err.Error()
	}
	// Sys only grows: it is the most the runtime held at once. VmHWM is the same seen by the
	// system, where there is one.
	fmt.Printf("RESULT memory=%d\ttook_ms=%d\trows=%d\tvmhwm_growth_kb=%d\terr=%s\n",
		after.Sys-before.Sys, took.Milliseconds(), rows, highWater()-hwm, strconv.Quote(errText))
}

// folderBytes is the size of the files in a folder and under it.
func folderBytes(dir string) int64 {
	var n int64
	filepath.Walk(dir, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// residentBytes is a process's memory in use, on a system that says (Linux); 0 elsewhere.
func residentBytes(pid int) int64 {
	return statusKB(fmt.Sprintf("/proc/%d/status", pid), "VmRSS:") << 10
}

// highWater is the most memory this process has held, in KB, where the system says.
func highWater() int64 {
	return statusKB("/proc/self/status", "VmHWM:")
}

func statusKB(path, key string) int64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, key); ok {
			n, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			return n
		}
	}
	return 0
}
