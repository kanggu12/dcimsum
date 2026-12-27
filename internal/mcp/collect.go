package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

// collectTools read machines, look for new ones and say how that work goes.
func collectTools() []*tool {
	return []*tool{
		define("collect_now", "Collect now",
			"Reads devices now over SSH, from their BMCs or over SNMP, and waits for the end. Says of each that failed why.",
			repeats|outside, operator, collectNow),
		define("get_job", "Get a job",
			"Shows how a job goes (a collection, a scan, a power order), with what failed and, for a power order, how it went on each device. Without a job, lists the last ones.",
			reads, viewer, getJob),
		define("check_connection", "Check the connection",
			"Tries the connections to a device (SSH and the BMC's ports, through the jump hosts) without signing in, and says which answered.",
			repeats|outside, operator, checkConnection),
		define("start_scan", "Start a discovery scan",
			"Looks for machines on the network: SSH servers and BMCs at the addresses given. With a credential it signs in to each once, to learn which machine it is.",
			outside, admin, startScan),
		define("get_scan", "Get the last scan",
			"Shows the last discovery scan and the machines it found: new ones, recorded ones and those that answer at other addresses than recorded.",
			reads, operator, getScan),
		define("add_found", "Add found machines",
			"Records new machines of the last scan as devices.",
			0, operator, addFound),
		define("set_credential", "Set the credential of devices",
			"Chooses the saved credential that devices are signed in to with over SSH, on their BMCs or over SNMP, in place of the one that the rules pick; or, with by_rules, lets the rules pick again. All of them or none.",
			repeats, admin, setCredential),
	}
}

type setCredentialInput struct {
	Devices    []string `json:"devices" minItems:"1" maxItems:"5000" doc:"The devices, by name or id."`
	Way        string   `json:"way" enum:"ssh,bmc,snmp,snmp_write" doc:"What it is for: signing in over SSH, to the BMC, or reading or switching over SNMP."`
	Credential string   `json:"credential,omitempty" doc:"The saved credential, by name or id."`
	ByRules    bool     `json:"by_rules,omitempty" doc:"Instead: none of their own, so that the rules pick."`
}

func setCredential(ctx context.Context, c *call, in *setCredentialInput) (any, error) {
	// None given is a slip as likely as a wish, and would take the credentials of all of them away.
	if (in.Credential != "") == in.ByRules {
		return nil, wrong("credential", "Give one of credential and by_rules.")
	}
	devs, err := c.devices(ctx, "devices", in.Devices)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"purpose": in.Way, "credential_id": 0}
	if in.Credential != "" {
		found, err := c.named(ctx, "credential", "credential", "/credentials", in.Credential)
		if err != nil {
			return nil, err
		}
		body["credential_id"] = found.ID
	}
	ids := make([]int64, len(devs))
	for i, d := range devs {
		ids[i] = d.ID
	}
	body["device_ids"] = ids
	var out struct {
		Changed int `json:"changed"`
	}
	if err := c.post(ctx, "/devices/credentials", body, &out); err != nil {
		return nil, err
	}
	return map[string]any{"devices": len(ids), "changed": out.Changed}, nil
}

type collectInput struct {
	Devices []string `json:"devices,omitempty" maxItems:"5000" doc:"The devices, by name or id."`
	Rack    string   `json:"rack,omitempty" doc:"Instead: all devices of a rack, by name, ROOM/RACK or id."`
	All     bool     `json:"all,omitempty" doc:"Instead: every device the schedule collects from."`
	Sources []string `json:"sources,omitempty" enum:"ssh,bmc,snmp" doc:"Only these ways; each device's own ways when left out."`
	Wait
}

func collectNow(ctx context.Context, c *call, in *collectInput) (any, error) {
	given := 0
	for _, g := range []bool{len(in.Devices) > 0, in.Rack != "", in.All} {
		if g {
			given++
		}
	}
	if given != 1 {
		return nil, wrong("devices", "Give one of devices, rack and all.")
	}
	var devs []device
	var err error
	if len(in.Devices) > 0 {
		if devs, err = c.devices(ctx, "devices", in.Devices); err != nil {
			return nil, err
		}
	} else {
		q := query()
		if in.Rack != "" {
			r, err := c.rack(ctx, "rack", in.Rack)
			if err != nil {
				return nil, err
			}
			q.Set("rack", num(r.ID))
		}
		if devs, err = every[device](ctx, c, "/devices", q, 5000); err != nil {
			return nil, err
		}
		// What the schedule takes: a planned device is not there yet, and one whose collection
		// is off is off for a reason.
		devs = slices.DeleteFunc(devs, func(d device) bool { return !d.Collect || d.Status == "planned" })
		if len(devs) == 0 {
			return nil, wrong("rack", "None of these devices is collected from on the schedule. Named in devices, they are.")
		}
	}
	ids := make([]int64, len(devs))
	for i, d := range devs {
		ids[i] = d.ID
	}
	body := map[string]any{"device_ids": ids}
	if len(in.Sources) > 0 {
		body["sources"] = in.Sources
	}
	var started struct {
		JobID int64 `json:"job_id"`
	}
	if err := c.post(ctx, "/collect", body, &started); err != nil {
		return nil, err
	}
	j, err := c.wait(ctx, started.JobID, in.Wait)
	if err != nil {
		return nil, err
	}
	return c.jobAnswer(ctx, j)
}

// jobAnswer is a job with what failed in it.
func (c *call) jobAnswer(ctx context.Context, j *job) (any, error) {
	out := struct {
		Job     *job           `json:"job"`
		Failed  *pageOfRuns    `json:"failed_runs,omitempty"`
		Actions []actionRow    `json:"devices,omitempty"`
		Steps   []powerStepRow `json:"steps,omitempty"`
		Note    string         `json:"note"`
	}{Job: j, Note: still(j)}
	if j.Failed > 0 || j.Held > 0 {
		var runs paged[run]
		if err := c.get(ctx, byID("/jobs", j.ID, "/runs"), query("failed", "true", "limit", "100"), &runs); err != nil {
			return nil, err
		}
		if len(runs.Items) > 0 {
			out.Failed = &pageOfRuns{runs.Total, runRows(runs.Items)}
		}
	}
	// A job of power has an order for each device; any other has none.
	var acts paged[actionRow]
	if err := c.get(ctx, "/power/actions", query("job_id", num(j.ID), "limit", "500"), &acts); err != nil {
		return nil, err
	}
	out.Actions = acts.Items
	// And what it did besides: the nodes it took out of work and put back (ops.go).
	steps, err := c.jobSteps(ctx, j.ID)
	out.Steps = steps
	if err != nil {
		return nil, err
	}
	return out, nil
}

// pageOfRuns is the first of the failed collections of a job, and how many there are.
type pageOfRuns struct {
	Total int64    `json:"total"`
	Items []runRow `json:"items"`
}

type getJobInput struct {
	Job    int64 `json:"job,omitempty" minimum:"1" doc:"The job's id; the last jobs when left out."`
	Before int64 `json:"before,omitempty" minimum:"1" doc:"For the list: only jobs older than this id."`
	Wait
}

func getJob(ctx context.Context, c *call, in *getJobInput) (any, error) {
	if in.Job == 0 {
		const size = 20
		var page paged[job]
		if err := c.get(ctx, "/jobs", query("limit", num(size), "before", num(in.Before)), &page); err != nil {
			return nil, err
		}
		return &list{total: -1, rows: rows(page.Items), before: func(i int) int64 { return page.Items[i].ID }, more: len(page.Items) == size}, nil
	}
	if in.Seconds == nil {
		// Looking does not wait unless it is asked to.
		in.Seconds = new(int64)
	}
	j, err := c.wait(ctx, in.Job, in.Wait)
	if err != nil {
		return nil, err
	}
	return c.jobAnswer(ctx, j)
}

type checkInput struct {
	Device string `json:"device" doc:"The device, by name or id."`
}

func checkConnection(ctx context.Context, c *call, in *checkInput) (any, error) {
	d, err := c.device(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	var out struct {
		Items json.RawMessage `json:"items"`
	}
	if err := c.post(ctx, byID("/devices", d.ID, "/check"), nil, &out); err != nil {
		return nil, err
	}
	return map[string]any{"device": d.Name, "tried": out.Items}, nil
}

type startScanInput struct {
	Targets       string `json:"targets" minLength:"1" doc:"Networks (192.0.2.0/24), ranges (192.0.2.10-40), addresses and names, apart by spaces or commas."`
	SSH           bool   `json:"ssh,omitempty" doc:"Look for SSH servers. Both are looked for when ssh and bmc are left out."`
	BMC           bool   `json:"bmc,omitempty" doc:"Look for BMCs."`
	SSHPort       int64  `json:"ssh_port,omitempty" minimum:"1" maximum:"65535"`
	SSHCredential string `json:"ssh_credential,omitempty" doc:"The saved credential to sign in to SSH servers with, by name or id."`
	BMCCredential string `json:"bmc_credential,omitempty" doc:"The saved credential to sign in to BMCs with, by name or id."`
	AccessPath    string `json:"access_path,omitempty" doc:"The hosts to go through, by the path's name or id."`
	DryRun        bool   `json:"dry_run,omitempty" doc:"Send nothing, and say how many addresses it would look at."`
	Wait
}

func startScan(ctx context.Context, c *call, in *startScanInput) (any, error) {
	body := map[string]any{"targets": in.Targets}
	for name, v := range map[string]bool{"ssh": in.SSH, "bmc": in.BMC, "dry_run": in.DryRun} {
		if v {
			body[name] = true
		}
	}
	if in.SSHPort > 0 {
		body["ssh_port"] = in.SSHPort
	}
	for _, r := range []struct{ field, what, path, id, name string }{
		{"ssh_credential", "credential", "/credentials", "ssh_credential_id", in.SSHCredential},
		{"bmc_credential", "credential", "/credentials", "bmc_credential_id", in.BMCCredential},
		{"access_path", "access path", "/access-paths", "access_path_id", in.AccessPath},
	} {
		if r.name == "" {
			continue
		}
		found, err := c.named(ctx, r.field, r.what, r.path, r.name)
		if err != nil {
			return nil, err
		}
		body[r.id] = found.ID
	}
	var started struct {
		Addresses int64 `json:"addresses"`
		Scan      *struct {
			JobID int64 `json:"job_id"`
		} `json:"scan"`
	}
	if err := c.post(ctx, "/scan", body, &started); err != nil {
		return nil, err
	}
	if started.Scan == nil {
		return map[string]any{"dry_run": true, "addresses": started.Addresses}, nil
	}
	j, err := c.wait(ctx, started.Scan.JobID, in.Wait)
	if err != nil {
		return nil, err
	}
	out, err := scanAnswer(ctx, c, "", &Pages{})
	if err != nil {
		return nil, err
	}
	if note := still(j); note != "" {
		out.head = append(out.head, "running", note)
	}
	return out, nil
}

type getScanInput struct {
	State string `json:"state,omitempty" enum:"new,recorded,moved" doc:"Only machines that no device is, that one is, or that answer at other addresses than recorded."`
	Pages
}

func getScan(ctx context.Context, c *call, in *getScanInput) (any, error) {
	return scanAnswer(ctx, c, in.State, &in.Pages)
}

// find is one address a scan found something at.
type find struct {
	ID           int64  `json:"id"`
	Address      string `json:"address"`
	Port         int64  `json:"port"`
	SignIn       string `json:"sign_in"`
	SignInDetail string `json:"sign_in_detail"`
	OS           string `json:"os"`
	Banner       string `json:"banner"`
}

// machine is one machine a scan found: its operating system, its BMC or both.
type machine struct {
	State        string `json:"state"`
	Name         string `json:"name"`
	Hostname     string `json:"hostname"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Serial       string `json:"serial"`
	SSH          *find  `json:"ssh"`
	BMC          *find  `json:"bmc"`
	Device       *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"device"`
	Changes json.RawMessage `json:"changes"`
}

// scanReport is what the API says of the last scan.
type scanReport struct {
	Scan     json.RawMessage `json:"scan"`
	Waiting  int64           `json:"waiting"`
	Machines []machine       `json:"machines"`
}

func scanAnswer(ctx context.Context, c *call, state string, p *Pages) (*list, error) {
	var r scanReport
	if err := c.get(ctx, "/scan", nil, &r); err != nil {
		return nil, err
	}
	all := slices.DeleteFunc(r.Machines, func(m machine) bool { return state != "" && m.State != state })
	// The new ones first: those are what a scan is looked at for.
	slices.SortStableFunc(all, func(a, b machine) int {
		rank := func(s string) int { return slices.Index([]string{"new", "moved", "recorded"}, s) }
		return cmp.Compare(rank(a.State), rank(b.State))
	})
	return &list{head: []any{"scan", r.Scan, "waiting", r.Waiting}, total: int64(len(all)), rows: rows(cutTo(p, all)), offset: p.Offset, narrow: "limit and state"}, nil
}

type addFoundInput struct {
	Items []struct {
		SSH  int64  `json:"ssh,omitempty" minimum:"1" doc:"The id of the ssh find of the machine in get_scan."`
		BMC  int64  `json:"bmc,omitempty" minimum:"1" doc:"The id of its bmc find."`
		Name string `json:"name,omitempty" doc:"What to call it."`
	} `json:"items,omitempty" maxItems:"1000"`
	AllNew  bool     `json:"all_new,omitempty" doc:"Instead of items: every machine that no device is."`
	Prefix  string   `json:"name_prefix,omitempty" doc:"Names those without a name by this and a number, instead of by their hostname."`
	Digits  int64    `json:"name_digits,omitempty" minimum:"1" maximum:"9" doc:"With name_prefix: how many digits the number has."`
	Kind    string   `json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other" default:"server"`
	Status  string   `json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed" default:"active"`
	Role    string   `json:"role,omitempty" doc:"Role, by name or id."`
	Tags    []string `json:"tags,omitempty"`
	Collect bool     `json:"collect,omitempty" doc:"Collect from them at once."`
	DryRun  bool     `json:"dry_run,omitempty" doc:"Change nothing, and say what would become of each."`
}

func addFound(ctx context.Context, c *call, in *addFoundInput) (any, error) {
	if (len(in.Items) > 0) == in.AllNew {
		return nil, wrong("items", "Give items, or all_new.")
	}
	items := []map[string]any{}
	add := func(ssh, bmc int64, name string) {
		it := map[string]any{}
		if ssh > 0 {
			it["ssh"] = ssh
		}
		if bmc > 0 {
			it["bmc"] = bmc
		}
		if name != "" {
			it["name"] = name
		}
		items = append(items, it)
	}
	for i, it := range in.Items {
		if it.SSH == 0 && it.BMC == 0 {
			return nil, wrong("items["+strconv.Itoa(i)+"]", "Give the id of its ssh find, of its bmc find or of both.")
		}
		add(it.SSH, it.BMC, it.Name)
	}
	if in.AllNew {
		var r scanReport
		if err := c.get(ctx, "/scan", nil, &r); err != nil {
			return nil, err
		}
		for _, m := range r.Machines {
			if m.State != "new" {
				continue
			}
			var ssh, bmc int64
			if m.SSH != nil {
				ssh = m.SSH.ID
			}
			if m.BMC != nil {
				bmc = m.BMC.ID
			}
			add(ssh, bmc, "")
		}
		if len(items) == 0 {
			return nil, wrong("all_new", "The last scan has no new machine.")
		}
	}
	body := map[string]any{"items": items, "collect": in.Collect, "dry_run": in.DryRun}
	if in.Prefix != "" {
		naming := map[string]any{"from": "number", "prefix": in.Prefix}
		if in.Digits > 0 {
			naming["digits"] = in.Digits
		}
		body["naming"] = naming
	}
	for name, v := range map[string]string{"kind": in.Kind, "status": in.Status} {
		if v != "" {
			body[name] = v
		}
	}
	if len(in.Tags) > 0 {
		body["tags"] = in.Tags
	}
	if strings.TrimSpace(in.Role) != "" {
		r, err := c.role(ctx, "role", in.Role)
		if err != nil {
			return nil, err
		}
		body["role_id"] = r.ID
	}
	var out struct {
		Added       int64             `json:"added"`
		Unconfirmed int64             `json:"unconfirmed"`
		JobID       *int64            `json:"job_id"`
		Items       []json.RawMessage `json:"items"`
	}
	if err := c.post(ctx, "/scan/add", body, &out); err != nil {
		return nil, err
	}
	return &list{head: []any{"dry_run", in.DryRun, "added", out.Added, "unconfirmed", out.Unconfirmed, "job", out.JobID}, total: -1, rows: rows(out.Items)}, nil
}

// Wait is how long a tool waits for the work it started. The tools embed it, and the schema is made
// of exported fields alone.
type Wait struct {
	Seconds *int64 `json:"wait_seconds,omitempty" minimum:"0" maximum:"50" default:"20" doc:"How long to wait for it to end, in seconds. Work that takes longer goes on; get_job says how it went."`
}

// job is a piece of work that runs on its own.
type job struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	// Order and Device are what a power order was, and of which device when it was for one alone.
	Order      string `json:"order,omitempty"`
	Device     string `json:"device,omitempty"`
	State      string `json:"state"`
	Total      int64  `json:"total"`
	Done       int64  `json:"done"`
	Failed     int64  `json:"failed"`
	Held       int64  `json:"held"`
	Actor      string `json:"actor"`
	CreatedAt  string `json:"created_at"`
	FinishedAt string `json:"finished_at"`
	Summary    any    `json:"summary"`
}

// UnmarshalJSON reads a job of the API. Of its params only the order is kept: the ids of a job for
// thousands of devices would be the whole answer.
func (j *job) UnmarshalJSON(b []byte) error {
	type plain job
	if err := json.Unmarshal(b, (*plain)(j)); err != nil {
		return err
	}
	var p struct {
		Params struct {
			Action string `json:"action"`
		} `json:"params"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	j.Order = p.Params.Action
	return nil
}

// running tells whether a job is still to end.
func (j *job) running() bool { return j.State == "queued" || j.State == "running" }

// wait reads a job until it has ended or the time is up, and gives it as it is then.
func (c *call) wait(ctx context.Context, id int64, w Wait) (*job, error) {
	seconds := int64(20)
	if w.Seconds != nil {
		seconds = *w.Seconds
	}
	end := time.Now().Add(time.Duration(seconds) * time.Second)
	// Most jobs on one device take a second or two: asked often at first and less later.
	pause := 200 * time.Millisecond
	for {
		var j job
		if err := c.get(ctx, byID("/jobs", id), nil, &j); err != nil {
			return nil, err
		}
		left := time.Until(end)
		if !j.running() || left <= 0 {
			return &j, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(min(pause, left)):
		}
		pause = min(pause*3/2, 2*time.Second)
	}
}

// still is the note about a job that has not ended.
func still(j *job) string {
	if !j.running() {
		return ""
	}
	return "It still runs: get_job with job " + strconv.FormatInt(j.ID, 10) + " says how it went."
}
