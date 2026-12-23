package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Lines are made of what a terminal was sent, whatever row a code or a character of it begins in.
func TestSerialLines(t *testing.T) {
	for _, c := range []struct {
		what  string
		parts []string
		want  []string
	}{
		{"plain, with an empty line and one that has not ended", []string{"one\r\n\r\ntwo\r\nlogin: "}, []string{"one", "", "two", "login:"}},
		{"a colour cut in two", []string{"\x1b[1;3", "1mFAILED\x1b[0m to start\r", "\n"}, []string{"FAILED to start"}},
		{"a title and another set of characters", []string{"\x1b]0;root@n1\x07# ls\r\n\x1b(Bfile\n\x1b]2;x\x1b\\end\n"}, []string{"# ls", "file", "end"}},
		{"a menu, whose parts stand at places of the screen", []string{"\x1b[2J\x1b[1;1HSetup\x1b[3;5HBoot order\x1b[4;5HExit"}, []string{"Setup", "Boot order", "Exit"}},
		{"what is printed over itself", []string{"10%\r20%\r100%\r\n"}, []string{"10%", "20%", "100%"}},
		{"a character taken back", []string{"rebootx\b\r\n"}, []string{"reboot"}},
		{"Korean cut in the middle of a letter", []string{"서\xec\x9a", "\xb8 전원\r\n"}, []string{"서울 전원"}},
		{"a code that was cut off, whose machine went on", []string{"\x1b]0;half a ti", "\nkernel: panic\n\x1bPabc\nnext\n\x1b[3\nlast\n"}, []string{"", "kernel: panic", "", "next", "", "last"}},
		{"the colours of a Linux console, which have no end", []string{"\x1b]Rone\x1b]P1ff", "00aatwo\n\x1b]P0\nthree\n"}, []string{"onetwo", "", "three"}},
		{"codes written the other way", []string{"a\u009b31mb\n"}, []string{"a31mb"}},
		{"what is no text", []string{"a\x00\x01\xffb\n"}, []string{"a\uFFFDb"}},
	} {
		var l liner
		for i, p := range c.parts {
			l.add(model.Millis(i+1), []byte(p))
		}
		var got []string
		for _, line := range l.end() {
			got = append(got, line.Text)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}
	// A line has the time at which it began.
	var l liner
	l.add(5, []byte("be"))
	l.add(9, []byte("gun\nnext\n"))
	if got := l.end(); len(got) != 2 || got[0].At != 5 || got[1].At != 9 {
		t.Errorf("times: %+v", got)
	}
	// One without an end goes on in the next.
	var long liner
	long.add(1, []byte(strings.Repeat("x", 3*serialLine)))
	if got := long.end(); len(got) != 3 {
		t.Errorf("a line of %d characters is %d lines", 3*serialLine, len(got))
	}
}

// It is read part by part from its end, searched whole, kept up to a size, and gone with its device.
func TestSerialLog(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var id, other int64
	write(t, s, func(tx *sql.Tx) (err error) {
		in := device("n1")
		in.BMCAddress, in.SerialLog = ptr("192.0.2.9"), true
		if id, err = s.CreateDevice(bySystem, tx, &in, false); err != nil {
			return err
		}
		// Set to it, and with no BMC there is nothing to read.
		in = device("n2")
		in.SerialLog = true
		other, err = s.CreateDevice(bySystem, tx, &in, false)
		return err
	})
	ports, err := s.SerialPorts(ctx)
	if err != nil || len(ports) != 1 || ports[0].ID != id {
		t.Fatalf("the ports to keep: %+v, %v", ports, err)
	}
	// A credential that is put right has what was refused tried again, and leaves the port where it is; another
	// address is another port.
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "bmc", Kind: "bmc", Username: "ops", Sudo: "none"})
		return err
	})
	if got, err := s.SerialPorts(ctx); err != nil || got[0].To != ports[0].To || got[0].Version == ports[0].Version {
		t.Errorf("after a change of a credential: %+v, %v", got, err)
	}
	// Nor does what is written of the way there, but another host on it.
	var path int64
	hop := model.Hop{Host: "192.0.2.1", Port: 22}
	write(t, s, func(tx *sql.Tx) (err error) {
		if hop.CredentialID, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "jump", Kind: "ssh_password", Sudo: "none"}); err != nil {
			return err
		}
		if path, err = s.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "a", Hops: []model.Hop{hop}}); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE devices SET bmc_access_path_id = ? WHERE id = ?", path, id)
		return err
	})
	where := func() string {
		t.Helper()
		to, err := s.SerialTo(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return to
	}
	was := where()
	write(t, s, func(tx *sql.Tx) error {
		return s.UpdateAccessPath(ctx, tx, path, 1, &model.AccessPathInput{Name: "a", Description: "words", Hops: []model.Hop{hop}})
	})
	if where() != was {
		t.Errorf("with a description of the way the port is at %q, not %q", where(), was)
	}
	hop.Host = "192.0.2.2"
	write(t, s, func(tx *sql.Tx) error {
		return s.UpdateAccessPath(ctx, tx, path, 2, &model.AccessPathInput{Name: "a", Hops: []model.Hop{hop}})
	})
	if where() == was {
		t.Error("over another host the port is where it was")
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE devices SET bmc_address = '192.0.2.10', version = version + 1 WHERE id = ?", id)
		return err
	})
	if got, err := s.SerialPorts(ctx); err != nil || got[0].To == ports[0].To {
		t.Errorf("after a change of the address: %+v, %v", got, err)
	} else if to, err := s.SerialTo(ctx, id); err != nil || to != got[0].To {
		t.Errorf("a person's console goes to %q, and what is kept is of %q: %v", to, got[0].To, err)
	}
	row := strings.Repeat(strings.Repeat("a", 63)+"\n", 1024)
	for i := range 5 {
		if err := s.AddSerial(ctx, id, model.Millis(100+i), []byte(row)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddSerial(ctx, id, 200, []byte("Kernel PANIC\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.AddSerial(ctx, id+1000, 1, []byte("x")); err != nil {
		t.Errorf("of a device that is gone: %v", err)
	}
	page, err := s.SerialLog(ctx, id, 0, "")
	if err != nil || page.Before == 0 || page.Lines[len(page.Lines)-1].Text != "Kernel PANIC" {
		t.Fatalf("the last part: %d lines, %v", len(page.Lines), err)
	}
	lines := len(page.Lines)
	for page.Before != 0 {
		if page, err = s.SerialLog(ctx, id, page.Before, ""); err != nil {
			t.Fatal(err)
		}
		lines += len(page.Lines)
	}
	if lines != 5*1024+1 {
		t.Errorf("%d lines part by part", lines)
	}
	if page, err := s.SerialLog(ctx, id, 0, "panic"); err != nil || len(page.Lines) != 1 || page.Lines[0].At != 200 {
		t.Errorf("found %+v, %v", page, err)
	}
	// A row ends in the middle of a line and of a code: a line is whole on one page, and is there once.
	var third int64
	write(t, s, func(tx *sql.Tx) (err error) {
		in := device("n3")
		third, err = s.CreateDevice(bySystem, tx, &in, false)
		return
	})
	var all []byte
	for i := range 6000 {
		all = fmt.Appendf(all, "\x1b[1;31mline %06d\x1b[0m of the kernel, with some words after it\r\n", i)
	}
	for i := 0; i < len(all); i += 50_001 {
		if err := s.AddSerial(ctx, third, model.Millis(i+1), all[i:min(i+50_001, len(all))]); err != nil {
			t.Fatal(err)
		}
	}
	var pages [][]SerialLine
	for before := int64(0); ; {
		page, err := s.SerialLog(ctx, third, before, "")
		if err != nil {
			t.Fatal(err)
		}
		pages = append([][]SerialLine{page.Lines}, pages...)
		if before = page.Before; before == 0 {
			break
		}
	}
	at := 0
	for _, page := range pages {
		for _, l := range page {
			if want := fmt.Sprintf("line %06d of the kernel, with some words after it", at); l.Text != want {
				t.Fatalf("line %d is %q", at, l.Text)
			}
			at++
		}
	}
	if at != 6000 || len(pages) < 3 {
		t.Errorf("%d lines on %d pages", at, len(pages))
	}
	// Without the end of a line there are pages all the same.
	menu := []byte(strings.Repeat("\x1b[2;70H12:00:01", 4000))
	for range 20 {
		if err := s.AddSerial(ctx, other, 1, menu); err != nil {
			t.Fatal(err)
		}
	}
	seen := 0
	for before, first := int64(0), true; first || before != 0; first = false {
		page, err := s.SerialLog(ctx, other, before, "")
		if err != nil || len(page.Lines) > 6*4000 {
			t.Fatalf("a page of a menu has %d lines, %v", len(page.Lines), err)
		}
		seen, before = seen+len(page.Lines), page.Before
	}
	if seen != 20*4000 {
		t.Errorf("%d lines of a menu", seen)
	}
	n := 0
	if err := s.EachSerialLine(ctx, id, func(SerialLine) error { n++; return nil }); err != nil || n != lines {
		t.Errorf("%d lines in the file, %v", n, err)
	}
	if page, err := s.SerialLog(ctx, id+1000, 0, ""); err != nil || len(page.Lines) != 0 || page.Before != 0 {
		t.Errorf("of one with nothing: %+v, %v", page, err)
	}
	// Past the size of one device the oldest goes.
	big := []byte(strings.Repeat("b", 6<<20))
	for range 3 {
		if err := s.AddSerial(ctx, id, 300, big); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.TrimSerial(ctx, id); err != nil {
		t.Fatal(err)
	}
	if from, size, err := s.SerialKept(ctx, id); err != nil || from == nil || *from != 300 || size != 12<<20 {
		t.Errorf("kept since %v, %d bytes, %v", from, size, err)
	}
	if _, err := s.Prune(ctx, Ends{Serial: 301}); err != nil {
		t.Fatal(err)
	}
	if from, size, _ := s.SerialKept(ctx, id); from != nil || size != 0 {
		t.Errorf("after its days: %v, %d", from, size)
	}
}
