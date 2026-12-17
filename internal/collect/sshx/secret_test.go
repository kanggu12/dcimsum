package sshx

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// When the probe does not start, the shell's message goes into the run's error, but never the
// password that went on stdin: a shell that echoes what it read would put it there.
func TestShellMessageHidesThePassword(t *testing.T) {
	const pw = "s3cret-Pw"
	s := newServer(t, "probe", pw)
	s.with(func() {
		s.reply = func(in []byte, _, errOut io.Writer) uint32 {
			// A restricted shell that complains about each line it was given.
			for _, line := range strings.SplitN(string(in), "\n", 4)[:3] {
				fmt.Fprintf(errOut, "rbash: %s: restricted\n", line)
			}
			fmt.Fprintf(errOut, "rbash: password %s refused\n", pw)
			return 1
		}
	})
	c := New()
	defer c.Close()
	tg := s.target()
	tg.Sudo = "password"
	_, err := c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.Protocol)
	if strings.Contains(err.Error(), pw) || strings.Contains(err.Error(), "DCIMSUM_PW='") {
		t.Fatalf("the error holds the password: %v", err)
	}
	if !strings.Contains(err.Error(), "restricted") {
		t.Fatalf("the shell's message is gone: %v", err)
	}
}
