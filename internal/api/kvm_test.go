package api

import (
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/kvm"
	"github.com/kanggu12/dcimsum/internal/store"
)

// screens are devices with a BMC whose KVM shows one colour, served by kvm.Picture as a BMC would
// serve it past the sign-in.
type screens struct {
	echo
	gmu    sync.Mutex
	gasked []collect.GraphicalAsk
}

// grey is the colour of their screens.
var grey = color.NRGBA{0xaa, 0xaa, 0xaa, 0xff}

func (s *screens) Graphical(_ context.Context, ask collect.GraphicalAsk) (io.ReadWriteCloser, string, error) {
	s.gmu.Lock()
	s.gasked = append(s.gasked, ask)
	s.gmu.Unlock()
	account := "collector"
	if ask.Password != "" {
		if account = ""; ask.Password != "right" {
			return nil, "", collect.Errorf(collect.AuthFailed, "the BMC's VNC server: the password was refused")
		}
	}
	pic := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	for i := range pic.Pix {
		pic.Pix[i] = []byte{grey.R, grey.G, grey.B, grey.A}[i%4]
	}
	ours, theirs := net.Pipe()
	go func() {
		defer theirs.Close()
		kvm.Picture(theirs, "n1", pic)
	}()
	if err := kvm.SignIn(ours, ""); err != nil {
		return nil, "", err
	}
	return ours, account, nil
}

// screenServer has two devices whose KVM answers.
func screenServer(t *testing.T) (*env, *screens, *client, []int64) {
	e := newEnv(t)
	dev := &screens{echo: echo{noBMCs: noBMCs{e}}}
	e.srv.collect = dev
	t.Cleanup(e.srv.CloseConsoles)
	a := e.setup()
	var ids []int64
	for _, n := range []string{"n1", "n2"} {
		ids = append(ids, int64(a.do("POST", "/devices", map[string]any{"name": n, "kind": "server"}).want(t, 201).body["id"].(float64)))
	}
	return e, dev, a, ids
}

// screen opens the stream of a graphical console, and gives the answer when there is none.
func (c *client) screen(t *testing.T, id string) (net.Conn, int) {
	t.Helper()
	h := http.Header{}
	if c.token != "" {
		h.Set("Authorization", "Bearer "+c.token)
	}
	conn, res, err := websocket.Dial(t.Context(), c.e.ts.URL+"/kvm/"+id+"/stream", &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: h, Subprotocols: []string{"binary"}})
	if err != nil {
		if res == nil {
			t.Fatal(err)
		}
		return nil, res.StatusCode
	}
	nc := websocket.NetConn(t.Context(), conn, websocket.MessageBinary)
	t.Cleanup(func() { nc.Close() })
	return nc, 0
}

// look signs in as a viewer does to what dcimsum offers, asks for the whole screen in 32-bit
// pixels, red first, and gives the colour of its middle.
func look(t *testing.T, c net.Conn) color.NRGBA {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	line := make([]byte, 12)
	if _, err := io.ReadFull(c, line); err != nil || string(line) != "RFB 003.008\n" {
		t.Fatalf("version %q %v", line, err)
	}
	io.WriteString(c, "RFB 003.008\n")
	types := make([]byte, 2)
	io.ReadFull(c, types)
	if types[0] != 1 || types[1] != 1 {
		t.Fatalf("dcimsum offers %v, not the one type None", types)
	}
	c.Write([]byte{1})
	result := make([]byte, 4)
	io.ReadFull(c, result)
	c.Write([]byte{1})
	head := make([]byte, 24)
	if _, err := io.ReadFull(c, head); err != nil {
		t.Fatal(err)
	}
	w, h := binary.BigEndian.Uint16(head), binary.BigEndian.Uint16(head[2:])
	io.CopyN(io.Discard, c, int64(binary.BigEndian.Uint32(head[20:])))
	c.Write([]byte{0, 0, 0, 0, 32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16, 0, 0, 0})
	req := []byte{3, 0, 0, 0, 0, 0}
	req = binary.BigEndian.AppendUint16(req, w)
	req = binary.BigEndian.AppendUint16(req, h)
	c.Write(req)
	// A server may send the screen in several rectangles of raw pixels, as x11vnc does; the one
	// with the point a quarter in from the top left says its colour. The middle is where X puts the
	// pointer, which x11vnc draws into the screen for a viewer that does not draw it itself.
	mx, my := int(w)/4, int(h)/4
	for {
		head := make([]byte, 4)
		if _, err := io.ReadFull(c, head); err != nil {
			t.Fatal(err)
		}
		if head[0] != 0 {
			t.Fatalf("a message of type %d", head[0])
		}
		for range binary.BigEndian.Uint16(head[2:]) {
			r := make([]byte, 12)
			if _, err := io.ReadFull(c, r); err != nil {
				t.Fatal(err)
			}
			x, y := int(binary.BigEndian.Uint16(r)), int(binary.BigEndian.Uint16(r[2:]))
			rw, rh := int(binary.BigEndian.Uint16(r[4:])), int(binary.BigEndian.Uint16(r[6:]))
			if enc := binary.BigEndian.Uint32(r[8:]); enc != 0 {
				t.Fatalf("a rectangle in encoding %d", enc)
			}
			px := make([]byte, rw*rh*4)
			if _, err := io.ReadFull(c, px); err != nil {
				t.Fatal(err)
			}
			if mx >= x && mx < x+rw && my >= y && my < y+rh {
				at := ((my-y)*rw + mx - x) * 4
				return color.NRGBA{px[at], px[at+1], px[at+2], 0xff}
			}
		}
	}
}

// waitFor waits until the audit log of a device has an entry.
func (e *env) waitFor(t *testing.T, device int64, entry string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if strings.Contains(strings.Join(e.audits(t, device), "\n"), entry) {
			return
		}
	}
	t.Errorf("the audit log has no %q:\n%s", entry, strings.Join(e.audits(t, device), "\n"))
}

func TestGraphicalConsole(t *testing.T) {
	e, dev, a, ids := screenServer(t)
	a.consoles(t, "operator")
	ops := e.user(a, "ops", "operator")
	other := e.user(a, "other", "operator")
	viewer := e.user(a, "looker", "viewer")
	path := fmt.Sprintf("/devices/%d/kvm", ids[0])

	opened := ops.do("POST", path, map[string]any{"way": "vnc"}).want(t, 201).body
	id := opened["id"].(string)
	if opened["port"] != float64(5900) || opened["account"] != "collector" || opened["way"] != "vnc" || opened["shown"] != false {
		t.Errorf("opened %v", opened)
	}
	// Somebody else's is not there for them, also in the list.
	if _, code := other.screen(t, id); code != 404 {
		t.Errorf("another person's: %d", code)
	}
	if n := len(other.do("GET", "/kvm", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Errorf("another person lists %d", n)
	}
	if n := len(a.do("GET", "/kvm", nil).want(t, 200).body["items"].([]any)); n != 1 {
		t.Errorf("an admin lists %d", n)
	}
	other.do("DELETE", "/kvm/"+id, nil).want(t, 404)
	c, code := ops.screen(t, id)
	if code != 0 {
		t.Fatalf("the stream: %d", code)
	}
	if got := look(t, c); got != grey {
		t.Errorf("the screen is %v", got)
	}
	// One page shows it.
	if _, code := ops.screen(t, id); code != 409 {
		t.Errorf("a second page: %d", code)
	}
	// The page closes, and the console ends with it, in the opener's name: no request of theirs
	// writes it.
	c.Close()
	e.waitFor(t, ids[0], "device.kvm_close ops")
	if n := len(ops.do("GET", "/kvm", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Errorf("still open: %d", n)
	}
	me := ops.do("GET", "/auth/me", nil).want(t, 200).body["user"].(map[string]any)
	if last, err := e.st.ListAudit(context.Background(), e.st.Read(), store.AuditFilter{Entity: "device", EntityID: ids[0], Limit: 1}); err != nil || len(last) != 1 || last[0].Action != "device.kvm_close" || last[0].UserID == nil || float64(*last[0].UserID) != me["id"] {
		t.Errorf("the end: %v %+v, the opener %v", err, last, me["id"])
	}

	// Another VNC port is for admins: on a host of many, as a hypervisor with virtual BMCs, it is
	// another machine, or a service that would be told the password.
	ops.do("POST", path, map[string]any{"way": "vnc", "port": 5901}).want(t, 403, "forbidden")
	wide := a.do("POST", path, map[string]any{"way": "vnc", "port": 5901}).want(t, 201).body["id"].(string)
	a.do("DELETE", "/kvm/"+wide, nil).want(t, 204)

	// Ended by its owner while a page shows it: the page's stream ends.
	id = ops.do("POST", path, map[string]any{"way": "vnc"}).want(t, 201).body["id"].(string)
	c, _ = ops.screen(t, id)
	look(t, c)
	ops.do("DELETE", "/kvm/"+id, nil).want(t, 204)
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.Copy(io.Discard, c); err != nil && !strings.Contains(err.Error(), "closed") && !strings.Contains(err.Error(), "EOF") {
		t.Errorf("the stream after its end: %v", err)
	}

	// A password of one's own: refused, told in the audit log without itself, and taken.
	ops.do("POST", path, map[string]any{"way": "vnc", "password": "wrong-one"}).want(t, 502, "console_failed")
	ops.do("POST", path, map[string]any{"way": "websocket", "password": "right"}).want(t, 422)
	own := ops.do("POST", path, map[string]any{"way": "vnc", "password": "right"}).want(t, 201).body
	if own["account"] != "" {
		t.Errorf("own password: %v", own)
	}
	ops.do("DELETE", "/kvm/"+own["id"].(string), nil).want(t, 204)
	if raw := string(a.do("GET", "/audit?limit=100", nil).want(t, 200).raw); strings.Contains(raw, "wrong-one") || strings.Contains(raw, `"right"`) {
		t.Error("the audit log has a password in it")
	}
	log := strings.Join(e.audits(t, ids[0]), "\n")
	for _, want := range []string{"device.kvm_open ops", "device.kvm_close ops", "device.console_refused ops"} {
		if !strings.Contains(log, want) {
			t.Errorf("the audit log has no %q:\n%s", want, log)
		}
	}
	dev.gmu.Lock()
	if last := dev.gasked[len(dev.gasked)-1]; last.Way.Kind != "vnc" || last.Password != "right" || last.Device != ids[0] {
		t.Errorf("asked %+v", last)
	}
	if dev.gasked[1].Way.Port != 5901 {
		t.Errorf("the port: %+v", dev.gasked[1])
	}
	dev.gmu.Unlock()

	// Who may: a viewer is below the setting; nobody once it is off, and what is open ends.
	viewer.do("POST", path, map[string]any{"way": "vnc"}).want(t, 403, "forbidden")
	id = ops.do("POST", path, map[string]any{"way": "vnc"}).want(t, 201).body["id"].(string)
	a.consoles(t, "off")
	ops.do("POST", path, map[string]any{"way": "vnc"}).want(t, 403, "consoles_off")
	if _, code := ops.screen(t, id); code != 403 {
		t.Errorf("the stream once they are off: %d", code)
	}
}

// One person has a few open at most, and many at once do not pass that.
func TestGraphicalConsoleLimits(t *testing.T) {
	e, _, a, ids := screenServer(t)
	a.consoles(t, "operator")
	ops := e.user(a, "ops", "operator")
	path := fmt.Sprintf("/devices/%d/kvm", ids[1])
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 7 {
		wg.Go(func() {
			r := ops.do("POST", path, map[string]any{"way": "vnc"})
			mu.Lock()
			codes[r.status]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if codes[201] != 4 || codes[429] != 3 {
		t.Errorf("answers %v", codes)
	}
}

// An iDRAC has VNC at a port of its own, which an operator may open without naming it.
func TestKVMPortOfAnIDRAC(t *testing.T) {
	e, dev, a, _ := screenServer(t)
	a.consoles(t, "operator")
	o := e.user(a, "olga", "operator")
	id := int64(a.do("POST", "/devices", map[string]any{"name": "r740", "kind": "server", "recorded_manufacturer": "Dell Inc."}).want(t, 201).body["id"].(float64))
	path := fmt.Sprintf("/devices/%d/kvm", id)
	if r := o.do("POST", path, map[string]any{"way": "vnc"}).want(t, 201); r.body["port"] != 5901.0 || dev.gasked[0].Way.Port != 5901 {
		t.Errorf("an iDRAC was asked at %v, and the console says %v", dev.gasked[0].Way, r.body["port"])
	}
	o.do("POST", path, map[string]any{"way": "vnc", "port": 5901}).want(t, 201)
	// The viewer of its own is there.
	o.do("POST", path, map[string]any{"way": "vnc", "port": 5900}).want(t, 403, "forbidden")
}
