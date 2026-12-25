package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/config"
)

// signature starts the first line of a file this package wrote. The rest of the line is the hash of
// what follows it, which tells a file that is as it was written, and can be written again, from one
// that someone changed since.
const (
	signature = `# Written by "dcimsum service install". SHA-256 of what follows: `
	// byGateway is the same of the files of a gateway.
	byGateway = `# Written by "dcimsum gateway install". SHA-256 of what follows: `
)

// signed puts the signature over a text.
func signed(text string) string { return signedBy(signature, text) }

func signedBy(signature, text string) string {
	sum := sha256.Sum256([]byte(text))
	return signature + hex.EncodeToString(sum[:]) + "\n" + text
}

// untouched is whether a file is one that signed or signedBy made and nobody changed.
func untouched(file string) bool {
	_, text, _ := strings.Cut(file, "\n")
	for _, by := range []string{signature, byGateway} {
		if strings.HasPrefix(file, by) {
			return file == signedBy(by, text)
		}
	}
	return false
}

// settingsNote is at the top of the settings drop-in, for who opens it. systemd reads drop-ins in
// the order of their names.
const settingsNote = `# The settings given to it as flags. Run it again with a flag to change that one, or with the flag
# empty (--public-url "") to take it away. What "systemctl edit dcimsum" writes is read before this
# file, so a variable in both has the value here.
`

// dropIn is the text of the settings drop-in, or "" when the unit does as it is. env are the
// settings as variables, c the same read, and systemd the version that will read the file, 0 when
// it is not known.
func dropIn(env []string, c *config.Config, systemd int) string {
	var unit, service strings.Builder
	for _, kv := range env {
		fmt.Fprintf(&service, "Environment=%s\n", word(kv))
	}
	if n := port(c.Listen); n > 0 && n < 1024 {
		service.WriteString("# A port below 1024 takes this right of root's, and only this one.\n" +
			"CapabilityBoundingSet=CAP_NET_BIND_SERVICE\nAmbientCapabilities=CAP_NET_BIND_SERVICE\n")
	}
	if c.Data != DataDir {
		// The folder may be on a disk of its own, which is there before the server then.
		fmt.Fprintf(&unit, "RequiresMountsFor=%s\n", word(c.Data))
		fmt.Fprintf(&service, "# The data is here and not in %s; the service may write nowhere else.\nStateDirectory=\nReadWritePaths=%s\n", DataDir, word(c.Data))
	}
	if within(c.Data, homes...) || within(c.DatabaseURLFile, homes...) || within(c.SecretKeyFile, homes...) || within(c.TLSCert, homes...) || within(c.TLSKey, homes...) {
		service.WriteString("# A file above is in a home, which the unit hides.\nProtectHome=read-only\n")
	}
	if systemd > 0 && systemd < 239 {
		service.WriteString("# systemd " + strconv.Itoa(systemd) + " does not know the group @system-service and would refuse nearly every call.\nSystemCallFilter=\n")
	}
	if service.Len() == 0 {
		return ""
	}
	text := settingsNote + "\n"
	if unit.Len() > 0 {
		text += "[Unit]\n" + unit.String() + "\n"
	}
	return text + "[Service]\n" + service.String()
}

// homes are the folders that ProtectHome= hides from the service, and shows it as read-only.
var homes = []string{"/home", "/root", "/run/user"}

// within is whether a path is one of some folders or in one of them.
func within(path string, dirs ...string) bool {
	for _, d := range dirs {
		if path == d || strings.HasPrefix(path, d+"/") {
			return true
		}
	}
	return false
}

// port is the number of the port in an address to listen on, 0 when it has none. A port may have a
// name there, as :https.
func port(listen string) int {
	_, p, err := net.SplitHostPort(listen)
	if err != nil {
		return 0
	}
	n, err := net.LookupPort("tcp", p)
	if err != nil {
		return 0
	}
	return n
}

// word writes s as one word of a unit file. In quotes a space is a space, a backslash and a quote
// are written as in C, and % starts a specifier there as well as outside: %% is the character.
func word(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(s) + `"`
}

// writable is whether systemd takes s as the value of a variable: it passes over one with a control
// character or with bytes that are not UTF-8, with no more than a line in its log.
func writable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// ReadEnv is what the Environment= lines of a unit file set, in their order, as systemd reads
// them: several words to a line, quotes, escapes, a line that goes on after a backslash, and an
// empty one that takes back all before it.
func ReadEnv(text string) []string {
	var out []string
	// A backslash at the end of a line joins it to the next with a space.
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\\\n", " ")
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.TrimSpace(key) != "Environment" {
			continue
		}
		if value = strings.TrimSpace(value); value == "" {
			out = nil
			continue
		}
		out = append(out, words(value)...)
	}
	return out
}

// words splits the value of a line of a unit file into its words.
func words(s string) []string {
	var out []string
	var w strings.Builder
	var quote rune
	in, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			// The escapes a person would write; any other character stands for itself.
			switch r {
			case 's':
				r = ' '
			case 't':
				r = '\t'
			case 'n':
				r = '\n'
			}
			w.WriteRune(r)
			escaped = false
		case r == '\\':
			in, escaped = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				w.WriteRune(r)
			}
		case r == '"' || r == '\'':
			in, quote = true, r
		case r == ' ' || r == '\t':
			if in {
				out = append(out, w.String())
				w.Reset()
				in = false
			}
		default:
			in = true
			w.WriteRune(r)
		}
	}
	if in {
		out = append(out, w.String())
	}
	for i, w := range out {
		out[i] = strings.ReplaceAll(w, "%%", "%")
	}
	return out
}
