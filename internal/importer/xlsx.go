package importer

// Reading an XLSX workbook: a zip of XML parts. The file comes from anyone who may import, and a
// workbook of a few kilobytes can unpack to gigabytes, hide a gigabyte between two tags, or name
// one long string from a million cells. So the parts are read once, as a stream, nothing goes to
// disk, and every piece is held to a limit before it is kept: the parts read, each piece of XML,
// each cell, the columns, the rows, and the text of the whole sheet.
//
// A spreadsheet library was used here first. Its limits bounded the size of what it unpacked,
// not what it made of it: it built a new string for every cell that names a shared string, and
// wrote large parts to temporary files, so a 2 MB file took 6 GB.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
)

const (
	// maxParts is the most parts a workbook may have. Excel writes a dozen or two; the zip reader
	// makes a record for every part before anything else can look, and a file of nothing but
	// empty parts took 215 MB that way.
	maxParts = 10000
	// maxUnpacked is the most the parts that are read may unpack to, together: the sheet, the
	// shared strings and the two small parts that say where they are. Reading goes through every
	// byte of them, so this bounds the time a file takes; 60 MB of the cheapest XML, empty cells,
	// takes a few seconds.
	maxUnpacked = 64 << 20
	// maxPiece is the most one piece of XML may take: a tag, or the text between two tags. The
	// XML decoder holds a piece whole, so this bounds what it holds. The longest cell Excel lets
	// anyone type, 32,767 characters with every one escaped as &amp;, is 160 KB; of Korean, 96 KB.
	maxPiece = 256 << 10
	// maxDepth is how deep elements may nest. A sheet goes six deep.
	maxDepth = 64
)

// errUnpacked and the others are what refuses a workbook, written as sentences for people.
var (
	errUnpacked = fmt.Errorf("the workbook unpacks to more than %d MB, more than this server reads", maxUnpacked>>20)
	errPiece    = fmt.Errorf("the workbook has a run of more than %d KB without a tag, which no spreadsheet program writes", maxPiece>>10)
	errDepth    = fmt.Errorf("the workbook nests its XML more than %d deep, which no spreadsheet program writes", maxDepth)
)

// readXLSX reads one sheet of a workbook: the first when sheet is empty.
func readXLSX(ctx context.Context, data []byte, sheet string) (*Table, error) {
	// The zip reader would make a record for every part first: the count is read from the end
	// of the file, where the zip says it, and a file of too many parts is refused unread.
	if n, ok := partCount(data); !ok || n > maxParts {
		return nil, fmt.Errorf("the workbook has more than %d parts, more than this server reads", maxParts)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("the file is not a workbook that can be read: %w", err)
	}
	// The end record counts parts in 16 bits, and the zip reader reads every record there is
	// and compares only those bits: 65,536 more parts than the count said get here. Their
	// records are made by now, but no part is read: a 23 MB file of 524,293 records, about what
	// a request can carry, takes 120 MiB to refuse here.
	if len(zr.File) > maxParts {
		return nil, fmt.Errorf("the workbook has more than %d parts, more than this server reads", maxParts)
	}
	x := &xlsx{ctx: ctx, zr: zr, rows: &rows{ctx: ctx}}
	book, err := x.workbookPart()
	if err != nil {
		return nil, err
	}
	names, targets, err := x.sheets(book)
	if err != nil {
		return nil, err
	}
	t := &Table{Sheets: names}
	if len(names) == 0 {
		return nil, ErrNoTable
	}
	t.Sheet = names[0]
	if sheet != "" {
		found := false
		for _, s := range names {
			found = found || s == sheet
		}
		if !found {
			return nil, fmt.Errorf("the workbook has no sheet %q", sheet)
		}
		t.Sheet = sheet
	}
	part := x.part(targets.sheets[t.Sheet])
	if part == nil {
		return nil, fmt.Errorf("the workbook has no part for the sheet %q", t.Sheet)
	}
	// The shared strings first: the sheet's cells name them by number.
	if s := x.part(targets.sharedStrings); s != nil {
		if err := x.sharedStrings(s); err != nil {
			return nil, err
		}
	}
	// The styles, for the numbers a cell shows with leading zeros.
	if s := x.part(targets.styles); s != nil {
		if err := x.styles(s); err != nil {
			return nil, err
		}
	}
	if err := x.sheet(part); err != nil {
		return nil, err
	}
	return shape(t, x.rows.all)
}

// partCount is how many parts the zip says it has, read from its end record the way the zip
// reader finds it: the last record in the last 65 KiB of the file, whose comment must fit in
// the file and may have bytes after it. A zip64 file, which keeps the count elsewhere, says
// false: a workbook small enough to send needs none of it.
func partCount(data []byte) (int, bool) {
	const endLen = 22
	// The zip reader looks back this far, a little more than the longest comment: a record
	// further back is no end record to it.
	from := max(len(data)-65<<10, 0)
	for i := len(data) - endLen; i >= from; i-- {
		if !bytes.Equal(data[i:i+4], []byte("PK\x05\x06")) {
			continue
		}
		end := data[i : i+endLen]
		if i+endLen+int(binary.LittleEndian.Uint16(end[20:22])) > len(data) {
			// The comment runs past the end: the zip reader looks no further back and says
			// the file is no zip.
			return 0, true
		}
		n := binary.LittleEndian.Uint16(end[10:12])
		size, offset := binary.LittleEndian.Uint32(end[12:16]), binary.LittleEndian.Uint32(end[16:20])
		// These are the values that send the zip reader to the zip64 record.
		if n == 0xffff || size == 0xffff || offset == 0xffffffff {
			return 0, false
		}
		return int(n), true
	}
	// No end record: the zip reader says the file is no zip.
	return 0, true
}

// xlsx is one workbook being read.
type xlsx struct {
	ctx      context.Context
	zr       *zip.Reader
	unpacked uint64
	// strings are the shared strings in blocks of sharedBlock, and count how many there are.
	strings [][]string
	count   int
	// long are the shared strings too long to keep, by number: a cell that names one is
	// refused, and one that nobody names (on another sheet) does not stop the read.
	long map[int]bool
	// zeros is, for each cell style by number, how many digits its numbers show at least: a
	// serial typed as 00123 in a cell formatted 00000 is stored as 123. 0 is no such format.
	zeros []int
	rows  *rows
}

// sharedBlock is how many shared strings one block holds. The table is kept in blocks so that
// it is never copied as it grows: one slice grown by append held its old and new arrays at
// once, and 3 million empty strings, refused at the 64 MB of text they count as, took 217 MiB
// on the way there, 252 MiB under Wine. In blocks of this size they take 71 MiB and 79 MiB.
const sharedBlock = 1 << 14

// addShared keeps the next shared string.
func (x *xlsx) addShared(s string) {
	if x.count%sharedBlock == 0 {
		// A block is made whole (256 KB) so that it never moves; the list of blocks that does
		// grow holds a few hundred at most.
		x.strings = append(x.strings, make([]string, 0, sharedBlock))
	}
	last := len(x.strings) - 1
	x.strings[last] = append(x.strings[last], s)
	x.count++
}

// part finds a part by name. Part names are compared without case, and some programs write
// them with backslashes.
func (x *xlsx) part(name string) *zip.File {
	if name == "" {
		return nil
	}
	for _, f := range x.zr.File {
		if strings.EqualFold(strings.ReplaceAll(f.Name, `\`, "/"), name) {
			return f
		}
	}
	return nil
}

// open opens a part for reading, counting what it unpacks to against the limit. The zip reader
// stops a part that unpacks to more than its size says, so the size is a bound.
func (x *xlsx) open(f *zip.File) (*pieces, error) {
	if f.UncompressedSize64 > maxUnpacked || x.unpacked+f.UncompressedSize64 > maxUnpacked {
		return nil, errUnpacked
	}
	x.unpacked += f.UncompressedSize64
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("the file is not a workbook that can be read: %w", err)
	}
	return newPieces(x.ctx, rc), nil
}

// workbookPart is the workbook's main part, as the package's relationships name it.
func (x *xlsx) workbookPart() (string, error) {
	rels, err := x.relationships("_rels/.rels", "")
	if err != nil {
		return "", err
	}
	for _, r := range rels {
		if strings.HasSuffix(r.kind, "/officeDocument") {
			return r.target, nil
		}
	}
	// A file without them is read where Excel puts the workbook.
	return "xl/workbook.xml", nil
}

// relationship is one entry of a part's relationships, with its target as a part name.
type relationship struct {
	id, kind, target string
}

// relationships reads the relationships part of a part in dir. A missing one is none.
func (x *xlsx) relationships(name, dir string) ([]relationship, error) {
	f := x.part(name)
	if f == nil {
		return nil, nil
	}
	p, err := x.open(f)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	var out []relationship
	for {
		tok, err := p.next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if e, ok := tok.(xml.StartElement); ok && e.Name.Local == "Relationship" {
			// A target outside the package (a link to a web page) is no part.
			if attr(e, "TargetMode") == "External" {
				continue
			}
			out = append(out, relationship{id: attr(e, "Id"), kind: attr(e, "Type"), target: resolve(dir, attr(e, "Target"))})
		}
		if len(out) > maxParts {
			return nil, fmt.Errorf("the workbook has more than %d parts, more than this server reads", maxParts)
		}
	}
}

// resolve turns a relationship's target into a part name: from the package's root when it
// starts with a slash, from the folder of the part it belongs to otherwise.
func resolve(dir, target string) string {
	if strings.HasPrefix(target, "/") {
		return strings.TrimPrefix(path.Clean(target), "/")
	}
	return strings.TrimPrefix(path.Clean(path.Join("/", dir, target)), "/")
}

// targets are the parts the sheets are in, by sheet name, and the shared strings' part.
type targets struct {
	sheets        map[string]string
	sharedStrings string
	styles        string
}

// sheets reads the names of the sheets in their order, and where each one is.
func (x *xlsx) sheets(book string) ([]string, targets, error) {
	dir, file := path.Split(book)
	rels, err := x.relationships(dir+"_rels/"+file+".rels", dir)
	if err != nil {
		return nil, targets{}, err
	}
	byID := map[string]string{}
	tg := targets{sheets: map[string]string{}}
	for _, r := range rels {
		byID[r.id] = r.target
		if strings.HasSuffix(r.kind, "/sharedStrings") {
			tg.sharedStrings = r.target
		}
		if strings.HasSuffix(r.kind, "/styles") {
			tg.styles = r.target
		}
	}
	if tg.sharedStrings == "" {
		tg.sharedStrings = dir + "sharedStrings.xml"
	}
	f := x.part(book)
	if f == nil {
		return nil, targets{}, errors.New("the file is not a workbook that can be read: it has no workbook part")
	}
	p, err := x.open(f)
	if err != nil {
		return nil, targets{}, err
	}
	defer p.Close()
	var names []string
	for {
		tok, err := p.next()
		if errors.Is(err, io.EOF) {
			return names, tg, nil
		}
		if err != nil {
			return nil, targets{}, err
		}
		e, ok := tok.(xml.StartElement)
		if !ok || e.Name.Local != "sheet" {
			continue
		}
		name := attr(e, "name")
		names = append(names, name)
		// The relationship id is r:id, in the namespace of relationships; read by its local name,
		// as the prefix is the writer's choice.
		tg.sheets[name] = byID[attr(e, "id")]
		if len(names) > maxParts {
			return nil, targets{}, fmt.Errorf("the workbook has more than %d sheets, more than this server reads", maxParts)
		}
	}
}

// sharedStrings reads the workbook's table of strings, which cells name by number. Each string
// counts against the text a sheet may hold, as the cells do.
func (x *xlsx) sharedStrings(f *zip.File) error {
	p, err := x.open(f)
	if err != nil {
		return err
	}
	defer p.Close()
	var text strings.Builder
	long := false
	for {
		tok, err := p.next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if e.Name.Local == "si" {
				text.Reset()
				long = false
			}
		case xml.CharData:
			// The text of a string is in its t, or in the t of each of its runs; the t of a
			// phonetic run (rPh) is a reading aid, not the string. Text is inside at(1).
			if p.at(1) != "t" || !(p.at(2) == "si" || (p.at(2) == "r" && p.at(3) == "si")) || long {
				continue
			}
			if text.Len()+len(e) > maxCell {
				long = true
				continue
			}
			text.Write(e)
		case xml.EndElement:
			if e.Name.Local != "si" {
				continue
			}
			s := unescapeX(text.String())
			if long {
				if x.long == nil {
					x.long = map[int]bool{}
				}
				x.long[x.count] = true
				s = ""
			}
			if err := x.rows.charge(textCost(s)); err != nil {
				return err
			}
			x.addShared(s)
		}
	}
}

// maxStyles is the most cell styles read; Excel allows 64,000.
const maxStyles = 1 << 16

// styles reads which cell styles show numbers with leading zeros: those whose format is only
// zeros, such as 00000, and the built-in format 1, which is 0. Other formats (dates, money,
// percentages) are not applied: a device list has none of them in the fields it fills.
func (x *xlsx) styles(f *zip.File) error {
	p, err := x.open(f)
	if err != nil {
		return err
	}
	defer p.Close()
	// Format 1 is "0"; the others a workbook defines are in numFmts, before the cell styles.
	widths := map[string]int{"1": 1}
	for {
		tok, err := p.next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		e, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch {
		case e.Name.Local == "numFmt" && p.at(2) == "numFmts":
			if code := attr(e, "formatCode"); code != "" && strings.Trim(code, "0") == "" && len(code) <= 30 {
				widths[attr(e, "numFmtId")] = len(code)
			}
		case e.Name.Local == "xf" && p.at(2) == "cellXfs" && len(x.zeros) < maxStyles:
			x.zeros = append(x.zeros, widths[attr(e, "numFmtId")])
		}
	}
}

// sheet reads the rows of a sheet into x.rows. Rows the sheet skips are blank rows, so that
// row numbers stay the sheet's.
func (x *xlsx) sheet(f *zip.File) error {
	p, err := x.open(f)
	if err != nil {
		return err
	}
	defer p.Close()
	var (
		row      []string
		rowNum   int
		col      int
		ref      string
		kind     string
		text     strings.Builder
		reading  bool
		inRow    bool
		lastRow  int
		cellLong bool
		style    int
	)
	for {
		tok, err := p.next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch e := tok.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "row":
				rowNum = lastRow + 1
				// A row number that does not count up is taken as the next row.
				if n, err := strconv.Atoi(attr(e, "r")); err == nil && n > lastRow {
					rowNum = n
				}
				if rowNum > MaxRows+1 {
					return fmt.Errorf("the sheet has more than %d rows", MaxRows)
				}
				for lastRow+1 < rowNum {
					if err := x.rows.add(nil); err != nil {
						return err
					}
					lastRow++
				}
				row, col, inRow = row[:0], 0, true
			case "c":
				col++
				if r := attr(e, "r"); r != "" {
					c, ok := columnOf(r)
					if !ok {
						return fmt.Errorf("the sheet has a cell named %q, which is no cell", short(r))
					}
					col = c
				}
				ref = colName(col) + strconv.Itoa(rowNum)
				kind, reading, cellLong = attr(e, "t"), false, false
				style, _ = strconv.Atoi(attr(e, "s"))
				text.Reset()
			case "v":
				// At a start tag the element itself is at(1): the value of a cell is its own v.
				reading = p.at(2) == "c"
			case "t":
				// An inline string's text, in its t or in the t of its runs, not of a phonetic run.
				reading = p.at(2) == "is" || (p.at(2) == "r" && p.at(3) == "is")
			}
		case xml.CharData:
			if !reading || cellLong {
				continue
			}
			if text.Len()+len(e) > maxCell {
				cellLong = true
				continue
			}
			text.Write(e)
		case xml.EndElement:
			switch e.Name.Local {
			case "v", "t":
				reading = false
			case "c":
				if cellLong {
					return fmt.Errorf("cell %s holds more than %d KB of text", ref, maxCell>>10)
				}
				v, err := x.value(kind, text.String(), ref, style)
				if err != nil {
					return err
				}
				if v == "" {
					continue
				}
				// Cells far out with nothing in them are formatting; one with a value is data
				// this server would not read, and is said rather than dropped.
				if col > MaxColumns {
					return fmt.Errorf("cell %s holds a value past column %s, the last column this server reads", ref, colName(MaxColumns))
				}
				for len(row) < col-1 {
					row = append(row, "")
				}
				if len(row) >= col {
					row[col-1] = v
				} else {
					row = append(row, v)
				}
			case "row":
				if !inRow {
					continue
				}
				if err := x.rows.add(row); err != nil {
					return err
				}
				lastRow, inRow = rowNum, false
			case "sheetData":
				return nil
			}
		}
	}
}

// value is what a cell shows, from its type and the text of its value.
func (x *xlsx) value(kind, text, ref string, style int) (string, error) {
	switch kind {
	case "s":
		if strings.TrimSpace(text) == "" {
			return "", nil
		}
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || n < 0 || n >= x.count {
			return "", fmt.Errorf("cell %s names shared string %s, which the workbook does not have", ref, short(text))
		}
		if x.long[n] {
			return "", fmt.Errorf("cell %s holds more than %d KB of text", ref, maxCell>>10)
		}
		return x.strings[n/sharedBlock][n%sharedBlock], nil
	case "inlineStr", "str":
		return unescapeX(text), nil
	case "b":
		switch strings.TrimSpace(text) {
		case "1":
			return "TRUE", nil
		case "0":
			return "FALSE", nil
		}
		return text, nil
	case "e", "d":
		return text, nil
	}
	if style >= 0 && style < len(x.zeros) && x.zeros[style] > 0 {
		return zeros(text, x.zeros[style]), nil
	}
	return general(text), nil
}

// zeros writes a number as a whole number of at least width digits, as a format of zeros
// shows it: 123 in 00000 is 00123, and 2.5 in 0 is 3.
func zeros(text string, width int) string {
	f, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	// Past 15 digits a number is not whole digits any more; it is shown in General.
	if err != nil || math.Abs(f) >= 1e15 {
		return general(text)
	}
	n := int64(math.Round(math.Abs(f)))
	s := fmt.Sprintf("%0*d", width, n)
	if f < 0 && n != 0 {
		s = "-" + s
	}
	return s
}

// general writes a number the way a spreadsheet shows it in its General form: 12, not 12.0 or
// 1.2E1, and with at most the 15 digits a spreadsheet keeps, so that 0.1+0.2 shows as 0.3. A
// number's own format (a date, leading zeros) is not applied: what is stored is what comes.
func general(text string) string {
	t := strings.TrimSpace(text)
	f, err := strconv.ParseFloat(t, 64)
	if err != nil || t == "" {
		return text
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	digits := strings.Trim(strings.NewReplacer("-", "", ".", "").Replace(s), "0")
	if len(digits) > 15 {
		return strconv.FormatFloat(f, 'G', 15, 64)
	}
	return s
}

// unescapeX undoes the _xHHHH_ form a workbook uses for characters XML cannot hold (a line feed
// typed in a cell is _x000D_ in some files), and _x005F_ for an underscore that starts one.
func unescapeX(s string) string {
	if !strings.Contains(s, "_x") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '_' && i+7 <= len(s) && s[i+1] == 'x' && s[i+6] == '_' {
			if n, err := strconv.ParseUint(s[i+2:i+6], 16, 16); err == nil {
				b.WriteRune(rune(n))
				i += 6
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// columnOf reads the column of a cell's name: A1 is 1, AA7 is 27. A spreadsheet has 16,384
// columns, XFD the last.
func columnOf(ref string) (int, bool) {
	n, letters := 0, 0
	for _, c := range ref {
		switch {
		case c >= 'A' && c <= 'Z':
			n = n*26 + int(c-'A') + 1
		case c >= 'a' && c <= 'z':
			n = n*26 + int(c-'a') + 1
		case c >= '0' && c <= '9' || c == '$':
			continue
		default:
			return 0, false
		}
		if letters++; letters > 3 {
			return 0, false
		}
	}
	return n, n >= 1 && n <= 16384
}

// colName is the letters of a column: 1 is A, 27 is AA.
func colName(n int) string {
	var b []byte
	for n > 0 {
		n--
		b = append([]byte{byte('A' + n%26)}, b...)
		n /= 26
	}
	return string(b)
}

// attr is an attribute's value by its local name, whatever its prefix.
func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// pieces reads the XML of a part one piece at a time, and knows which elements it is in. A
// piece larger than maxPiece, or elements deeper than maxDepth, stop the read.
type pieces struct {
	ctx   context.Context
	rc    io.ReadCloser
	lim   *pieceLimit
	dec   *xml.Decoder
	stack []string
	n     int
}

func newPieces(ctx context.Context, rc io.ReadCloser) *pieces {
	lim := &pieceLimit{r: rc}
	dec := xml.NewDecoder(lim)
	// Only UTF-8, which is what spreadsheet programs write; no entities but XML's own.
	dec.CharsetReader = nil
	return &pieces{ctx: ctx, rc: rc, lim: lim, dec: dec}
}

func (p *pieces) Close() error { return p.rc.Close() }

// next is the next piece. Raw: no checking that end tags match and no namespaces, so the
// decoder keeps no list of open elements of its own; this one keeps a short one.
func (p *pieces) next() (xml.Token, error) {
	// A part of many small pieces is checked for a request that is gone now and then.
	if p.n++; p.n%(1<<16) == 0 {
		if err := p.ctx.Err(); err != nil {
			return nil, err
		}
	}
	p.lim.n = 0
	tok, err := p.dec.RawToken()
	if err != nil {
		if errors.Is(err, errPiece) || errors.Is(err, io.EOF) {
			return nil, err
		}
		return nil, fmt.Errorf("the file is not a workbook that can be read: %w", err)
	}
	switch e := tok.(type) {
	case xml.StartElement:
		if len(p.stack) >= maxDepth {
			return nil, errDepth
		}
		p.stack = append(p.stack, e.Name.Local)
	case xml.EndElement:
		if len(p.stack) > 0 {
			p.stack = p.stack[:len(p.stack)-1]
		}
	}
	return tok, nil
}

// at is the element n levels up the list of open elements: after a start tag, 1 is that
// element; after text, 1 is the element the text is in.
func (p *pieces) at(n int) string {
	if n > len(p.stack) {
		return ""
	}
	return p.stack[len(p.stack)-n]
}

// pieceLimit counts what the decoder reads since the last piece and stops it past maxPiece:
// the decoder holds a piece whole until it ends, so a gigabyte without a tag would be held.
type pieceLimit struct {
	r io.Reader
	n int
}

func (l *pieceLimit) Read(b []byte) (int, error) {
	if l.n >= maxPiece {
		return 0, errPiece
	}
	if len(b) > maxPiece-l.n {
		b = b[:maxPiece-l.n]
	}
	n, err := l.r.Read(b)
	l.n += n
	return n, err
}
