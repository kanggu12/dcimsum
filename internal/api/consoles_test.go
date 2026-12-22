package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/store"
)

// echo is a device that prints what is typed into it.
type echo struct {
	noBMCs
	mu    sync.Mutex
	asked []collect.ConsoleAsk
	open  []*echoTerm
	say   error
}

type echoTerm struct {
	r    *io.PipeReader
	w    *io.PipeWriter
	mu   sync.Mutex
	size [2]int
}

func (e *echo) Console(_ context.Context, ask collect.ConsoleAsk) (collect.Terminal, string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.asked = append(e.asked, ask)
	if e.say != nil {
		return nil, "", e.say
	}
	account := "collector"
	if ask.Account != nil {
		if account = ask.Account.Username; ask.Account.Password != "right" {
			return nil, "", collect.Errorf(collect.AuthFailed, "the device refused the account")
		}
	}
	t := &echoTerm{}
	t.r, t.w = io.Pipe()
	go t.w.Write([]byte("$ "))
	e.open = append(e.open, t)
	return t, account, nil
}

func (t *echoTerm) Read(b []byte) (int, error) { return t.r.Read(b) }
func (t *echoTerm) Write(b []byte) (int, error) {
	go t.w.Write(append([]byte{}, b...))
	return len(b), nil
}
func (t *echoTerm) Resize(c, r int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.size = [2]int{c, r}
	return nil
}
func (t *echoTerm) Break(context.Context) error {
	return collect.Errorf(collect.Unsupported, "no break here")
}
func (t *echoTerm) Close() error { return t.r.CloseWithError(io.ErrClosedPipe) }

// consoleServer has two devices that answer.
func consoleServer(t *testing.T) (*env, *echo, *client) {
	e := newEnv(t)
	dev := &echo{noBMCs: noBMCs{e}}
	e.srv.collect = dev
	t.Cleanup(e.srv.CloseConsoles)
	a := e.setup()
	for _, n := range []string{"n1", "n2"} {
		a.do("POST", "/devices", map[string]any{"name": n, "kind": "server"}).want(t, 201)
	}
	return e, dev, a
}

// consoles sets who may open them.
func (c *client) consoles(t *testing.T, role string) {
	t.Helper()
	c.do("PUT", "/settings", map[string]any{"values": map[string]any{"console.role": role}}, "If-Match", c.do("GET", "/settings", nil).header.Get("ETag")).want(t, 200)
}

// wire is a page's end of a console.
type wire struct {
	t *testing.T
	c *websocket.Conn
}

// at opens the stream of a console, and gives the answer when there is none.
func (c *client) at(t *testing.T, id string, headers ...string) (*wire, int) {
	t.Helper()
	h := http.Header{}
	if c.token != "" {
		h.Set("Authorization", "Bearer "+c.token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		h.Set(headers[i], headers[i+1])
	}
	conn, res, err := websocket.Dial(t.Context(), c.e.ts.URL+"/consoles/"+id+"/stream", &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: h})
	if err != nil {
		if res == nil {
			t.Fatal(err)
		}
		return nil, res.StatusCode
	}
	t.Cleanup(func() { conn.CloseNow() })
	return &wire{t, conn}, 0
}

// next is the next message: what was printed, or what the server tells, but for the word that the
// line is there, which comes at any time.
func (w *wire) next() (string, map[string]any) {
	w.t.Helper()
	for {
		if said, m := w.any(); m == nil || m["type"] != "alive" {
			return said, m
		}
	}
}

// any is the next message, whatever it is.
func (w *wire) any() (string, map[string]any) {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 10*time.Second)
	defer cancel()
	kind, b, err := w.c.Read(ctx)
	if err != nil {
		w.t.Fatal("the stream ended:", err)
	}
	if kind == websocket.MessageBinary {
		return string(b), nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		w.t.Fatal(err)
	}
	return "", m
}

// told reads on to a message of a type.
func (w *wire) told(kind string) map[string]any {
	w.t.Helper()
	for {
		if _, m := w.next(); m != nil && m["type"] == kind {
			return m
		}
	}
}

// prints reads on until something was printed.
func (w *wire) prints(want string) {
	w.t.Helper()
	got := ""
	for !strings.Contains(got, want) {
		s, _ := w.next()
		got += s
	}
}

func (w *wire) send(kind websocket.MessageType, s string) {
	w.t.Helper()
	if err := w.c.Write(w.t.Context(), kind, []byte(s)); err != nil {
		w.t.Fatal(err)
	}
}

// audits are the actions of the audit log about a device, the newest first.
func (e *env) audits(t *testing.T, device int64) []string {
	t.Helper()
	// Written by the server itself for an end that nobody asked for, a moment after it.
	items, err := e.st.ListAudit(context.Background(), e.st.Read(), store.AuditFilter{Entity: "device", EntityID: device, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, i := range items {
		out = append(out, i.Action+" "+i.Actor)
	}
	return out
}

func TestConsole(t *testing.T) {
	e, dev, a := consoleServer(t)
	a.consoles(t, "operator")
	o := e.user(a, "olga", "operator")
	r := a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh", "cols": 120, "rows": 40}).want(t, 201)
	id := r.body["id"].(string)
	if r.body["account"] != "collector" || r.body["shared"] != true || r.body["device"] != "n1" {
		t.Errorf("the console is %s", r.raw)
	}
	if ask := dev.asked[0]; ask.Size != (collect.Size{Cols: 120, Rows: 40}) || ask.Account != nil || ask.Kind != "ssh" {
		t.Errorf("asked for %+v", ask)
	}
	w, _ := a.at(t, id, "Origin", e.ts.URL)
	if m := w.told("state"); m["mine"] != true || m["typing"] != "admin" || m["cols"] != 120.0 {
		t.Errorf("the state is %v", m)
	}
	w.prints("$ ")
	w.send(websocket.MessageBinary, "uptime\r")
	w.prints("uptime\r")
	w.send(websocket.MessageText, `{"type":"resize","cols":90,"rows":30}`)
	if m := w.told("state"); m["cols"] != 90.0 || m["rows"] != 30.0 {
		t.Errorf("after a new size: %v", m)
	}
	for _, bad := range []string{`{"type":"resize","cols":5,"rows":30}`, `{"type":"what"}`, `no`, `{"type":"break"}`} {
		w.send(websocket.MessageText, bad)
		if m := w.told("error"); m["detail"] == "" {
			t.Errorf("%s: %v", bad, m)
		}
	}

	// A page that is behind is sent nothing until it says so.
	w.send(websocket.MessageText, `{"type":"pause"}`)
	w.send(websocket.MessageText, `{"type":"what"}`)
	w.told("error")
	w.send(websocket.MessageBinary, "held\r")
	quiet := make(chan string, 1)
	go func() {
		// Closed also when there is no message, so that the test does not wait for one.
		defer close(quiet)
		p, _ := w.next()
		quiet <- p
	}()
	select {
	case p := <-quiet:
		t.Errorf("%q was sent to a page that asked for nothing", p)
	case <-time.After(200 * time.Millisecond):
	}
	w.send(websocket.MessageText, `{"type":"resume"}`)
	if p := <-quiet; !strings.Contains(p, "held") {
		t.Errorf("after it went on: %q", p)
	}

	// Another one looks, and takes over.
	w2, _ := o.at(t, id)
	if m := w2.told("state"); m["mine"] != false || m["watching"] != 2.0 {
		t.Errorf("the second is told %v", m)
	}
	w2.prints("uptime")
	w2.send(websocket.MessageBinary, "lost")
	w2.send(websocket.MessageText, `{"type":"take"}`)
	if m := w2.told("state"); m["mine"] != true || m["typing"] != "olga" {
		t.Errorf("after taking over: %v", m)
	}
	for m := w.told("state"); m["typing"] != "olga"; m = w.told("state") {
	}
	w2.send(websocket.MessageBinary, "whoami\r")
	s := ""
	for !strings.Contains(s, "whoami") {
		p, _ := w.next()
		s += p
	}
	if strings.Contains(s, "lost") {
		t.Error("something was typed by one who had not the keyboard")
	}
	if items := o.do("GET", "/consoles?device_id=1", nil).want(t, 200).body["items"].([]any); len(items) != 1 || items[0].(map[string]any)["typing"] != "olga" {
		t.Errorf("the list: %v", items)
	}
	if items := o.do("GET", "/consoles?device_id=2", nil).want(t, 200).body["items"].([]any); len(items) != 0 {
		t.Errorf("the other device's: %v", items)
	}

	o.do("DELETE", "/consoles/"+id, nil).want(t, 204)
	if m := w.told("end"); m["why"] != "person" || m["detail"] != "olga" {
		t.Errorf("the end: %v", m)
	}
	o.do("DELETE", "/consoles/"+id, nil).want(t, 404)
	if _, status := a.at(t, id); status != 404 {
		t.Errorf("the stream of a console that has ended: %d", status)
	}
	got := strings.Join(e.audits(t, 1), ", ")
	if want := "device.console_close olga, device.console_take olga, device.console_join olga, device.console_open admin, device.create admin"; got != want {
		t.Errorf("the audit log has\n%s\nnot\n%s", got, want)
	}

	// One that ends by itself is in the log too.
	id = a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201).body["id"].(string)
	w, _ = a.at(t, id)
	w.prints("$ ")
	dev.open[1].w.Close()
	if m := w.told("end"); m["why"] != "device" {
		t.Errorf("a shell that was left: %v", m)
	}
	for i := 0; e.audits(t, 1)[0] != "device.console_close "; i++ {
		if i > 200 {
			t.Fatal("no entry of the end:", e.audits(t, 1))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestConsoleRole(t *testing.T) {
	e, _, a := consoleServer(t)
	o, v := e.user(a, "olga", "operator"), e.user(a, "vera", "viewer")
	id := a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201).body["id"].(string)
	for _, c := range []*client{o, v} {
		c.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 403, "forbidden")
		c.do("GET", "/consoles", nil).want(t, 403, "forbidden")
		c.do("DELETE", "/consoles/"+id, nil).want(t, 403, "forbidden")
		if _, status := c.at(t, id); status != 403 {
			t.Errorf("the stream for one without the role: %d", status)
		}
	}
	if _, status := e.client().at(t, id); status != 401 {
		t.Errorf("the stream for nobody: %d", status)
	}
	if a.do("GET", "/auth/me", nil).body["can_console"] != true || o.do("GET", "/auth/me", nil).body["can_console"] != false {
		t.Error("can_console does not say who may")
	}
	a.consoles(t, "operator")
	o.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201)
	v.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 403, "forbidden")
	// A token has the rights it was given and not those of its owner.
	tok := a.do("POST", "/tokens", map[string]any{"name": "read", "scope": "viewer"}).want(t, 201).body["text"].(string)
	tc := e.client()
	tc.token = tok
	if _, status := tc.at(t, id); status != 403 {
		t.Errorf("a viewer's token of an admin: %d", status)
	}
	w, _ := a.at(t, id)
	w.prints("$ ")
	a.consoles(t, "off")
	if m := w.told("end"); m["why"] != "off" {
		t.Errorf("a console that is open when they are turned off: %v", m)
	}
	for range 1000 {
		if e.srv.consoles.Count() == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if n := e.srv.consoles.Count(); n != 0 {
		t.Errorf("%d consoles go on while they are turned off", n)
	}
	a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 403, "consoles_off")
	if a.do("GET", "/auth/me", nil).body["can_console"] != false {
		t.Error("can_console while consoles are off")
	}
}

// A page of another site can have the browser open a WebSocket with the cookie of whoever looks at
// it, and nothing but the Origin tells.
func TestConsoleOfAnotherSite(t *testing.T) {
	e, _, a := consoleServer(t)
	id := a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201).body["id"].(string)
	for _, o := range []string{"https://evil.example", "null", "http://127.0.0.1.evil.example", e.ts.URL + "0", "//", "http://"} {
		if _, status := a.at(t, id, "Origin", o); status != 403 {
			t.Errorf("from %s: %d", o, status)
		}
	}
	// Behind a proxy that does not pass on the name it was asked for.
	e.srv.cfg.PublicURL = "https://dc.example/dcim"
	if _, status := a.at(t, id, "Origin", "https://dc.example"); status != 0 {
		t.Errorf("from the address people open: %d", status)
	}
	if _, status := a.at(t, id, "Origin", "http://dc.example"); status != 403 {
		t.Errorf("from that address without TLS: %d", status)
	}
	// The name the request was sent to is this server, but a page that came without TLS is not its.
	if _, status := a.at(t, id, "Origin", e.ts.URL); status != 403 {
		t.Errorf("from a page over http of an installation over https: %d", status)
	}
	// Asked for as a page.
	a.do("GET", "/consoles/"+id+"/stream", nil).want(t, 426)
	// Opening one takes the page's own value, as every write does.
	csrf := a.csrf
	a.csrf = ""
	a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 403, "csrf")
	a.csrf = csrf
}

func TestConsoleOwnAccount(t *testing.T) {
	e, dev, a := consoleServer(t)
	a.consoles(t, "operator")
	o, p := e.user(a, "olga", "operator"), e.user(a, "pia", "operator")
	open := func(c *client, pass string) reply {
		return c.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh", "username": "olga.k", "password": pass})
	}
	r := open(o, "right").want(t, 201)
	id := r.body["id"].(string)
	if r.body["shared"] != false || r.body["account"] != "olga.k" || dev.asked[0].Account.Password != "right" {
		t.Errorf("the console is %s", r.raw)
	}
	if strings.Contains(string(r.raw), "right") {
		t.Error("the answer has the password in it")
	}
	// It is hers alone; an admin sees that it is there and can end it, and no more.
	for _, c := range []*client{a, p} {
		if _, status := c.at(t, id); status != 404 {
			t.Errorf("somebody else's console was shown: %d", status)
		}
	}
	p.do("DELETE", "/consoles/"+id, nil).want(t, 404)
	if n := len(p.do("GET", "/consoles", nil).body["items"].([]any)); n != 0 {
		t.Error("another operator sees it in the list")
	}
	if n := len(a.do("GET", "/consoles", nil).body["items"].([]any)); n != 1 {
		t.Error("an admin does not see it in the list")
	}
	if _, status := o.at(t, id); status != 0 {
		t.Errorf("her own: %d", status)
	}
	a.do("DELETE", "/consoles/"+id, nil).want(t, 204)

	// Passwords cannot be tried one after the other.
	last := 0
	for range 5 {
		last = open(o, "wrong").status
	}
	if last != 429 {
		t.Errorf("after five wrong passwords: %d", last)
	}
	if r := open(p, "wrong").want(t, 502, "console_failed"); r.body["class"] != "auth" {
		t.Errorf("a wrong password: %s", r.raw)
	}
	log, _ := json.Marshal(e.audits(t, 1))
	if n := strings.Count(string(log), "console_refused"); n < 3 {
		t.Errorf("%d refusals are in the audit log: %s", n, log)
	}
	raw := string(a.do("GET", "/audit?limit=100", nil).want(t, 200).raw)
	if strings.Contains(raw, "wrong") || strings.Contains(raw, `"right"`) {
		t.Error("the audit log has a password in it")
	}
	a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh", "password": "x"}).want(t, 422)
}

func TestConsoleProblems(t *testing.T) {
	e, dev, a := consoleServer(t)
	for _, c := range []struct {
		err    error
		status int
		code   string
		class  string
	}{
		{collect.Errorf(collect.NotConfigured, "n1 has no host_ip to connect to"), 409, "no_address", ""},
		{collect.Errorf(collect.ReachUnconfirmed, "not confirmed"), 409, "reach_unconfirmed", ""},
		{collect.Errorf(collect.InUse, "another program has the serial port open"), 409, "console_busy", ""},
		{collect.Errorf(collect.Unreachable, "no answer"), 502, "console_failed", "unreachable"},
		// What a library said of it is for the log, and not for a page.
		{&collect.Error{Class: collect.AuthFailed, Detail: "the BMC refused the user name or password", Err: errors.New("rakp1 failed")}, 502, "console_failed", "auth"},
		{collect.Errorf(collect.HostKeyChanged, "another key"), 502, "console_failed", "host_key_changed"},
		{store.ErrNotFound, 404, "not_found", ""},
	} {
		dev.mu.Lock()
		dev.say = c.err
		dev.mu.Unlock()
		r := a.do("POST", "/devices/1/consoles", map[string]any{"kind": "serial"}).want(t, c.status, c.code)
		if got, _ := r.body["class"].(string); got != c.class {
			t.Errorf("%v: the class is %q", c.err, got)
		}
		if strings.Contains(string(r.raw), "rakp1") {
			t.Errorf("a library's words went to the page: %s", r.raw)
		}
	}
	a.do("POST", "/devices/99/consoles", map[string]any{"kind": "ssh"}).want(t, 404)
	a.do("POST", "/devices/1/consoles", map[string]any{"kind": "telnet"}).want(t, 422)
	a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh", "way": "ipmi"}).want(t, 422)
	e.srv.collect = nil
	a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 503, "stopping")
}

// What somebody may no longer do ends while they do it.
func TestConsoleEndsWithTheSignIn(t *testing.T) {
	e, _, a := consoleServer(t)
	e.srv.streamCheck = 50 * time.Millisecond
	a.consoles(t, "operator")
	o, p := e.user(a, "olga", "operator"), e.user(a, "pia", "operator")
	id := o.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201).body["id"].(string)
	w, _ := o.at(t, id)
	w.prints("$ ")
	w2, _ := p.at(t, id)
	o.do("POST", "/auth/logout", nil).want(t, 204)
	if m := w.told("end"); m["why"] != "signed_out" {
		t.Errorf("after signing out: %v", m)
	}
	// The console is there for the others.
	w2.send(websocket.MessageBinary, "x")
	w2.prints("x")
	// A role taken away.
	u := a.do("GET", "/users", nil).want(t, 200)
	for _, i := range u.body["items"].([]any) {
		if m := i.(map[string]any); m["username"] == "pia" {
			a.do("PUT", "/users/"+itoa(int(m["id"].(float64))), map[string]any{"role": "viewer", "display_name": "", "disabled": false}, "If-Match", `"`+itoa(int(m["version"].(float64)))+`"`).want(t, 200)
		}
	}
	if m := w2.told("end"); m["why"] != "signed_out" {
		t.Errorf("after the role was taken away: %v", m)
	}
}

// A page says itself that it is behind, and is sent nothing for a while. It has to be told all the same
// when it may no longer look.
func TestConsoleHeldBackEndsToo(t *testing.T) {
	e, _, a := consoleServer(t)
	e.srv.streamCheck = 50 * time.Millisecond
	a.consoles(t, "operator")
	o := e.user(a, "olga", "operator")
	id := a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201).body["id"].(string)
	w, _ := a.at(t, id)
	w.prints("$ ")
	w2, _ := o.at(t, id)
	w2.prints("$ ")
	w2.send(websocket.MessageText, `{"type":"pause"}`)
	time.Sleep(50 * time.Millisecond)
	o.do("POST", "/auth/logout", nil).want(t, 204)
	time.Sleep(150 * time.Millisecond)
	w.send(websocket.MessageBinary, "secret")
	w.prints("secret")
	for {
		s, m := w2.next()
		if strings.Contains(s, "secret") {
			t.Error("one who has signed out was shown what was printed after it")
		}
		if m != nil && m["type"] == "end" {
			if m["why"] != "signed_out" {
				t.Errorf("told %v", m)
			}
			break
		}
	}
}

// Without a most to them, one script that opens streams takes the memory of the server.
func TestConsoleStreamsHaveAMost(t *testing.T) {
	e, _, a := consoleServer(t)
	e.srv.looks.each = 2
	id := a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201).body["id"].(string)
	one, _ := a.at(t, id)
	a.at(t, id)
	if _, status := a.at(t, id); status != 429 {
		t.Errorf("a third stream of one person: %d", status)
	}
	one.c.CloseNow()
	for i := 0; ; i++ {
		if _, status := a.at(t, id); status == 0 {
			break
		} else if i > 200 {
			t.Fatalf("after one was closed: %d", status)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The consoles end with the server, and what looks at them is told.
// A page hears that its line is there also while nothing is printed, and how much of what it typed
// has come in: by that it knows what did not when the line breaks.
func TestConsoleSaysItIsAlive(t *testing.T) {
	_, _, a := consoleServer(t)
	id := a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201).body["id"].(string)
	w, _ := a.at(t, id)
	alive := func(typed float64) map[string]any {
		t.Helper()
		for {
			if _, m := w.any(); m != nil && m["type"] == "alive" && m["typed"] == typed {
				return m
			}
		}
	}
	run := alive(0)["run"]
	if list := a.do("GET", "/consoles", nil).want(t, 200).body["run"]; run == "" || run != list {
		t.Errorf("the stream is of the run %v, the list of %v", run, list)
	}
	w.send(websocket.MessageBinary, "uptime\r")
	w.send(websocket.MessageBinary, "w\r")
	alive(9)
	// Without anything typed or printed, too.
	start := time.Now()
	alive(9)
	if took := time.Since(start); took > aliveEvery+2*time.Second {
		t.Errorf("nothing was heard for %s", took)
	}
}

// What was typed into a line that the page has given up by then is not carried out when the line
// comes back: the page said that it was not sent.
func TestConsoleDropsWhatComesLate(t *testing.T) {
	_, _, a := consoleServer(t)
	for _, answers := range []bool{true, false} {
		id := a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201).body["id"].(string)
		w, _ := a.at(t, id)
		w.prints("$ ")
		if answers {
			w.send(websocket.MessageText, `{"type":"alive"}`)
		}
		time.Sleep(lateAfter + 500*time.Millisecond)
		w.send(websocket.MessageBinary, "reboot\r")
		if !answers {
			// A program that never answered is not judged by it.
			w.prints("reboot")
			continue
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		for {
			kind, b, err := w.c.Read(ctx)
			if err != nil {
				break
			}
			if kind == websocket.MessageBinary && strings.Contains(string(b), "reboot") {
				t.Fatal("it was typed into the device")
			}
		}
		cancel()
		// The console itself goes on.
		w2, _ := a.at(t, id)
		w2.told("live")
	}
}

func TestConsolesEndWithTheServer(t *testing.T) {
	e, _, a := consoleServer(t)
	id := a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 201).body["id"].(string)
	w, _ := a.at(t, id)
	w.prints("$ ")
	e.srv.CloseConsoles()
	if m := w.told("end"); m["why"] != "stopping" {
		t.Errorf("told %v", m)
	}
	a.do("POST", "/devices/1/consoles", map[string]any{"kind": "ssh"}).want(t, 503, "stopping")
}
