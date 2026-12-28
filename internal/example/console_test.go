package example

import (
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// screen gathers what a console prints.
type screen struct {
	t    *testing.T
	term collect.Terminal
	mu   sync.Mutex
	said string
	end  error
}

func look(t *testing.T, term collect.Terminal) *screen {
	s := &screen{t: t, term: term}
	t.Cleanup(func() { term.Close() })
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := term.Read(b)
			s.mu.Lock()
			s.said += string(b[:n])
			s.end = err
			s.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return s
}

// wants waits for text, and gives what was printed up to it. What was printed is forgotten.
func (s *screen) wants(text string) string {
	s.t.Helper()
	for i := 0; ; i++ {
		s.mu.Lock()
		at := strings.Index(s.said, text)
		said := s.said
		if at >= 0 {
			s.said = s.said[at+len(text):]
			s.mu.Unlock()
			return said[:at+len(text)]
		}
		s.mu.Unlock()
		if i > 2000 {
			s.t.Fatalf("%q was not printed, but %q", text, said)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (s *screen) types(line string) {
	s.t.Helper()
	if _, err := io.WriteString(s.term, line); err != nil {
		s.t.Fatal(err)
	}
}

func TestConsoleShell(t *testing.T) {
	w, _ := world(t)
	d := &model.Device{Meta: model.Meta{ID: 7}, DeviceInput: model.DeviceInput{Name: "gpu050", Kind: "server", RecordedModel: "SYS-G"}}
	term, err := w.Console(d, collect.ConsoleSSH, "ops", collect.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	s := look(t, term)
	s.wants("made up")
	s.wants(":~$ ")
	for line, want := range map[string]string{"whoami": "ops\r\n", "hostname": "gpu050\r\n", "nvidia-smi": "\r\n  0 ", "df": "Mounted on", "free": "Mem:", "uptime": "load average", "rm -rf /": "command not found"} {
		s.types(line + "\r")
		s.wants(want)
		s.wants(":~$ ")
	}
	// Keys as a terminal sends them: a correction, an arrow, Ctrl-C.
	s.types("echp\x7fo\x1b[A hi\r")
	s.wants("\r\nhi\r\n")
	s.types("abc\x03")
	s.wants("^C\r\n")
	s.types("exit\r")
	s.wants("logout")
	for i := 0; ; i++ {
		s.mu.Lock()
		end := s.end
		s.mu.Unlock()
		if end == io.EOF {
			break
		}
		if i > 1000 {
			t.Fatal("the shell goes on after exit:", end)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A machine that is started anew in its own shell shows that on its serial port, as one does whose BMC was told.
func TestConsoleReboot(t *testing.T) {
	w, _ := world(t)
	w.SetPace(20 * time.Millisecond)
	d := &model.Device{Meta: model.Meta{ID: 8}, DeviceInput: model.DeviceInput{Name: "cn051", Kind: "server"}}
	term, err := w.Console(d, collect.ConsoleSerial, "admin", collect.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	s := look(t, term)
	s.wants("cn051 login: ")
	s.types("root\r")
	s.wants("Password: ")
	s.types("secret\r")
	s.wants(":~$ ")
	s.types("sudo reboot\r")
	s.wants("The system will reboot now!")
	s.wants("Power down")
	if got := s.wants("cn051 login: "); !strings.Contains(got, "GRUB loading.") {
		t.Errorf("it came back without having started: %q", got)
	}
	s.types("root\r")
	s.wants("Password: ")
	s.types("secret\r")
	s.wants(":~$ ")
	s.types("poweroff\r")
	s.wants("Power down")
	if m := w.machineAt(d, time.Now()); !m.off() {
		t.Error("it is not off")
	}
}

// The serial port shows the machine go down and come up, as a real one's does.
func TestConsoleSerial(t *testing.T) {
	w, _ := world(t)
	w.SetPace(20 * time.Millisecond)
	d := &model.Device{Meta: model.Meta{ID: 7}, DeviceInput: model.DeviceInput{Name: "cn050", Kind: "server"}}
	term, err := w.Console(d, collect.ConsoleSerial, "admin", collect.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	s := look(t, term)
	s.wants("cn050 login: ")
	s.types("root\r")
	s.wants("Password: ")
	s.types("secret\r")
	if got := s.wants("root@cn050"); strings.Contains(got, "secret") {
		t.Error("the password is shown")
	}
	if err := w.Control(d).Send(t.Context(), collect.Order{Action: collect.OrderRestart}); err != nil {
		t.Fatal(err)
	}
	s.wants("Power down")
	got := s.wants("cn050 login: ")
	for _, want := range []string{"System BIOS", "GRUB loading.", "Linux version", "Multi-User System", "ttyS1"} {
		if !strings.Contains(got, want) {
			t.Errorf("starting it printed no %q", want)
		}
	}
	// A shell on it would have been lost meanwhile, and a machine that is off has none.
	sh, err := w.Console(d, collect.ConsoleSSH, "ops", collect.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	s2 := look(t, sh)
	s2.wants(":~$ ")
	w.Control(d).Send(t.Context(), collect.Order{Action: collect.OrderForceOff})
	for i := 0; ; i++ {
		s2.mu.Lock()
		end := s2.end
		s2.mu.Unlock()
		if end != nil {
			if collect.ClassOf(end) != collect.Unreachable {
				t.Errorf("the shell of a machine that was switched off ended with %v", end)
			}
			break
		}
		if i > 1000 {
			t.Fatal("the shell goes on although the machine is off")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := w.Console(d, collect.ConsoleSSH, "ops", collect.Size{}); collect.ClassOf(err) != collect.Unreachable {
		t.Errorf("a shell on a machine that is off: %v", err)
	}
	bmc, err := w.Console(d, collect.ConsoleBMC, "ops", collect.Size{})
	if err != nil {
		t.Fatal(err)
	}
	s3 := look(t, bmc)
	s3.wants("bmc> ")
	s3.types("power\r")
	s3.wants("Power is off, drawing 0 W")
}
