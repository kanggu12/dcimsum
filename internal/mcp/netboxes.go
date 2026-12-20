package mcp

import (
	"context"
	"strings"
)

// netboxTools run the NetBoxes that are followed. One is added in the web interface, on the command
// line or with api_call, as it takes a token.
func netboxTools() []*tool {
	return []*tool{
		define("list_netboxes", "List the NetBoxes that are followed",
			"Lists the NetBoxes that dcimsum reads again and again, with how often, what is done about differences, and how the last run went.",
			reads, admin, listNetBoxes),
		define("preview_netbox", "Preview a NetBox run",
			"Reads a NetBox and says what its next run would create, change, keep and refuse; nothing is stored.",
			reads|outside, admin, previewNetBox),
		define("run_netbox", "Run a NetBox",
			"Reads a NetBox now and takes in what is new there, and says what that did.",
			outside, admin, runNetBox),
	}
}

// netboxRow is a followed NetBox in an answer.
type netboxRow struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	EveryHours  int64      `json:"every_hours"`
	Differences string     `json:"differences"`
	Partly      bool       `json:"partly"`
	Software    string     `json:"software"`
	RunAt       string     `json:"run_at"`
	NextAt      string     `json:"next_at"`
	Outcome     string     `json:"outcome"`
	Error       string     `json:"error"`
	Detail      string     `json:"detail"`
	LastRun     *netboxRun `json:"last_run"`
}

type netboxRun struct {
	ID       int64  `json:"id"`
	JobID    *int64 `json:"job_id"`
	Created  int64  `json:"created"`
	Updated  int64  `json:"updated"`
	Kept     int64  `json:"kept"`
	Problems int64  `json:"problems"`
	Gone     int64  `json:"gone"`
	Removed  int64  `json:"removed"`
}

func listNetBoxes(ctx context.Context, c *call, _ *nothing) (any, error) {
	var page paged[netboxRow]
	if err := c.get(ctx, "/netboxes", nil, &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items)}, nil
}

// netbox finds a followed NetBox by its name or id. With no name it is the only one there is.
func (c *call) netbox(ctx context.Context, name string) (*netboxRow, error) {
	var page paged[netboxRow]
	if err := c.get(ctx, "/netboxes", nil, &page); err != nil {
		return nil, err
	}
	if name == "" && len(page.Items) == 1 {
		return &page.Items[0], nil
	}
	return pick("netbox", "followed NetBox", name, page.Items, func(r *netboxRow) int64 { return r.ID },
		func(r *netboxRow) bool { return same(r.Name, strings.TrimSpace(name)) }, func(r *netboxRow) string { return r.Name })
}

// netboxReport is what a run did or would do. Of each list it has the first hundred, and the totals
// say how many there are.
type netboxReport struct {
	Applied       bool             `json:"applied"`
	Counts        map[string]any   `json:"counts"`
	Changes       []map[string]any `json:"changes"`
	ChangesTotal  int              `json:"changes_total"`
	Kept          []map[string]any `json:"kept"`
	KeptTotal     int              `json:"kept_total"`
	Problems      []map[string]any `json:"problems"`
	ProblemsTotal int              `json:"problems_total"`
	Gone          []map[string]any `json:"gone"`
	GoneTotal     int              `json:"gone_total"`
	Removed       []map[string]any `json:"removed"`
	RemovedTotal  int              `json:"removed_total"`
}

func (r *netboxReport) cut() *netboxReport {
	for _, l := range []*[]map[string]any{&r.Changes, &r.Kept, &r.Problems, &r.Gone, &r.Removed} {
		*l = (*l)[:min(len(*l), 100)]
	}
	return r
}

type netboxInput struct {
	NetBox string `json:"netbox,omitempty" doc:"The followed NetBox, by name or id; the only one when there is one."`
}

func previewNetBox(ctx context.Context, c *call, in *netboxInput) (any, error) {
	n, err := c.netbox(ctx, in.NetBox)
	if err != nil {
		return nil, err
	}
	var r netboxReport
	if err := c.post(ctx, byID("/netboxes", n.ID, "/preview"), nil, &r); err != nil {
		return nil, err
	}
	return map[string]any{"netbox": n.Name, "would": r.cut()}, nil
}

type runNetBoxInput struct {
	NetBox string `json:"netbox,omitempty" doc:"The followed NetBox, by name or id; the only one when there is one."`
	Wait
}

func runNetBox(ctx context.Context, c *call, in *runNetBoxInput) (any, error) {
	n, err := c.netbox(ctx, in.NetBox)
	if err != nil {
		return nil, err
	}
	var started struct {
		JobID int64 `json:"job_id"`
	}
	if err := c.post(ctx, byID("/netboxes", n.ID, "/run"), nil, &started); err != nil {
		return nil, err
	}
	j, err := c.wait(ctx, started.JobID, in.Wait)
	if err != nil {
		return nil, err
	}
	out := struct {
		Job    *job          `json:"job"`
		Report *netboxReport `json:"did,omitempty"`
		Note   string        `json:"note"`
	}{Job: j, Note: still(j)}
	if j.running() {
		return out, nil
	}
	var runs paged[netboxRun]
	if err := c.get(ctx, byID("/netboxes", n.ID, "/runs"), nil, &runs); err != nil {
		return nil, err
	}
	for _, r := range runs.Items {
		if r.JobID == nil || *r.JobID != j.ID {
			continue
		}
		var run struct {
			Report *netboxReport `json:"report"`
		}
		if err := c.get(ctx, byID("/netbox-runs", r.ID), nil, &run); err != nil {
			return nil, err
		}
		if run.Report != nil {
			out.Report = run.Report.cut()
		}
	}
	return out, nil
}
