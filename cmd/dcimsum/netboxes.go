package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// netboxUsage is the usage of the commands for NetBoxes that are followed.
const netboxUsage = `Usage:
  dcimsum netbox list [--json]          the NetBoxes that are followed, and how their last runs went
  dcimsum netbox add NAME --address URL [--token-file FILE] [--every 24h | 7d | never]
                [--differences keep|netbox|add] [--partly yes|no] [--create-missing yes|no]
                [--trust-addresses yes|no] [--ca-file FILE] [--insecure yes|no]
                                        follow one, with its token in a file, on standard input (-)
                                        or in NETBOX_TOKEN; --dry-run says what its first run would
                                        do and stores nothing
  dcimsum netbox set NAME [--name NEW] and the flags of add
                                        change what is given and leave the rest; --dry-run says what
                                        a run would do then
  dcimsum netbox preview NAME [--json]  what the next run would do
  dcimsum netbox run NAME [--json]      run one now and say what it did
  dcimsum netbox runs NAME [--json]     its runs, the newest first
  dcimsum netbox report NAME [--run ID] [--json]
                                        what its last run, or another one, did thing by thing
  dcimsum netbox remove NAME [--yes]    stop following one; what came from it stays

Differences are what has changed in NetBox and here. keep changes what NetBox wrote itself and keeps
what was changed here since, netbox changes every value that NetBox has to it, add only adds.
Credentials are sent to an address from NetBox after an admin confirmed the device's connection, or
at once with --trust-addresses yes.
`

// netbox is the part of a followed NetBox the command line shows and sends back changed.
type netbox struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
	netboxIn
	RunAt    string     `json:"run_at"`
	NextAt   string     `json:"next_at"`
	Outcome  string     `json:"outcome"`
	Error    string     `json:"error"`
	Detail   string     `json:"detail"`
	Software string     `json:"software"`
	LastRun  *netboxRun `json:"last_run"`
}

// netboxIn is a NetBox as it is sent: what the server fills in itself is not part of it.
type netboxIn struct {
	SendID         int64   `json:"-"`
	Name           string  `json:"name"`
	URL            string  `json:"url"`
	CA             string  `json:"ca,omitempty"`
	InsecureTLS    bool    `json:"insecure_tls,omitempty"`
	EveryHours     int64   `json:"every_hours,omitempty"`
	Differences    string  `json:"differences,omitempty"`
	CreateMissing  bool    `json:"create_missing,omitempty"`
	TrustAddresses bool    `json:"trust_addresses,omitempty"`
	Partly         bool    `json:"partly"`
	Description    string  `json:"description,omitempty"`
	Token          *string `json:"token,omitempty"`
}

// netboxRun is a run with what it did as numbers.
type netboxRun struct {
	ID        int64  `json:"id"`
	JobID     *int64 `json:"job_id"`
	Actor     string `json:"actor"`
	StartedAt string `json:"started_at"`
	Outcome   string `json:"outcome"`
	Error     string `json:"error"`
	Detail    string `json:"detail"`
	Created   int64  `json:"created"`
	Updated   int64  `json:"updated"`
	Kept      int64  `json:"kept"`
	Problems  int64  `json:"problems"`
	Gone      int64  `json:"gone"`
	Removed   int64  `json:"removed"`
}

// netboxReport is what a run did or would do, thing by thing.
type netboxReport struct {
	Version string `json:"netbox_version"`
	Applied bool   `json:"applied"`
	Counts  map[string]struct {
		Created, Updated, Untouched int
	} `json:"counts"`
	Problems []struct {
		Entity, Key, Field, Message string
	} `json:"problems"`
	ProblemsTotal int `json:"problems_total"`
	Notes         []struct {
		Key, Message string
	} `json:"notes"`
	NotesTotal int `json:"notes_total"`
	Changes    []struct {
		Entity, Key, Did string
		Fields           []struct {
			Field, From, To string
		}
	} `json:"changes"`
	ChangesTotal int `json:"changes_total"`
	Kept         []struct {
		Entity, Key, Field, Here, There string
	} `json:"kept"`
	KeptTotal    int          `json:"kept_total"`
	Gone         []netboxLeft `json:"gone"`
	GoneTotal    int          `json:"gone_total"`
	Removed      []netboxLeft `json:"removed"`
	RemovedTotal int          `json:"removed_total"`
}

type netboxLeft struct {
	Entity, Key, Since string
}

// every is how often a NetBox is read, in words.
func (n *netboxIn) every() string {
	switch h := n.EveryHours; {
	case h == 0:
		return "by hand"
	case h%24 == 0:
		return fmt.Sprintf("%dd", h/24)
	default:
		return fmt.Sprintf("%dh", h)
	}
}

// hoursOf reads how often a NetBox is to be read: 6h, 1d, never.
func hoursOf(s string) (int64, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "never" {
		return 0, nil
	}
	unit := int64(1)
	n, ok := strings.CutSuffix(s, "h")
	if !ok {
		n, ok = strings.CutSuffix(s, "d")
		unit = 24
	}
	v, err := strconv.ParseInt(n, 10, 64)
	if !ok || err != nil || v < 1 || v*unit > 168 {
		return 0, fmt.Errorf("--every is from 1h to 7d, or never, not %q", s)
	}
	return v * unit, nil
}

// netboxNamed is the followed NetBox with a name, in any case.
func (c *apiClient) netboxNamed(name string) (*netbox, error) {
	list, _, err := listOf[netbox](c, "/netboxes")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Name, strings.TrimSpace(name)) {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("no NetBox %q is followed (dcimsum netbox list shows them)", name)
}

func (n *netbox) path() string { return "/netboxes/" + strconv.FormatInt(n.ID, 10) }

// netboxCmd lists the NetBoxes that are followed, and adds, changes, runs and removes them.
func netboxCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("netbox", netboxUsage, args, stdout)
	if err != nil {
		return err
	}
	switch what {
	case "list":
		return netboxList(newLook("netbox list", stdout, stderr), rest)
	case "add", "set":
		fs := flag.NewFlagSet("dcimsum netbox "+what, flag.ContinueOnError)
		fs.SetOutput(stderr)
		return netboxPut(fs, what == "add", rest, stdin, stdout)
	case "preview", "run", "runs", "report":
		l := newLook("netbox "+what, stdout, stderr)
		run := new(int64)
		if what == "report" {
			run = l.Int64("run", 0, "the run with this number; the last one without it")
		}
		c, one, err := netboxOf(l.FlagSet, rest)
		if err != nil {
			return err
		}
		switch what {
		case "preview":
			c.http.Timeout = netboxWait
			return c.previewNetBox(l, one.path()+"/preview", nil)
		case "run":
			return c.runNetBox(l, one)
		case "runs":
			return c.netboxRuns(l, one)
		}
		return c.netboxReport(l, one, *run)
	case "remove":
		fs := flag.NewFlagSet("dcimsum netbox remove", flag.ContinueOnError)
		fs.SetOutput(stderr)
		yes := fs.Bool("yes", false, "do not ask")
		c, one, err := netboxOf(fs, rest)
		if err != nil {
			return err
		}
		if !*yes {
			fmt.Fprintf(stderr, "Stop following the NetBox %s? What came from it stays. [y/N] ", visible(one.Name))
			line, err := bufio.NewReader(stdin).ReadString('\n')
			if line = strings.TrimSpace(line); err != nil && line == "" {
				fmt.Fprintln(stderr)
				return errors.New("nobody answered, so nothing was done (--yes goes on without asking)")
			}
			if !strings.EqualFold(line, "y") && !strings.EqualFold(line, "yes") {
				return errors.New("nothing was done")
			}
		}
		if _, err := c.ask(http.MethodDelete, one.path(), one.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is not followed any more.\n", visible(one.Name))
		return nil
	}
	return fmt.Errorf("netbox has no %q\n\n%s", what, strings.TrimRight(netboxUsage, "\n"))
}

// netboxOf is the server and the one NetBox that a command names.
func netboxOf(fs *flag.FlagSet, args []string) (*apiClient, *netbox, error) {
	names, err := parseFlags(fs, args)
	if err != nil {
		return nil, nil, err
	}
	if len(names) != 1 {
		return nil, nil, fmt.Errorf("%s takes the name of one NetBox (dcimsum netbox list shows them)", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	c, err := loadClient()
	if err != nil {
		return nil, nil, err
	}
	one, err := c.netboxNamed(names[0])
	return c, one, err
}

// netboxList shows the NetBoxes that are followed.
func netboxList(l *look, args []string) error {
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[netbox](c, "/netboxes")
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, n := range list {
		did := ""
		if n.LastRun != nil {
			did = n.LastRun.did()
		}
		rows = append(rows, []string{n.Name, n.URL, n.every(), n.Differences, when(n.RunAt), n.Outcome, did, when(n.NextAt), why(nil, n.Error, n.Detail)})
	}
	if err := l.table([]string{"NETBOX", "ADDRESS", "EVERY", "DIFFERENCES", "LAST RUN", "WENT", "DID", "NEXT", "WRONG"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "NetBox", "NetBoxes")
	return nil
}

// did is what a run did, short.
func (r *netboxRun) did() string {
	if r.Outcome == "failed" {
		return ""
	}
	var out []string
	for _, v := range []struct {
		n    int64
		word string
	}{{r.Created, "created"}, {r.Updated, "updated"}, {r.Kept, "kept"}, {r.Problems, "refused"}, {r.Gone, "gone"}, {r.Removed, "deleted here"}} {
		if v.n > 0 {
			out = append(out, fmt.Sprintf("%d %s", v.n, v.word))
		}
	}
	if len(out) == 0 {
		return "nothing new"
	}
	return strings.Join(out, ", ")
}

// netboxPut adds a NetBox or changes one. Only the flags that are given change anything.
func netboxPut(fs *flag.FlagSet, adding bool, args []string, stdin io.Reader, stdout io.Writer) error {
	name, every := new(string), "24h"
	if !adding {
		name = fs.String("name", "", "another name for it")
	}
	address := fs.String("address", "", "the NetBox's address, as its pages open")
	token := fs.String("token-file", "", "a file with an API token of a user who can read DCIM and IPAM; - is standard input (NETBOX_TOKEN when not given)")
	fs.StringVar(&every, "every", every, "how often it is read, from 1h to 7d, or never, which is when someone asks")
	differences := fs.String("differences", "keep", "keep, netbox or add: keep what was changed here, change it where NetBox has a value, or only add")
	partly := fs.String("partly", "yes", "yes or no: leave out what cannot be taken in and take in the rest")
	missing := fs.String("create-missing", "no", "yes or no: make the sites, rooms, racks and roles things name that do not exist")
	trust := fs.String("trust-addresses", "no", "yes or no: send credentials to the addresses in NetBox without an admin's confirmation of each device")
	ca := fs.String("ca-file", "", "a file with the certificate of the authority that signed the address's; - is standard input, and an empty name takes it away")
	insecure := fs.String("insecure", "no", "yes or no: read a NetBox whose TLS certificate cannot be verified, such as a self-signed one")
	text := fs.String("description", "", "a line about it")
	dry := fs.Bool("dry-run", false, "only say what a run with these settings would do, and store nothing")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fmt.Errorf("%s takes one name", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	if adding && *address == "" {
		return errors.New("give the NetBox's address: --address https://netbox.example.net")
	}
	if *ca == "-" && *token == "-" {
		return errors.New("standard input holds one of the two: give the other as a file")
	}
	hours, wrong := hoursOf(every)
	said := func(flag, v string) bool {
		if v != "yes" && v != "no" {
			wrong = errors.Join(wrong, fmt.Errorf("--%s is yes or no, not %q", flag, v))
		}
		return v == "yes"
	}
	in := netboxIn{Name: names[0], EveryHours: hours, Differences: *differences, Partly: said("partly", *partly),
		CreateMissing: said("create-missing", *missing), TrustAddresses: said("trust-addresses", *trust), InsecureTLS: said("insecure", *insecure)}
	if wrong != nil {
		return wrong
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	path, version := "/netboxes", int64(0)
	set := in
	if !adding {
		was, err := c.netboxNamed(names[0])
		if err != nil {
			return err
		}
		path, version = was.path(), was.Version
		in = was.netboxIn
		in.SendID = was.ID
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "name":
			in.Name = *name
		case "address":
			in.URL = *address
		case "every":
			in.EveryHours = set.EveryHours
		case "differences":
			in.Differences = set.Differences
		case "partly":
			in.Partly = set.Partly
		case "create-missing":
			in.CreateMissing = set.CreateMissing
		case "trust-addresses":
			in.TrustAddresses = set.TrustAddresses
		case "insecure":
			in.InsecureTLS = set.InsecureTLS
		case "description":
			in.Description = *text
		case "ca-file":
			in.CA, err = fileText(*ca, stdin)
			wrong = errors.Join(wrong, err)
		case "token-file":
			s, err := fileText(*token, stdin)
			in.Token, wrong = &s, errors.Join(wrong, err)
		}
	})
	if wrong != nil {
		return wrong
	}
	if s := os.Getenv("NETBOX_TOKEN"); in.Token == nil && adding {
		if s == "" {
			return errors.New("give a NetBox API token with --token-file or in NETBOX_TOKEN; make one in NetBox under the user menu, API Tokens")
		}
		in.Token = &s
	}
	if *dry {
		c.http.Timeout = netboxWait
		l := &look{fs, new(bool), stdout, fs.Output()}
		return c.previewNetBox(l, "/netboxes/preview", struct {
			netboxIn
			ID int64 `json:"id,omitempty"`
		}{in, in.SendID})
	}
	method, did := http.MethodPost, "is followed"
	if !adding {
		method, did = http.MethodPut, "was changed"
	}
	var got netbox
	if _, err := c.ask(method, path, version, in, &got); err != nil {
		return err
	}
	then := ", read when someone asks (dcimsum netbox run)"
	if got.EveryHours > 0 {
		then = ", read every " + got.every()
	}
	fmt.Fprintf(stdout, "%s %s%s.\n", visible(got.Name), did, then)
	return nil
}

// previewNetBox shows what a run would do.
func (c *apiClient) previewNetBox(l *look, path string, body any) error {
	var raw json.RawMessage
	if _, err := c.do(http.MethodPost, path, body, &raw); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var r netboxReport
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	r.print(l.stdout)
	fmt.Fprintln(l.stdout, "A preview: nothing was stored.")
	return nil
}

// runNetBox has the server run a NetBox now, waits for it and shows what it did.
func (c *apiClient) runNetBox(l *look, one *netbox) error {
	var job struct {
		JobID int64 `json:"job_id"`
	}
	if _, err := c.do(http.MethodPost, one.path()+"/run", nil, &job); err != nil {
		return err
	}
	for pause := 200 * time.Millisecond; ; pause = min(pause*2, 2*time.Second) {
		var j struct {
			State string `json:"state"`
			Error string `json:"error"`
		}
		if _, err := c.do(http.MethodGet, "/jobs/"+strconv.FormatInt(job.JobID, 10), nil, &j); err != nil {
			return err
		}
		if j.State != "queued" && j.State != "running" {
			break
		}
		time.Sleep(pause)
	}
	// Not simply the last run: the schedule may have made another by now.
	runs, _, err := listOf[netboxRun](c, one.path()+"/runs")
	if err != nil {
		return err
	}
	at := slices.IndexFunc(runs, func(r netboxRun) bool { return r.JobID != nil && *r.JobID == job.JobID })
	if at < 0 {
		return errors.New("the run was cut off, so nothing was stored")
	}
	return c.netboxReport(l, one, runs[at].ID)
}

// netboxRuns shows the runs of a NetBox.
func (c *apiClient) netboxRuns(l *look, one *netbox) error {
	raw, err := listAll(c, one.path()+"/runs", url.Values{})
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	list, err := readAs[netboxRun](raw)
	if err != nil {
		return err
	}
	var rows [][]string
	for _, r := range list {
		by := r.Actor
		if by == "" {
			by = "(schedule)"
		}
		rows = append(rows, []string{strconv.FormatInt(r.ID, 10), when(r.StartedAt), by, r.Outcome, r.did(), why(nil, r.Error, r.Detail)})
	}
	if err := l.table([]string{"RUN", "WHEN", "BY", "WENT", "DID", "WRONG"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "run", "runs")
	return nil
}

// netboxReport shows what a run did; 0 is the last one. One that stored nothing is a failure.
func (c *apiClient) netboxReport(l *look, one *netbox, run int64) error {
	if run == 0 {
		if one.LastRun == nil {
			return fmt.Errorf("%s has not been read yet", visible(one.Name))
		}
		run = one.LastRun.ID
	}
	var raw json.RawMessage
	if _, err := c.do(http.MethodGet, "/netbox-runs/"+strconv.FormatInt(run, 10), nil, &raw); err != nil {
		return err
	}
	var got struct {
		netboxRun
		NetBoxID int64         `json:"netbox_id"`
		Report   *netboxReport `json:"report"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return err
	}
	if got.NetBoxID != one.ID {
		return fmt.Errorf("run %d is of another NetBox", run)
	}
	if *l.asJSON {
		if err := l.json(raw); err != nil {
			return err
		}
	} else if got.Report != nil {
		got.Report.print(l.stdout)
	}
	switch got.Outcome {
	case "failed":
		return fmt.Errorf("%s could not be read: %s", visible(one.Name), visible(why(nil, got.Error, got.Detail)))
	case "refused":
		return fmt.Errorf("%d %s refused, so nothing was stored", got.Problems, plural(int(got.Problems), "thing"))
	}
	return nil
}

// print writes a report: the numbers of each kind, and then every thing that is not as it was.
func (r *netboxReport) print(w io.Writer) {
	fmt.Fprintf(w, "NetBox %s\n", visible(r.Version))
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\tCREATED\tUPDATED\tUNTOUCHED")
	kinds := make([]string, 0, len(r.Counts))
	for k := range r.Counts {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	for _, k := range kinds {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\n", visible(k), r.Counts[k].Created, r.Counts[k].Updated, r.Counts[k].Untouched)
	}
	tw.Flush()
	// The server names the first thousand of each.
	rest := func(shown, total int) {
		if total > shown {
			fmt.Fprintf(w, "and %d more\n", total-shown)
		}
	}
	for _, v := range r.Changes {
		fmt.Fprintf(w, "%s %s %s", visible(v.Did), visible(v.Entity), visible(v.Key))
		for i, f := range v.Fields {
			sep := ","
			if i == 0 {
				sep = ":"
			}
			fmt.Fprintf(w, "%s %s %s to %s", sep, visible(f.Field), quoted(f.From), quoted(f.To))
		}
		fmt.Fprintln(w)
	}
	rest(len(r.Changes), r.ChangesTotal)
	for _, v := range r.Kept {
		fmt.Fprintf(w, "kept %s %s: %s is %s here and %s in NetBox\n", visible(v.Entity), visible(v.Key), visible(v.Field), quoted(v.Here), quoted(v.There))
	}
	rest(len(r.Kept), r.KeptTotal)
	for _, v := range r.Problems {
		field := ""
		if v.Field != "" {
			field = " " + visible(v.Field) + ":"
		}
		fmt.Fprintf(w, "refused %s %s:%s %s\n", visible(v.Entity), visible(v.Key), field, visible(v.Message))
	}
	rest(len(r.Problems), r.ProblemsTotal)
	for _, v := range r.Gone {
		fmt.Fprintf(w, "gone from NetBox since %s: %s %s\n", when(v.Since), visible(v.Entity), visible(v.Key))
	}
	rest(len(r.Gone), r.GoneTotal)
	for _, v := range r.Removed {
		fmt.Fprintf(w, "deleted here, still in NetBox: %s %s\n", visible(v.Entity), visible(v.Key))
	}
	rest(len(r.Removed), r.RemovedTotal)
	for _, v := range r.Notes {
		fmt.Fprintf(w, "note %s: %s\n", visible(v.Key), visible(v.Message))
	}
	rest(len(r.Notes), r.NotesTotal)
}

// quoted is a value in a report; one that is empty says so.
func quoted(s string) string {
	if s == "" {
		return "(empty)"
	}
	return visible(s)
}
