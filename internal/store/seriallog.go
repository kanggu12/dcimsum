package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What the serial ports of devices print, for those that are set to have it kept (serial_log). It is stored
// as it came, with the control codes of the terminal in it, and made into lines when it is read: a code may
// begin at the end of one row and end in the next.

const (
	// SerialMost is how much is kept of one device, whatever the days say: a machine that prints without end
	// fills a gigabyte in a day at the speed of a serial line.
	SerialMost = 16 << 20
	// serialRows is how many rows are, for a port that prints a little all the time.
	serialRows = 100_000
	// serialPage is about how much a page of it is made of, and serialLines how many lines a search gives.
	serialPage  = 128 << 10
	serialLines = 1000
	// serialLine is the longest line there is; a longer one goes on in the next.
	serialLine = 2000
)

// SerialPort is a device whose serial port is to be kept.
type SerialPort struct {
	ID   int64
	Name string
	// To is where its port is: the BMC's address and the hosts on the way there. Version is another one when
	// the device, that way or a credential was changed, whatever of it.
	To, Version string
}

const serialPorts = `SELECT d.id, d.name, d.version, ifnull(d.bmc_address, ''), ifnull(d.bmc_ssh_port, 0), ifnull(p.version, 0),
	ifnull((SELECT group_concat(h.host || ':' || h.port, ' ' ORDER BY h.seq) FROM access_path_hops h WHERE h.path_id = d.bmc_access_path_id), '')
	FROM devices d LEFT JOIN access_paths p ON p.id = d.bmc_access_path_id WHERE `

func readSerialPorts(ctx context.Context, q querier, where string, args ...any) ([]SerialPort, error) {
	rows, err := q.QueryContext(ctx, serialPorts+where, args...)
	if err != nil {
		return nil, err
	}
	var out []SerialPort
	for rows.Next() {
		var p SerialPort
		var version, port, path int64
		var address, hops string
		if err := rows.Scan(&p.ID, &p.Name, &version, &address, &port, &path, &hops); err != nil {
			rows.Close()
			return nil, err
		}
		p.To, p.Version = fmt.Sprintf("%s %d %s", strings.TrimSpace(address), port, hops), fmt.Sprintf("%d.%d", version, path)
		out = append(out, p)
	}
	return out, closeRows(rows)
}

// SerialPorts are the devices whose serial port is to be kept and that have a BMC to reach it by.
func (s *Store) SerialPorts(ctx context.Context) ([]SerialPort, error) {
	out, err := readSerialPorts(ctx, s.Read(), "d.serial_log = 1 AND ifnull(d.bmc_address, '') <> '' AND d.bmc_protocol <> 'none' ORDER BY d.id")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	// One stamp for all credentials: to find which of them each device gets takes longer than a try of the few
	// that failed. A secret read from a secret store has another time when it was changed there.
	var n, versions, changed, rules, own int64
	if err := s.Read().QueryRowContext(ctx, `SELECT count(*), ifnull(sum(version), 0), ifnull(max(secret_at), 0),
		(SELECT ifnull(sum(version), 0) + count(*) FROM credential_rules), (SELECT count(*) FROM device_credentials) FROM credentials`).Scan(&n, &versions, &changed, &rules, &own); err != nil {
		return nil, err
	}
	stamp := fmt.Sprintf(" %d.%d.%d.%d.%d", n, versions, changed, rules, own)
	for i := range out {
		out[i].Version += stamp
	}
	return out, nil
}

// SerialTo is where the serial port of a device is, as SerialPorts has it.
func (s *Store) SerialTo(ctx context.Context, device int64) (string, error) {
	out, err := readSerialPorts(ctx, s.Read(), "d.id = ?", device)
	if err != nil || len(out) == 0 {
		return "", err
	}
	return out[0].To, nil
}

// AddSerial stores what a serial port printed. A device that was deleted meanwhile has nowhere to put it.
func (s *Store) AddSerial(ctx context.Context, device int64, at model.Millis, b []byte) error {
	return s.Write(MayBeLost(ctx), func(tx *sql.Tx) error {
		if ok, err := exists(ctx, tx, "devices", device); err != nil || !ok {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO serial_log (device_id, at, data) VALUES (?, ?, ?)", device, at, b)
		return err
	})
}

// TrimSerial deletes the oldest of a device past what is kept of one.
func (s *Store) TrimSerial(ctx context.Context, device int64) error {
	rows, err := s.Read().QueryContext(ctx, "SELECT id, length(data) FROM serial_log WHERE device_id = ? ORDER BY id DESC", device)
	if err != nil {
		return err
	}
	var last, all, n int64
	for rows.Next() {
		var id, size int64
		if err := rows.Scan(&id, &size); err != nil {
			rows.Close()
			return err
		}
		if all, n = all+size, n+1; all > SerialMost || n > serialRows {
			last = id
			break
		}
	}
	if err := closeRows(rows); err != nil || last == 0 {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM serial_log WHERE device_id = ? AND id <= ?", device, last)
		return err
	})
}

// SerialLine is a line that a serial port printed, with when it began.
type SerialLine struct {
	At   model.Millis `json:"at"`
	Text string       `json:"text"`
}

// SerialPage is a part of what a device printed, in the order it did.
type SerialPage struct {
	Lines []SerialLine `json:"lines" nullable:"false"`
	// Before is where the part before this one ends.
	Before int64 `json:"before" doc:"Give it as before for what was printed before this; 0 when this is the first of it."`
}

// SerialLog is the last part of what a device printed, before a place when one is given. With words to look
// for it is the last lines that have them, of all that is kept.
func (s *Store) SerialLog(ctx context.Context, device, before int64, find string) (*SerialPage, error) {
	type part struct {
		id   int64
		at   model.Millis
		data []byte
	}
	var parts []part
	size := 0
	page := &SerialPage{Lines: []SerialLine{}}
	where, args := "", []any{device}
	if before > 0 {
		where, args = " AND id < ?", append(args, before)
		// A row ends anywhere in a line. The part after this one begins with the first whole line of its first
		// row, and what stands before that is the end of this one.
		p := part{id: before}
		switch err := s.Read().QueryRowContext(ctx, "SELECT at, data FROM serial_log WHERE device_id = ? AND id = ?", device, before).Scan(&p.at, &p.data); {
		case err == nil:
			p.data = p.data[:bytes.IndexByte(p.data, '\n')+1]
			parts = append(parts, p)
		case !errors.Is(err, sql.ErrNoRows):
			return nil, err
		}
	}
	rows, err := s.Read().QueryContext(ctx, "SELECT id, at, data FROM serial_log WHERE device_id = ?"+where+" ORDER BY id DESC", args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p part
		if err := rows.Scan(&p.id, &p.at, &p.data); err != nil {
			rows.Close()
			return nil, err
		}
		if last := len(parts) - 1; find == "" && size > serialPage && last >= 0 && parts[last].id != before {
			// The pages of a firmware have no ends of lines at all: those are parted between two rows.
			if i := bytes.IndexByte(parts[last].data, '\n'); i >= 0 || size > 2*serialPage {
				parts[last].data, page.Before = parts[last].data[i+1:], parts[last].id
				break
			}
		}
		size += len(p.data)
		parts = append(parts, p)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	var l liner
	for i := len(parts) - 1; i >= 0; i-- {
		l.add(parts[i].at, parts[i].data)
	}
	lines := l.end()
	if find == "" {
		page.Lines = append(page.Lines, lines...)
		return page, nil
	}
	find = strings.ToLower(find)
	for _, line := range lines {
		if strings.Contains(strings.ToLower(line.Text), find) {
			page.Lines = append(page.Lines, line)
		}
	}
	page.Lines = page.Lines[max(0, len(page.Lines)-serialLines):]
	return page, nil
}

// EachSerialLine goes through all lines that are kept of a device, the first first, for a file of them.
func (s *Store) EachSerialLine(ctx context.Context, device int64, line func(SerialLine) error) error {
	var l liner
	for after := int64(0); ; {
		rows, err := s.Read().QueryContext(ctx, "SELECT id, at, data FROM serial_log WHERE device_id = ? AND id > ? ORDER BY id LIMIT 200", device, after)
		if err != nil {
			return err
		}
		n := 0
		for rows.Next() {
			var at model.Millis
			var data []byte
			if err := rows.Scan(&after, &at, &data); err != nil {
				rows.Close()
				return err
			}
			l.add(at, data)
			n++
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		lines := l.out
		l.out = nil
		if n == 0 {
			lines = l.end()
		}
		for _, v := range lines {
			if err := line(v); err != nil {
				return err
			}
		}
		if n == 0 {
			return nil
		}
	}
}

// liner makes lines of what a terminal was sent. The codes for colours and the like are left out, and what
// sends the cursor to another place of the screen, as the menus of a firmware do, begins a new line.
type liner struct {
	out  []SerialLine
	line bytes.Buffer
	at   model.Millis
	// in is where in a code it is, by codeText and its like, and ret that the last character was a return.
	in  int
	ret bool
	// skip is how many characters of a code are still to come.
	skip int
}

const (
	codeText = iota
	// codeBegun is after the escape, codeCSI in a code with a letter at its end, codeWord in a title that
	// ends with a bell or an escape and a backslash, and codeSkip before the one character that ends a code.
	codeBegun
	codeCSI
	codeTitle
	codeWord
	codeWordEnd
	codeSkip
)

func (l *liner) add(at model.Millis, data []byte) {
	for _, c := range data {
		if l.in != codeText && (c == '\n' || c == '\r') {
			// No code goes over a line. One without its end is of a machine that was cut off, or is noise of
			// the line, and takes nothing of what comes after it.
			l.in = codeText
		}
		if c == '\n' || c == '\r' {
			l.skip = 0
		}
		if l.skip > 0 {
			l.skip--
			continue
		}
		switch l.in {
		case codeBegun:
			switch c {
			case '[':
				l.in = codeCSI
			case ']':
				l.in = codeTitle
			case 'P', '^', '_', 'X':
				l.in = codeWord
			case '(', ')', '*', '+', '#', '%', ' ':
				l.in = codeSkip
			default:
				l.in = codeText
			}
			continue
		case codeCSI:
			if c >= 0x40 && c <= 0x7e {
				if l.in = codeText; c == 'H' || c == 'f' || c == 'J' || c == 'd' {
					l.wrap()
				}
			}
			continue
		case codeTitle:
			// The colours of a Linux console are set and put back with this too, and with no end to it.
			switch c {
			case 'R':
				l.in = codeText
			case 'P':
				l.in, l.skip = codeText, 7
			default:
				l.in = codeWord
			}
			continue
		case codeWord:
			switch c {
			case 0x07:
				l.in = codeText
			case 0x1b:
				l.in = codeWordEnd
			}
			continue
		case codeWordEnd, codeSkip:
			l.in = codeText
			continue
		}
		switch {
		case c == 0x1b:
			l.in = codeBegun
			continue
		case c == '\n':
			// Also an empty line is one that it printed.
			if l.line.Len() == 0 {
				l.at = at
			}
			l.push()
			l.ret = false
			continue
		case c == '\r':
			l.ret = true
			continue
		case c == '\b':
			if b := l.line.Bytes(); len(b) > 0 {
				l.line.Truncate(len(b) - 1)
			}
			continue
		case c < 0x20 && c != '\t' || c == 0x7f:
			continue
		}
		if l.ret {
			// What is printed over a line, as the percents of a download are, is one of its own.
			l.ret = false
			l.wrap()
		}
		if l.line.Len() == 0 {
			l.at = at
		}
		// Not in the middle of a character, unless there is no end to it.
		if l.line.WriteByte(c); l.line.Len() >= serialLine && (c < 0x80 || l.line.Len() >= 2*serialLine) {
			l.push()
		}
	}
}

// wrap ends a line that has something in it.
func (l *liner) wrap() {
	if l.line.Len() > 0 {
		l.push()
	}
}

func (l *liner) push() {
	text := strings.Map(func(r rune) rune {
		if r >= 0x80 && r < 0xa0 {
			// The other way to write a terminal's codes, which one that shows the line would follow.
			return -1
		}
		return r
	}, strings.ToValidUTF8(l.line.String(), "\uFFFD"))
	l.out = append(l.out, SerialLine{At: l.at, Text: strings.TrimRight(text, " \t")})
	l.line.Reset()
}

// end is all lines, with the one that has not ended yet, as the question for a name has none.
func (l *liner) end() []SerialLine {
	l.wrap()
	return l.out
}

// SerialKept is since when there is something of a device, and how much.
func (s *Store) SerialKept(ctx context.Context, device int64) (since *model.Millis, size int64, err error) {
	var at sql.NullInt64
	if err := s.Read().QueryRowContext(ctx, "SELECT min(at), ifnull(sum(length(data)), 0) FROM serial_log WHERE device_id = ?", device).Scan(&at, &size); err != nil {
		return nil, 0, err
	}
	if at.Valid {
		m := model.Millis(at.Int64)
		since = &m
	}
	return since, size, nil
}
