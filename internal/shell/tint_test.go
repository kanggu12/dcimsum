package shell

import (
	"bytes"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
)

var colours = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// A command has its colours on a terminal alone: in a file or a pipe it is what it was.
func TestTintIsForTerminals(t *testing.T) {
	var b bytes.Buffer
	if got := Tint(&b, "dcimsum setup --data /x"); got != "dcimsum setup --data /x" {
		t.Errorf("%q", got)
	}
	if got := Help(&b, "Usage: dcimsum serve"); got != "Usage: dcimsum serve" {
		t.Errorf("%q", got)
	}
}

// passes is what gives all it is given on, as what counts the errors of the output does (cmd/dcimsum).
type passes struct{ io.Writer }

func (p passes) To() io.Writer { return p.Writer }

func TestTintIsForATerminalBehindAnother(t *testing.T) {
	was := isTerminal
	defer func() { isTerminal = was }()
	isTerminal = func(int) bool { return true }
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm")
	f, err := os.CreateTemp(t.TempDir(), "tty")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got := Tint(passes{f}, "dcimsum setup"); !colours.MatchString(got) {
		t.Errorf("no colour in %q", got)
	}
	if got := Tint(passes{&bytes.Buffer{}}, "dcimsum setup"); got != "dcimsum setup" {
		t.Errorf("%q", got)
	}
	t.Setenv("NO_COLOR", "1")
	if got := Tint(passes{f}, "dcimsum setup"); got != "dcimsum setup" {
		t.Errorf("%q", got)
	}
}

// The colours take nothing from the words and add none.
func TestPaintKeepsTheWords(t *testing.T) {
	for _, c := range []string{"dcimsum setup", "sudo /usr/local/bin/dcimsum setup --data '/a b'  --x=1", `printf '%s\n' "$PASSWORD" | dcimsum setup --password-stdin --name "Server room"`, "https://dcim.example.com/setup?code=x", "", "  two  blanks "} {
		if got := colours.ReplaceAllString(paint(c), ""); got != c {
			t.Errorf("%q is %q", c, got)
		}
	}
	got := paint("sudo dcimsum gateway --server URL | less")
	want := program + "sudo" + again + " " + program + "dcimsum" + again + " gateway " + option + "--server" + again + " " + own + "URL" + again + " | " + program + "less" + again
	if got != want {
		t.Errorf("\n%q\n%q", got, want)
	}
}

func TestHelpColoursTheCommands(t *testing.T) {
	text := "dcimsum is a console.\n\nUsage:\n  dcimsum serve [flags]     run the server (dcimsum serve -h)\n                            and more of dcimsum\n  words without one\n"
	got := help(text)
	if colours.ReplaceAllString(got, "") != text {
		t.Fatalf("%q", got)
	}
	lines := strings.Split(got, "\n")
	for i, painted := range []bool{false, false, false, true, false, false} {
		if strings.Contains(lines[i], "\x1b") != painted {
			t.Errorf("%q", lines[i])
		}
	}
	if !strings.HasSuffix(lines[3], "     run the server (dcimsum serve -h)") {
		t.Errorf("%q", lines[3])
	}
}
