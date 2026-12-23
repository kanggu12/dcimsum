package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/term"
)

// openConsole is a console as the server lists it.
type openConsole struct {
	ID       string    `json:"id"`
	Device   string    `json:"device"`
	Kind     string    `json:"kind"`
	Way      string    `json:"way"`
	Account  string    `json:"account"`
	Shared   bool      `json:"shared"`
	OpenedBy string    `json:"opened_by"`
	OpenedAt time.Time `json:"opened_at"`
	Watching int       `json:"watching"`
	Typing   string    `json:"typing"`
	Waiting  bool      `json:"waiting"`
}

// consoleKinds are the kinds in words.
var consoleKinds = map[string]string{"ssh": "SSH", "serial": "serial port", "bmc": "BMC"}

// kind is what sort of console it is, a serial port with the way it goes over.
func (o openConsole) kind() string {
	if o.Way != "" {
		return consoleKinds[o.Kind] + " over " + map[string]string{"ipmi": "IPMI", "ssh": "SSH"}[o.Way]
	}
	return consoleKinds[o.Kind]
}

// consoleCmd opens a console on a device in this terminal, or joins one that is open.
func consoleCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	l := newLook("console", stdout, stderr)
	serial := l.Bool("serial", false, "the serial port, through the BMC (Serial over LAN)")
	bmc := l.Bool("bmc", false, "the command line of the BMC itself")
	user := l.String("user", "", "sign in to the device with this account, and not with its credential; the password is asked for")
	over := l.String("over", "", "with --serial: ipmi (Serial over LAN) or ssh (an order on the BMC's command line, for iDRAC, iLO 5, XClarity and OpenBMC); without it ipmi, and ssh for a BMC behind a jump host")
	force := l.Bool("force", false, "with --serial: end the session another program has on the serial port")
	take := l.Bool("take", false, "take the keyboard when somebody else has it")
	list := l.Bool("list", false, "list the consoles that are open")
	join := l.String("join", "", "look at the open console with this ID")
	log := l.Bool("log", false, "what the serial port printed, of a device whose output is kept (dcimsum set NAME --serial-log on)")
	find := l.String("find", "", "with --log: only the lines with these words")
	all := l.Bool("all", false, "with --log: everything that is kept, and not only the last part")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	switch {
	case *list || *join != "":
		if *list && *join != "" || len(words) > 0 {
			return errors.New("--list and --join ID stand alone")
		}
	case len(words) != 1:
		return errors.New("console takes one device's name, --list or --join ID")
	case (*find != "" || *all) && !*log:
		return errors.New("--find and --all go with --log")
	case *find != "" && *all:
		return errors.New("--find looks through all that is kept, and --all prints it")
	case *log && (*serial || *bmc || *user != "" || *force || *take || *over != ""):
		return errors.New("--log opens no console, and goes with --find or --all alone")
	case *serial && *bmc:
		return errors.New("--serial and --bmc are two different consoles")
	case *force && !*serial:
		return errors.New("--force goes with --serial")
	case *over != "" && !*serial:
		return errors.New("--over goes with --serial")
	case *over != "" && *over != "ipmi" && *over != "ssh":
		return errors.New("--over is ipmi or ssh")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	if *list {
		return listConsoles(c, l)
	}
	if *log {
		return serialLog(c, l, words[0], *find, *all)
	}
	in, ok := stdin.(*os.File)
	if !ok || !term.IsTerminal(int(in.Fd())) {
		return errors.New("a console needs a terminal to type in")
	}
	size := func() (cols, rows int) {
		cols, rows, err := term.GetSize(int(in.Fd()))
		if err != nil || cols < 10 || rows < 2 {
			return 80, 24
		}
		return min(cols, 500), min(rows, 300)
	}
	id := *join
	if id == "" {
		ask := map[string]any{"kind": "ssh"}
		if *serial {
			ask["kind"] = "serial"
			ask["force"] = *force
			if *over != "" {
				ask["way"] = *over
			}
		} else if *bmc {
			ask["kind"] = "bmc"
		}
		dev, err := findDevice(c, words[0])
		if err != nil {
			return err
		}
		if *user != "" {
			password, err := readSignInPassword(stdin, bufio.NewReader(stdin), stderr)
			if err != nil {
				return err
			}
			ask["username"], ask["password"] = *user, password
		}
		ask["cols"], ask["rows"] = size()
		var got openConsole
		if _, err := c.do(http.MethodPost, fmt.Sprintf("/devices/%d/consoles", dev), ask, &got); err != nil {
			var p *apiError
			if errors.As(err, &p) && p.Code == "console_busy" {
				return fmt.Errorf("%w\n--force ends the other session", err)
			}
			return err
		}
		id = got.ID
		fmt.Fprintf(stderr, "[%s, %s, as %s. Enter and ~? for the keys that are for dcimsum.]\n", visible(got.Device), got.kind(), visible(got.Account))
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	was, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return err
	}
	// Whatever happens, the terminal is given back as it was.
	defer term.Restore(int(in.Fd()), was)
	a := &attached{c: c, id: id, out: stdout, say: stderr, size: size, resized: resized, take: *take, retry: 2 * time.Second, patience: 2 * time.Minute}
	return a.run(ctx, in)
}

// serialLog prints what a device's serial port printed.
func serialLog(c *apiClient, l *look, name, find string, all bool) error {
	id, err := findDevice(c, name)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/devices/%d/serial-log", id)
	if all && !*l.asJSON {
		_, err := c.do(http.MethodGet, path+"/file", nil, l.stdout)
		return err
	}
	type line struct {
		At   time.Time `json:"at"`
		Text string    `json:"text"`
	}
	var got struct {
		Kept  bool   `json:"kept"`
		Lines []line `json:"lines"`
	}
	for before := int64(0); ; {
		var page struct {
			Kept   bool   `json:"kept"`
			Before int64  `json:"before"`
			Lines  []line `json:"lines"`
		}
		if _, err := c.do(http.MethodGet, fmt.Sprintf("%s?q=%s&before=%d", path, url.QueryEscape(find), before), nil, &page); err != nil {
			return err
		}
		// The parts come from the last to the first.
		got.Kept, got.Lines = page.Kept, append(page.Lines, got.Lines...)
		if before = page.Before; before == 0 || !all {
			break
		}
	}
	if *l.asJSON {
		return l.json(got)
	}
	for _, v := range got.Lines {
		if _, err := fmt.Fprintln(l.stdout, v.At.Local().Format("2006-01-02 15:04:05"), visible(v.Text)); err != nil {
			return err
		}
	}
	if len(got.Lines) == 0 && !got.Kept {
		return fmt.Errorf("the output of %s is not kept; dcimsum set %s --serial-log on begins with it", name, name)
	}
	return nil
}

// listConsoles prints the consoles that are open.
func listConsoles(c *apiClient, l *look) error {
	items, err := listAll(c, "/consoles", url.Values{})
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(items)
	}
	open, err := readAs[openConsole](items)
	if err != nil {
		return err
	}
	rows := [][]string{}
	for _, o := range open {
		typing := o.Typing
		if typing == "" {
			typing = "-"
		}
		if o.Waiting {
			// Nobody types into it: its BMC does not answer.
			typing = "waits for the BMC"
		}
		rows = append(rows, []string{o.ID, o.Device, o.kind(), o.Account, o.OpenedBy, o.OpenedAt.Local().Format("2006-01-02 15:04"), fmt.Sprint(o.Watching), typing})
	}
	if len(rows) > 0 {
		if err := l.table([]string{"ID", "DEVICE", "KIND", "ACCOUNT", "OPENED BY", "SINCE", "WATCHING", "TYPING"}, rows); err != nil {
			return err
		}
	}
	l.counted(len(rows), "console", "consoles")
	return nil
}

// attached is a console shown in this terminal.
type attached struct {
	c        *apiClient
	id       string
	out, say io.Writer
	size     func() (cols, rows int)
	resized  <-chan os.Signal
	take     bool
	// A lost connection is made again every retry, for as long as patience.
	retry, patience time.Duration
	// mine says whether what is typed here goes to the device, typing who has the keyboard.
	mine   bool
	typing string
	// waits says that the device does not answer and the server waits for it.
	waits bool
	// sent counts what was typed into this stream, in bytes, and took how much of it the server said
	// it has. unsent is how much of it was lost with a line before.
	sent, took, unsent int64
	// beats says that this server says every few seconds that the line is there, and quiet for how
	// long it may say nothing before the line is given up, quietMost when it is 0.
	// answer says that one of those words waits for its answer.
	beats, answer bool
	quiet         time.Duration
	// told is set once something was said about who types, and said is what was said last.
	told bool
	said string
}

// note tells something about the console, on a line of its own, in a terminal that is raw.
func (a *attached) note(format string, args ...any) {
	fmt.Fprintf(a.say, "\r\n["+format+"]\r\n", args...)
}

// news is a message of the stream.
type news struct {
	kind  websocket.MessageType
	bytes []byte
	err   error
}

// keyHelp is what ~? prints.
const keyHelp = "\r\nAfter Enter:\r\n" +
	"  ~.  end the console\r\n" +
	"  ~d  leave it open and go\r\n" +
	"  ~t  take the keyboard\r\n" +
	"  ~B  send a break to the serial port\r\n" +
	"  ~~  type one ~\r\n"

// errLeft is the end of a console that goes on without this terminal.
var errLeft = errors.New("left")

// quietMost is how long the server may say nothing: it says every five seconds that the line is there.
const quietMost = 12 * time.Second

// errQuiet is a line on which nothing is heard any more, which no program is told of.
var errQuiet = errors.New("nothing is heard from the server")

// run shows the console and types into it until it ends or is left.
func (a *attached) run(ctx context.Context, keys io.Reader) error {
	typed := make(chan []byte)
	go func() {
		defer close(typed)
		for {
			b := make([]byte, 4096)
			n, err := keys.Read(b)
			if n > 0 {
				select {
				case typed <- b[:n]:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	esc := &escapes{fresh: true}
	lost := time.Time{}
	for {
		stream, err := a.dial(ctx)
		if err == nil {
			if !lost.IsZero() {
				// The server sends the last of what was printed once more, so the screen is begun anew.
				fmt.Fprint(a.out, "\x1bc")
				if a.unsent > 0 {
					a.note("%d characters were typed that the server did not get", a.unsent)
					a.unsent = 0
				}
			}
			lost = time.Time{}
			err = a.show(ctx, stream, typed, esc)
			stream.CloseNow()
			a.unsent += a.sent - a.took
			if err == nil || errors.Is(err, errLeft) {
				return nil
			}
		}
		var p *apiError
		if errors.As(err, &p) {
			if !lost.IsZero() && p.Status == http.StatusNotFound {
				a.note("the console has ended meanwhile")
				return nil
			}
			if lost.IsZero() || p.Status < 500 {
				return err
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if lost.IsZero() {
			if a.typing == "" && !a.told {
				// It was never there.
				return err
			}
			lost = time.Now()
			a.note("the connection to the server was lost; trying again")
		} else if time.Since(lost) > a.patience {
			return fmt.Errorf("the connection was lost and could not be made again: %w", err)
		}
		select {
		case <-time.After(a.retry):
		case <-ctx.Done():
			return ctx.Err()
		case b, ok := <-typed:
			// Nothing typed meanwhile goes anywhere, but Ctrl-C gives up.
			if !ok || strings.ContainsRune(string(b), 3) {
				return fmt.Errorf("the connection was lost: %w", err)
			}
			a.unsent += int64(len(b))
		}
	}
}

// dial opens the stream of the console.
func (a *attached) dial(ctx context.Context) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	h := http.Header{}
	if a.c.token != "" {
		h.Set("Authorization", "Bearer "+a.c.token)
	}
	// The client's own limit would end the stream after some minutes.
	hc := *a.c.http
	hc.Timeout = 0
	s, res, err := websocket.Dial(ctx, a.c.base+"/consoles/"+url.PathEscape(a.id)+"/stream", &websocket.DialOptions{HTTPClient: &hc, HTTPHeader: h})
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
	s.SetReadLimit(1 << 20)
	return s, nil
}

// show passes what is typed and printed, until the stream ends. nil is the end of the console.
func (a *attached) show(ctx context.Context, stream *websocket.Conn, typed <-chan []byte, esc *escapes) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	got := make(chan news)
	go func() {
		for {
			kind, b, err := stream.Read(ctx)
			select {
			case got <- news{kind: kind, bytes: b, err: err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	send := func(kind websocket.MessageType, b []byte) error {
		wctx, done := context.WithTimeout(ctx, 20*time.Second)
		defer done()
		return stream.Write(wctx, kind, b)
	}
	fit := func() error {
		cols, rows := a.size()
		return send(websocket.MessageText, fmt.Appendf(nil, `{"type":"resize","cols":%d,"rows":%d}`, cols, rows))
	}
	if a.take {
		a.take = false
		if err := send(websocket.MessageText, []byte(`{"type":"take"}`)); err != nil {
			return err
		}
	}
	first, live := true, false
	a.sent, a.took, a.beats = 0, 0, false
	quiet := cmp.Or(a.quiet, quietMost)
	still := time.NewTimer(quiet)
	defer still.Stop()
	for {
		select {
		case <-still.C:
			if a.beats {
				return errQuiet
			}
		case n := <-got:
			still.Reset(quiet)
			if n.err != nil {
				return n.err
			}
			if n.kind == websocket.MessageBinary {
				if !live {
					// Printed before this terminal came, and answered by the one that showed it then.
					n.bytes = termAsks.ReplaceAll(n.bytes, nil)
				}
				if _, err := a.out.Write(n.bytes); err != nil {
					return errLeft
				}
				continue
			}
			had := a.mine
			over, isLive, err := a.hear(n.bytes)
			if a.answer {
				// Answered, or the server takes what is typed after a silence for what was typed before it.
				a.answer = false
				if err := send(websocket.MessageText, []byte(`{"type":"alive"}`)); err != nil {
					return err
				}
			}
			live = live || isLive
			if over || err != nil {
				return err
			}
			if a.mine && (first || !had) {
				first = false
				if err := fit(); err != nil {
					return err
				}
			}
		case <-a.resized:
			if a.mine {
				if err := fit(); err != nil {
					return err
				}
			}
		case b, ok := <-typed:
			if !ok {
				return errLeft
			}
			pass, order := esc.take(b)
			if len(pass) > 0 {
				switch {
				case a.waits:
					// Said when the wait began, and nothing typed meanwhile goes anywhere.
				case !a.mine:
					a.who()
				default:
					a.sent += int64(len(pass))
					if err := send(websocket.MessageBinary, pass); err != nil {
						return err
					}
				}
			}
			switch order {
			case '.':
				if _, err := a.c.do(http.MethodDelete, "/consoles/"+url.PathEscape(a.id), nil, nil); err != nil {
					return err
				}
				a.note("ended")
				return errLeft
			case 'd':
				a.note("left open; dcimsum console --join %s goes back to it", visible(a.id))
				return errLeft
			case 't':
				if err := send(websocket.MessageText, []byte(`{"type":"take"}`)); err != nil {
					return err
				}
			case 'B':
				if err := send(websocket.MessageText, []byte(`{"type":"break"}`)); err != nil {
					return err
				}
			case '?':
				fmt.Fprint(a.say, keyHelp)
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// who says who has the keyboard, once for each who has it.
func (a *attached) who() {
	s := "nobody has the keyboard; Enter and ~t take it"
	if a.typing != "" {
		s = visible(a.typing) + " has the keyboard; Enter and ~t take it"
	}
	if s != a.said {
		a.said = s
		a.note("%s", s)
	}
}

// termAsks is what a program asks a terminal: what it is, where its cursor stands, how large it is,
// which colours it has, whether it draws pictures. A terminal answers as if somebody typed, so once more would be in the shell.
var termAsks = regexp.MustCompile(`\x05|\x1bZ|` +
	`\x1b\[(?:[>=]?[0-9;]*c|\??[0-9;]*n|\??[0-9;]*\$p|[0-9;]*x|\?u|>[0-9]*q|(?:1[1345689]|2[01])(?:;[0-9]*)*t|\?[0-9;]*S)|` +
	`\x1bP[+$]q[^\x1b\x07]*(?:\x1b\\|\x07)|` +
	`\x1b_G(?:[^;\x1b]*,)?a=q[^\x1b]*\x1b\\|` +
	`\x1b\](?:4|5|1[0-9]|52);[0-9a-z;?]*\?(?:\x1b\\|\x07)`)

// hear takes a message about the console. It says whether the console is over, and whether what comes
// from now on is being printed and no longer a replay.
func (a *attached) hear(b []byte) (over, live bool, err error) {
	var m struct {
		Type, Typing, Why, Detail string
		Mine, Waiting             bool
		Typed                     int64
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return false, false, fmt.Errorf("the server sent something else than a console: %w", err)
	}
	switch m.Type {
	case "state":
		had := a.mine
		a.mine, a.typing = m.Mine, m.Typing
		if m.Waiting != a.waits {
			if a.waits = m.Waiting; a.waits {
				a.note("the BMC does not answer; the console waits for it, and nothing typed now is sent")
			}
		}
		if a.mine {
			a.said = ""
			if a.told && !had {
				a.note("you have the keyboard")
			}
		} else {
			a.who()
		}
		a.told = true
	case "alive":
		a.beats, a.answer, a.took = true, true, m.Typed
	case "live":
		return false, true, nil
	case "missed":
		a.note("some of the output was left out: it came faster than it could be shown")
	case "error":
		a.note("%s", visible(m.Detail))
	case "end":
		a.note("%s", ending(m.Why, visible(m.Detail)))
		return true, false, nil
	}
	return false, false, nil
}

// ending says why a console is over.
func ending(why, detail string) string {
	with := func(s, more string) string {
		if detail == "" {
			return s
		}
		return s + more + detail
	}
	switch why {
	case "person":
		return with("the console was ended", " by ")
	case "left":
		return "the console was ended: nobody looked at it any more"
	case "idle":
		return "the console was ended: nothing was typed or printed for a long time"
	case "off":
		return "the console was ended: consoles were turned off in the settings"
	case "stopping":
		return "the server is stopping"
	case "signed_out":
		return "the sign-in to dcimsum no longer allows consoles"
	case "lost":
		return with("the connection to the device was lost", ": ")
	case "taken":
		return with("another program took the serial port", ", from ")
	case "moved":
		why = "the BMC of the device is at another address now"
	case "refused":
		return with("the BMC no longer takes the account", ": ")
	}
	return "the device ended the console"
}

// escapes finds the orders for dcimsum in what is typed: ~ and a letter after Enter, as in ssh.
type escapes struct {
	// fresh is set at the start of a line, held while a ~ there waits for its letter.
	fresh, held bool
}

// take gives what goes to the device, up to the first order in it. An order is the last thing that
// was typed in one go, or what follows it is dropped.
func (e *escapes) take(b []byte) (pass []byte, order byte) {
	for _, c := range b {
		if e.held {
			e.held = false
			switch c {
			case '.', 'd', 't', 'B', '?':
				// The line is as empty as it was.
				e.fresh = true
				return pass, c
			case '~':
				pass = append(pass, '~')
				e.fresh = false
				continue
			}
			pass = append(pass, '~')
			e.fresh = false
		}
		if c == '~' && e.fresh {
			e.held = true
			continue
		}
		pass = append(pass, c)
		e.fresh = c == '\r' || c == '\n'
	}
	return pass, 0
}
