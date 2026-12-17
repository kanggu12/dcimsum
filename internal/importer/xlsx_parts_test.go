package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

// oneSheet is a workbook of one sheet with a name and one device, made with z's options.
func oneSheet(t *testing.T, z *zip.Writer) {
	t.Helper()
	workbook(t, z, "")
	w, err := z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, sheetHead+`<row><c t="inlineStr"><is><t>name</t></is></c></row><row><c t="inlineStr"><is><t>n1</t></is></c></row>`+sheetTail)
}

// withEmptyRecords is a workbook whose central directory holds extra more records than its end
// record says, modulo 65,536: the end record counts records in 16 bits, and the zip reader reads
// every record there is and compares only those 16 bits with it.
func withEmptyRecords(t *testing.T, extra int) []byte {
	t.Helper()
	data := zipped(t, oneSheet)
	end := data[len(data)-22:]
	if !bytes.Equal(end[:4], []byte("PK\x05\x06")) {
		t.Fatal("no end record")
	}
	records := int(binary.LittleEndian.Uint16(end[10:12]))
	size := binary.LittleEndian.Uint32(end[12:16])
	offset := binary.LittleEndian.Uint32(end[16:20])
	head := data[:offset]
	dir := append([]byte(nil), data[offset:offset+size]...)
	// An empty record: no name, stored, no bytes, at the first part's place.
	rec := make([]byte, 46)
	copy(rec, "PK\x01\x02")
	binary.LittleEndian.PutUint16(rec[4:], 20)
	binary.LittleEndian.PutUint16(rec[6:], 20)
	for range extra {
		dir = append(dir, rec...)
	}
	out := append(append([]byte(nil), head...), dir...)
	e := make([]byte, 22)
	copy(e, "PK\x05\x06")
	binary.LittleEndian.PutUint16(e[8:], uint16(records+extra))
	binary.LittleEndian.PutUint16(e[10:], uint16(records+extra))
	binary.LittleEndian.PutUint32(e[12:], uint32(len(dir)))
	binary.LittleEndian.PutUint32(e[16:], uint32(len(head)))
	return append(out, e...)
}

// A workbook of 65,536 parts more than its end record says is refused for its parts: the count
// read from the end record alone let it through, and the zip reader made a record for each.
func TestPartCountThatWraps(t *testing.T) {
	data := withEmptyRecords(t, 1<<16)
	if n, _ := partCount(data); n > maxParts {
		t.Fatalf("the end record says %d parts; the file was not made as meant", n)
	}
	_, err := ReadTable(context.Background(), "list.xlsx", data, "")
	if err == nil || !strings.Contains(err.Error(), "parts") {
		t.Fatalf("a workbook of %d parts: %v", 1<<16+5, err)
	}
}

// partCount reads the end record the zip reader reads: the last one in the last 65 KiB, with
// bytes after its comment allowed. One it did not find counted as no parts, and the zip
// reader then read every record of a file past the limit.
func TestPartCountFindsTheEndTheZipReaderFinds(t *testing.T) {
	cases := map[string]struct {
		comment int
		after   int
	}{
		"no comment":                          {0, 0},
		"a comment":                           {100, 0},
		"bytes after the comment":             {100, 600},
		"the longest comment":                 {0xffff, 0},
		"the longest comment and bytes after": {0xffff, 600},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			data := zipped(t, func(t *testing.T, z *zip.Writer) {
				oneSheet(t, z)
				if err := z.SetComment(strings.Repeat("c", c.comment)); err != nil {
					t.Fatal(err)
				}
			})
			data = append(data, make([]byte, c.after)...)
			zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatalf("the zip reader does not read the file: %v", err)
			}
			if n, ok := partCount(data); !ok || n != len(zr.File) {
				t.Fatalf("partCount says %d, %v; the zip reader read %d parts", n, ok, len(zr.File))
			}
		})
	}
}
