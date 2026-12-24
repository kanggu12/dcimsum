package alerts

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// All of these talk to servers made here, on this machine's loopback address: nothing is sent to
// anything outside the test.

func secretOf(address, secret string) vault.ChannelSecret {
	return vault.ChannelSecret{Address: address, Secret: secret}
}

// receiver keeps what was posted to it and answers as told.
type receiver struct {
	*httptest.Server
	mu     sync.Mutex
	got    []http.Header
	bodies []string
	answer func(n int, w http.ResponseWriter, r *http.Request)
}

func newReceiver(t *testing.T, answer func(n int, w http.ResponseWriter, r *http.Request)) *receiver {
	t.Helper()
	r := &receiver{answer: answer}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.got, r.bodies = append(r.got, req.Header.Clone()), append(r.bodies, string(b))
		n := len(r.got)
		r.mu.Unlock()
		if r.answer != nil {
			r.answer(n, w, req)
		}
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

func delivery(kind, address, secret string) *Delivery {
	return &Delivery{Channel: &model.AlertChannel{AlertChannelFields: model.AlertChannelFields{Kind: kind, Language: "en"}}, Secret: secretOf(address, secret), Key: "key-1", Zone: time.UTC,
		Message: Message{Event: "issues", Site: "Lab", URL: "https://dcim.example", At: at, OpenedCount: 1, Opened: []Fault{fault(1, "cn001", "A01", "ssh", "critical")}}}
}

func TestPlainWebhook(t *testing.T) {
	r := newReceiver(t, nil)
	s := &Sender{Version: "1.2.3", ThisHost: true}
	if out := s.Send(context.Background(), delivery("webhook", r.URL+"/in?token=abcdefgh", "shh")); out.Error != "" || out.Status != 200 {
		t.Fatalf("%+v", out)
	}
	h := r.got[0]
	if h.Get("Idempotency-Key") != "key-1" || h.Get("X-Dcimsum-Event") != "issues" || h.Get("User-Agent") != "dcimsum/1.2.3" || h.Get("Content-Type") != "application/json" {
		t.Errorf("%v", h)
	}
	// As a receiver checks it.
	if h.Get("X-Dcimsum-Signature") != "sha256="+Sign("shh", h.Get("X-Dcimsum-Timestamp"), []byte(r.bodies[0])) {
		t.Errorf("signature %s", h.Get("X-Dcimsum-Signature"))
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(r.bodies[0]), &body); err != nil {
		t.Fatal(err)
	}
	if body["version"] != 1.0 || body["id"] != "key-1" || body["title"] != "Critical: cn001 SSH collection failed, Room A / A01" || body["opened_count"] != 1.0 || len(body["ended"].([]any)) != 0 ||
		body["opened"].([]any)[0].(map[string]any)["opened_at"] != "2027-03-04T05:06:00.000Z" {
		t.Errorf("%s", r.bodies[0])
	}
	// Without a secret there is no signature, which a receiver would take for one it can check.
	s.Send(context.Background(), delivery("webhook", r.URL, ""))
	if r.got[1].Get("X-Dcimsum-Signature") != "" {
		t.Error("signed with nothing")
	}
}

func TestSlackAndTeamsShapes(t *testing.T) {
	r := newReceiver(t, nil)
	s := &Sender{ThisHost: true}
	for _, kind := range []string{"slack", "teams"} {
		if out := s.Send(context.Background(), delivery(kind, r.URL, "")); out.Error != "" {
			t.Fatalf("%s: %+v", kind, out)
		}
	}
	var sl struct {
		Text        string
		Attachments []struct{ Color, Text, Fallback string }
	}
	if err := json.Unmarshal([]byte(r.bodies[0]), &sl); err != nil || sl.Text != "*<https://dcim.example/issues?state=all&told=key-1|Lab: Critical: cn001 SSH collection failed, Room A / A01>*" {
		t.Errorf("%v %q", err, sl.Text)
	}
	if len(sl.Attachments) != 2 || sl.Attachments[0].Color != "danger" || sl.Attachments[0].Text != "*Critical*  cn001 SSH collection failed  _Room A / A01, since Mar 4 05:06_" ||
		sl.Attachments[1].Text != "<https://dcim.example/issues?told=key-1&ack=1|Acknowledge>    <https://dcim.example/issues?state=all&told=key-1|Open dcimsum>" {
		t.Errorf("%+v", sl.Attachments)
	}
	var te struct {
		Type        string
		Attachments []struct {
			ContentType string
			Content     struct {
				Type    string
				Version string
				Body    []struct {
					Type, Style string
					Items       []struct{ Type, Text string }
				}
				Actions []struct{ Type, Title, URL string }
			}
		}
	}
	if err := json.Unmarshal([]byte(r.bodies[1]), &te); err != nil || te.Type != "message" || len(te.Attachments) != 1 {
		t.Fatalf("%v %s", err, r.bodies[1])
	}
	a := te.Attachments[0]
	if c := a.Content; a.ContentType != "application/vnd.microsoft.card.adaptive" || c.Type != "AdaptiveCard" || c.Version != "1.2" || len(c.Body) != 2 || c.Body[0].Style != "attention" || c.Body[1].Style != "attention" ||
		c.Body[1].Items[0].Text != "**Critical**  cn001 SSH collection failed" || len(c.Actions) != 2 || c.Actions[0].Title != "Acknowledge" || c.Actions[0].URL != "https://dcim.example/issues?told=key-1&ack=1" {
		t.Errorf("%s", r.bodies[1])
	}
}

// Many faults keep within what Slack shows of an attachment and how many it takes.
func TestSlackTakesManyFaults(t *testing.T) {
	d := delivery("slack", "", "")
	d.Message.Opened, d.Message.Ended = nil, nil
	for i := range 40 {
		level := "critical"
		if i%4 != 0 {
			level = "warning"
		}
		f := fault(i+1, fmt.Sprintf("cn%03d", i+1), fmt.Sprintf("A%02d", i), health.Codes[i%len(health.Codes)], level)
		d.Message.Opened = append(d.Message.Opened, f)
		f.EndedAt = ptr(at + 60_000)
		d.Message.Ended = append(d.Message.Ended, f)
	}
	d.Message.OpenedCount, d.Message.EndedCount = 900, 900
	b, err := json.Marshal(payload(d))
	if err != nil {
		t.Fatal(err)
	}
	var sl struct {
		Text        string
		Attachments []struct{ Color, Text, Pretext string }
	}
	if err := json.Unmarshal(b, &sl); err != nil {
		t.Fatal(err)
	}
	colors := map[string]int{}
	for _, a := range sl.Attachments {
		colors[a.Color]++
		if strings.Count(a.Text, "\n") >= 5 {
			t.Errorf("Slack folds this: %s", a.Text)
		}
	}
	if len(sl.Attachments) > 20 || colors["danger"] == 0 || colors["warning"] == 0 || colors["good"] == 0 {
		t.Errorf("%d attachments, %v", len(sl.Attachments), colors)
	}
}

// What opened may be enough for all the attachments Slack takes. The parts after it still have one each: they had
// none left to stand in, which was the end of the server. Only what opened has no name over it.
func TestSlackHasRoomForEveryPart(t *testing.T) {
	d := delivery("slack", "", "")
	d.Message.Opened, d.Message.Again, d.Message.Acked, d.Message.Ended = nil, nil, nil, nil
	d.Message.OpenedCount, d.Message.AgainCount, d.Message.AckedCount, d.Message.EndedCount = 30, 30, 30, 30
	// A template of a channel may make each line this long.
	d.Channel.LineTemplate = "{device} " + strings.Repeat("see the wiki, ", 34)
	for i := range maxLines {
		f := fault(i+1, fmt.Sprintf("cn%03d", i+1), fmt.Sprintf("A%02d", i), health.Codes[i+3], []string{"critical", "warning"}[i%2])
		for _, list := range []*[]Fault{&d.Message.Opened, &d.Message.Again, &d.Message.Acked, &d.Message.Ended} {
			*list = append(*list, f)
		}
	}
	b, err := json.Marshal(payload(d))
	if err != nil {
		t.Fatal(err)
	}
	var sl struct{ Attachments []struct{ Pretext string } }
	if err := json.Unmarshal(b, &sl); err != nil {
		t.Fatal(err)
	}
	heads := 0
	for _, a := range sl.Attachments {
		if a.Pretext != "" {
			heads++
		}
	}
	if len(sl.Attachments) != 20 || heads != 3 {
		t.Errorf("%d attachments, %d of them with the name of a part", len(sl.Attachments), heads)
	}
}

// A message that cannot be written is given up, and the server goes on.
func TestAMessageThatCannotBeWritten(t *testing.T) {
	d := delivery("webhook", "https://hooks.example/x", "")
	// Without a time zone there is no time to write.
	d.Zone, d.Channel.LineTemplate = nil, "{since}"
	if out := (&Sender{}).Send(context.Background(), d); out.Error != "protocol" || out.Detail != "the message could not be written" {
		t.Errorf("%+v", out)
	}
}

// What each answer means, and which are worth another try.
func TestAnswersOfAWebhook(t *testing.T) {
	for _, c := range []struct {
		status int
		header string
		kind   string
		again  bool
		after  time.Duration
	}{
		{200, "", "", false, 0}, {202, "", "", false, 0}, {204, "", "", false, 0},
		{302, "", "redirect", false, 0}, {400, "", "status", false, 0}, {404, "", "status", false, 0}, {410, "", "status", false, 0},
		{408, "", "status", true, 0}, {429, "7", "status", true, 7 * time.Second}, {429, "999999999999", "status", true, time.Hour}, {503, "nonsense", "status", true, 0}, {500, "", "status", true, 0},
	} {
		r := newReceiver(t, func(_ int, w http.ResponseWriter, req *http.Request) {
			if c.header != "" {
				w.Header().Set("Retry-After", c.header)
			}
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(c.status)
			if c.status >= 400 {
				fmt.Fprintf(w, "no such hook: %s\n", req.URL.Path)
			}
		})
		out := (&Sender{ThisHost: true}).Send(context.Background(), delivery("slack", r.URL+"/services/SECRETSECRET", ""))
		if out.Error != c.kind || out.Again != c.again || out.After != c.after || out.Status != c.status {
			t.Errorf("%d: %+v", c.status, out)
		}
		if strings.Contains(out.Detail, "SECRET") || c.kind == "status" && out.Detail != "no such hook: …" {
			t.Errorf("%d says %q", c.status, out.Detail)
		}
		if r.count() != 1 {
			t.Errorf("%d: asked %d times", c.status, r.count())
		}
	}
}

// A receiver that is not there, does not answer, hangs up half way, or has a certificate nobody
// vouches for.
func TestWebhookFailures(t *testing.T) {
	gone := newReceiver(t, nil)
	gone.Close()
	cut := newReceiver(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
	})
	release := make(chan struct{})
	slow := newReceiver(t, func(int, http.ResponseWriter, *http.Request) { <-release })
	defer close(release)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer secure.Close()
	plainHTTP := newReceiver(t, nil)
	for name, c := range map[string]struct {
		address, kind string
		again         bool
	}{
		"refused":         {gone.URL + "/SECRETSECRET", "unreachable", true},
		"cut":             {cut.URL + "/SECRETSECRET", "protocol", true},
		"slow":            {slow.URL + "/SECRETSECRET", "timeout", true},
		"unknown issuer":  {secure.URL + "/SECRETSECRET", "tls", true},
		"not TLS":         {strings.Replace(plainHTTP.URL, "http:", "https:", 1) + "/SECRETSECRET", "tls", true},
		"no such name":    {"http://nowhere.invalid/SECRETSECRET", "unreachable", true},
		"no address":      {"", "address", false},
		"not an address":  {"ftp://files.example/SECRETSECRET", "address", false},
		"broken address":  {"http://[::1/SECRETSECRET", "address", false},
		"nothing but one": {"SECRETSECRET", "address", false},
	} {
		// Only the slow one is to be waited for in vain: on a busy machine a handshake takes longer than half a second.
		wait := 30 * time.Second
		if name == "slow" {
			wait = 500 * time.Millisecond
		}
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		out := (&Sender{ThisHost: true}).Send(ctx, delivery("webhook", c.address, ""))
		cancel()
		if out.Error != c.kind || out.Again != c.again || strings.Contains(out.Detail, "SECRET") || out.Detail == "" {
			t.Errorf("%s: %+v", name, out)
		}
	}
	// With the issuer known it arrives.
	roots := x509.NewCertPool()
	roots.AddCert(secure.Certificate())
	if out := (&Sender{ThisHost: true, Roots: roots}).Send(context.Background(), delivery("webhook", secure.URL, "")); out.Error != "" {
		t.Errorf("%+v", out)
	}
}

// A name that stands for a closed address is found out when it is connected to, and a redirect
// to one is not followed.
func TestClosedWhenConnecting(t *testing.T) {
	inside := newReceiver(t, nil)
	u, _ := url.Parse(inside.URL)
	// The name is resolved by the system; what is checked is the number it connects to.
	conn, err := outbound.Dialer(false).DialContext(context.Background(), "tcp", net.JoinHostPort("localhost", u.Port()))
	if err == nil {
		conn.Close()
		t.Fatal("connected to this host")
	}
	if out := failed(err, vault.ChannelSecret{}); out.Error != "address" || out.Again {
		t.Errorf("%+v", out)
	}
	front := newReceiver(t, func(_ int, w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, inside.URL, http.StatusFound) })
	if out := (&Sender{ThisHost: true}).Send(context.Background(), delivery("webhook", front.URL, "")); out.Error != "redirect" {
		t.Errorf("%+v", out)
	}
	if inside.count() != 0 {
		t.Error("something was sent to the closed address")
	}
}

// mailServer is a small SMTP server: enough of the protocol to see what a client does with each
// answer.
type mailServer struct {
	addr string
	mu   sync.Mutex
	// letters are the messages taken, and asked every command, with sign-ins decoded.
	letters []string
	asked   []string
}

type mailRules struct {
	cert     *tls.Certificate
	implicit bool
	// auth is the ways to sign in it offers, "" for none.
	auth string
	// answers replaces the answer to a command, by its first word or whole line; "cut" hangs up.
	answers map[string]string
}

func newMailServer(t *testing.T, rules mailRules) *mailServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	m := &mailServer{addr: ln.Addr().String()}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go m.serve(c, rules)
		}
	}()
	return m
}

func (m *mailServer) serve(c net.Conn, rules mailRules) {
	defer func() { c.Close() }()
	secure := rules.implicit
	if rules.implicit {
		c = tls.Server(c, &tls.Config{Certificates: []tls.Certificate{*rules.cert}})
	}
	r := bufio.NewReader(c)
	say := func(s string) { io.WriteString(c, s+"\r\n") }
	line := func() (string, bool) {
		l, err := r.ReadString('\n')
		return strings.TrimRight(l, "\r\n"), err == nil
	}
	decoded := func() string {
		l, _ := line()
		b, _ := base64.StdEncoding.DecodeString(l)
		return string(b)
	}
	note := func(s string) { m.mu.Lock(); m.asked = append(m.asked, s); m.mu.Unlock() }
	say("220 mail.example ESMTP")
	for {
		l, ok := line()
		if !ok {
			return
		}
		word, _, _ := strings.Cut(l, " ")
		word = strings.ToUpper(word)
		a, special := rules.answers[l]
		if !special {
			a, special = rules.answers[word]
		}
		if word != "AUTH" {
			note(l)
		}
		if special {
			if a == "cut" {
				return
			}
			say(a)
			continue
		}
		switch word {
		case "EHLO":
			ext := []string{"mail.example"}
			if rules.cert != nil && !secure {
				ext = append(ext, "STARTTLS")
			}
			if rules.auth != "" && secure {
				ext = append(ext, "AUTH "+rules.auth)
			}
			for i, e := range ext {
				sep := "-"
				if i == len(ext)-1 {
					sep = " "
				}
				say("250" + sep + e)
			}
		case "STARTTLS":
			say("220 go ahead")
			c = tls.Server(c, &tls.Config{Certificates: []tls.Certificate{*rules.cert}})
			r, secure = bufio.NewReader(c), true
		case "AUTH":
			if strings.HasPrefix(l, "AUTH PLAIN ") {
				b, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(l, "AUTH PLAIN "))
				note("plain " + strings.ReplaceAll(string(b), "\x00", "|"))
			} else {
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
				user := decoded()
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
				note("login " + user + "|" + decoded())
			}
			say("235 welcome")
		case "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, ok := line()
				if !ok {
					return
				}
				if l == "." {
					break
				}
				b.WriteString(l + "\n")
			}
			if a := rules.answers["."]; a != "" {
				if a != "cut" {
					say(a)
					continue
				}
				return
			}
			m.mu.Lock()
			m.letters = append(m.letters, b.String())
			m.mu.Unlock()
			say("250 taken")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (m *mailServer) said() (letters, asked []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.letters...), append([]string(nil), m.asked...)
}

// certificate is the one of Go's own test server, for 127.0.0.1 and example.com.
func certificate(t *testing.T) (*tls.Certificate, *x509.CertPool) {
	t.Helper()
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	return &s.TLS.Certificates[0], pool
}

func letterTo(addr, security, user, password string, to ...string) *Delivery {
	host, port, _ := net.SplitHostPort(addr)
	n, _ := strconv.ParseInt(port, 10, 64)
	d := delivery("email", "", password)
	d.Channel.MailHost, d.Channel.MailPort, d.Channel.MailSecurity, d.Channel.MailUser = host, n, security, user
	d.Channel.MailFrom, d.Channel.MailTo, d.Channel.Language = "서버룸 <alerts@example.com>", to, "ko"
	d.Message.Refs = []string{"first", "second", "key-1"}
	return d
}

func TestMail(t *testing.T) {
	cert, roots := certificate(t)
	s := &Sender{ThisHost: true, Roots: roots}
	for name, c := range map[string]struct {
		rules    mailRules
		security string
		user     string
		signIn   string
	}{
		"STARTTLS and PLAIN": {mailRules{cert: cert, auth: "LOGIN PLAIN"}, "starttls", "ops", "plain |ops|pass word"},
		"TLS and LOGIN":      {mailRules{cert: cert, implicit: true, auth: "LOGIN"}, "tls", "ops", "login ops|pass word"},
		"no TLS, no sign-in": {mailRules{}, "none", "", ""},
	} {
		m := newMailServer(t, c.rules)
		out := s.Send(context.Background(), letterTo(m.addr, c.security, c.user, "pass word", "a@example.com", "Bee <b@example.com>"))
		letters, asked := m.said()
		if out.Error != "" || out.Status != 250 || len(letters) != 1 {
			t.Errorf("%s: %+v, %d letters, %q", name, out, len(letters), asked)
			continue
		}
		all := strings.Join(asked, "\n")
		if c.signIn != "" && !strings.Contains(all, c.signIn) || c.signIn == "" && strings.Contains(all, "pass") {
			t.Errorf("%s: %q", name, asked)
		}
		if !strings.Contains(all, "MAIL FROM:<alerts@example.com>") || !strings.Contains(all, "RCPT TO:<a@example.com>\nRCPT TO:<b@example.com>") {
			t.Errorf("%s: %q", name, asked)
		}
		head, _, _ := strings.Cut(letters[0], "\n\n")
		msg, err := mail.ReadMessage(strings.NewReader(letters[0]))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		kind, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
		if err != nil || kind != "multipart/alternative" {
			t.Fatalf("%s: %s %v", name, kind, err)
		}
		parts := multipart.NewReader(msg.Body, params["boundary"])
		for _, want := range [][2]string{{"text/plain; charset=utf-8", "[심각] cn001 SSH 수집 실패\r\n    Room A / A01"}, {"text/html; charset=utf-8", `<b style="color:#d64545">심각</b>`}} {
			p, err := parts.NextPart()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			text, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
			if err != nil || p.Header.Get("Content-Type") != want[0] || !strings.Contains(string(text), want[1]) {
				t.Errorf("%s: %s %v %s", name, p.Header.Get("Content-Type"), err, text)
			}
		}
		if msg.Header.Get("In-Reply-To") != "<first@example.com>" || strings.Join(strings.Fields(msg.Header.Get("References")), " ") != "<first@example.com> <second@example.com>" {
			t.Errorf("%s: it answers %q, %q", name, msg.Header.Get("In-Reply-To"), msg.Header.Get("References"))
		}
		if !strings.Contains(head, "Message-ID: <key-1@example.com>") || !strings.Contains(head, "Auto-Submitted: auto-generated") || !strings.Contains(head, "\"Bee\" <b@example.com>") {
			t.Errorf("%s: %s", name, head)
		}
		for _, l := range strings.Split(head, "\n") {
			if v, ok := strings.CutPrefix(l, "Subject: "); ok {
				if got, err := new(mime.WordDecoder).DecodeHeader(v); err != nil || got != "[Lab] 심각: cn001 SSH 수집 실패, Room A / A01" {
					t.Errorf("%s: subject %q %v", name, got, err)
				}
			}
			if len(l) > 900 || strings.ContainsFunc(l, func(r rune) bool { return r > 126 }) {
				t.Errorf("%s: header %q", name, l)
			}
		}
	}
}

func TestMailFailures(t *testing.T) {
	cert, roots := certificate(t)
	for name, c := range map[string]struct {
		rules    mailRules
		security string
		user     string
		roots    *x509.CertPool
		kind     string
		status   int
		again    bool
	}{
		"no STARTTLS offered":    {mailRules{}, "starttls", "ops", roots, "no_tls", 0, false},
		"unknown issuer":         {mailRules{cert: cert}, "starttls", "ops", nil, "tls", 0, true},
		"sign-in refused":        {mailRules{cert: cert, auth: "PLAIN", answers: map[string]string{"AUTH": "535 5.7.8 pass word is wrong"}}, "starttls", "ops", roots, "auth", 535, false},
		"sign-in later":          {mailRules{cert: cert, auth: "PLAIN", answers: map[string]string{"AUTH": "454 4.7.0 try later"}}, "starttls", "ops", roots, "status", 454, true},
		"no way to sign in":      {mailRules{cert: cert, auth: "GSSAPI"}, "starttls", "ops", roots, "auth", 0, false},
		"sender refused":         {mailRules{answers: map[string]string{"MAIL": "553 5.7.1 not yours"}}, "none", "", nil, "status", 553, false},
		"nobody there":           {mailRules{answers: map[string]string{"RCPT": "550 5.1.1 unknown"}}, "none", "", nil, "recipient", 550, false},
		"greylisted":             {mailRules{answers: map[string]string{"RCPT": "451 4.7.1 later"}}, "none", "", nil, "recipient", 451, true},
		"letter refused":         {mailRules{answers: map[string]string{".": "552 5.3.4 too big"}}, "none", "", nil, "status", 552, false},
		"cut before the letter":  {mailRules{answers: map[string]string{"DATA": "cut"}}, "none", "", nil, "protocol", 0, true},
		"cut after the letter":   {mailRules{answers: map[string]string{".": "cut"}}, "none", "", nil, "protocol", 0, true},
		"closed to new messages": {mailRules{answers: map[string]string{"MAIL": "421 4.3.2 closing"}}, "none", "", nil, "status", 421, true},
	} {
		m := newMailServer(t, c.rules)
		out := (&Sender{ThisHost: true, Roots: c.roots}).Send(context.Background(), letterTo(m.addr, c.security, c.user, "pass word", "a@example.com"))
		if out.Error != c.kind || out.Status != c.status || out.Again != c.again || strings.Contains(out.Detail, "pass word") {
			t.Errorf("%s: %+v", name, out)
		}
		if letters, asked := m.said(); len(letters) != 0 || strings.Contains(strings.Join(asked, " "), "pass word") && c.kind != "auth" {
			t.Errorf("%s: %d letters, %q", name, len(letters), asked)
		}
	}
	// One who left does not keep the others from being told, and the log names them.
	m := newMailServer(t, mailRules{answers: map[string]string{"RCPT TO:<gone@example.com>": "550 5.1.1 unknown"}})
	out := (&Sender{ThisHost: true}).Send(context.Background(), letterTo(m.addr, "none", "", "", "gone@example.com", "a@example.com"))
	if letters, _ := m.said(); out.Error != "" || out.Detail != "refused: gone@example.com" || len(letters) != 1 {
		t.Errorf("%+v, %d letters", out, len(letters))
	}
	// This host is closed to mail as to webhooks.
	if out := (&Sender{}).Send(context.Background(), letterTo(m.addr, "none", "", "", "a@example.com")); out.Error != "address" {
		t.Errorf("%+v", out)
	}
	if field, err := CheckMail("mail.example", "alerts@example.com", []string{"a@example.com\r\nBcc: b@example.com"}, false); err == nil || field != "mail_to" {
		t.Errorf("%s %v", field, err)
	}
}

// What people and machines name themselves is words in a mail, never a part of its page.
func TestMailPageKeepsNamesAsWords(t *testing.T) {
	evil := `<img src=x onerror="a()">&'`
	safe := "&lt;img src=x onerror=&#34;a()&#34;&gt;&amp;&#39;"
	m := &MessageText{Site: evil, Title: evil, Body: evil, Link: "https://dc.example.com/issues?a=1&b=2", LinkText: evil, Ack: "javascript:a()", AckText: "Acknowledge",
		Parts: []MessagePart{{Head: evil, Rest: evil, Lines: []MessageLine{
			{Tone: "critical", Level: evil, What: evil, Where: evil, URL: `https://dc.example.com/"onclick="a()`},
			{Tone: "good", What: "cn002", URL: "data:text/html,x"},
			{Tone: "plain", What: "cn003"},
		}}}}
	page := m.html()
	if strings.Contains(page, "<img") || strings.Contains(page, `"onclick`) || strings.Contains(page, "javascript:") || strings.Contains(page, "data:") {
		t.Errorf("a name became a part of the page: %s", page)
	}
	if n := strings.Count(page, safe); n != 9 {
		t.Errorf("%d of 9 names are there as they are written: %s", n, page)
	}
	for _, want := range []string{`href="https://dc.example.com/issues?a=1&amp;b=2"`, `solid #d64545"><b style="color:#d64545">`, `solid #3d9a5f">cn002</td>`, `">cn003</td>`, "Acknowledge&nbsp;"} {
		if !strings.Contains(page, want) {
			t.Errorf("no %s in %s", want, page)
		}
	}
	if strings.Count(page, "<tr>") != strings.Count(page, "</tr>") || strings.Count(page, "<a ") != strings.Count(page, "</a>") || !strings.HasSuffix(page, "</table></body></html>\n") {
		t.Errorf("the page is not closed: %s", page)
	}
}
