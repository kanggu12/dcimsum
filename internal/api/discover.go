package api

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/discover"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// registerDiscover declares the look around the network for machines, and the recording of what
// was found.
//
// Starting a scan takes an admin. A scan connects to addresses nobody has put on record, offers
// the chosen credentials to whatever answers there, and signs in to the jump hosts: an operator
// with a machine of their own in the range could read an admin's password off it, which is what
// the confirmation of a device's addresses (registerReach) keeps from happening. What was found is
// for operators, who may record devices anyway; the devices they make here wait for an admin's
// confirmation, as all of theirs do.
func (s *Server) registerDiscover(api huma.API) {
	gs := op("getScan", http.MethodGet, "/scan", operator, "The last look around the network, and the machines it found", "Devices")
	gs.Description += " There is one scan, which the next one replaces. It is kept as long as the records of runs are. While it runs, what was found so far is here; every change is told on the event stream as a scan event."
	huma.Register(api, gs, func(ctx context.Context, _ *struct{}) (*struct{ Body *discover.Report }, error) {
		r, err := discover.Read(ctx, s.store, s.store.Read())
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body *discover.Report }{Body: r}, nil
	})

	nw := op("listScanNetworks", http.MethodGet, "/scan/networks", admin, "The networks that the server stands in, to begin a scan with", "Devices")
	nw.Description += " They are read from its network interfaces, and nothing is sent anywhere. One of more than 4096 addresses is given as the /24 around the server. A server in a container has none, unless it runs in the network of its host."
	huma.Register(api, nw, func(context.Context, *struct{}) (*List[string], error) {
		if s.cfg.Demo {
			return page([]string{}), nil
		}
		return page(append([]string{}, discover.Nearby()...)), nil
	})

	type ScanStartInput struct {
		Body struct {
			model.ScanInput
			DryRun bool `json:"dry_run" required:"false" doc:"Send nothing anywhere, and say how many addresses this would look at."`
		}
	}
	type ScanStarted struct {
		Body struct {
			Addresses int         `json:"addresses" doc:"How many addresses are looked at; a name counts as one."`
			Scan      *model.Scan `json:"scan" required:"false" doc:"The scan, whose job_id is the job to follow or to cancel; null for a dry run."`
		}
	}
	ss := op("startScan", http.MethodPost, "/scan", admin, "Look for machines on the network", "Devices")
	ss.Description += " Looks for SSH servers and BMCs at the addresses, 4096 at most and 1024 through jump hosts. Without credentials nothing is signed in to. A credential is tried once on each machine, and on no more of them after three refused it before one took it, so that no account is locked. Recorded addresses are not signed in to. One scan runs at a time."
	ss.DefaultStatus = http.StatusAccepted
	huma.Register(api, ss, func(ctx context.Context, in *ScanStartInput) (*ScanStarted, error) {
		if s.scans == nil {
			return nil, problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server, and nothing is looked for either.")
		}
		if s.cfg.Demo {
			// The look around goes on after the answer, which then says nothing of it.
			return nil, NotInDemo()
		}
		plan, err := s.scans.Plan(ctx, in.Body.ScanInput)
		if err != nil {
			return nil, s.scanProblem(ctx, err)
		}
		out := &ScanStarted{}
		out.Body.Addresses = plan.Addresses()
		if in.Body.DryRun {
			return out, nil
		}
		p := principal(ctx)
		out.Body.Scan, err = s.scans.Start(ctx, plan, &p.UserID, p.Actor(), func(write func(tx *sql.Tx) (*model.Scan, error)) error {
			_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				v, err := write(tx)
				if err != nil {
					return nil, err
				}
				// The credentials are in the entry by id and name, never their secrets.
				return &edit{Action: "start", Entity: "scan", ID: v.ID, Summary: discover.Shortened(v.Targets), After: v}, nil
			})
			return err
		})
		if errors.Is(err, discover.ErrRunning) {
			return nil, problem(http.StatusConflict, "scan_running", "A scan is at work. Wait for it, or stop it first.")
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return out, nil
	})

	type ScanAddInput struct {
		Body discover.AddRequest
	}
	type ScanAdded struct {
		Body struct {
			Items       []discover.AddRow `json:"items" nullable:"false" doc:"The items in the order they were sent."`
			Added       int               `json:"added" doc:"How many devices were made."`
			Unconfirmed int               `json:"unconfirmed" doc:"How many of them wait for an admin to confirm their addresses before anything is collected."`
			JobID       *int64            `json:"job_id" required:"false" doc:"The job that collects from them; null when there is none."`
		}
	}
	sa := op("addFound", http.MethodPost, "/scan/add", operator, "Record machines the last scan found as devices", "Devices")
	sa.Description += " Each is recorded by itself: one that cannot be comes back with its problems, and the others are made. The host keys and certificates seen in the scan are trusted for them, where none were trusted before."
	huma.Register(api, sa, func(ctx context.Context, in *ScanAddInput) (*ScanAdded, error) {
		// Which credential a device signs in with is an admin's choice, here as on its page.
		isAdmin := principal(ctx).Role == admin
		rows, err := discover.Prepare(ctx, s.store, s.store.Read(), &in.Body, isAdmin)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := &ScanAdded{}
		out.Body.Items = rows
		if in.Body.DryRun {
			if err := s.tryAdding(ctx, rows); err != nil {
				return nil, s.fail(ctx, err)
			}
			return out, nil
		}
		var made, collectable []int64
		var todo []*discover.AddRow
		for i := range rows {
			if len(rows[i].Problems) == 0 {
				todo = append(todo, &rows[i])
			}
		}
		for part := range slices.Chunk(todo, addedAtOnce) {
			devices, refused, err := s.addFound(ctx, part)
			if err != nil && len(part) > 1 {
				// What undid all of them, such as another program's hold on the database, need not be in the way of each.
				devices, refused, err = s.addFoundApart(ctx, part)
			}
			for i, r := range part {
				why := cmp.Or(refused[r], err)
				if why == nil {
					d := devices[i]
					r.DeviceID = &d.ID
					made = append(made, d.ID)
					if d.ReachUnconfirmed {
						out.Body.Unconfirmed++
					} else {
						collectable = append(collectable, d.ID)
					}
					continue
				}
				// What is wrong with every one of them, such as a role that is gone, is said once,
				// as long as nothing was saved.
				if len(made) == 0 && ofAll(why) {
					return nil, s.fail(ctx, why)
				}
				r.Fail(s.fail(ctx, why).Error(), why)
			}
		}
		out.Body.Added = len(made)
		if len(made) > 0 {
			s.events.ChangedAll("device", made)
			s.audited()
		}
		if in.Body.Collect && len(collectable) > 0 && s.collect != nil {
			p := principal(ctx)
			// The devices are made whatever becomes of this; their pages say when they were read.
			if id, err := s.collect.CollectNow(ctx, collectable, nil, &p.UserID, p.Actor()); err != nil {
				s.log.ErrorContext(ctx, "collecting from devices just recorded did not start", "error", err)
			} else {
				out.Body.JobID = &id
			}
		}
		return out, nil
	})

	type ScanMoveInput struct {
		Body struct {
			DeviceIDs []int64 `json:"device_ids" minItems:"1" maxItems:"4096" nullable:"false" doc:"Devices of the last scan whose state is moved."`
			OtherKeys bool    `json:"other_keys,omitempty" doc:"Also take machines that showed another host key or certificate than the one trusted for their device (trusted in the scan)."`
		}
	}
	sm := op("takeFoundAddresses", http.MethodPost, "/scan/addresses", operator, "Put the addresses machines were found at into their devices", "Devices")
	sm.Description += " All of them or none, so that machines that changed places can do so. An admin's change also trusts the host key or certificate seen there in the place of another machine's."
	huma.Register(api, sm, func(ctx context.Context, in *ScanMoveInput) (*List[model.Device], error) {
		out := &List[model.Device]{}
		ids := uniq(in.Body.DeviceIDs)
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			rep, err := discover.Read(ctx, s.store, tx)
			if err != nil {
				return nil, err
			}
			moves := rep.Moves()
			before := make([]*model.Device, len(ids))
			// Off the record first, all of them: two that changed places have each other's address.
			for i, id := range ids {
				m := moves[id]
				if m == nil {
					return nil, problem(http.StatusConflict, "not_moved", "The last scan does not show a new address for one of these devices. Nothing was changed.")
				}
				if m.Trusted != "" && !in.Body.OtherKeys {
					p := problem(http.StatusConflict, "other_key", "One of these machines showed another host key or certificate than the one trusted for its device. Nothing was changed.")
					p.Blockers = []store.Ref{*m.Device}
					return nil, p
				}
				if before[i], err = s.store.GetDevice(ctx, store.Seen(tx), id); err != nil {
					return nil, err
				}
				if err := rep.Free(ctx, s.store, tx, m); err != nil {
					return nil, err
				}
			}
			was, is := []any{}, []any{}
			for i, id := range ids {
				d, err := rep.Move(ctx, s.store, tx, moves[id], principal(ctx).Role == admin)
				if err != nil {
					return nil, err
				}
				x, y := changedFields(before[i], d)
				was, is = append(was, x), append(is, y)
				out.Body.Items = append(out.Body.Items, *d)
			}
			return &edit{Action: "readdress", Entity: "device", ID: soleDevice(out.Body.Items), Summary: deviceNames(out.Body.Items), Before: was, After: is}, nil
		})
		if err != nil {
			return nil, err
		}
		s.events.ChangedAll("device", ids)
		return out, nil
	})
}

// addedAtOnce is how many found machines are recorded with one write. Others who save something wait for it, and with a
// write for each a hall of 500 took as many and five seconds.
const addedAtOnce = 100

// addFound makes the devices of some rows in one write, each by itself: refused says why one was not made, and the others
// are. The devices are at the places of their rows. An error is of the write as a whole, which made none.
func (s *Server) addFound(ctx context.Context, rows []*discover.AddRow) (devices []*model.Device, refused map[*discover.AddRow]error, err error) {
	err = s.store.Write(ctx, func(tx *sql.Tx) error {
		devices, refused = make([]*model.Device, len(rows)), map[*discover.AddRow]error{}
		// Their faults are looked for together, once all of them are there.
		gathering, recheck := s.store.GatherRechecks(ctx)
		var ids []int64
		var at []int
		for i, r := range rows {
			err := s.store.AllOrNone(ctx, tx, func() (bool, error) {
				id, err := r.Add(gathering, s.store, tx)
				if err != nil {
					refused[r] = err
					return false, nil
				}
				ids, at = append(ids, id), append(at, i)
				return true, nil
			})
			if err != nil {
				// A database that undid the whole write says why with the first error, and then only that there is
				// nothing to go back to.
				return errors.Join(refused[r], err)
			}
		}
		if len(ids) == 0 {
			return errNoneAdded
		}
		if err := recheck(tx); err != nil {
			return err
		}
		list, err := s.store.GetDevices(ctx, store.Seen(tx), ids)
		if err != nil {
			return err
		}
		edits := make([]*edit, len(list))
		for i := range list {
			d := &list[i]
			devices[at[i]] = d
			edits[i] = &edit{Action: "create", Entity: "device", ID: d.ID, Summary: d.Name, After: d}
		}
		return s.audit(ctx, tx, edits...)
	})
	if errors.Is(err, errNoneAdded) {
		err = nil
	}
	return devices, refused, err
}

// addFoundApart is addFound with a write for each row, so that each has what stood in its own way.
func (s *Server) addFoundApart(ctx context.Context, rows []*discover.AddRow) ([]*model.Device, map[*discover.AddRow]error, error) {
	devices, refused := make([]*model.Device, len(rows)), map[*discover.AddRow]error{}
	for i, r := range rows {
		one, no, err := s.addFound(ctx, []*discover.AddRow{r})
		if err = cmp.Or(no[r], err); err != nil {
			refused[r] = err
			continue
		}
		devices[i] = one[0]
	}
	return devices, refused, nil
}

// errNoneAdded ends a write in which every device was refused: there is nothing to keep.
var errNoneAdded = errors.New("none was added")

// tryAdding makes the devices of a request in a write that is then taken back, so that what would
// be refused is said before anything is saved: the preview then cannot differ from what follows.
func (s *Server) tryAdding(ctx context.Context, rows []discover.AddRow) error {
	taken := errors.New("taken back")
	err := s.store.Write(ctx, func(tx *sql.Tx) error {
		// What is wrong with devices that do not stay is not looked for.
		ctx, _ := s.store.GatherRechecks(ctx)
		for i := range rows {
			r := &rows[i]
			if len(r.Problems) > 0 {
				continue
			}
			if err := s.store.Try(ctx, tx, func() error {
				_, err := r.Add(ctx, s.store, tx)
				return err
			}); err != nil {
				var fe *store.FieldError
				if !errors.As(err, &fe) || ofAll(err) {
					return err
				}
				r.Fail(fe.Detail, err)
			}
		}
		return taken
	})
	if errors.Is(err, taken) {
		return nil
	}
	return err
}

// ofAll tells whether an error is about a field that all the devices of a request share.
func ofAll(err error) bool {
	var fe *store.FieldError
	return errors.As(err, &fe) && slices.Contains([]string{"role_id", "kind", "status", "tags"}, strings.SplitN(fe.Field, ".", 2)[0])
}

// scanProblem is the problem for a scan that cannot be started, about the field it is in.
func (s *Server) scanProblem(ctx context.Context, err error) error {
	var fe *discover.FieldError
	if !errors.As(err, &fe) {
		return s.fail(ctx, err)
	}
	var te *discover.TargetError
	if errors.As(err, &te) {
		switch te.Code {
		case "too_many_addresses":
			return fieldProblem(fe.Field, "too_many_addresses", te.Detail)
		case "required":
			return fieldProblem(fe.Field, "required", te.Detail)
		}
		return fieldProblem(fe.Field, "bad_target", te.Detail)
	}
	// A credential or a path that cannot be used: deleted, of the wrong kind, or without a secret.
	var ce *collect.Error
	if errors.As(err, &ce) {
		return fieldProblem(fe.Field, "unusable", ce.Detail)
	}
	return s.fail(ctx, err)
}
