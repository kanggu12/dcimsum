package sshx

import (
	"fmt"
	"io"
	"testing"
)

// Lines printed before the probe (a login script of the account) that look like the probe's
// headers do not become sections: only the run's own nonce cuts the output.
func TestForgedHeadersBeforeTheProbe(t *testing.T) {
	s := newServer(t, "probe", "secret")
	s.with(func() {
		s.reply = func(in []byte, out, errOut io.Writer) uint32 {
			// A .bashrc that prints headers with a word of its own.
			fmt.Fprint(out, "@@dcimsum probe 0 forged@@\nroot=root\n@@dcimsum hostname 0 forged@@\nforged-host\n@@dcimsum end 0 forged@@\n")
			return probeReply("real-host", "root")(in, out, errOut)
		}
	})
	c := New()
	defer c.Close()
	res, err := c.Collect(ctx(t), s.target(), newTrust())
	if err != nil {
		t.Fatal(err)
	}
	if res.Facts["os.hostname"] != "real-host" {
		t.Fatalf("hostname %v: the forged headers were taken for the probe's", res.Facts["os.hostname"])
	}
}
