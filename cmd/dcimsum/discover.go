package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

// found is a machine the last scan found, as far as the command line shows it.
type found struct {
	SSH *struct {
		ID      int64  `json:"id"`
		Address string `json:"address"`
		SignIn  string `json:"sign_in"`
	} `json:"ssh"`
	BMC *struct {
		ID      int64  `json:"id"`
		Address string `json:"address"`
		Redfish string `json:"redfish"`
		IPMI    bool   `json:"ipmi"`
		SignIn  string `json:"sign_in"`
	} `json:"bmc"`
	Name         string `json:"name"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Serial       string `json:"serial"`
	State        string `json:"state"`
	Trusted      string `json:"trusted"`
	Device       *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"device"`
	Changes []struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"changes"`
}

// is says what the machine is to the records: new, a device, or a device with other addresses.
func (m found) is() string {
	if m.Device == nil {
		return "new"
	}
	out := m.Device.Name
	if m.State == "moved" {
		for _, c := range m.Changes {
			from := c.From
			if from == "" {
				from = "no address"
			}
			out += ", recorded with " + from
		}
	}
	return out
}

// signedIn says how signing in came out, on either side.
func (m found) signedIn() string {
	var out []string
	add := func(side, state string) {
		word := map[string]string{"ok": "yes", "refused": "refused", "held": "held back", "known": "not tried, recorded",
			"key_changed": "not tried, its key changed", "failed": "failed", "waiting": "waiting"}[state]
		if word != "" {
			out = append(out, side+" "+word)
		}
	}
	if m.SSH != nil {
		add("ssh", m.SSH.SignIn)
	}
	if m.BMC != nil {
		add("bmc", m.BMC.SignIn)
	}
	return strings.Join(out, ", ")
}

// scanReport is the answer of GET /scan.
type scanReport struct {
	Scan *struct {
		JobID      int64    `json:"job_id"`
		State      string   `json:"state"`
		Error      string   `json:"error"`
		Addresses  int64    `json:"addresses"`
		Done       int64    `json:"done"`
		Unresolved []string `json:"unresolved"`
	} `json:"scan"`
	Machines []json.RawMessage `json:"machines"`
	Waiting  int               `json:"waiting"`
}

// running tells whether the scan is still at work.
func (r *scanReport) running() bool { return r.Scan.State == "queued" || r.Scan.State == "running" }

// discoverCmd looks for machines on the network, shows what the last look found, and records it.
func discoverCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("discover", stdout, stderr)
	ssh := l.Bool("ssh", false, "look for SSH servers; without --ssh and --bmc, for both")
	bmc := l.Bool("bmc", false, "look for BMCs, by Redfish and IPMI")
	port := l.Int64("port", 22, "the SSH port")
	var creds []string
	l.Func("credential", "sign in once to what is found, with the credential of this name; give one for SSH, one for BMCs, or both", func(s string) error {
		creds = append(creds, s)
		return nil
	})
	via := l.String("via", "", "go through this access path, by its name or that of its jump host")
	near := l.Bool("networks", false, "print the networks that the server stands in, to begin with")
	last := l.Bool("last", false, "show what the last scan found, without another one")
	add := l.Bool("add", false, "record the new machines as devices, and collect from them")
	fix := l.Bool("fix-addresses", false, "put the new addresses of recorded machines into their devices")
	otherKeys := l.Bool("other-keys", false, "with --fix-addresses: also machines that show another host key or certificate than the trusted one")
	prefix := l.String("prefix", "", "with --add: name the devices by this and a number, not by their hostnames")
	kind := l.String("kind", "server", "with --add: server, switch, storage, pdu, patch_panel, ups, cooling, sensor or other")
	role := l.String("role", "", "with --add: give the devices this role")
	tag := l.String("tag", "", "with --add: give the devices these tags, apart by commas")
	dry := l.Bool("dry-run", false, "say how many addresses would be looked at; or with --last, what --add would make")
	targets, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	switch {
	case *near && (len(targets) > 0 || *last || *add || *fix || *dry):
		return errors.New("--networks only prints networks: it goes with no addresses, and with --json alone")
	case *near:
		c, err := loadClient()
		if err != nil {
			return err
		}
		list, _, err := listOf[string](c, "/scan/networks")
		if err != nil {
			return err
		}
		if *l.asJSON {
			return l.json(list)
		}
		if len(list) == 0 {
			fmt.Fprintln(stdout, "The server knows of no network that it stands in; one in a container does not see its host's.")
		}
		for _, n := range list {
			fmt.Fprintln(stdout, n)
		}
		return nil
	case *last && len(targets) > 0:
		return errors.New("--last shows the scan there was; leave it out to look at " + targets[0])
	case !*last && len(targets) == 0:
		return errors.New("give the addresses to look at, as 192.0.2.0/24, 192.0.2.10-40 or names; --networks for those that the server stands in; or --last for what the last scan found")
	case (*prefix != "" || *role != "" || *tag != "") && !*add:
		return errors.New("--prefix, --role and --tag go with --add")
	case *dry && *fix:
		return errors.New("--dry-run does not go with --fix-addresses: without it, the list shows the addresses that changed")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	// Found before a scan is run for it, which may take minutes.
	var roleID *int64
	if *role != "" {
		id, err := c.roleNamed(*role)
		if err != nil {
			return err
		}
		roleID = &id
	}
	if !*last {
		body := map[string]any{"targets": strings.Join(targets, " "), "ssh": *ssh, "bmc": *bmc, "ssh_port": *port, "dry_run": *dry}
		if err := pickCredentials(c, creds, body); err != nil {
			return err
		}
		if *via != "" {
			id, err := pathNamed(c, *via)
			if err != nil {
				return err
			}
			body["access_path_id"] = id
		}
		var started struct {
			Addresses int64 `json:"addresses"`
			Scan      *struct {
				JobID int64 `json:"job_id"`
			} `json:"scan"`
		}
		if _, err := c.do(http.MethodPost, "/scan", body, &started); err != nil {
			return err
		}
		if *dry {
			fmt.Fprintf(stdout, "%s would be looked at. Nothing was sent.\n", addresses(started.Addresses))
			return nil
		}
		fmt.Fprintf(stderr, "Looking at %s: job %d. Ctrl-C stops it.\n", addresses(started.Addresses), started.Scan.JobID)
		if err := waitForScan(c, stderr); err != nil {
			return err
		}
	}
	r, machines, err := lastScan(c)
	if err != nil {
		return err
	}
	if len(r.Scan.Unresolved) > 0 {
		names := make([]string, len(r.Scan.Unresolved))
		for i, n := range r.Scan.Unresolved {
			names[i] = visible(n)
		}
		fmt.Fprintf(stderr, "No address for %s.\n", strings.Join(names, ", "))
	}
	if *add {
		return addFound(c, machines, *dry, map[string]any{"kind": *kind, "role_id": roleID, "tags": words(*tag), "collect": true, "dry_run": *dry}, *prefix, stdout, stderr)
	}
	if *fix {
		return fixAddresses(c, machines, *otherKeys, stdout)
	}
	if *l.asJSON {
		return l.json(r.Machines)
	}
	rows := make([][]string, len(machines))
	for i, m := range machines {
		row := []string{"", "", "", m.Name, strings.TrimSpace(m.Manufacturer + " " + m.Model), m.Serial, m.is(), m.signedIn()}
		if m.SSH != nil {
			row[0] = m.SSH.Address
		}
		if m.BMC != nil {
			row[1] = m.BMC.Address
			switch {
			case m.BMC.Redfish != "":
				row[2] = "redfish"
			case m.BMC.IPMI:
				row[2] = "ipmi"
			}
		}
		rows[i] = row
	}
	if err := l.table([]string{"HOST", "BMC", "SPEAKS", "NAME", "MODEL", "SERIAL", "DEVICE", "SIGNED IN"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "machine", "machines")
	return r.ended()
}

// ended is an error for a scan that did not come to its end, so that a script can tell.
func (r *scanReport) ended() error {
	switch {
	case r.Scan.State == "failed":
		return fmt.Errorf("the scan failed: %s", visible(r.Scan.Error))
	case r.Scan.State == "canceled" || r.Scan.State == "interrupted":
		return fmt.Errorf("the scan was stopped after %d of %d addresses", r.Scan.Done, r.Scan.Addresses)
	}
	return nil
}

func addresses(n int64) string {
	if n == 1 {
		return "1 address"
	}
	return fmt.Sprintf("%d addresses", n)
}

// words are the words of a list with commas.
func words(s string) []string {
	out := []string{}
	for w := range strings.SplitSeq(s, ",") {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// lastScan reads the scan there is.
func lastScan(c *apiClient) (*scanReport, []found, error) {
	r := &scanReport{}
	if _, err := c.do(http.MethodGet, "/scan", nil, r); err != nil {
		return nil, nil, err
	}
	if r.Scan == nil {
		return nil, nil, errors.New("there was no scan yet")
	}
	machines, err := readAs[found](r.Machines)
	return r, machines, err
}

// waitForScan waits until the scan is over, and says how far it is every few seconds. Ctrl-C
// stops the scan itself: left alone it would go on in the server, with nobody looking.
func waitForScan(c *apiClient, stderr io.Writer) error {
	ctx, done := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer done()
	told := time.Now()
	stopped := false
	// Quick at first, for a handful of addresses, and then no more than once a second.
	for pause := 100 * time.Millisecond; ; pause = min(pause*2, time.Second) {
		r, machines, err := lastScan(c)
		if err != nil {
			return err
		}
		if !r.running() {
			return nil
		}
		if time.Since(told) > 5*time.Second {
			told = time.Now()
			fmt.Fprintf(stderr, "%d of %s, %d found\n", r.Scan.Done, addresses(r.Scan.Addresses), len(machines))
		}
		if stopped {
			time.Sleep(pause)
			continue
		}
		select {
		case <-time.After(pause):
		case <-ctx.Done():
			stopped = true
			if _, err := c.do(http.MethodPost, fmt.Sprintf("/jobs/%d/cancel", r.Scan.JobID), nil, nil); err != nil {
				return err
			}
			// A second Ctrl-C ends this program at once.
			done()
		}
	}
}

// pickCredentials puts the named credentials into a scan's request, each for the side its kind
// is for.
func pickCredentials(c *apiClient, names []string, body map[string]any) error {
	if len(names) == 0 {
		return nil
	}
	list, _, err := listOf[struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Kind string `json:"kind"`
	}](c, "/credentials")
	if err != nil {
		return err
	}
	for _, n := range names {
		at := -1
		for i := range list {
			if strings.EqualFold(list[i].Name, strings.TrimSpace(n)) {
				at = i
			}
		}
		if at < 0 {
			return fmt.Errorf("there is no credential %q (dcimsum credentials lists them)", n)
		}
		field, what := "ssh_credential_id", "SSH"
		switch list[at].Kind {
		case "ssh_password", "ssh_key":
		case "bmc":
			field, what = "bmc_credential_id", "BMCs"
		default:
			return fmt.Errorf("%q signs in to neither SSH servers nor BMCs", n)
		}
		if body[field] != nil {
			return fmt.Errorf("%q is a second credential for %s; a scan takes one", n, what)
		}
		body[field] = list[at].ID
	}
	return nil
}

// pathNamed is an access path by its name, or by the one jump host it goes through.
func pathNamed(c *apiClient, name string) (int64, error) {
	list, _, err := listOf[struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Hops []struct {
			Host string `json:"host"`
		} `json:"hops"`
	}](c, "/access-paths")
	if err != nil {
		return 0, err
	}
	var through []int64
	for _, p := range list {
		if strings.EqualFold(p.Name, strings.TrimSpace(name)) {
			return p.ID, nil
		}
		if len(p.Hops) == 1 && strings.EqualFold(p.Hops[0].Host, strings.TrimSpace(name)) {
			through = append(through, p.ID)
		}
	}
	switch len(through) {
	case 1:
		return through[0], nil
	case 0:
		return 0, fmt.Errorf("no access path is named %q or goes through it alone", name)
	}
	return 0, fmt.Errorf("%d access paths go through %q; give the name of one", len(through), name)
}

// addFound records the new machines, or says what would be recorded.
func addFound(c *apiClient, machines []found, dry bool, body map[string]any, prefix string, stdout, stderr io.Writer) error {
	items := []map[string]any{}
	for _, m := range machines {
		if m.State != "new" {
			continue
		}
		it := map[string]any{}
		if m.SSH != nil {
			it["ssh"] = m.SSH.ID
		}
		if m.BMC != nil {
			it["bmc"] = m.BMC.ID
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		fmt.Fprintln(stdout, "No new machine was found.")
		return nil
	}
	body["items"] = items
	if prefix != "" {
		body["naming"] = map[string]any{"from": "number", "prefix": prefix}
	}
	var out struct {
		Items []struct {
			Name     string `json:"name"`
			Problems []struct {
				Message string `json:"message"`
			} `json:"problems"`
		} `json:"items"`
		Added       int64  `json:"added"`
		Unconfirmed int64  `json:"unconfirmed"`
		JobID       *int64 `json:"job_id"`
	}
	if _, err := c.do(http.MethodPost, "/scan/add", body, &out); err != nil {
		return err
	}
	left := 0
	for _, it := range out.Items {
		if len(it.Problems) > 0 {
			left++
			// One line for each, to be read beside the list.
			fmt.Fprintf(stderr, "%s: %s\n", visible(it.Name), visible(it.Problems[0].Message))
		} else {
			fmt.Fprintln(stdout, visible(it.Name))
		}
	}
	if dry {
		fmt.Fprintf(stderr, "%s would be added. Nothing was saved.\n", count(int64(len(out.Items)-left), "device"))
	} else {
		fmt.Fprintf(stderr, "Added %s.\n", count(out.Added, "device"))
		if out.JobID != nil {
			fmt.Fprintf(stderr, "Collecting from them: job %d.\n", *out.JobID)
		}
		if out.Unconfirmed > 0 {
			fmt.Fprintln(stderr, "Nothing is collected from them until an admin confirms their addresses.")
		}
	}
	if left > 0 {
		return fmt.Errorf("%s left out", count(int64(left), "machine"))
	}
	return nil
}

// fixAddresses puts the addresses machines were found at into their devices.
func fixAddresses(c *apiClient, machines []found, otherKeys bool, stdout io.Writer) error {
	ids, other := []int64{}, 0
	take := func(m found) bool { return m.State == "moved" && m.Device != nil && (m.Trusted == "" || otherKeys) }
	for _, m := range machines {
		if take(m) {
			ids = append(ids, m.Device.ID)
		} else if m.Trusted != "" && m.Device != nil {
			other++
			fmt.Fprintf(stdout, "%s: shows another host key or certificate than the trusted one; --other-keys takes it too\n", visible(m.Device.Name))
		}
	}
	if len(ids) == 0 {
		if other == 0 {
			fmt.Fprintln(stdout, "No recorded machine was found at another address.")
		}
		return nil
	}
	if _, err := c.do(http.MethodPost, "/scan/addresses", map[string]any{"device_ids": ids, "other_keys": otherKeys}, nil); err != nil {
		return err
	}
	for _, m := range machines {
		if !take(m) {
			continue
		}
		for _, ch := range m.Changes {
			fmt.Fprintf(stdout, "%s: %s\n", visible(m.Device.Name), visible(strings.TrimSpace(ch.From+" to "+ch.To)))
		}
	}
	return nil
}
