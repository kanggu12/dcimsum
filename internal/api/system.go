package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Info is what anyone may know about the installation: enough to draw the sign-in page.
type Info struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// SetupDone is false until the first run is finished; the pages then lead to setup.
	SetupDone bool `json:"setup_done"`
	// Timezone is the zone times are shown in.
	Timezone string `json:"timezone"`
	// PublicURL is the address people open this installation at, when the server was told it.
	PublicURL string `json:"public_url,omitempty"`
	// SignIn are the identity providers the sign-in page has a button for.
	SignIn []SignInWay `json:"sign_in" nullable:"false"`
	// Demo has the pages say what they are, with the way to an installation of one's own.
	Demo bool `json:"demo,omitempty" doc:"The demo, which runs in the browser of whoever looks at it. No server on a network says so."`
}

// Health says whether the server can do its work, for monitoring and for load balancers.
type Health struct {
	Status string `json:"status" enum:"ok,failing,waiting" doc:"waiting is a server that waits for a command to be done with its database, as one that puts a backup back."`
	// Database says whether the database takes writes: "ok", "disk almost full" (under 32 MiB
	// free on its disk), "does not answer" or "does not take writes". A full disk shows here first.
	Database string `json:"database"`
}

func (s *Server) registerSystem(api huma.API) {
	info := op("getInfo", http.MethodGet, "/info", public, "About this installation", "System")
	huma.Register(api, info,
		func(ctx context.Context, _ *struct{}) (*struct{ Body Info }, error) {
			st, err := s.step(ctx, s.store.Read())
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			ways, err := s.signInWays(ctx)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body Info }{Body: Info{SignIn: ways, PublicURL: s.cfg.PublicURL, Name: s.settings.String("install.name"), Version: s.cfg.Version, SetupDone: st == "done",
				Timezone: s.settings.String("install.timezone"), Demo: s.cfg.Demo}}, nil
		})

	huma.Register(api, op("getOverview", http.MethodGet, "/overview", viewer, "Counts for the front page", "System"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body *store.Overview }, error) {
			o, err := s.overviews.same(ctx, s.store, "", 2*time.Second, func(ctx context.Context) (*store.Overview, error) {
				return s.store.GetOverview(ctx, s.store.Read())
			})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body *store.Overview }{Body: o}, nil
		})

	type HealthOutput struct {
		Status int
		Body   Health
	}
	huma.Register(api, op("getHealth", http.MethodGet, "/health", public, "Whether the server works", "System"),
		func(ctx context.Context, _ *struct{}) (*HealthOutput, error) {
			out := &HealthOutput{Status: http.StatusOK, Body: Health{Status: "ok", Database: "ok"}}
			// A write that changes nothing proves the disk takes writes and the database is not
			// locked; a read alone would pass on a full disk.
			if err := s.writable(ctx); errors.Is(err, store.ErrLowSpace) {
				s.log.Warn("health check: the disk of the data folder is almost full", "error", err)
				out.Status, out.Body = http.StatusServiceUnavailable, Health{Status: "failing", Database: "disk almost full"}
			} else if store.Gone(err) {
				s.log.Warn("health check: the database does not answer", "error", err)
				out.Status, out.Body = http.StatusServiceUnavailable, Health{Status: "failing", Database: "does not answer"}
			} else if err != nil {
				s.log.Warn("health check: the database does not take writes", "error", err)
				out.Status, out.Body = http.StatusServiceUnavailable, Health{Status: "failing", Database: "does not take writes"}
			}
			return out, nil
		})

	huma.Register(api, op("listFactCatalog", http.MethodGet, "/facts", viewer, "Everything collection can report, with types and units", "System"),
		func(ctx context.Context, _ *struct{}) (*List[facts.Fact], error) {
			return page(facts.All()), nil
		})

	huma.Register(api, op("getSettings", http.MethodGet, "/settings", viewer, "The installation's settings", "System"),
		func(ctx context.Context, _ *struct{}) (*One[SettingsView], error) {
			v, err := s.settingsView(ctx, s.store.Read())
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[SettingsView]{ETag: etag(v.Version), Body: v}, nil
		})

	type SettingsInput struct {
		IfMatch string `header:"If-Match" doc:"The settings version, as getSettings' ETag. Required."`
		Body    struct {
			Values map[string]json.RawMessage `json:"values" doc:"The settings to change, by key; the others stay."`
		}
	}
	huma.Register(api, op("updateSettings", http.MethodPut, "/settings", admin, "Change settings", "System"),
		func(ctx context.Context, in *SettingsInput) (*One[SettingsView], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			if err := s.saveSettings(ctx, in.Body.Values, version); err != nil {
				return nil, err
			}
			v, err := s.settingsView(ctx, s.store.Read())
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[SettingsView]{ETag: etag(v.Version), Body: v}, nil
		})

	type AuditInput struct {
		Entity   string `query:"entity" maxLength:"50"`
		EntityID int64  `query:"entity_id" minimum:"0"`
		UserID   int64  `query:"user_id" minimum:"0"`
		Q        string `query:"q" maxLength:"200" doc:"Words that must all be found in the name of what was changed, who did it, the address it came from, or the request's id."`
		Action   string `query:"action" maxLength:"60" doc:"What was done: update, create, delete and so on to anything, or with the thing in front, as in device.update."`
		Before   int64  `query:"before" minimum:"0" doc:"Only entries with an id below this, for the next page."`
		// Since and Until bound the time of the entries, so that "what changed last night" is
		// one question, not paging back through a busy day.
		Since time.Time `query:"since" doc:"Only entries at or after this time."`
		Until time.Time `query:"until" doc:"Only entries before this time."`
		Limit int       `query:"limit" minimum:"1" maximum:"1000" default:"200"`
	}
	la := op("listAudit", http.MethodGet, "/audit", operator, "The audit log, newest first", "System")
	// An entry of a large bulk edit is megabytes: a list that carried them all ran a server out of
	// memory. The history of one thing, which a page of that thing shows, keeps them.
	la.Description += " Entries come without before and after (null); getAudit has them. The history of one thing, with entity and entity_id both given, keeps them for each entry of up to 64 KiB."
	la.Description += adminsOnlyAudit
	huma.Register(api, la,
		func(ctx context.Context, in *AuditInput) (*List[model.AuditEntry], error) {
			// The log is for operators, and of somebody who is one of some places it is that of these.
			v, err := s.store.ListAudit(store.Operating(ctx), s.store.Read(), store.AuditFilter{Entity: in.Entity, EntityID: in.EntityID, UserID: in.UserID, Q: in.Q, Action: in.Action, Before: in.Before,
				Since: millisOf(in.Since), Until: millisOf(in.Until), Limit: in.Limit, Hidden: hiddenAudit(ctx)})
			return listOf(s, ctx, v, err)
		})
	ga := op("getAudit", http.MethodGet, "/audit/{id}", operator, "One audit entry, with the thing before and after", "System")
	ga.Description += adminsOnlyAudit
	huma.Register(api, ga,
		func(ctx context.Context, in *IDInput) (*struct{ Body *model.AuditEntry }, error) {
			v, err := s.store.GetAudit(store.Operating(ctx), s.store.Read(), in.ID)
			if err == nil && slices.Contains(hiddenAudit(ctx), v.Entity) {
				// Not found, as an entry that does not exist: a refusal would say there is one.
				err = store.ErrNotFound
			}
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body *model.AuditEntry }{Body: v}, nil
		})

	type JobsInput struct {
		Limit  int   `query:"limit" minimum:"1" maximum:"1000" default:"100"`
		Before int64 `query:"before" minimum:"0" doc:"Only jobs with an id below this, for the next page."`
	}
	huma.Register(api, op("listJobs", http.MethodGet, "/jobs", viewer, "Long-running work, newest first", "System"),
		func(ctx context.Context, in *JobsInput) (*List[model.Job], error) {
			v, err := s.store.ListJobs(ctx, s.store.Read(), in.Before, in.Limit)
			return listOf(s, ctx, v, err)
		})
	huma.Register(api, op("getJob", http.MethodGet, "/jobs/{id}", viewer, "One job", "System"),
		func(ctx context.Context, in *IDInput) (*struct{ Body *model.Job }, error) {
			v, err := s.store.GetJob(ctx, s.store.Read(), in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body *model.Job }{Body: v}, nil
		})
	cj := op("cancelJob", http.MethodPost, "/jobs/{id}/cancel", operator, "Stop a running job", "System")
	cj.DefaultStatus = http.StatusAccepted
	cj.Description += " A job of orders to devices is stopped by those who may give them (the power.role setting)."
	huma.Register(api, cj, func(ctx context.Context, in *IDInput) (*Empty, error) {
		// The cancel itself is audited; the job's end is in the job. The job is stopped only
		// once the entry is committed, so that no job is stopped by someone the audit log does
		// not name: an entry that cannot be written, or a commit that fails, stops nothing. A
		// job that is not running leaves no entry.
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			if !s.jobs.IsRunning(in.ID) {
				return jobs.ErrNotRunning
			}
			// Stopped in the middle, a restart leaves a machine off: that is for those who may
			// turn it off.
			j, err := s.store.GetJob(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return err
			}
			if (j.Kind == collect.PowerJob || j.Kind == collect.PutBackJob) && !s.roleCanPower(principal(ctx).Role) {
				return problem(http.StatusForbidden, "forbidden", "Orders to devices need the "+s.settings.String("power.role")+" role, and so does stopping them.")
			}
			return s.audit(ctx, tx, &edit{Action: "cancel", Entity: "job", ID: in.ID, Summary: "job " + itoa(int(in.ID))})
		})
		if errors.Is(err, jobs.ErrNotRunning) {
			return nil, problem(http.StatusConflict, "not_running", "The job is not running.")
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.audited()
		// A job that ended by itself since the check has nothing left to stop: the entry
		// records the cancel asked for, and the job its own end.
		if err := s.jobs.Cancel(in.ID); err != nil && !errors.Is(err, jobs.ErrNotRunning) {
			return nil, s.fail(ctx, err)
		}
		return nil, nil
	})

	// Events: open pages listen here and fetch again only what changed.
	ev := op("events", http.MethodGet, "/events", viewer, "Changes as they happen, as server-sent events", "System")
	ev.Description += " The stream ends when the sign-in or token it was opened with ends: signed out, revoked, expired or its user disabled."
	ev.Description += " An event of the type ping comes every 25 seconds and says nothing else than that the stream is alive."
	ev.Description += " One person can have " + itoa(maxStreamsEach) + " open (429 over it) and the server " + itoa(maxStreams) + " in all (503)."
	ev.Middlewares = huma.Middlewares{s.openStream}
	sse.Register(api, ev, map[string]any{"message": events.Event{}}, func(ctx context.Context, _ *struct{}, send sse.Sender) {
		p := principal(ctx)
		ch := ctx.Value(eventsKey).(<-chan events.Event)
		// A word every 25 seconds keeps proxies that close quiet connections from closing this one,
		// finds out that a page has gone, and tells the page that the server has not: one that stands
		// still closes nothing.
		tick := time.NewTicker(25 * time.Second)
		defer tick.Stop()
		// The stream is checked again as it goes: it was let in once, and a page left open
		// would otherwise go on hearing of every change after its user was signed out,
		// disabled or had the token revoked.
		recheck := time.NewTicker(s.streamCheck)
		defer recheck.Stop()
		checked := time.Now()
		allowed := func() bool {
			checked = time.Now()
			return s.stillSignedIn(ctx, p)
		}
		// Before the greeting: what changes after it is told against what was there.
		mine, err := s.newWatch(ctx)
		if err != nil {
			// The page asks again by itself.
			return
		}
		if send.Comment("hello") != nil {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if send.Data(events.Event{Type: "ping"}) != nil {
					return
				}
			case <-recheck.C:
				if !allowed() {
					return
				}
			case e, ok := <-ch:
				// A closed channel is the server stopping.
				if !ok {
					return
				}
				// Checked before telling, as well, unless just checked: a busy stream would
				// otherwise read the database for every event. An account or a team that changed is
				// always looked at: the event itself is for admins, and passed over it left a page with
				// the rooms of a moment ago.
				if (e.Entity == "user" || e.Entity == "team" || time.Since(checked) > time.Second) && !allowed() {
					return
				}
				if ok, err := mine.passes(ctx, e); err != nil {
					return
				} else if !ok {
					continue
				}
				if send.Data(e) != nil {
					return
				}
			}
		}
	})
}

// adminsOnlyAudit is what the descriptions of the audit log say about the entries an operator
// does not see.
const adminsOnlyAudit = " Entries about users, tokens, calendar addresses, alert channels and saved views are for admins only."

// hiddenAudit is the entities whose audit entries the request may not read. Who signs in and
// when, the users there are with the tokens and calendar addresses they made, where alerts go and
// what people keep as views are for admins: an operator reads the log of the inventory, and the users
// list itself is closed to them.
func hiddenAudit(ctx context.Context) []string {
	if principal(ctx).Can(admin) {
		return nil
	}
	return []string{"user", "token", "calendar", "alert_channel", "view"}
}

// writable is whether the database takes writes, from a test write at most once a second; the
// callers in between get the answer of the last one. The write is not the caller's: one that hung
// up in the middle of it left its own "canceled" as the answer for everyone, and a server that was
// well was taken out of service.
func (s *Server) writable(ctx context.Context) error {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	if time.Since(s.healthAt) < time.Second {
		return s.healthErr
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	s.healthErr = s.store.Writable(wctx)
	s.healthAt = time.Now()
	return s.healthErr
}
