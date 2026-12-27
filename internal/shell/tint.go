package shell

import (
	"io"
	"os"
	"regexp"
	"strings"

	"golang.org/x/term"
)

// The colours a command has on a terminal: the program, its options, and what one puts something of one's own in place of. They
// are three of the sixteen that a terminal has by itself, so that they are read on a dark one and on a light one.
const (
	program = "\x1b[1;36m"
	option  = "\x1b[36m"
	own     = "\x1b[33m"
	again   = "\x1b[0m"
)

// tinted is whether what is written to w may have colours: a terminal that shows them, and nobody who asked for none. What
// passes all it is given on to a file says to which.
func tinted(w io.Writer) bool {
	if to, ok := w.(interface{ To() io.Writer }); ok {
		w = to.To()
	}
	f, ok := w.(*os.File)
	return ok && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && isTerminal(int(f.Fd()))
}

var isTerminal = term.IsTerminal

// Tint is a command as it is shown on w.
func Tint(w io.Writer, command string) string {
	if !tinted(w) {
		return command
	}
	return paint(command)
}

// Help is a text about commands as it is shown on w: the lines set in by two blanks begin with a command, with what is said of
// it after two blanks more.
func Help(w io.Writer, text string) string {
	if !tinted(w) {
		return text
	}
	return help(text)
}

// Of a usage: what stands for a word of one's own, as FILE or [--name NAME].
var placeholder = regexp.MustCompile(`^[\["'|]*[A-Z][A-Z0-9_-]+[\]"'|.]*$`)

// paint colours a command: the first word of it and of what follows a pipe is the program, but for a sudo before it.
func paint(command string) string {
	var out strings.Builder
	first := true
	for i, word := range strings.SplitAfter(command, " ") {
		bare := strings.TrimRight(word, " ")
		after := word[len(bare):]
		colour := ""
		switch {
		case bare == "":
		case bare == "|" || bare == "&&" || bare == ";":
			first = true
		case first && i == 0 && strings.Contains(bare, "://"):
			colour, first = option, false
		case first:
			colour, first = program, bare == "sudo"
		case strings.HasPrefix(strings.TrimLeft(bare, "["), "-"):
			colour = option
		case placeholder.MatchString(bare):
			colour = own
		}
		if colour == "" {
			out.WriteString(word)
		} else {
			out.WriteString(colour + bare + again + after)
		}
	}
	return out.String()
}

// Words that begin a line of a usage that is a command.
var commands = regexp.MustCompile(`^(  +)((?:sudo |printf |curl |docker |ssh )?.*?\bdcimsum\b.*?)(  +.*)?$`)

func help(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if m := commands.FindStringSubmatch(line); m != nil && !strings.HasPrefix(line, "        ") {
			lines[i] = m[1] + paint(m[2]) + m[3]
		} else if rest, ok := strings.CutPrefix(line, "Usage: "); ok && rest != "" {
			lines[i] = "Usage: " + paint(rest)
		}
	}
	return strings.Join(lines, "\n")
}
