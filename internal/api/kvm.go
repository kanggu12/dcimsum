package api

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/kvm"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Screens opens the graphical consoles of devices; the collector does.
type Screens interface {
	Graphical(ctx context.Context, ask collect.GraphicalAsk) (conn io.ReadWriteCloser, account string, err error)
}

// screenLimit is the most one message of the browser may carry: a paste into the clipboard of the
// machine is the longest.
const screenLimit = 1 << 20

// newScreens makes the manager of the graphical consoles, with the limits of the text consoles.
func (s *Server) newScreens() *kvm.Manager {
	return kvm.New(s.log, func() kvm.Limits {
		return kvm.Limits{
			Idle: time.Duration(s.settings.Int("console.idle_min", 60)) * time.Minute,
			Off:  s.settings.String("console.role") == "off",
		}
	}, func() { s.events.Changed("console", 0) }, func(i kvm.Screen, why, by string) {
		if why == kvm.ByPerson && by == "" {
			// Written with the request, which says who it was.
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		entry := &model.AuditEntry{Action: "device.kvm_close", Entity: "device", EntityID: &i.DeviceID, Summary: i.Device, After: jsonOf(screenEnded(i, why))}
		if by != "" && by == i.OpenedBy {
			// The opener's page closed it: theirs, though no request of theirs writes it.
			opener := i.OpenedByID
			entry.Actor, entry.UserID = by, &opener
		}
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			return s.store.AddAudit(ctx, tx, entry)
		})
		if err != nil {
			s.log.Error("writing the end of a graphical console to the audit log", "device", i.Device, "error", err)
			return
		}
		s.audited()
	})
}

// screenNoted is what the audit log says about a graphical console; never its password.
func screenNoted(i kvm.Screen) map[string]any {
	return map[string]any{"console": i.ID, "way": i.Way, "port": i.Port, "account": i.Account}
}

// screenEnded is the same of one that has ended.
func screenEnded(i kvm.Screen, why string) map[string]any {
	m := screenNoted(i)
	m["why"], m["seconds"] = why, int64(time.Since(i.OpenedAt.Time()).Seconds())
	return m
}

// auditScreen writes an entry about a graphical console, with who made the request.
func (s *Server) auditScreen(ctx context.Context, action string, i kvm.Screen, after map[string]any) error {
	err := s.store.Write(ctx, func(tx *sql.Tx) error {
		return s.audit(ctx, tx, &edit{Action: action, Entity: "device", ID: i.DeviceID, Summary: i.Device, After: after})
	})
	if err == nil {
		s.audited()
	}
	return err
}

// noScreen is the answer for a graphical console that is not there, or is somebody else's.
func noScreen() *Problem {
	return problem(http.StatusNotFound, "not_found", "There is no such graphical console; it may have ended.")
}

// registerKVM declares the graphical consoles of devices.
func (s *Server) registerKVM(api huma.API) {
	const needs = " Needs the role that the console.role setting names (admin unless it was changed)."

	type ListInput struct {
		DeviceID int64 `query:"device_id" doc:"Only those of this device."`
	}
	type ListOutput struct {
		Body struct {
			Items []kvm.Screen `json:"items" nullable:"false"`
		}
	}
	list := op("listKVM", http.MethodGet, "/kvm", operator, "List the open graphical consoles", "Consoles")
	list.Description += needs + " People see their own, admins all of them."
	huma.Register(api, list, func(ctx context.Context, in *ListInput) (*ListOutput, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		p := principal(ctx)
		out := &ListOutput{}
		out.Body.Items = []kvm.Screen{}
		for _, i := range s.screens.List(in.DeviceID) {
			if (i.OpenedByID == p.UserID || p.Can(admin)) && s.reaches(ctx, p.Access, i.DeviceID) {
				out.Body.Items = append(out.Body.Items, i)
			}
		}
		return out, nil
	})

	type OpenInput struct {
		ID   int64 `path:"id"`
		Body struct {
			Way      string `json:"way" enum:"vnc,websocket" doc:"vnc is plain VNC on a TCP port of the BMC, as most BMCs serve their KVM; websocket is OpenBMC's KVM at /kvm/0 of its HTTPS server, signed in to with the device's BMC credential."`
			Port     int    `json:"port,omitempty" minimum:"1" maximum:"65535" doc:"For vnc the TCP port, 5900 when left out, or 5901 for an iDRAC, which has its own viewer at 5900, and another one for admins only; for websocket the HTTPS port, that of the BMC address when left out, and another one only where dcimsum has trusted that port's certificate already."`
			Password string `json:"password,omitempty" maxLength:"256" doc:"For vnc: a password of your own for the BMC's VNC, in the place of the device's BMC credential. It is used once and not kept."`
		}
	}
	open := op("openKVM", http.MethodPost, "/devices/{id}/kvm", operator, "Open a device's graphical console", "Consoles")
	open.Description += needs
	open.Description += " dcimsum connects to the KVM of the device's BMC, through the BMC's access path, and signs in to it; GET /kvm/{id}/stream then shows it." +
		" It is for the person who opened it, on one page, and ends when that page closes, when nothing was typed and no pointer moved for console.idle_min minutes, or when no page took it within a minute." +
		" A BMC that cannot be reached or refuses the sign-in is a console_failed problem, whose class is that of a collection run."
	open.DefaultStatus = http.StatusCreated
	huma.Register(api, open, func(ctx context.Context, in *OpenInput) (*struct{ Body kvm.Screen }, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		screens, ok := s.collect.(Screens)
		if !ok {
			return nil, problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server, and neither are consoles.")
		}
		p, b := principal(ctx), &in.Body
		d, err := s.store.GetDevice(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if b.Password != "" && b.Way != kvm.VNC {
			return nil, fieldProblem("password", "invalid", "A password of your own is for VNC; a websocket signs in with the device's BMC credential.")
		}
		port := b.Port
		if b.Way == kvm.VNC {
			usual, err := collect.VNCPort(store.Program(ctx), s.store, s.store.Read(), d)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			if port == 0 {
				port = usual
			}
			if port != usual && !p.Can(admin) {
				// Where the BMC's address is a host of many, as a hypervisor with virtual BMCs, another
				// port is another machine, or a service that is told the password.
				return nil, problem(http.StatusForbidden, "forbidden", "Only admins open VNC on another port than "+itoa(usual)+".")
			}
		}
		ask := collect.GraphicalAsk{Device: d.ID, Way: collect.KVMWay{Kind: b.Way, Port: port}, Password: b.Password}
		tried := func(error) {}
		if b.Password != "" {
			// A console must not be a way to try passwords on a device at the speed of the network.
			door := "device " + itoa(int(d.ID)) + " kvm"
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
					s.noteRefused(ctx, d, "kvm", "")
				default:
					undo()
				}
			}
		}
		var account string
		sess, err := s.screens.Open(ctx, kvm.Screen{DeviceID: d.ID, Device: d.Name, Way: b.Way, Port: port}, kvm.Person{ID: p.UserID, Name: p.Username},
			func(ctx context.Context) (io.ReadWriteCloser, error) {
				conn, who, err := screens.Graphical(store.Program(ctx), ask)
				tried(err)
				account = who
				return conn, err
			})
		if err != nil {
			return nil, s.screenProblem(ctx, err)
		}
		sess.SetAccount(account)
		info := sess.Info()
		after := screenNoted(info)
		after["own_password"] = b.Password != ""
		if err := s.auditScreen(ctx, "kvm_open", info, after); err != nil {
			// No console that the audit log does not know of.
			sess.End(kvm.Stopping, "")
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body kvm.Screen }{info}, nil
	})

	type OneInput struct {
		ID string `path:"id" maxLength:"64"`
	}
	end := op("closeKVM", http.MethodDelete, "/kvm/{id}", operator, "End a graphical console", "Consoles")
	end.Description += needs + " The one who opened it may end it, and admins every one."
	huma.Register(api, end, func(ctx context.Context, in *OneInput) (*struct{}, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		p := principal(ctx)
		sess, err := s.screens.Get(in.ID)
		if err != nil || sess.Info().OpenedByID != p.UserID && !p.Can(admin) {
			return nil, noScreen()
		}
		info := sess.Info()
		if err := s.auditScreen(ctx, "kvm_close", info, screenEnded(info, kvm.ByPerson)); err != nil {
			return nil, s.fail(ctx, err)
		}
		// By the request, which wrote the audit entry.
		sess.End(kvm.ByPerson, "")
		return nil, nil
	})

	stream := op("streamKVM", http.MethodGet, "/kvm/{id}/stream", operator, "Show a graphical console, over a WebSocket", "Consoles")
	stream.Description += needs
	stream.Description += " The WebSocket carries RFB, VNC's protocol, in binary messages, as noVNC and other viewers speak it over a WebSocket; it asks for no password, as dcimsum has signed in to the BMC." +
		" It is for the one who opened the console, once. The console ends with the stream, and the stream when the sign-in or token it was opened with does."
	stream.Responses = map[string]*huma.Response{"101": {Description: "The WebSocket"}}
	huma.Register(api, stream, func(ctx context.Context, in *OneInput) (*huma.StreamResponse, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		p := principal(ctx)
		sess, err := s.screens.Get(in.ID)
		if err != nil || sess.Info().OpenedByID != p.UserID {
			return nil, noScreen()
		}
		return &huma.StreamResponse{Body: func(hctx huma.Context) { s.serveScreen(hctx, p, sess) }}, nil
	})
}

// screenProblem turns why a graphical console did not open into the problem the API sends.
func (s *Server) screenProblem(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, kvm.ErrTooMany):
		return problem(http.StatusTooManyRequests, "too_many_consoles", "You have as many graphical consoles open as one person can have. End one, and try again.")
	case errors.Is(err, kvm.ErrFull):
		return problem(http.StatusServiceUnavailable, "too_many_consoles", "The server has as many graphical consoles open as it takes.")
	case errors.Is(err, kvm.ErrGone):
		return problem(http.StatusServiceUnavailable, "stopping", "The server is stopping.")
	}
	return s.consoleProblem(ctx, err)
}

// serveScreen passes a graphical console between the browser and the BMC over a WebSocket.
func (s *Server) serveScreen(hctx huma.Context, p *auth.Principal, sess *kvm.Session) {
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
	if err := sess.Take(); err != nil {
		writeProblem(s.api, hctx, problem(http.StatusConflict, "console_shown", "A page shows this graphical console already; open another one."))
		return
	}
	// The origin was looked at above. Pictures are compressed by RFB already; viewers ask for
	// "binary", the one subprotocol of noVNC.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled, Subprotocols: []string{"binary"}})
	if err != nil {
		s.log.Debug("a graphical console's stream did not begin", "error", err)
		sess.End(kvm.Lost, "")
		return
	}
	defer c.CloseNow()
	// net/http no longer watches the connection, so the end of it is found by reading and asking.
	ctx, cancel := context.WithCancel(hctx.Context())
	defer cancel()
	browser := websocket.NetConn(ctx, c, websocket.MessageBinary)
	c.SetReadLimit(screenLimit)
	go s.watchScreen(ctx, c, p, sess)
	why := sess.Show(browser)
	code := websocket.StatusNormalClosure
	if why == kvm.Lost {
		code = websocket.StatusGoingAway
	}
	c.Close(code, why)
}

// watchScreen asks now and then whether the browser is there, and whether who looks still may.
func (s *Server) watchScreen(ctx context.Context, c *websocket.Conn, p *auth.Principal, sess *kvm.Session) {
	ask, recheck := time.NewTicker(askEvery), time.NewTicker(s.streamCheck)
	defer ask.Stop()
	defer recheck.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sess.Ended():
			return
		case <-ask.C:
			actx, done := context.WithTimeout(ctx, tellTime)
			err := c.Ping(actx)
			done()
			if err != nil {
				sess.End(kvm.Lost, "")
				return
			}
		case <-recheck.C:
			role, access, err := s.roleNow(ctx, p)
			if err != nil {
				// The database does not answer. What somebody does on a device meanwhile goes on.
				continue
			}
			if !s.roleCanConsole(role) || !s.reaches(ctx, access, sess.Info().DeviceID) {
				sess.End(kvm.SignedOut, "")
				return
			}
		}
	}
}
