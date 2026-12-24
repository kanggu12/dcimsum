package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/console"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Terminals opens consoles on devices; the collector does.
type Terminals interface {
	Console(ctx context.Context, ask collect.ConsoleAsk) (t collect.Terminal, account string, err error)
}

const (
	// keysLimit is the most one message of a stream may carry: a page sends a long paste in parts.
	keysLimit = 64 << 10
	// tellTime is how long one message may take to reach the one who looks.
	tellTime = 20 * time.Second
	// askEvery is how often the other end of a stream is asked whether it is there. It also keeps
	// proxies that close quiet connections from closing this one.
	askEvery = 25 * time.Second
	// aliveEvery is how often a stream says that it is there, in a message that the page can see: a
	// line that has gone quiet looks to a browser like a console on which nothing happens, and what
	// is typed into it is lost without a word.
	aliveEvery = 5 * time.Second
	// lateAfter is how long a page that answers those words may be silent. One gives its line up twelve
	// seconds after the last word it heard, which was said at most five before the line broke: what
	// comes in after seven may have been typed into a line that the page has given up, and told its
	// person was not sent. A command must not run then, minutes after it was typed.
	lateAfter = 7 * time.Second
)

// roleCanConsole tells whether a role may open consoles: the console.role setting says from which
// one on, or that nobody may.
func (s *Server) roleCanConsole(role string) bool {
	need := s.settings.String("console.role")
	return need != "off" && (&auth.Principal{Role: role}).Can(need)
}

// mayConsole refuses a request whose role does not reach the one that consoles need.
func (s *Server) mayConsole(ctx context.Context) error {
	need := s.settings.String("console.role")
	if need == "off" {
		return problem(http.StatusForbidden, "consoles_off", "Consoles are turned off in the settings (console.role).")
	}
	if !s.roleCanConsole(principal(ctx).Role) {
		return problem(http.StatusForbidden, "forbidden", "Consoles need the "+need+" role.")
	}
	return nil
}

// sees tells whether a person may look at a console and type into it: one that somebody opened
// with an account of their own is theirs alone, also from admins.
func sees(p *auth.Principal, i console.Info) bool { return i.Shared || i.OpenedByID == p.UserID }

// newConsoles makes the manager of the consoles.
func (s *Server) newConsoles() *console.Manager {
	return console.New(s.log, func() console.Limits {
		return console.Limits{
			Left: time.Duration(s.settings.Int("console.keep_min", 10)) * time.Minute,
			Idle: time.Duration(s.settings.Int("console.idle_min", 60)) * time.Minute,
			Off:  s.settings.String("console.role") == "off",
		}
	}, func() { s.events.Changed("console", 0) }, func(i console.Info, why string) {
		if why == console.ByPerson || i.OpenedByID == 0 {
			// Written with the request, which says who it was. One that dcimsum opened to keep what it prints
			// ends and begins by itself.
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			return s.store.AddAudit(ctx, tx, &model.AuditEntry{
				Action: "device.console_close", Entity: "device", EntityID: &i.DeviceID, Summary: i.Device, After: jsonOf(closed(i, why)),
			})
		})
		if err != nil {
			s.log.Error("writing the end of a console to the audit log", "device", i.Device, "kind", i.Kind, "error", err)
			return
		}
		s.audited()
	})
}

// CloseConsoles ends every console, for the server's stop: net/http does not wait for them.
func (s *Server) CloseConsoles() {
	s.consoles.Close()
	s.screens.Close()
}

// noted is what the audit log says about a console.
func noted(i console.Info) map[string]any {
	m := map[string]any{"console": i.ID, "kind": i.Kind, "account": i.Account}
	if i.Way != "" {
		m["way"] = i.Way
	}
	return m
}

// closed is the same of one that has ended.
func closed(i console.Info, why string) map[string]any {
	m := noted(i)
	m["why"], m["seconds"] = why, int64(time.Since(i.OpenedAt.Time()).Seconds())
	return m
}

// auditConsole writes an entry about a console, with who made the request.
func (s *Server) auditConsole(ctx context.Context, action string, i console.Info, after map[string]any) error {
	err := s.store.Write(ctx, func(tx *sql.Tx) error {
		return s.audit(ctx, tx, &edit{Action: action, Entity: "device", ID: i.DeviceID, Summary: i.Device, After: after})
	})
	if err == nil {
		s.audited()
	}
	return err
}

// registerConsoles declares the consoles of devices.
func (s *Server) registerConsoles(api huma.API) {
	const needs = " Needs the role that the console.role setting names (admin unless it was changed)."

	type ListInput struct {
		DeviceID int64 `query:"device_id" minimum:"1"`
	}
	type ListOutput struct {
		Body struct {
			Items []console.Info `json:"items" nullable:"false"`
			Run   string         `json:"run" doc:"Names the run of the server that holds the consoles. While it is the same, a console that is no longer in the list has ended by itself or was ended; with another one, it is gone with the server that held it."`
		}
	}
	list := op("listConsoles", http.MethodGet, "/consoles", operator, "List the open consoles", "Consoles")
	list.Description += needs + " One that somebody else opened with an account of their own is listed to admins only."
	huma.Register(api, list, func(ctx context.Context, in *ListInput) (*ListOutput, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		p, out := principal(ctx), &ListOutput{}
		out.Body.Items, out.Body.Run = []console.Info{}, s.consoles.Run()
		for _, i := range s.consoles.List(in.DeviceID) {
			if (sees(p, i) || p.Can(admin)) && s.reaches(ctx, p.Access, i.DeviceID) {
				out.Body.Items = append(out.Body.Items, i)
			}
		}
		return out, nil
	})

	type OpenInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Kind     string `json:"kind" enum:"ssh,serial,bmc" doc:"ssh is a shell on the device, serial its serial port through the BMC, bmc the BMC's own command line over SSH."`
			Way      string `json:"way,omitempty" enum:"ipmi,ssh" doc:"For serial: ipmi is Serial over LAN, and ssh an order on the BMC's own command line, which goes through jump hosts and is known for iDRAC, iLO 5, XClarity and OpenBMC. Left out, it is ipmi, and ssh for a BMC that has an access path."`
			Username string `json:"username,omitempty" maxLength:"256" doc:"Sign in with this account in the place of the device's credential. It is for this console alone and written down nowhere, and the console is for the person who opened it alone."`
			Password string `json:"password,omitempty" maxLength:"1024"`
			Cols     int    `json:"cols,omitempty" minimum:"10" maximum:"500" doc:"The width of the terminal in characters; 80 when left out."`
			Rows     int    `json:"rows,omitempty" minimum:"2" maximum:"300" doc:"Its height; 24 when left out."`
			Force    bool   `json:"force,omitempty" doc:"For serial: end the session that another program has on the serial port."`
		}
	}
	open := op("openConsole", http.MethodPost, "/devices/{id}/consoles", operator, "Open a console on a device", "Consoles")
	open.DefaultStatus = http.StatusCreated
	open.Description += needs
	open.Description += " The console stays open on the server: GET /consoles/{id}/stream shows it and types into it. A serial port that has a console open gives that one."
	open.Description += " A device that cannot be reached or refuses the sign-in is a console_failed problem, whose class is that of a collection run. A serial port that another program holds is console_busy, with the address of that program in by when the BMC says it; force takes the port."
	open.Description += " A console of a serial port whose BMC stops answering, as one that starts anew does, waits for it for some minutes and goes on by itself."
	huma.Register(api, open, func(ctx context.Context, in *OpenInput) (*struct{ Body console.Info }, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		term, ok := s.collect.(Terminals)
		if !ok {
			return nil, problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server, and neither are consoles.")
		}
		p, b := principal(ctx), &in.Body
		d, err := s.store.GetDevice(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if b.Username == "" && b.Password != "" {
			return nil, fieldProblem("username", "required", "Say whose password it is.")
		}
		if b.Way != "" && b.Kind != collect.ConsoleSerial {
			return nil, fieldProblem("way", "invalid", "Only a serial port has more than one way to it.")
		}
		way := ""
		if b.Kind == collect.ConsoleSerial {
			way = collect.SerialWay(d, b.Way)
		}
		ask := collect.ConsoleAsk{Device: d.ID, Kind: b.Kind, Way: way, Force: b.Force, Size: collect.Size{Cols: b.Cols, Rows: b.Rows}}
		if ask.Size.Cols == 0 {
			ask.Size.Cols = 80
		}
		if ask.Size.Rows == 0 {
			ask.Size.Rows = 24
		}
		tried := func(error) {}
		if b.Username != "" {
			ask.Account = &collect.Auth{Username: b.Username, Password: b.Password}
			// A console must not be a way to try passwords on a device at the speed of the network.
			door := "device " + itoa(int(d.ID)) + " " + b.Kind + " " + b.Username
			wait, undo := s.accounts.Try(door, p.Username)
			if wait > 0 {
				return nil, tooMany(wait)
			}
			undone := undo
			defer func() { undone() }()
			tried = func(err error) {
				undone = func() {}
				switch {
				case err == nil:
					s.accounts.Succeed(door, p.Username)
				case collect.ClassOf(err) == collect.AuthFailed:
					s.accounts.Fail(door, p.Username)
					s.noteRefused(ctx, d, b.Kind, b.Username)
				default:
					undo()
				}
			}
		}
		to := ""
		if b.Kind == collect.ConsoleSerial {
			if to, err = s.store.SerialTo(store.Program(ctx), d.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
		}
		sess, found, err := s.consoles.Open(ctx, console.Open{
			To:   to,
			Info: console.Info{DeviceID: d.ID, Device: d.Name, Kind: b.Kind, Way: way, Shared: ask.Account == nil, Cols: ask.Size.Cols, Rows: ask.Size.Rows},
			By:   console.Person{ID: p.UserID, Name: p.Username},
			Dial: func(ctx context.Context) (collect.Terminal, string, error) {
				t, account, err := term.Console(store.Program(ctx), ask)
				tried(err)
				return t, account, err
			},
		})
		if err != nil {
			return nil, s.consoleProblem(ctx, err)
		}
		info := sess.Info()
		if !found {
			after := noted(info)
			after["own_account"] = ask.Account != nil
			if err := s.auditConsole(ctx, "console_open", info, after); err != nil {
				// No console that the audit log does not know of.
				sess.End(console.Stopping, "")
				return nil, s.fail(ctx, err)
			}
		}
		return &struct{ Body console.Info }{info}, nil
	})

	type OneInput struct {
		ID string `path:"id" maxLength:"64"`
	}
	end := op("closeConsole", http.MethodDelete, "/consoles/{id}", operator, "End a console", "Consoles")
	end.Description += needs + " Whoever may look at it may end it, and admins every one."
	huma.Register(api, end, func(ctx context.Context, in *OneInput) (*struct{}, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		p := principal(ctx)
		sess, err := s.consoles.Get(in.ID)
		if err != nil || !sees(p, sess.Info()) && !p.Can(admin) || !s.reaches(ctx, p.Access, sess.Info().DeviceID) {
			return nil, noConsole()
		}
		info := sess.Info()
		if err := s.auditConsole(ctx, "console_close", info, closed(info, console.ByPerson)); err != nil {
			return nil, s.fail(ctx, err)
		}
		sess.End(console.ByPerson, p.Username)
		return nil, nil
	})

	stream := op("streamConsole", http.MethodGet, "/consoles/{id}/stream", operator, "Look at a console and type into it, over a WebSocket", "Consoles")
	stream.Description += needs
	stream.Description += " Binary messages are what the console prints, from the last of what it has printed on, and what is typed into it." +
		" Text messages are JSON. The server sends {\"type\":\"state\"} with typing (who has the keyboard), mine, watching, waiting (the device has stopped answering and what is typed goes nowhere), cols and rows; {\"type\":\"alive\"} every 5 seconds and after what was typed came in, with run, as GET /consoles has it, and typed, how many bytes this stream has taken so far; {\"type\":\"live\"} once, between the last of what was printed before and what is printed now, whose questions to the terminal are to be answered; {\"type\":\"missed\"} when a part was left out because it was read too slowly;" +
		" {\"type\":\"error\",\"detail\"} and {\"type\":\"end\",\"why\",\"detail\"}. It takes {\"type\":\"resize\",\"cols\",\"rows\"}, {\"type\":\"take\"}, which takes the keyboard from the one who has it, {\"type\":\"break\"}, a serial break," +
		" {\"type\":\"pause\"} and {\"type\":\"resume\"}, for a page that is behind with showing what it was sent," +
		" and {\"type\":\"alive\"} in answer to the server's: a stream that answers and then is silent for 7 seconds is ended with whatever comes next, so that nothing typed into a line that broke is carried out later." +
		" Only the one who has the keyboard types and sets the size. The stream ends when the sign-in or token it was opened with does."
	stream.Responses = map[string]*huma.Response{"101": {Description: "The WebSocket"}}
	huma.Register(api, stream, func(ctx context.Context, in *OneInput) (*huma.StreamResponse, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		p := principal(ctx)
		sess, err := s.consoles.Get(in.ID)
		if err != nil || !sees(p, sess.Info()) || !s.reaches(ctx, p.Access, sess.Info().DeviceID) {
			return nil, noConsole()
		}
		return &huma.StreamResponse{Body: func(hctx huma.Context) { s.serveConsole(hctx, p, sess) }}, nil
	})
}

// noConsole is the answer for a console that is not there, or is somebody else's.
func noConsole() *Problem {
	return problem(http.StatusNotFound, "not_found", "There is no such console; it may have ended.")
}

// noteRefused writes to the audit log that a device refused an account somebody typed in.
func (s *Server) noteRefused(ctx context.Context, d *model.Device, kind, account string) {
	// Also when the page has gone meanwhile.
	ctx = context.WithoutCancel(ctx)
	i := console.Info{DeviceID: d.ID, Device: d.Name}
	if err := s.auditConsole(ctx, "console_refused", i, map[string]any{"kind": kind, "account": account}); err != nil {
		s.log.Error("writing a refused sign-in to the audit log", "device", d.Name, "error", err)
	}
}

// consoleProblem turns why a console did not open into the problem the API sends.
func (s *Server) consoleProblem(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, console.ErrTooMany):
		return problem(http.StatusTooManyRequests, "too_many_consoles", "You have as many consoles open as one person can have. End one, and try again.")
	case errors.Is(err, console.ErrFull):
		return problem(http.StatusServiceUnavailable, "too_many_consoles", "The server has as many consoles open as it takes.")
	case errors.Is(err, console.ErrGone):
		return problem(http.StatusServiceUnavailable, "stopping", "The server is stopping.")
	}
	var why *collect.Error
	if !errors.As(err, &why) {
		return s.fail(ctx, err)
	}
	switch why.Class {
	case collect.NotConfigured:
		return problem(http.StatusConflict, "no_address", "No console was opened: "+why.Detail+".")
	case collect.ReachUnconfirmed:
		return problem(http.StatusConflict, "reach_unconfirmed", "No console was opened: "+why.Detail+".")
	case collect.InUse:
		p := problem(http.StatusConflict, "console_busy", "No console was opened: "+why.Detail+".")
		p.By = why.By
		return p
	}
	// What a library said of it is for the log: a page has no use for the names of its messages.
	s.log.Info("a console did not open", "class", why.Class, "error", err)
	detail := why.Detail
	var hop *collect.HopError
	if errors.As(err, &hop) {
		// Which host on the way it was.
		detail = "jump host " + itoa(hop.Hop+1) + " (" + hop.Address + "): " + detail
	}
	var op *net.OpError
	switch {
	case detail == "":
		detail = why.Error()
	case errors.As(err, &op) && op.Err != nil:
		// Refused, and no answer, are two things.
		detail += ": " + op.Err.Error()
	}
	// Not a 401 or a 403, which would be about the sign-in to dcimsum.
	p := problem(http.StatusBadGateway, "console_failed", "No console was opened: "+detail+".")
	p.Class = why.Class
	return p
}

// ownOrigin tells whether a WebSocket is asked for by a page of this installation or by a program.
// A page of another site can open one with the cookie of whoever looks at it, and no CSRF value
// goes with it, but a browser says where the page is from.
func (s *Server) ownOrigin(ctx context.Context, origin, host string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	// A page over http at the same name is whoever sits on the line.
	if s.overTLS(ctx) && !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	if strings.EqualFold(u.Host, host) {
		return true
	}
	// Behind a proxy that names another host to the server.
	own, err := url.Parse(s.cfg.PublicURL)
	return err == nil && own.Host != "" && strings.EqualFold(u.Host, own.Host) && strings.EqualFold(u.Scheme, own.Scheme)
}

// told is a message of the server about a console, in JSON.
type told struct {
	Type string `json:"type"`
	*console.State
	Why    string `json:"why,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Run and Typed are of an alive message.
	Run   string `json:"run,omitempty"`
	Typed *int64 `json:"typed,omitempty"`
}

// serveConsole shows a console to one person over a WebSocket, until either ends.
func (s *Server) serveConsole(hctx huma.Context, p *auth.Principal, sess *console.Session) {
	r, w := humago.Unwrap(hctx)
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		hctx.SetHeader("Upgrade", "websocket")
		writeProblem(s.api, hctx, problem(http.StatusUpgradeRequired, "", "This is a WebSocket."))
		return
	}
	if !s.ownOrigin(hctx.Context(), r.Header.Get("Origin"), r.Host) {
		writeProblem(s.api, hctx, problem(http.StatusForbidden, "other_origin", "The page that asks is not from this server's address. Start the server with the address people open it at (--public-url)."))
		return
	}
	if p := s.looks.enter(p.UserID); p != nil {
		writeProblem(s.api, hctx, p)
		return
	}
	defer s.looks.leave(p.UserID)
	// The origin was looked at above. Compression would hold every key back for nothing.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		s.log.Debug("a console's stream did not begin", "error", err)
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(keysLimit)
	// net/http no longer watches the connection, so the end of it is found by reading and asking.
	ctx, cancel := context.WithCancel(hctx.Context())
	defer cancel()
	view, err := sess.Look(console.Person{ID: p.UserID, Name: p.Username})
	if err != nil {
		// It ended while the WebSocket began.
		tell(ctx, c, told{Type: "end", Why: console.ByDevice})
		c.Close(websocket.StatusNormalClosure, "")
		return
	}
	defer view.Leave()
	if view.First() {
		info := sess.Info()
		after := noted(info)
		after["opened_by"] = info.OpenedBy
		if err := s.auditConsole(ctx, "console_join", info, after); err != nil {
			s.log.Error("writing who looks at a console to the audit log", "device", info.Device, "error", err)
		}
	}
	hold, keys := &gate{}, newTypist(func(b []byte) {
		// What one who has not the keyboard types goes nowhere; their page knows and says so.
		if _, err := view.Type(b); err != nil {
			s.log.Debug("typing into a console", "device", sess.Info().Device, "error", err)
		}
	})
	view.OnFall(keys.drop)
	// What was read goes to the device also when the stream ends right after it, and before that the
	// view does not leave: without the keyboard it would go nowhere.
	typing, stop := context.WithCancel(context.WithoutCancel(ctx))
	typed := make(chan struct{})
	defer func() {
		cancel()
		keys.finish(typed, typedLast)
		stop()
	}()
	go func() {
		defer close(typed)
		keys.run(typing)
	}()
	in := &intake{came: make(chan struct{}, 1)}
	go func() {
		defer cancel()
		s.hearConsole(ctx, typing, c, p, sess, view, hold, keys, in)
	}()
	go s.sayAlive(ctx, c, in)
	go s.watchConsole(ctx, cancel, c, p, sess.Info().DeviceID, view, hold, keys)
	for {
		n, err := view.Next(ctx)
		// Asked after there is something: while a console is quiet, a stream waits in Next.
		if err != nil || hold.wait(ctx) != nil {
			return
		}
		switch {
		case n.State != nil:
			err = tell(ctx, c, told{Type: "state", State: n.State})
		case n.Live:
			err = tell(ctx, c, told{Type: "live"})
		case n.Why != "":
			tell(ctx, c, told{Type: "end", Why: n.Why, Detail: n.Detail})
			c.Close(websocket.StatusNormalClosure, "")
			return
		case view.Ended():
			// Dismissed while this waited at the gate: why comes next.
		default:
			if n.Missed {
				err = tell(ctx, c, told{Type: "missed"})
			}
			if err == nil {
				wctx, done := context.WithTimeout(ctx, tellTime)
				err = c.Write(wctx, websocket.MessageBinary, n.Said)
				done()
			}
		}
		if err != nil {
			return
		}
	}
}

// tell sends a message about a console.
func tell(ctx context.Context, c *websocket.Conn, m told) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	ctx, done := context.WithTimeout(ctx, tellTime)
	defer done()
	return c.Write(ctx, websocket.MessageText, b)
}

// intake counts what one stream has taken of what was typed. came has a value put in it when that
// grew.
type intake struct {
	n    atomic.Int64
	came chan struct{}
}

// sayAlive tells a page now and then that its line is there, and how much of what was typed has come
// in, which it also hears as that grows. Beside the reading of the stream: a page that is behind with
// what is printed takes its time to read this, and what it types is to be heard all the same.
func (s *Server) sayAlive(ctx context.Context, c *websocket.Conn, in *intake) {
	tick := time.NewTicker(aliveEvery)
	defer tick.Stop()
	for {
		n := in.n.Load()
		if tell(ctx, c, told{Type: "alive", Run: s.consoles.Run(), Typed: &n}) != nil {
			// The end of the stream is found by those who read and write it.
			return
		}
		select {
		case <-tick.C:
		case <-in.came:
		case <-ctx.Done():
			return
		}
	}
}

// hearConsole takes what one person types and asks for, until their end of the stream is gone.
// typing is for what has its place between what is typed, and may be done after that.
func (s *Server) hearConsole(ctx, typing context.Context, c *websocket.Conn, p *auth.Principal, sess *console.Session, view *console.View, hold *gate, keys *typist, in *intake) {
	// answers says that the page answers the word that its line is there.
	answers := false
	for goesOn := true; goesOn; {
		since := time.Now()
		kind, b, err := c.Read(ctx)
		if err != nil || answers && time.Since(since) > lateAfter {
			// Late, all that waits in the line is dropped with it, and the page makes a new one.
			return
		}
		if kind == websocket.MessageBinary {
			goesOn = keys.put(ctx, b)
			in.n.Add(int64(len(b)))
			poke(in.came)
			continue
		}
		var m struct {
			Type       string
			Cols, Rows int
		}
		if err := json.Unmarshal(b, &m); err != nil {
			tell(ctx, c, told{Type: "error", Detail: "The message is not JSON."})
			continue
		}
		switch m.Type {
		case "alive":
			answers = true
		case "resize":
			if m.Cols < 10 || m.Cols > 500 || m.Rows < 2 || m.Rows > 300 {
				tell(ctx, c, told{Type: "error", Detail: "A terminal is 10 to 500 characters wide and 2 to 300 high."})
				continue
			}
			if err := view.Resize(m.Cols, m.Rows); err != nil {
				s.log.Debug("resizing a console", "device", sess.Info().Device, "error", err)
			}
		case "take":
			goesOn = keys.then(ctx, func() {
				if from := view.Take(); from != "" && from != p.Username {
					info := sess.Info()
					after := noted(info)
					after["from"] = from
					if err := s.auditConsole(typing, "console_take", info, after); err != nil {
						s.log.Error("writing who took a console to the audit log", "device", info.Device, "error", err)
					}
				}
			})
		case "pause":
			hold.shut()
		case "resume":
			hold.open()
		case "break":
			goesOn = keys.then(ctx, func() {
				bctx, done := context.WithTimeout(typing, tellTime)
				defer done()
				if err := view.Break(bctx); err != nil {
					tell(ctx, c, told{Type: "error", Detail: "No break was sent: " + err.Error() + "."})
				}
			})
		default:
			tell(ctx, c, told{Type: "error", Detail: "The message is of no known type: resize, take, break, pause, resume or alive."})
		}
	}
}

// gate holds a stream back while its page is behind. A browser reads a WebSocket as fast as it
// comes, whatever the page does with it, so the page has to say so itself: what a console prints
// without end would fill its memory, and Ctrl-C would show long after it was pressed.
type gate struct {
	mu   sync.Mutex
	held chan struct{}
	// off is a gate that holds nothing back any more.
	off bool
}

func (g *gate) shut() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held == nil && !g.off {
		g.held = make(chan struct{})
	}
}

func (g *gate) open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held != nil {
		close(g.held)
		g.held = nil
	}
}

// end opens the gate for good.
func (g *gate) end() {
	g.mu.Lock()
	g.off = true
	g.mu.Unlock()
	g.open()
}

// wait returns once the gate is open.
func (g *gate) wait(ctx context.Context) error {
	g.mu.Lock()
	held := g.held
	g.mu.Unlock()
	if held == nil {
		return nil
	}
	select {
	case <-held:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// silentMost is how often in a row the other end of a stream may leave a question unanswered while
// the device takes nothing of what it typed.
const silentMost = 4

// lost says whether the other end of a stream is gone, from how a question whether it is there ended,
// and from how often the reading of it had begun or ended to wait before and after. The answer stands
// behind what was typed and could not be read yet, so no answer says little while the reading waits;
// that the question could not be sent says all. silent counts the questions in a row that nothing was
// heard after.
func lost(err error, before, after int64, silent *int) bool {
	switch {
	case err == nil:
		*silent = 0
		return false
	case !errors.Is(err, context.DeadlineExceeded) || before == after && after%2 == 0:
		return true
	case before != after:
		*silent = 0
		return false
	}
	*silent++
	return *silent >= silentMost
}

// watchConsole asks now and then whether the other end is there, and whether who looks still may.
func (s *Server) watchConsole(ctx context.Context, gone context.CancelFunc, c *websocket.Conn, p *auth.Principal, device int64, view *console.View, hold *gate, keys *typist) {
	ask, recheck := time.NewTicker(askEvery), time.NewTicker(s.streamCheck)
	defer ask.Stop()
	defer recheck.Stop()
	silent := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ask.C:
			actx, done := context.WithTimeout(ctx, tellTime)
			waits := keys.waits.Load()
			err := c.Ping(actx)
			done()
			if lost(err, waits, keys.waits.Load(), &silent) {
				gone()
				return
			}
		case <-recheck.C:
			role, access, err := s.roleNow(ctx, p)
			if err != nil {
				// The database does not answer. What somebody does on a device meanwhile goes on.
				continue
			}
			if !s.roleCanConsole(role) || !s.reaches(ctx, access, device) {
				view.Dismiss(console.SignedOut)
				// Also for one who had asked to be told nothing for a while.
				hold.end()
				return
			}
		}
	}
}
