// Package netboxes follows NetBoxes: it reads each again and again, by itself or when someone asks,
// and takes in what is new there. What a run does with what is here already is in importer/follow.go.
package netboxes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// JobKind is the kind of the job that a run is.
const JobKind = "netbox"

const (
	// readLimit bounds one read of a NetBox, as for one that is read once (api.netboxReadLimit).
	readLimit = 10 * time.Minute
	// lookEvery is how often it is looked at which are due.
	lookEvery = 5 * time.Second
	// triedGap is the least time between two runs that the schedule starts with the same settings.
	triedGap = 5 * time.Minute
	// tellEach is how many things changed are told to open pages one by one; with more they are told to
	// fetch everything again.
	tellEach = 200
)

// ErrRunning is for a run of a NetBox that is being read already.
var ErrRunning = errors.New("a run of this NetBox is under way")

// Options are the parts an engine works with.
type Options struct {
	Store  *store.Store
	Vault  *vault.Vault
	Jobs   *jobs.Manager
	Events *events.Broker
	Log    *slog.Logger
	// Real reads a token that is in a secret store; nil where none is.
	Real func(ctx context.Context, secret string) (string, error)
	// ThisHost lets a NetBox be on this server.
	ThisHost bool
}

// By is who a run is for; nobody for one on the schedule.
type By struct {
	UserID  *int64
	TokenID *int64
	Actor   string
	// RequestID and IP are of the request that asked for it.
	RequestID, IP string
}

// Engine runs the NetBoxes.
type Engine struct {
	o   Options
	now func() time.Time

	mu sync.Mutex
	// running are the NetBoxes with a run under way.
	running map[int64]bool
	// tried is when the schedule last started a run of each, and of which version of its settings.
	tried map[int64]try
	// work holds one thing while a run or a preview is at work: each reads whole lists of a NetBox into
	// memory and then holds the database's only writer.
	work chan struct{}

	wg     sync.WaitGroup
	cancel context.CancelFunc
}

type try struct {
	at      time.Time
	version int64
}

// New makes an engine. Start has it run what is due.
func New(o Options) *Engine {
	return &Engine{o: o, now: time.Now, running: map[int64]bool{}, tried: map[int64]try{}, work: make(chan struct{}, 1)}
}

// Start runs the NetBoxes that are due, until Stop.
func (e *Engine) Start(ctx context.Context) {
	ctx, e.cancel = context.WithCancel(ctx)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		t := time.NewTicker(lookEvery)
		defer t.Stop()
		for {
			if err := e.look(ctx); err != nil && ctx.Err() == nil {
				e.o.Log.Error("looking which NetBoxes to read", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// Stop starts no more runs. Those at work are jobs, which end with the other jobs.
func (e *Engine) Stop() {
	if e.cancel == nil {
		return
	}
	e.cancel()
	e.wg.Wait()
}

// look starts a run of every NetBox that is due.
func (e *Engine) look(ctx context.Context) error {
	list, err := e.o.Store.ListNetBoxes(ctx, e.o.Store.Read())
	if err != nil {
		return err
	}
	now := model.Millis(e.now().UnixMilli())
	for _, n := range list {
		if n.NextAt == nil || *n.NextAt > now {
			continue
		}
		// A run whose end could not be stored, as on a full disk, leaves the NetBox due.
		if last := e.tried[n.ID]; last.version == n.Version && e.now().Sub(last.at) < triedGap {
			continue
		}
		e.tried[n.ID] = try{e.now(), n.Version}
		if _, err := e.Run(ctx, n.ID, By{}); err != nil && !errors.Is(err, ErrRunning) && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return nil
}

// Running is whether a run of a NetBox is under way.
func (e *Engine) Running(id int64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running[id]
}

// Run starts a run of a NetBox as a job, and gives the job.
func (e *Engine) Run(ctx context.Context, id int64, by By) (int64, error) {
	n, err := e.o.Store.GetNetBox(ctx, e.o.Store.Read(), id)
	if err != nil {
		return 0, err
	}
	e.mu.Lock()
	if e.running[id] {
		e.mu.Unlock()
		return 0, ErrRunning
	}
	e.running[id] = true
	e.mu.Unlock()
	done := func() {
		e.mu.Lock()
		delete(e.running, id)
		e.mu.Unlock()
		e.o.Events.Changed("netbox", id)
	}
	// One step: how far a read is nobody knows before its end.
	job, err := e.o.Jobs.Start(ctx, jobs.Spec{Kind: JobKind, UserID: by.UserID, Actor: by.Actor, Total: 1, Params: map[string]any{"netbox_id": id, "name": n.Name}},
		func(ctx context.Context, j *jobs.Job) (any, error) {
			// Also after a panic in it, which the jobs catch.
			defer done()
			return e.job(ctx, j, id, by)
		})
	if err != nil {
		done()
		return 0, err
	}
	e.o.Events.Changed("netbox", id)
	return job, nil
}

// job is the work of one run. A NetBox that cannot be read fails the job, and so does a run that stored
// nothing because something was refused.
func (e *Engine) job(ctx context.Context, j *jobs.Job, id int64, by By) (any, error) {
	if err := e.turn(ctx); err != nil {
		return nil, err
	}
	defer func() { <-e.work }()
	// Read again: it may have been changed while this waited for its turn.
	n, err := e.o.Store.GetNetBox(ctx, e.o.Store.Read(), id)
	if err != nil {
		return nil, err
	}
	run := &model.NetBoxRun{NetBoxID: id, JobID: &j.ID, Actor: by.Actor, StartedAt: model.Millis(e.now().UnixMilli())}
	rep, err := e.read(ctx, n, nil)
	if err == nil {
		err = e.take(ctx, n, rep, run, by)
	}
	if errors.Is(context.Cause(ctx), jobs.ErrCanceled) {
		// Kept as a run that failed, so that the schedule does not start it again at once.
		err = errStopped
	}
	switch {
	case ctx.Err() != nil && !errors.Is(err, errStopped):
		return nil, ctx.Err()
	case errors.Is(err, store.ErrChanged), errors.Is(err, store.ErrNotFound):
		return nil, errors.New("the NetBox was changed while it was read, so nothing was stored")
	case err != nil:
		run.Outcome, run.Error, run.Detail, run.FinishedAt = model.NetBoxFailed, importer.ClassOf(err), err.Error(), model.Millis(e.now().UnixMilli())
		if errors.Is(err, errStopped) {
			run.Error = "stopped"
		}
		// With a context of its own: that of a run someone stopped has ended.
		if werr := e.o.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
			_, err := e.o.Store.EndNetBoxRun(context.WithoutCancel(ctx), tx, n.Version, run, "", false, []byte("{}"))
			return err
		}); werr != nil && !errors.Is(werr, store.ErrChanged) {
			e.o.Log.Error("storing how a run of a NetBox went", "netbox", n.Name, "error", werr)
		}
		return nil, err
	}
	summary := map[string]any{"netbox_id": id, "run_id": run.ID, "name": n.Name, "outcome": run.Outcome, "created": run.Created, "updated": run.Updated, "untouched": run.Untouched,
		"kept": run.Kept, "problems": run.Problems, "gone": run.Gone, "removed": run.Removed}
	j.Step(run.Outcome == model.NetBoxRefused)
	if run.Outcome == model.NetBoxRefused {
		return nil, fmt.Errorf("%d things of the NetBox were refused, so nothing was stored", run.Problems)
	}
	return summary, nil
}

// errStopped is a run that someone stopped.
var errStopped = errors.New("the run was stopped")

// turn waits until no other run or preview is at work.
func (e *Engine) turn(ctx context.Context) error {
	select {
	case e.work <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// NetBoxReport is what a run did or would do.
type NetBoxReport struct {
	Version string                    `json:"netbox_version" doc:"The version NetBox reported."`
	Read    map[string]int            `json:"read" doc:"How many objects of each kind NetBox has: sites, locations, racks, device_roles, device_types, devices, cables, prefixes, ip_addresses."`
	Applied bool                      `json:"applied" doc:"Whether anything was stored; never in a preview."`
	Counts  map[string]*NetBoxCounted `json:"counts" doc:"What happened to the things of each kind."`

	Problems      []importer.Problem `json:"problems" nullable:"false" doc:"What was refused and why, the first 1000. The entity netbox is an object that cannot be carried over, keyed as NetBox has it."`
	ProblemsTotal int                `json:"problems_total"`
	Notes         []importer.Note    `json:"notes" nullable:"false" doc:"What was carried over with a change, such as a half unit counted as a whole one, the first 1000."`
	NotesTotal    int                `json:"notes_total"`
	importer.FollowReport
}

// NetBoxCounted is what happened to the things of one kind.
type NetBoxCounted struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Untouched int `json:"untouched"`
}

// mostNamed is how many problems and notes a report has at most.
const mostNamed = 1000

// taken is one read of a NetBox, on its way in.
type taken struct {
	read *importer.NetBoxRead
	rep  *NetBoxReport
}

// read reads a NetBox. token is nil for the stored one.
func (e *Engine) read(ctx context.Context, n *model.NetBox, token *string) (*taken, error) {
	if token == nil {
		sealed, err := e.o.Store.NetBoxSecret(ctx, e.o.Store.Read(), n.ID)
		if err != nil {
			return nil, err
		}
		open, err := e.o.Vault.OpenNetBox(n.ID, sealed)
		if err != nil || open == "" {
			return nil, &importer.NetBoxError{Field: "token", Class: "not_configured", Msg: "the NetBox has no token that can be opened; give it one again"}
		}
		token = &open
	}
	if e.o.Real != nil {
		real, err := e.o.Real(ctx, *token)
		if err != nil {
			return nil, &importer.NetBoxError{Field: "token", Class: collect.ClassOf(err), Msg: "the token could not be read from its secret store: " + err.Error()}
		}
		token = &real
	}
	rctx, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	read, err := importer.ReadNetBox(rctx, importer.NetBoxSource{URL: n.URL, Token: *token, CA: n.CA, InsecureTLS: n.InsecureTLS, ThisHost: e.o.ThisHost})
	if err != nil {
		if ctx.Err() == nil && rctx.Err() != nil {
			return nil, &importer.NetBoxError{Field: "url", Class: "timeout", Msg: "reading the NetBox took longer than 10 minutes"}
		}
		return nil, err
	}
	return &taken{read: read}, nil
}

// writerOf is who a run writes as where nobody asked for it.
func writerOf(n *model.NetBox) string { return "NetBox " + n.Name }

// errTakenBack takes a write back that was a preview, or that had a problem.
var errTakenBack = errors.New("taken back")

// take puts what was read into the database and stores how it went in run, or works out what would
// happen when run is nil.
func (e *Engine) take(ctx context.Context, n *model.NetBox, t *taken, run *model.NetBoxRun, by By) error {
	st := e.o.Store
	// What NetBox has that cannot come over is a problem like any other; it stops the run unless what
	// can be taken in is to be.
	before := t.read.Problems
	dry := run == nil || len(before) > 0 && !n.Partly
	var res *importer.Result
	var f *importer.Follow
	// Collection sends credentials to the addresses that come in here, and whoever may write to the
	// NetBox chose them. They wait for an admin unless one said that they need not.
	ctx = store.WithWriter(ctx, store.Writer{Name: writerOf(n), Admin: n.TrustAddresses})
	err := st.Write(ctx, func(tx *sql.Tx) error {
		if run != nil {
			// Changed since it was read, with another token or rule for differences.
			if cur, err := st.GetNetBox(ctx, tx, n.ID); err != nil || cur.Version != n.Version {
				return errors.Join(err, store.ErrChanged)
			}
		}
		f = &importer.Follow{Wins: n.Differences == model.NetBoxWins, Moved: n.Moved, Items: map[string]*store.SourceItem{}, Has: t.read.Has, Now: model.Millis(e.now().UnixMilli())}
		if n.ID != 0 {
			var err error
			if f.Items, err = st.NetBoxItems(ctx, tx, n.ID); err != nil {
				return err
			}
		}
		opts := importer.Options{Mode: "update", DryRun: dry, CreateMissing: n.CreateMissing, Partly: n.Partly, Lenient: true, Follow: f}
		if n.Differences == model.NetBoxAdd {
			opts.Mode = "create"
		}
		env := importer.Env{Store: st, Audit: func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error {
			if dry {
				return nil
			}
			return e.audit(ctx, tx, by, n, entity, action, id, n.Name+": "+summary, before, after)
		}}
		var err error
		if res, err = importer.Apply(ctx, env, tx, t.read.Document, opts); err != nil {
			return err
		}
		t.rep = report(t.read, res, f, before)
		if run == nil {
			return errTakenBack
		}
		e.fill(run, t.rep)
		if !res.Applied {
			return errTakenBack
		}
		var changed []*store.SourceItem
		for ref := range f.Changed {
			if it := f.Items[ref]; it != nil {
				changed = append(changed, it)
			}
		}
		if err := st.SaveNetBoxItems(ctx, tx, n.ID, changed, f.Dropped); err != nil {
			return err
		}
		return e.end(ctx, tx, n, run, t.rep, by)
	})
	switch {
	case run == nil && errors.Is(err, errTakenBack):
		// What would be created has no number yet that means anything.
		for i, c := range t.rep.Changes {
			if c.Did == "created" {
				t.rep.Changes[i].ID = 0
			}
		}
		return nil
	case errors.Is(err, errTakenBack):
		// The run itself is kept, with what stopped it.
		return st.Write(ctx, func(tx *sql.Tx) error { return e.end(ctx, tx, n, run, t.rep, by) })
	case err == nil:
		e.tell(t.rep)
	}
	return err
}

// report puts together what a person is told.
func report(read *importer.NetBoxRead, res *importer.Result, f *importer.Follow, before []importer.Problem) *NetBoxReport {
	problems := append(append([]importer.Problem{}, before...), res.Problems...)
	notes := slices.Concat(read.Notes, res.Unfit)
	r := &NetBoxReport{Version: read.Version, Read: read.Counts, Applied: res.Applied, Counts: map[string]*NetBoxCounted{}, ProblemsTotal: len(problems), NotesTotal: len(notes),
		Problems: problems[:min(len(problems), mostNamed)], Notes: notes[:min(len(notes), mostNamed)], FollowReport: f.Report}
	for entity, c := range res.Counts {
		if c.Created+c.Updated+c.Unchanged+c.Skipped > 0 {
			r.Counts[entity] = &NetBoxCounted{Created: c.Created, Updated: c.Updated, Untouched: c.Unchanged + c.Skipped}
		}
	}
	return r
}

// fill writes a run's numbers from its report.
func (e *Engine) fill(run *model.NetBoxRun, r *NetBoxReport) {
	run.Created, run.Updated, run.Untouched = 0, 0, 0
	for _, c := range r.Counts {
		run.Created, run.Updated, run.Untouched = run.Created+int64(c.Created), run.Updated+int64(c.Updated), run.Untouched+int64(c.Untouched)
	}
	run.Kept, run.Problems, run.Gone, run.Removed = int64(r.KeptTotal), int64(r.ProblemsTotal), int64(r.GoneTotal), int64(r.RemovedTotal)
	switch {
	case !r.Applied:
		// Nothing of it was kept.
		run.Outcome, run.Created, run.Updated = model.NetBoxRefused, 0, 0
	case r.ProblemsTotal > 0:
		run.Outcome = model.NetBoxPartly
	default:
		run.Outcome = model.NetBoxDone
	}
}

// end stores a run with its report, and an entry of the audit log when it changed something.
func (e *Engine) end(ctx context.Context, tx *sql.Tx, n *model.NetBox, run *model.NetBoxRun, r *NetBoxReport, by By) error {
	run.FinishedAt = model.Millis(e.now().UnixMilli())
	text, err := json.Marshal(r)
	if err != nil {
		return err
	}
	id, err := e.o.Store.EndNetBoxRun(ctx, tx, n.Version, run, r.Version, r.Applied, text)
	if err != nil {
		return err
	}
	run.ID = id
	if run.Created+run.Updated == 0 {
		return nil
	}
	return e.audit(ctx, tx, by, n, "netbox", "run", n.ID, n.Name, nil, map[string]any{"run_id": id, "job_id": run.JobID, "counts": r.Counts, "kept": run.Kept, "problems": run.Problems, "gone": run.Gone})
}

// audit writes an entry for something a run did: by whoever asked for the run, or by the NetBox itself.
func (e *Engine) audit(ctx context.Context, tx *sql.Tx, by By, n *model.NetBox, entity, action string, id int64, summary string, before, after any) error {
	raw := func(v any) model.RawJSON {
		b, err := json.Marshal(v)
		if v == nil || err != nil {
			return nil
		}
		return b
	}
	actor := by.Actor
	if actor == "" {
		actor = writerOf(n)
	}
	return e.o.Store.AddAudit(ctx, tx, &model.AuditEntry{UserID: by.UserID, TokenID: by.TokenID, Actor: actor, RequestID: by.RequestID, IP: by.IP,
		Action: entity + "." + action, Entity: entity, EntityID: &id, Summary: summary, Before: raw(before), After: raw(after)})
}

// tell has open pages fetch what a run changed.
func (e *Engine) tell(r *NetBoxReport) {
	if r.ChangesTotal > tellEach {
		e.o.Events.Publish(events.Event{Type: "resync"})
		return
	}
	by := map[string][]int64{}
	for _, c := range r.Changes {
		by[c.Entity] = append(by[c.Entity], c.ID)
	}
	for entity, ids := range by {
		e.o.Events.ChangedAll(entity, ids)
	}
	if len(r.Changes) > 0 {
		e.o.Events.Changed("audit", 0)
	}
}

// Preview works out what the next run of a NetBox would do, and stores nothing. token is nil for the
// stored one; n can be one that is not stored at all.
func (e *Engine) Preview(ctx context.Context, n *model.NetBox, token *string) (rep *NetBoxReport, err error) {
	if err := e.turn(ctx); err != nil {
		return nil, err
	}
	defer func() { <-e.work }()
	defer func() {
		// What a NetBox sends is not this program's to trust, and the request would end with no word.
		if r := recover(); r != nil {
			e.o.Log.Error("a preview of a NetBox panicked", "panic", r, "stack", string(debug.Stack()))
			err = errors.New("the preview stopped on an internal fault")
		}
	}()
	t, err := e.read(ctx, n, token)
	if err != nil {
		return nil, err
	}
	if err := e.take(ctx, n, t, nil, By{}); err != nil {
		return nil, err
	}
	return t.rep, nil
}
