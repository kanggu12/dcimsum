package main

// The commands that talk to a running server over its API, the same API the web interface uses:
// sign in once, then list devices, start a collection, export and import. They never open the
// database themselves, so they work from any machine that can reach the server, with the
// rights of the user who signed in.

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/kanggu12/dcimsum/internal/shell"
)

// clientConfig is where the command line keeps the server and its token, in the user's
// config folder, readable by the user only.
type clientConfig struct {
	Server  string `json:"server"`
	Token   string `json:"token"`
	TokenID int64  `json:"token_id"`
}

func clientConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "dcimsum", "client.json"), nil
}

// loadClient reads the saved server and token; DCIMSUM_SERVER and DCIMSUM_TOKEN take their
// place, so that a script can work without signing in.
func loadClient() (*apiClient, error) { return clientFor("") }

// clientFor is loadClient for a server named on the command line, which comes before
// DCIMSUM_SERVER; none named is "".
func clientFor(server string) (*apiClient, error) {
	c, err := savedClient()
	if err != nil {
		return nil, err
	}
	token := os.Getenv("DCIMSUM_TOKEN")
	said := "--server " + server
	if server == "" {
		server = os.Getenv("DCIMSUM_SERVER")
		said = "DCIMSUM_SERVER=" + server
	}
	if server != "" {
		// The saved token is for the server it was made on, and goes to no other.
		if token == "" && c.Token != "" && strings.TrimRight(server, "/") != strings.TrimRight(c.Server, "/") {
			return nil, fmt.Errorf("the saved sign-in is for %s, not for %s: set DCIMSUM_TOKEN too, or run dcimsum login %s", c.Server, said, server)
		}
		c.Server = server
	}
	if token != "" {
		c.Token = token
	}
	if c.Server == "" || c.Token == "" {
		return nil, errors.New("not signed in: run dcimsum login URL, or set DCIMSUM_SERVER and DCIMSUM_TOKEN")
	}
	return newAPIClient(c.Server, c.Token)
}

// savedClient is what dcimsum login saved; nothing saved is an empty one.
func savedClient() (c clientConfig, err error) {
	p, err := clientConfigPath()
	if err != nil {
		return c, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return c, nil
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s is not a saved sign-in: %w", p, err)
	}
	return c, nil
}

// apiClient makes API requests to one server.
type apiClient struct {
	base  string
	token string
	csrf  string
	http  *http.Client
}

func newAPIClient(server, token string) (*apiClient, error) {
	u, err := url.Parse(strings.TrimRight(server, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%q is not a server address like https://dcim.example.net", server)
	}
	return &apiClient{base: u.String() + "/api/v1", token: token, http: &http.Client{Jar: &serverJar{}, Timeout: 5 * time.Minute,
		// Not followed: the request carries a token or a password, and Go sends both along to
		// another address of the same host, http after https as well.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// serverJar keeps the cookies of the one server a client talks to, and sends them back to it. Go's
// own jar keeps those that are for https from a server asked over http, which is right for a
// browser and not here: a server whose public address is https marks its cookies so, and on the
// machine it runs on it is asked at http://127.0.0.1. The password went the same way before the
// cookie came back.
type serverJar struct {
	mu      sync.Mutex
	cookies map[string]string
}

func (j *serverJar) SetCookies(_ *url.URL, cookies []*http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cookies == nil {
		j.cookies = map[string]string{}
	}
	for _, c := range cookies {
		j.cookies[c.Name] = c.Value
	}
}

func (j *serverJar) Cookies(*url.URL) []*http.Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []*http.Cookie
	for name, value := range j.cookies {
		out = append(out, &http.Cookie{Name: name, Value: value})
	}
	return out
}

// apiError is a Problem the server answered with.
type apiError struct {
	Status int    `json:"status"`
	Detail string `json:"detail"`
	Code   string `json:"code"`
	Fields []struct {
		Field   string `json:"field"`
		Message string `json:"message"`
	} `json:"fields"`
	Blockers []struct {
		Entity string `json:"entity"`
		Name   string `json:"name"`
	} `json:"blockers"`
}

func (e *apiError) Error() string {
	var b strings.Builder
	b.WriteString(visible(e.Detail))
	for _, f := range e.Fields {
		fmt.Fprintf(&b, "\n  %s: %s", visible(f.Field), visible(f.Message))
	}
	// What is in the way, by name: the devices in those units, the cables of one to be deleted.
	var names []string
	for _, r := range e.Blockers {
		if len(names) == 10 {
			names = append(names, fmt.Sprintf("and %d more", len(e.Blockers)-10))
			break
		}
		switch {
		case r.Name == "":
		case r.Entity == "access_path":
			// It has the name of the gateway that it begins at, mostly.
			names = append(names, "access path "+visible(r.Name))
		default:
			names = append(names, visible(r.Name))
		}
	}
	if len(names) > 0 {
		fmt.Fprintf(&b, "\n  in the way: %s", strings.Join(names, ", "))
	}
	return b.String()
}

// do sends a request with a JSON body (when in is not nil) and reads a JSON answer into out
// (when out is not nil). The answer's headers are returned.
func (c *apiClient) do(method, path string, in, out any) (http.Header, error) {
	return c.ask(method, path, 0, in, out)
}

// ask is do for a change of something that was read at version: the server refuses it when
// someone changed the thing in the meantime. Version 0 names none.
func (c *apiClient) ask(method, path string, version int64, in, out any) (http.Header, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if version != 0 {
		req.Header.Set("If-Match", strconv.Quote(strconv.FormatInt(version, 10)))
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if to := res.Header.Get("Location"); res.StatusCode >= 300 && res.StatusCode < 400 {
		return res.Header, fmt.Errorf("%s sends to another address, %s; give the address dcimsum itself is at", c.base, visible(to))
	}
	if res.StatusCode >= 400 {
		p := &apiError{Status: res.StatusCode}
		if err := json.NewDecoder(res.Body).Decode(p); err != nil || p.Detail == "" {
			p.Detail = res.Status
		}
		return res.Header, p
	}
	if out == nil {
		return res.Header, nil
	}
	if w, ok := out.(io.Writer); ok {
		_, err = io.Copy(w, res.Body)
		return res.Header, err
	}
	return res.Header, json.NewDecoder(res.Body).Decode(out)
}

// login signs in with a username and password and makes a token for this machine, so that the
// password is not kept anywhere.
func login(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	username := fs.String("user", "", "the username (asked when not given)")
	days := fs.Int64("days", 0, "how many days the token works; 0 for no end")
	code := fs.String("code", "", "the code from your phone, or a recovery code, for a user with a second step (asked when not given)")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return errors.New("give the server's address: dcimsum login https://dcim.example.net")
	}
	c, err := newAPIClient(rest[0], "")
	if err != nil {
		return err
	}
	in := bufio.NewReader(stdin)
	if *username == "" {
		if *username, err = askName(in, stderr); err != nil {
			return err
		}
	}
	password, err := readSignInPassword(stdin, in, stderr)
	if err != nil {
		return err
	}
	me, err := signIn(c, in, *username, password, *code, stderr)
	if err != nil {
		return err
	}
	if me.SecondStep.Needed {
		// The settings ask for a second step, and nothing else answers until there is one.
		fmt.Fprintln(stdout, "This server takes a code from your phone beside the password. Set that up first.")
		if err := setUpSecond(c, in, stdout, stderr); err != nil {
			c.do(http.MethodPost, "/auth/logout", nil, nil)
			return err
		}
	}
	host, _ := os.Hostname()
	var made struct {
		Token struct {
			ID int64 `json:"id"`
		} `json:"token"`
		Text string `json:"text"`
	}
	_, err = c.do(http.MethodPost, "/tokens", map[string]any{"name": "command line on " + host, "scope": me.Role, "expires_days": *days}, &made)
	// The session was only for making the token.
	c.do(http.MethodPost, "/auth/logout", nil, nil)
	if err != nil {
		return err
	}
	p, err := clientConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(clientConfig{Server: strings.TrimSuffix(c.base, "/api/v1"), Token: made.Text, TokenID: made.Token.ID}, "", "  ")
	if err := saveClientConfig(p, b); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Signed in as %s (%s). The token is saved in %s.\n", visible(*username), visible(me.Role), p)
	return nil
}

// saveClientConfig writes the saved sign-in readable by its user only. os.WriteFile keeps the
// mode of a file that is there, so a token went into a file others could read: the new file is
// made beside it by CreateTemp, which makes it 0600, and moved over the old one whole.
func saveClientConfig(p string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(p), ".client-*.json")
	if err != nil {
		return err
	}
	tmp := f.Name()
	// Gone after the move; on a failure before it, nothing half written stays.
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// readSignInPassword reads a password once without showing it on a terminal, or a line from a
// pipe.
func readSignInPassword(stdin io.Reader, in *bufio.Reader, stderr io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(stderr, "Password: ")
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stderr)
		return string(b), err
	}
	line, err := in.ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no password given")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// logout revokes the saved token and forgets it.
func logout(args []string, stdout, stderr io.Writer) error {
	// No flags, but -h says so instead of signing out.
	fs := flag.NewFlagSet("dcimsum logout", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	p, err := clientConfigPath()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(stdout, "Not signed in.")
		return nil
	}
	if err != nil {
		return err
	}
	var cfg clientConfig
	if json.Unmarshal(b, &cfg) == nil && cfg.TokenID != 0 {
		if c, err := newAPIClient(cfg.Server, cfg.Token); err == nil {
			if _, err := c.do(http.MethodDelete, "/tokens/"+strconv.FormatInt(cfg.TokenID, 10), nil, nil); err != nil {
				fmt.Fprintln(stdout, "The server did not revoke the token:", err)
			}
		}
	}
	if err := os.Remove(p); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Signed out.")
	return nil
}

// device is the part of a listed device the command line shows.
type device struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Status   string  `json:"status"`
	RackName string  `json:"rack_name"`
	Position *int64  `json:"position_u"`
	HostIP   *string `json:"host_ip"`
	Drift    int64   `json:"drift_count"`
	Health   string  `json:"health"`
	// Collect is whether the schedule collects from the device.
	Collect  bool `json:"collect_enabled"`
	Observed struct {
		PowerState string `json:"power_state"`
		PowerStale bool   `json:"power_stale"`
		LastSSH    string `json:"last_ssh"`
	} `json:"observed"`
}

// listDevices reads every page of a device list.
func (c *apiClient) listDevices(query url.Values) ([]device, error) {
	var all []device
	for offset := 0; ; {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set("limit", "500")
		q.Set("offset", strconv.Itoa(offset))
		var page struct {
			Items []device `json:"items"`
			Total int      `json:"total"`
		}
		if _, err := c.do(http.MethodGet, "/devices?"+q.Encode(), nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		offset += len(page.Items)
		if len(page.Items) == 0 || offset >= page.Total {
			return all, nil
		}
	}
}

// deviceFlags adds the flags that narrow a list of devices, and gives back what they say as the
// server takes it, with the room and the role looked up by name.
func deviceFlags(fs *flag.FlagSet) func(c *apiClient) (url.Values, error) {
	status := fs.String("status", "", "only devices with this status")
	kind := fs.String("kind", "", "only this kind: server, switch, storage, pdu, patch_panel, ups, cooling, sensor or other")
	role := fs.String("role", "", "only devices of this role")
	in := fs.String("room", "", "only what is in this server room, as ROOM or SITE/ROOM")
	tag := fs.String("tag", "", "only devices with this tag")
	of := fs.String("cluster", "", "only devices that are nodes of this cluster")
	path := fs.String("access-path", "", "only devices that are reached on this access path, they or their BMCs")
	through := fs.String("gateway", "", "only devices that are reached through this gateway, they or their BMCs")
	team := teamFlag(fs, "devices")
	node := fs.String("node", "", "only devices a cluster says are down, firing, drained, unknown or ready; none is those that are no node")
	custom := fieldFilterFlag(fs)
	return func(c *apiClient) (url.Values, error) {
		q := url.Values{}
		custom(q)
		for k, v := range map[string]string{"status": *status, "kind": *kind, "tag": *tag, "node": *node} {
			if v != "" {
				q.Set(k, v)
			}
		}
		if err := team(c, q); err != nil {
			return nil, err
		}
		if *in != "" {
			r, err := findRoom(c, *in)
			if err != nil {
				return nil, err
			}
			q.Set("room", strconv.FormatInt(r.ID, 10))
		}
		if *path != "" {
			id, err := pathNamed(c, *path)
			if err != nil {
				return nil, err
			}
			q.Set("access_path", strconv.FormatInt(id, 10))
		}
		if *through != "" {
			one, err := c.gatewayNamed(*through)
			if err != nil {
				return nil, err
			}
			q.Set("gateway", strconv.FormatInt(one.ID, 10))
		}
		if *of != "" {
			one, err := c.clusterNamed(*of)
			if err != nil {
				return nil, err
			}
			q.Set("cluster", strconv.FormatInt(one.ID, 10))
		}
		if *role != "" {
			roles, _, err := listOf[struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			}](c, "/roles")
			if err != nil {
				return nil, err
			}
			for _, r := range roles {
				if strings.EqualFold(r.Name, *role) {
					q.Set("role", strconv.FormatInt(r.ID, 10))
				}
			}
			if !q.Has("role") {
				return nil, fmt.Errorf("there is no role %q", *role)
			}
		}
		return q, nil
	}
}

// devicesCmd lists devices as a table, or as JSON.
func devicesCmd(args []string, stdout, stderr io.Writer) error {
	// A word of its own only in front, so that the list still finds devices by any text.
	if len(args) > 0 && args[0] == "answer" {
		return deviceAnswerCmd(args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("dcimsum devices", flag.ContinueOnError)
	fs.SetOutput(stderr)
	narrow := deviceFlags(fs)
	health := fs.String("health", "", "only devices in this state: ok, warning, critical or unknown")
	life := lifeFilterFlags(fs)
	ofView := viewFlag(fs, "devices")
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	text, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q, err := narrow(c)
	if err != nil {
		return err
	}
	if *health != "" {
		q.Set("health", *health)
	}
	life(q)
	if len(text) > 0 {
		q.Set("q", strings.Join(text, " "))
	}
	if q, _, err = ofView(c, q); err != nil {
		return err
	}
	list, err := c.listDevices(q)
	if err != nil {
		return err
	}
	if *asJSON {
		if list == nil {
			list = []device{}
		}
		b, err := json.MarshalIndent(list, "", "  ")
		if err != nil {
			return err
		}
		_, err = stdout.Write(append(visibleJSON(b), '\n'))
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tKIND\tSTATUS\tHEALTH\tRACK\tU\tHOST IP\tPOWER\tCOLLECTION\tDRIFT")
	for _, d := range list {
		u, ip, drift := "", "", ""
		if d.Position != nil {
			u = strconv.FormatInt(*d.Position, 10)
		}
		if d.HostIP != nil {
			ip = *d.HostIP
		}
		if d.Drift > 0 {
			drift = strconv.FormatInt(d.Drift, 10)
		}
		// What a BMC that no longer answers said of the power is not how it is now.
		if d.Observed.PowerStale {
			d.Observed.PowerState = ""
		}
		// Every word from the server goes through visible: a tab or a newline in a name would
		// also break the table.
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", visible(d.Name), visible(d.Kind), visible(d.Status), visible(d.Health),
			visible(d.RackName), u, visible(ip), visible(d.Observed.PowerState), visible(d.Observed.LastSSH), drift)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d devices\n", len(list))
	return nil
}

// collectCmd starts a collection from the named devices, or from all of them.
func collectCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum collect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	all := fs.Bool("all", false, "collect from every device that collection is on for, but planned ones, as the schedule does")
	source := fs.String("only", "", "ssh, bmc or snmp; every way the device has when not given")
	rack := fs.String("rack", "", "collect from the devices of this rack that collection is on for, but planned ones")
	room := fs.String("room", "", "the rack's room, when racks of two rooms have the name")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if !*all && *rack == "" && len(names) == 0 {
		return errors.New("name the devices, or give --rack or --all")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, err := c.listDevices(url.Values{})
	if err != nil {
		return err
	}
	// Names are told apart as the server does it: in any case.
	byName := map[string]int64{}
	for _, d := range list {
		byName[strings.ToLower(d.Name)] = d.ID
	}
	var ids []int64
	if *all {
		// The devices the schedule takes: a planned device is not there yet, and one with
		// collection off is left alone. Collecting by hand also clears a credential's refusals,
		// so a device left out here is not tried with a password that was paused.
		for _, d := range list {
			if d.Collect && d.Status != "planned" {
				ids = append(ids, d.ID)
			}
		}
		if len(ids) == 0 && len(names) == 0 {
			return errors.New("collection is on for no device that is not planned")
		}
	}
	if *rack != "" {
		in, err := c.inRack(*rack, *room)
		if err != nil {
			return err
		}
		for _, d := range in {
			if d.Collect && d.Status != "planned" && !slices.Contains(ids, d.ID) {
				ids = append(ids, d.ID)
			}
		}
		if len(ids) == 0 && len(names) == 0 {
			return errors.New("collection is on for no device in the rack that is not planned")
		}
	}
	for _, name := range names {
		id, ok := byName[strings.ToLower(strings.TrimSpace(name))]
		if !ok {
			return fmt.Errorf("there is no device %q", name)
		}
		// Named twice, or named beside --all, it is still one device.
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	body := map[string]any{"device_ids": ids}
	if *source != "" {
		body["sources"] = []string{*source}
	}
	var job struct {
		JobID int64 `json:"job_id"`
	}
	if _, err := c.do(http.MethodPost, "/collect", body, &job); err != nil {
		return err
	}
	devices := "devices"
	if len(ids) == 1 {
		devices = "device"
	}
	fmt.Fprintf(stdout, "Collecting from %d %s: job %d.\n", len(ids), devices, job.JobID)
	return nil
}

// exportCmd writes the inventory as a dcimsum file.
func exportCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "the file to write; standard output when not given")
	format := fs.String("format", "json", "json for the inventory, or the devices as csv, xlsx, ssh-config or ansible")
	bare := fs.Bool("no-pictures", false, "leave the pictures under the plans out of the json")
	narrow := deviceFlags(fs)
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	path, ok := map[string]string{"json": "/export?", "csv": "/devices/export?format=csv&", "xlsx": "/devices/export?format=xlsx&",
		"ssh-config": "/export/ssh-config?", "ansible": "/export/ansible?"}[*format]
	if !ok {
		return fmt.Errorf("%s is not a format: json, csv, xlsx, ssh-config or ansible", visible(*format))
	}
	if *format == "xlsx" && *out == "" {
		return errors.New("a workbook is not text: give the file with --out")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q, err := narrow(c)
	if err != nil {
		return err
	}
	if *format == "json" {
		// The dcimsum file is the inventory, or one room of it: less of it would not import.
		for k := range q {
			if k != "room" {
				return errors.New("the json file is the whole inventory or one --room; the other filters go with the other formats")
			}
		}
		if q.Has("room") {
			q = url.Values{"room_id": q["room"]}
		}
		if *bare {
			q.Set("pictures", "false")
		}
	} else if *bare {
		return errors.New("--no-pictures goes with the json file")
	}
	// To a terminal, maybe: the names in it go out as visibleJSON writes them. A file given with
	// --out gets the server's bytes as they are.
	show := visibleJSON
	if *format != "json" {
		show = func(b []byte) []byte { return []byte(visibleText(string(b))) }
	}
	return download(c, path+q.Encode(), *out, stdout, stderr, show)
}

// saveTo has write fill the file dst, and leaves what was there when it fails.
func saveTo(dst string, stderr io.Writer, write func(io.Writer) error) error {
	asked := dst
	if fi, err := os.Stat(dst); err == nil && !fi.Mode().IsRegular() {
		// A device or a pipe is written to. Moved over it, the file took its place: as root,
		// --out /dev/null left a plain file where /dev/null had been.
		if fi.IsDir() {
			return fmt.Errorf("%s is a folder; give a file", dst)
		}
		f, err := os.OpenFile(dst, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		return errors.Join(write(f), f.Close())
	}
	// A link stays a link: what it leads to is what is written.
	if real, err := filepath.EvalSymlinks(dst); err == nil {
		dst = real
	}
	// Written next to the file and moved over it, so that a cut connection leaves no half file.
	// Under a name nobody can have put there before: a link of a known name in a shared folder
	// would have had the file written to where it leads.
	f, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*.part")
	if err != nil {
		return err
	}
	tmp := f.Name()
	err = write(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	fmt.Fprintln(stderr, "Wrote", asked)
	return nil
}

// validJSON says what is wrong with text that should be JSON, and on which line.
func validJSON(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return errors.New("it is empty")
	}
	var v any
	err := json.Unmarshal(data, &v)
	var at *json.SyntaxError
	if errors.As(err, &at) {
		return fmt.Errorf("it is not JSON (line %d: %w)", 1+bytes.Count(data[:min(int(at.Offset), len(data))], []byte("\n")), err)
	}
	return err
}

// importResult is what an import answered.
type importResult struct {
	Applied bool `json:"applied"`
	Counts  map[string]struct {
		Created, Updated, Unchanged, Skipped, Deleted int
	} `json:"counts"`
	Problems []struct {
		Entity, Key, Field, Code, Message string
	} `json:"problems"`
	// Grown are the rooms that were made larger for the racks that came in.
	Grown []struct {
		Room     string `json:"room"`
		WasWidth int64  `json:"was_width_mm"`
		WasDepth int64  `json:"was_depth_mm"`
		Width    int64  `json:"width_mm"`
		Depth    int64  `json:"depth_mm"`
	} `json:"grown"`
	// NoToken are the secret stores that have to be given their token.
	NoToken []string `json:"no_token"`
}

// mapFlags is --map field=column, given more than once.
type mapFlags []string

func (m *mapFlags) String() string     { return strings.Join(*m, ",") }
func (m *mapFlags) Set(v string) error { *m = append(*m, v); return nil }

// importCmd takes in a dcimsum file, or a CSV or XLSX sheet of devices.
func importCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	update := fs.Bool("update", false, "also change what exists to what the file says")
	dry := fs.Bool("dry-run", false, "say what would happen and store nothing")
	missing := fs.Bool("create-missing", false, "make the sites, rooms, racks and roles the file names that do not exist")
	sheet := fs.String("sheet", "", "the sheet of a workbook to read")
	site := fs.String("site", "", "for a sheet: the site of racks in rows that name none")
	room := fs.String("room", "", "for a sheet: the room of racks in rows that name none")
	newSite := fs.String("new-room-site", "", "for a sheet, with --create-missing: the site of the rooms to make for rows that name a room and no site")
	skip := fs.Bool("skip-problems", false, "for a sheet: leave out the rows that cannot be taken in and take in the rest")
	var maps mapFlags
	fs.Var(&maps, "map", "for a sheet: field=column, the column (by name) that fills a field; more than once")
	files, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(files) != 1 {
		return errors.New("give one file: dcimsum import FILE")
	}
	file := files[0]
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	mode := "create"
	if *update {
		mode = "update"
	}
	var res importResult
	if strings.EqualFold(filepath.Ext(file), ".json") {
		if *skip {
			return errors.New("--skip-problems is for a sheet of devices; a dcimsum file goes in whole or not at all")
		}
		q := url.Values{"mode": {mode}, "dry_run": {strconv.FormatBool(*dry)}, "create_missing": {strconv.FormatBool(*missing)}}
		// Some editors put a byte order mark before the text.
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		if err := validJSON(data); err != nil {
			return fmt.Errorf("%s is not a dcimsum file: %w", file, err)
		}
		var doc json.RawMessage = data
		if _, err := c.do(http.MethodPost, "/import?"+q.Encode(), doc, &res); err != nil {
			return err
		}
		return printImport(stdout, &res, *dry)
	}
	body := map[string]any{"filename": filepath.Base(file), "file": data, "sheet": *sheet}
	var preview struct {
		Preview struct {
			Columns []string       `json:"columns"`
			Guess   map[string]int `json:"guess"`
		} `json:"preview"`
	}
	if _, err := c.do(http.MethodPost, "/import/table", body, &preview); err != nil {
		return err
	}
	mapping := preview.Preview.Guess
	for _, m := range maps {
		field, column, ok := strings.Cut(m, "=")
		if !ok {
			return fmt.Errorf("--map %q: write it as field=column", m)
		}
		i := indexOf(preview.Preview.Columns, column)
		if i < 0 {
			return fmt.Errorf("--map %q: the sheet has no column %q; it has %s", m, column, visible(strings.Join(preview.Preview.Columns, ", ")))
		}
		mapping[field] = i
	}
	if _, ok := mapping["name"]; !ok {
		return fmt.Errorf("no column is taken as the device names; give it with --map name=COLUMN (the columns are %s)",
			visible(strings.Join(preview.Preview.Columns, ", ")))
	}
	printMapping(stderr, preview.Preview.Columns, mapping)
	body["mapping"], body["mode"], body["dry_run"], body["create_missing"], body["skip_problems"] = mapping, mode, *dry, *missing, *skip
	body["site"], body["room"], body["new_room_site"] = *site, *room, *newSite
	var out struct {
		Unused  []int        `json:"unused"`
		Result  importResult `json:"result"`
		LeftOut []struct {
			Key, Message string
		} `json:"left_out"`
	}
	if _, err := c.do(http.MethodPost, "/import/table", body, &out); err != nil {
		return err
	}
	// What the sheet has and nothing reads is said, as someone may be waiting for it in the records.
	var unused []string
	for _, i := range out.Unused {
		if i >= 0 && i < len(preview.Preview.Columns) {
			unused = append(unused, cmp.Or(preview.Preview.Columns[i], fmt.Sprintf("column %d", i+1)))
		}
	}
	if len(unused) > 0 {
		fmt.Fprintf(stderr, "Not taken in: %s\n", visible(strings.Join(unused, ", ")))
	}
	for _, p := range out.LeftOut {
		fmt.Fprintf(stdout, "left out %s: %s\n", visible(p.Key), visible(p.Message))
	}
	return printImport(stdout, &out.Result, *dry)
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if strings.EqualFold(v, s) {
			return i
		}
	}
	return -1
}

// printMapping says which column fills which field, so that a wrong guess is seen.
func printMapping(w io.Writer, columns []string, m map[string]int) {
	fields := make([]string, 0, len(m))
	for f := range m {
		fields = append(fields, f)
	}
	sort.Slice(fields, func(i, j int) bool { return m[fields[i]] < m[fields[j]] })
	for _, f := range fields {
		fmt.Fprintf(w, "  %-14s <- %s\n", visible(f), visible(columns[m[f]]))
	}
}

// printImport prints what an import did, and returns an error when it stored nothing because
// of problems, so that a script sees it in the exit status.
func printImport(w io.Writer, r *importResult, dry bool) error {
	kinds := make([]string, 0, len(r.Counts))
	for k := range r.Counts {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\tCREATED\tUPDATED\tUNCHANGED\tSKIPPED")
	for _, k := range kinds {
		c := r.Counts[k]
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\n", visible(k), c.Created, c.Updated, c.Unchanged, c.Skipped)
	}
	tw.Flush()
	for _, g := range r.Grown {
		fmt.Fprintf(w, "Room %s made larger for its new racks: %s x %s m, it was %s x %s m\n", visible(g.Room), metres(g.Width), metres(g.Depth), metres(g.WasWidth), metres(g.WasDepth))
	}
	for _, name := range r.NoToken {
		fmt.Fprintf(w, "Give the secret store %s its token: %s\n", visible(name), shell.Tint(w, "dcimsum stores set "+visible(name)+" --secret-file FILE"))
	}
	for _, p := range r.Problems {
		field := ""
		if p.Field != "" {
			field = " " + visible(p.Field) + ":"
		}
		fmt.Fprintf(w, "%s %s:%s %s\n", visible(p.Entity), visible(p.Key), field, visible(p.Message))
	}
	switch {
	case len(r.Problems) > 0:
		return fmt.Errorf("%d problems; nothing was stored", len(r.Problems))
	case dry:
		fmt.Fprintln(w, "A dry run: nothing was stored.")
	default:
		fmt.Fprintln(w, "Stored.")
	}
	return nil
}

// removeExampleCmd takes the example installation out again, or says what that would delete.
func removeExampleCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum remove-example", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dry := fs.Bool("dry-run", false, "say what would be deleted and delete nothing")
	// A word before --dry-run once hid it from flag, and the example was deleted for real.
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var res importResult
	if *dry {
		_, err = c.do(http.MethodGet, "/example", nil, &res)
	} else {
		_, err = c.do(http.MethodPost, "/example/remove", nil, &res)
	}
	if err != nil {
		return err
	}
	if len(res.Counts) == 0 && len(res.Problems) == 0 {
		fmt.Fprintln(stdout, "There is nothing of the example left.")
		return nil
	}
	kinds := make([]string, 0, len(res.Counts))
	for k := range res.Counts {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		fmt.Fprintf(stdout, "%-16s %d\n", visible(k), res.Counts[k].Deleted)
	}
	for _, p := range res.Problems {
		fmt.Fprintf(stdout, "%s %s: %s\n", visible(p.Entity), visible(p.Key), visible(p.Message))
	}
	switch {
	case len(res.Problems) > 0:
		return fmt.Errorf("%d things are in the way; nothing was deleted", len(res.Problems))
	case *dry:
		fmt.Fprintln(stdout, "A dry run: nothing was deleted.")
	default:
		fmt.Fprintln(stdout, "The example is deleted.")
	}
	return nil
}
