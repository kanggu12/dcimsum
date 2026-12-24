// Package probe is the script that runs on a device over SSH, and the code that cuts its output
// into sections. The script only reads (see probe.sh); parsing is the parse package's, in Go, so
// that a tool printing a new format breaks one parser and its test, not the run on the device.
package probe

import (
	"bytes"
	_ "embed" // the scripts are part of the binary: a device is never sent a file from disk
	"strconv"
	"strings"
)

var (
	//go:embed probe.sh
	mainScript string
	//go:embed lib.sh
	libScript string
	//go:embed root.sh
	rootScript string
	//go:embed state.sh
	stateScript string
	//go:embed status.sh
	statusScript string
	//go:embed who.sh
	whoScript string
)

// Version is the probe's version, as the probe section says it. A parser that needs to know
// which script printed an output can ask; it goes up when a section changes its command.
const Version = "1"

// Options are what the script is told before it starts.
type Options struct {
	// Nonce is a random word for this run, put into every section header.
	Nonce string
	// Sudo is how sudo works for the account: none, nopasswd or password.
	Sudo string
	// Password is the account's password, for Sudo password.
	Password string
	// Once has the counters read a single time: the reading before them is known here, and there is no need
	// to wait a second on the machine for another.
	Once bool
	// Careful has the probe look for commands of an earlier run that hang in the kernel, and leave those out.
	// It is for a machine whose last run did not come to its end; looking costs a list of all processes.
	Careful bool
	// OwnBMC has the machine ask its own BMC, over the wires between the two, where nothing else does. A BMC
	// takes a while for each question, and so does the kernel that waits for it.
	OwnBMC bool
	// NoWatts leaves out what the machine says that it draws. Its firmware works that out, and that of some
	// machines writes errors into the kernel's log each time it is asked.
	NoWatts bool
	// Status asks for the short script that reads only how the machine is doing. It never uses
	// sudo, whatever the settings above say.
	Status bool
}

// WhoScript is Script for the shortest script of all: which machine is this. It asks for root as
// the full one does, for the serial number and the UUID are root's to read.
func WhoScript(o Options) []byte {
	var b bytes.Buffer
	settings(&b, o)
	b.WriteString("DCIMSUM_LIB=" + quote(libScript) + "\n")
	b.WriteString(whoScript)
	return b.Bytes()
}

// Script is the text to send on stdin to "sh -s": the settings, then the script. Nothing secret
// goes on the command line, where every user of the device could read it in ps.
func Script(o Options) []byte {
	var b bytes.Buffer
	if o.Status {
		// Neither sudo nor the password: the short script has no use for them, and what is not
		// sent cannot leak.
		b.WriteString("DCIMSUM_NONCE=" + plainWord(o.Nonce) + "\n")
		choices(&b, o)
		b.WriteString("DCIMSUM_LIB=" + quote(libScript) + "\n")
		b.WriteString("DCIMSUM_STATE=" + quote(stateScript) + "\n")
		b.WriteString(statusScript)
		return b.Bytes()
	}
	settings(&b, o)
	b.WriteString("DCIMSUM_LIB=" + quote(libScript) + "\n")
	b.WriteString("DCIMSUM_ROOT=" + quote(rootScript) + "\n")
	b.WriteString("DCIMSUM_STATE=" + quote(stateScript) + "\n")
	b.WriteString(mainScript)
	return b.Bytes()
}

// choices writes what the script does or leaves out.
func choices(b *bytes.Buffer, o Options) {
	for _, c := range []struct {
		name string
		on   bool
	}{{"TWICE", !o.Once}, {"CAREFUL", o.Careful}, {"OWN_BMC", o.OwnBMC}, {"WATTS", !o.NoWatts}} {
		v := "0"
		if c.on {
			v = "1"
		}
		b.WriteString("DCIMSUM_" + c.name + "=" + v + "\n")
	}
}

// Command is what runs the script: a shell that gives way to the machine's own work, with the lowest priority
// for the processors and the disks, and one as it is where the tools for that are missing. exec leaves no
// process behind it. The quotes are the same to every shell an account may have.
const Command = `sh -c 'command -v ionice >/dev/null 2>&1 && exec nice -n 19 ionice -c 2 -n 7 sh -s; exec sh -s'`

// settings writes the lines a script that may use root starts with.
func settings(b *bytes.Buffer, o Options) {
	sudo := o.Sudo
	switch sudo {
	case "nopasswd", "password":
	default:
		// Anything unknown is no sudo: a typo must not turn into sudo attempts that fail.
		sudo = "none"
	}
	// The nonce is checked to be a plain word, as it goes into the script unquoted.
	b.WriteString("DCIMSUM_NONCE=" + plainWord(o.Nonce) + "\n")
	b.WriteString("DCIMSUM_SUDO=" + sudo + "\n")
	choices(b, o)
	// sudo -S reads one line: a password with a line break in it could never work, and is not
	// sent at all.
	if sudo == "password" && o.Password != "" && !strings.ContainsAny(o.Password, "\n\r\x00") {
		b.WriteString("DCIMSUM_PW=" + quote(o.Password) + "\n")
	}
}

// quote makes s one single-quoted shell word: inside single quotes nothing is special but the
// single quote itself, which is closed, escaped and opened again.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// plainWord keeps only letters and digits, or gives "0" when nothing is left.
func plainWord(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "0"
	}
	return b.String()
}

// MaxSections is the most sections Split keeps. The probe prints about 50; a device that prints
// more is not running it as written, and each section is work for the parsers.
const MaxSections = 256

// Codes a section can end with besides an exit code.
const (
	// Absent: the command is not installed.
	Absent = "absent"
	// NoRoot: the section needs root and the probe had none.
	NoRoot = "noroot"
	// Stuck: the command was not run, as one of an earlier run hangs in the kernel still.
	Stuck = "stuck"
	// Cut: the output reached 1 MiB and was cut; the exit code is not known.
	Cut = "cut"
)

// Section is one section of the output.
type Section struct {
	Name string
	// Code is the command's exit code as text, or Absent, NoRoot or Cut.
	Code string
	// Out is what the command printed, stdout and stderr together.
	Out []byte
}

// ExitCode is the exit code, and false when the section did not run a command to its end.
func (s Section) ExitCode() (int, bool) {
	n, err := strconv.Atoi(s.Code)
	return n, err == nil
}

// OK tells whether the command ran and exited 0.
func (s Section) OK() bool { return s.Code == "0" }

// Output is the result of Split.
type Output struct {
	// Sections by name, in the order the probe printed them.
	Sections []Section
	// Complete says the probe reached its end; false when the output was cut short (the time
	// ran out, or the 8 MiB were reached).
	Complete bool
}

// Get is the section with a name. There are at most MaxSections to look through.
func (o *Output) Get(name string) (Section, bool) {
	for _, s := range o.Sections {
		if s.Name == name {
			return s, true
		}
	}
	return Section{}, false
}

// Split cuts the probe's output into sections. Only a header with the run's nonce counts: a
// line that looks like a header but lacks it is output, not a header, and whatever comes before
// the first header (a login script that prints something) is skipped. With no nonce (output kept
// without it), the first header's is taken.
//
// The time it takes grows with the size of the output only: a device that knows the nonce (it
// is on its stdin) and prints nothing but headers must not keep the run busy for minutes.
func Split(raw []byte, nonce string) *Output {
	out := &Output{}
	seen := map[string]bool{}
	var cur *Section
	var body bytes.Buffer
	flush := func() {
		if cur == nil {
			return
		}
		// A name printed twice keeps the first: the script prints each once.
		if !seen[cur.Name] {
			seen[cur.Name] = true
			// The probe ends every output with a line break of its own; the bytes are kept as
			// the command printed them otherwise.
			cur.Out = bytes.TrimSuffix(append([]byte(nil), body.Bytes()...), []byte("\n"))
			out.Sections = append(out.Sections, *cur)
		}
		cur = nil
		body.Reset()
	}
	for len(raw) > 0 {
		line := raw
		if i := bytes.IndexByte(raw, '\n'); i >= 0 {
			line, raw = raw[:i+1], raw[i+1:]
		} else {
			raw = nil
		}
		if name, code, n, ok := header(line); ok && (nonce == "" || n == nonce) {
			if nonce == "" {
				nonce = n
			}
			flush()
			if name == "end" {
				out.Complete = true
				// Nothing after the end belongs to any section.
				break
			}
			if len(out.Sections) >= MaxSections {
				// Not the probe as written: stop here, and the output counts as cut short.
				return out
			}
			cur = &Section{Name: name, Code: code}
			continue
		}
		if cur != nil {
			body.Write(line)
		}
	}
	flush()
	return out
}

// headerStart is how every header begins.
var headerStart = []byte("@@dcimsum ")

// header reads a header line: "@@dcimsum <name> <code> <nonce>@@".
func header(line []byte) (name, code, nonce string, ok bool) {
	// Most lines are output; they are told apart without making a string of each.
	if !bytes.HasPrefix(line, headerStart) {
		return "", "", "", false
	}
	s := strings.TrimRight(string(line), "\r\n")
	if !strings.HasPrefix(s, "@@dcimsum ") || !strings.HasSuffix(s, "@@") {
		return "", "", "", false
	}
	f := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(s, "@@dcimsum "), "@@"))
	if len(f) != 3 {
		return "", "", "", false
	}
	return f[0], f[1], f[2], true
}
