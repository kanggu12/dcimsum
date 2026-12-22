package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/signal"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"github.com/kanggu12/dcimsum/internal/kvm"
)

// openScreen is a graphical console as the server lists it.
type openScreen struct {
	ID       string    `json:"id"`
	Device   string    `json:"device"`
	Way      string    `json:"way"`
	Port     int       `json:"port"`
	Account  string    `json:"account"`
	OpenedBy string    `json:"opened_by"`
	OpenedAt time.Time `json:"opened_at"`
	Shown    bool      `json:"shown"`
}

// screenCmd opens a device's graphical console and passes it to a VNC viewer on this machine: the
// server signs in to the BMC, and the viewer connects to a port here with a password that holds for
// this run only. Without one, anyone else who can reach the port, as another user of a shared jump
// host, could connect first and have the console signed in with the BMC's account.
func screenCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	l := newLook("screen", stdout, stderr)
	openbmc := l.Bool("openbmc", false, "OpenBMC's KVM, a WebSocket at /kvm/0 of the BMC, in the place of plain VNC")
	port := l.Int("port", 0, "the BMC's port: VNC's, 5900 or 5901 for an iDRAC unless an admin gives another; for --openbmc its HTTPS port")
	own := l.Bool("password", false, "sign in to the BMC's VNC with a password of your own, which is asked for, and not with the device's credential")
	listen := l.String("listen", "127.0.0.1:5900", "where the VNC viewer connects")
	list := l.Bool("list", false, "list the graphical consoles that are open")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	switch {
	case *list:
		if len(words) > 0 {
			return errors.New("--list stands alone")
		}
	case len(words) != 1:
		return errors.New("screen takes one device's name, or --list")
	case *own && *openbmc:
		return errors.New("--password is for VNC; OpenBMC's KVM signs in with the device's BMC credential")
	case *port < 0 || *port > 65535:
		return errors.New("--port is from 1 to 65535")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	if *list {
		return listScreens(c, l)
	}
	ask := map[string]any{"way": "vnc"}
	if *openbmc {
		ask["way"] = "websocket"
	}
	if *port > 0 {
		ask["port"] = *port
	}
	if *own {
		password, err := readSignInPassword(stdin, bufio.NewReader(stdin), stderr)
		if err != nil {
			return err
		}
		ask["password"] = password
	}
	dev, err := findDevice(c, words[0])
	if err != nil {
		return err
	}
	// The port is taken before the console is opened: one that is in use is found without a sign-in
	// to the BMC.
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	defer ln.Close()
	// The password of this run, which the viewer is asked for.
	password, err := screenPassword()
	if err != nil {
		return err
	}
	var got openScreen
	if _, err := c.do(http.MethodPost, fmt.Sprintf("/devices/%d/kvm", dev), ask, &got); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "[%s: connect a VNC viewer to %s within a minute, with the password %s. Ctrl-C ends it.]\n", visible(got.Device), ln.Addr(), password)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	// A viewer that does not come: the server ends the console after a minute, and so does this.
	viewer, err := acceptViewer(ctx, ln, time.Minute, password, stderr)
	if err != nil {
		c.do(http.MethodDelete, "/kvm/"+url.PathEscape(got.ID), nil, nil)
		return err
	}
	defer viewer.Close()
	stream, err := dialScreen(ctx, c, got.ID)
	if err != nil {
		return err
	}
	defer stream.CloseNow()
	conn := websocket.NetConn(ctx, stream, websocket.MessageBinary)
	// The server's side asks for no password, as it signed in to the BMC itself; the viewer signed
	// in here, and from its ClientInit on the two speak the same messages.
	if err := kvm.SignIn(conn, ""); err != nil {
		return err
	}
	done := make(chan struct{}, 2)
	go func() { io.Copy(viewer, conn); done <- struct{}{} }()
	go func() { io.Copy(conn, viewer); done <- struct{}{} }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	// The stream's end ends the console on the server.
	conn.Close()
	fmt.Fprintf(stderr, "[%s: the graphical console ended.]\n", visible(got.Device))
	return nil
}

// screenAlphabet are the letters of a password of one run: none that is read as another, as 0 and
// o or 1 and l, and 32 of them, so that a byte's last five bits pick one evenly.
const screenAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"

// screenPassword is a password of chance for one run, of eight letters: VNC keeps no more.
func screenPassword() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = screenAlphabet[b[i]&31]
	}
	return string(b), nil
}

// acceptViewer waits, at most wait, for a viewer that signs in with the password. One that gives
// another, or none, is let go and said, and the next one is waited for.
func acceptViewer(ctx context.Context, ln net.Listener, wait time.Duration, password string, stderr io.Writer) (net.Conn, error) {
	end := time.Now().Add(wait)
	for {
		c, err := accept(ctx, ln, time.Until(end))
		if err != nil {
			return nil, err
		}
		// A viewer has some seconds to sign in, and cannot hold the port longer.
		_ = c.SetDeadline(time.Now().Add(30 * time.Second))
		err = kvm.Ask(c, password)
		_ = c.SetDeadline(time.Time{})
		if err == nil {
			return c, nil
		}
		c.Close()
		if errors.Is(err, kvm.ErrPassword) {
			fmt.Fprintf(stderr, "[a viewer from %s gave a wrong password.]\n", c.RemoteAddr())
		} else {
			fmt.Fprintf(stderr, "[what connected from %s did not sign in: %v.]\n", c.RemoteAddr(), err)
		}
	}
}

// accept waits for one connection, at most wait.
func accept(ctx context.Context, ln net.Listener, wait time.Duration) (net.Conn, error) {
	type got struct {
		c   net.Conn
		err error
	}
	ch := make(chan got, 1)
	go func() {
		c, err := ln.Accept()
		ch <- got{c, err}
	}()
	select {
	case g := <-ch:
		return g.c, g.err
	case <-time.After(wait):
		return nil, errors.New("no VNC viewer connected")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// dialScreen opens the stream of a graphical console.
func dialScreen(ctx context.Context, c *apiClient, id string) (*websocket.Conn, error) {
	dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	h := http.Header{}
	if c.token != "" {
		h.Set("Authorization", "Bearer "+c.token)
	}
	// The client's own limit would end the stream after some minutes.
	hc := *c.http
	hc.Timeout = 0
	s, res, err := websocket.Dial(dctx, c.base+"/kvm/"+url.PathEscape(id)+"/stream", &websocket.DialOptions{HTTPClient: &hc, HTTPHeader: h, Subprotocols: []string{"binary"}})
	if err != nil {
		if res != nil && res.StatusCode >= 400 {
			p := &apiError{Status: res.StatusCode}
			if json.NewDecoder(res.Body).Decode(p) != nil || p.Detail == "" {
				p.Detail = res.Status
			}
			return nil, p
		}
		return nil, err
	}
	return s, nil
}

// listScreens prints the graphical consoles that are open.
func listScreens(c *apiClient, l *look) error {
	items, err := listAll(c, "/kvm", url.Values{})
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(items)
	}
	open, err := readAs[openScreen](items)
	if err != nil {
		return err
	}
	rows := [][]string{}
	for _, o := range open {
		rows = append(rows, []string{o.ID, o.Device, o.Way, fmt.Sprint(o.Port), o.Account, o.OpenedBy, o.OpenedAt.Local().Format("2006-01-02 15:04")})
	}
	if len(rows) > 0 {
		if err := l.table([]string{"ID", "DEVICE", "WAY", "PORT", "ACCOUNT", "OPENED BY", "SINCE"}, rows); err != nil {
			return err
		}
	}
	l.counted(len(rows), "graphical console", "graphical consoles")
	return nil
}
