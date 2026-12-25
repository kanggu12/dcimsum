package site

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/gateway"
)

// impostor connects with the token and answers every channel with some bytes, whatever was asked.
func (f *front) impostor(hello, answer []byte) (closed <-chan struct{}) {
	f.t.Helper()
	c, _, err := websocket.Dial(f.t.Context(), "http://"+f.line.ln.Addr().String()+"/api/v1/gateway/link", &websocket.DialOptions{Subprotocols: []string{gateway.Protocol},
		HTTPHeader: http.Header{"Authorization": {"Bearer token of hash"}}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { c.CloseNow() })
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	sc, chans, reqs, err := ssh.NewServerConn(websocket.NetConn(context.Background(), c, websocket.MessageBinary), cfg)
	if err != nil {
		f.t.Fatal(err)
	}
	go func() {
		for r := range reqs {
			// Always something to hand over, by its own word.
			r.Reply(true, []byte(`{"waiting":5,"waiting_from":1}`))
		}
	}()
	go func() {
		for n := range chans {
			ch, reqs, err := n.Accept()
			if err != nil {
				continue
			}
			go ssh.DiscardRequests(reqs)
			go io.Copy(io.Discard, ch)
			go func() {
				ch.Write(answer)
				ch.CloseWrite()
				time.Sleep(50 * time.Millisecond)
				ch.Close()
			}()
		}
	}()
	go sc.SendRequest(gateway.Hello, true, hello)
	over := make(chan struct{})
	go func() { sc.Wait(); close(over) }()
	return over
}

// Whoever has the token may send anything. The server has none of it in its way: what is asked for fails, and it goes on.
func TestAnythingFromAGateway(t *testing.T) {
	frame := func(v any) []byte {
		var b bytes.Buffer
		j, _ := json.Marshal(v)
		gateway.WriteFrame(&b, j)
		return b.Bytes()
	}
	kept := func(k collect.Kept, count int) []byte {
		var body, out bytes.Buffer
		gateway.PackKept(&body, &k)
		out.Write(frame(gateway.KeptHead{Format: gateway.KeptFormat, Sides: []gateway.KeptCount{{Side: k.Side, Count: count}}}))
		gateway.WriteFrame(&out, body.Bytes())
		return out.Bytes()
	}
	side := collect.Side{Device: 7, Source: collect.SourceSNMP}
	hello, _ := json.Marshal(gateway.Greeting{Instance: "x", Version: "test", Networks: []string{"\x1b[31m10.0.0.0/8"}, Now: 1 << 62})
	for name, answer := range map[string][]byte{
		"nothing": nil, "zeros": make([]byte, 5000), "ones": bytes.Repeat([]byte{0xff}, 5000), "text": []byte("SSH-2.0-OpenSSH"),
		"no readings":            frame(gateway.KeptHead{Format: gateway.KeptFormat}),
		"less than none":         frame(gateway.KeptHead{Format: gateway.KeptFormat, Sides: []gateway.KeptCount{{Side: side, Count: -1 << 40}}}),
		"more than there are":    kept(collect.Kept{Side: side, Run: "snmp"}, 1<<40),
		"an empty one":           kept(collect.Kept{Side: side}, 1),
		"one of another device":  append(frame(gateway.KeptHead{Format: gateway.KeptFormat, Sides: []gateway.KeptCount{{Side: side, Count: 1}}}), kept(collect.Kept{Side: collect.Side{Device: 8, Source: "ssh"}}, 1)[4:]...),
		"one of another version": frame(gateway.KeptHead{Format: 99}),
	} {
		t.Run(name, func(t *testing.T) {
			n := &notes{got: map[collect.Side][]collect.Kept{}}
			f := newFront(t, func(f *front) { n.hub = f.hub; f.hub.SetKeeper(n) })
			f.impostor(hello, answer)
			until(t, "it is connected", f.linked)
			g := f.hub.Gateway(f.id, "Busan")
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			if g.Reader == nil {
				t.Fatal("no readings are asked for")
			}
			if res, err := g.Reader.ReadSNMP(ctx, collect.SNMPTarget{Address: "10.0.0.4"}); err == nil {
				t.Errorf("a reading of nothing: %+v", res)
			}
			if list, err := g.Lookup(ctx, "bmc.example"); err == nil && len(list) > 0 {
				t.Errorf("a name is %v", list)
			}
			for _, network := range []string{"tcp", "udp"} {
				c, err := g.Dial(ctx, network, "10.0.0.4:22")
				if err != nil {
					continue
				}
				c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
				read := make(chan struct{})
				go func(c net.Conn) { defer close(read); io.CopyN(io.Discard, c, 100) }(c)
				select {
				case <-read:
				case <-time.After(time.Second):
				}
				c.Close()
				<-read
			}
			time.Sleep(100 * time.Millisecond)
			// The devices are not held for ever by what never comes.
			until(t, "the devices can be read", func() bool { return !f.hub.Filling(f.id, side) })
			for _, n := range f.state().Networks {
				if n != "[31m10.0.0.0/8" {
					t.Errorf("shown as it came: %q", n)
				}
			}
		})
	}
	// One that does not say who it is, or something that is none, is no gateway.
	f := newFront(t, nil)
	select {
	case <-f.impostor([]byte("nonsense"), nil):
	case <-time.After(5 * time.Second):
		t.Error("a greeting that is none is taken")
	}
	if f.linked() {
		t.Error("it is connected")
	}
}
