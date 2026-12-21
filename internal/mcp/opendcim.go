package mcp

import (
	"context"
	"strings"
)

// opendcimTools take things in from the openDCIMs that are stored. One is stored in the web
// interface, on the command line or with api_call, as it takes a key or password.
func opendcimTools() []*tool {
	return []*tool{
		define("list_opendcims", "List the openDCIMs",
			"Lists the openDCIMs that things are taken in from, with their addresses, users, ways of signing in and when each was last taken in.",
			reads, admin, listOpenDCIMs),
		define("preview_opendcim", "Preview an openDCIM import",
			"Reads an openDCIM and says what taking it in would create, change and refuse, and what comes over with a change; nothing is stored.",
			reads|outside, admin, previewOpenDCIM),
		define("import_opendcim", "Import an openDCIM",
			"Reads an openDCIM and takes in its data centers, cabinets, devices and connections, and says what that did.",
			outside, admin, importOpenDCIM),
	}
}

// opendcimRow is a stored openDCIM in an answer.
type opendcimRow struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	URL         string  `json:"url"`
	Auth        string  `json:"auth"`
	User        string  `json:"user"`
	Weights     string  `json:"weights"`
	HasSecret   bool    `json:"has_secret"`
	ImportedAt  *string `json:"imported_at"`
	Description string  `json:"description,omitempty"`
}

func listOpenDCIMs(ctx context.Context, c *call, _ *nothing) (any, error) {
	var page paged[opendcimRow]
	if err := c.get(ctx, "/opendcims", nil, &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items)}, nil
}

// opendcim finds a stored openDCIM by its name or id. With no name it is the only one there is.
func (c *call) opendcim(ctx context.Context, name string) (*opendcimRow, error) {
	var page paged[opendcimRow]
	if err := c.get(ctx, "/opendcims", nil, &page); err != nil {
		return nil, err
	}
	if name == "" && len(page.Items) == 1 {
		return &page.Items[0], nil
	}
	return pick("opendcim", "stored openDCIM", name, page.Items, func(r *opendcimRow) int64 { return r.ID },
		func(r *opendcimRow) bool { return same(r.Name, strings.TrimSpace(name)) }, func(r *opendcimRow) string { return r.Name })
}

// opendcimResult is what an import did or would do. Of each list it has the first hundred, and the
// totals say how many there are.
type opendcimResult struct {
	Read    map[string]int   `json:"read"`
	LeftOut []map[string]any `json:"left_out"`
	Notes   []map[string]any `json:"notes"`
	Result  struct {
		Applied  bool             `json:"applied"`
		Counts   map[string]any   `json:"counts"`
		Problems []map[string]any `json:"problems"`
	} `json:"result"`
}

func (r *opendcimResult) cut() map[string]any {
	out := map[string]any{"read": r.Read, "applied": r.Result.Applied, "counts": r.Result.Counts,
		"problems_total": len(r.Result.Problems), "left_out_total": len(r.LeftOut), "notes_total": len(r.Notes)}
	out["problems"] = r.Result.Problems[:min(len(r.Result.Problems), 100)]
	out["left_out"] = r.LeftOut[:min(len(r.LeftOut), 100)]
	out["notes"] = r.Notes[:min(len(r.Notes), 100)]
	return out
}

type opendcimInput struct {
	OpenDCIM      string `json:"opendcim,omitempty" doc:"The stored openDCIM, by name or id; the only one when there is one."`
	Update        bool   `json:"update,omitempty" doc:"Also change what exists to what openDCIM has; without it, what exists is left alone."`
	CreateMissing bool   `json:"create_missing,omitempty" doc:"Make the sites, rooms, racks and roles that things name but that neither openDCIM nor this installation has."`
	SkipProblems  bool   `json:"skip_problems,omitempty" doc:"Leave out the openDCIM objects that cannot be carried over, and take in the rest. Without it, any such object stops the import."`
}

func previewOpenDCIM(ctx context.Context, c *call, in *opendcimInput) (any, error) {
	return takeOpenDCIM(ctx, c, in, true)
}

func importOpenDCIM(ctx context.Context, c *call, in *opendcimInput) (any, error) {
	return takeOpenDCIM(ctx, c, in, false)
}

func takeOpenDCIM(ctx context.Context, c *call, in *opendcimInput, dry bool) (any, error) {
	o, err := c.opendcim(ctx, in.OpenDCIM)
	if err != nil {
		return nil, err
	}
	mode := "create"
	if in.Update {
		mode = "update"
	}
	body := map[string]any{"mode": mode, "dry_run": dry, "create_missing": in.CreateMissing, "skip_problems": in.SkipProblems}
	var r opendcimResult
	if err := c.post(ctx, byID("/opendcims", o.ID, "/import"), body, &r); err != nil {
		return nil, err
	}
	what := "did"
	if dry {
		what = "would"
	}
	return map[string]any{"opendcim": o.Name, what: r.cut()}, nil
}
