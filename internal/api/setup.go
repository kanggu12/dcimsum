package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The first run is a few steps, each saved as soon as it is done, so that a setup cut short
// (a closed tab, a restarted server) goes on from where it stopped:
//
//	admin    nobody exists yet; the first admin is made with the setup code
//	install  the installation's name and time zone
//	start    an empty start, or the example data
//	done     set up
//
// The step is kept in meta under setup.step.
const setupStepKey = "setup.step"

// SetupState is where the first run stands.
type SetupState struct {
	Step string `json:"step" enum:"admin,install,start,done"`
	// CodeRequired says that making the first admin needs the setup code the server printed
	// when it started (it is also in the setup-code file in the data folder).
	CodeRequired bool `json:"code_required"`
	// ExampleAvailable says that the example data can be loaded.
	ExampleAvailable bool `json:"example_available"`
}

// step is the current step.
func (s *Server) step(ctx context.Context, q store.Querier) (string, error) {
	n, err := s.store.CountUsers(ctx, q)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "admin", nil
	}
	st, err := s.store.GetMeta(ctx, q, setupStepKey)
	if err != nil && err != store.ErrNotFound {
		return "", err
	}
	// Users made another way (the command line) with no step recorded: set up.
	if st == "" {
		return "done", nil
	}
	return st, nil
}

// loadExample takes the example installation in, the way an import of its file would.
func (s *Server) loadExample(ctx context.Context) error {
	var d importer.Document
	if err := json.Unmarshal(s.cfg.Example, &d); err != nil {
		return fmt.Errorf("the example data: %w", err)
	}
	// Its warranties end and its models stop being supported as long after today as after the
	// day the file was written.
	today, err := s.store.Today(ctx)
	if err != nil {
		return err
	}
	d.MoveDaysTo(today)
	if s.cfg.Machines != nil {
		// Off in the file, as someone who imports it elsewhere has no machines to collect from.
		on := true
		for i := range d.Devices {
			// A PDU is read over SNMP alone, at an address of its own.
			if v := &d.Devices[i]; (v.HostIP != "" && v.Kind != "pdu") || v.SNMPAddress != "" {
				v.CollectEnabled = &on
			}
		}
	}
	// The example's devices are dcimsum's own, with addresses an admin did not type: said so
	// to the store, which then needs no admin to confirm them.
	ctx = store.AsSystem(ctx, "example")
	// Everything the example creates is recorded by id as it is made, in the same write, so
	// that "delete the example" later takes exactly that.
	env := s.importEnv(ctx, "example")
	audit := env.Audit
	env.Audit = func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error {
		if action == "create" {
			if err := s.store.AddExampleItem(ctx, tx, entity, id); err != nil {
				return err
			}
		}
		return audit(tx, entity, action, id, summary, before, after)
	}
	// The version of each, once all is loaded: a thing at another version when the example is
	// taken out was changed by someone since, and is not taken with it.
	env.Finish = func(tx *sql.Tx) error {
		if err := s.exampleClusters(ctx, tx, env.Audit); err != nil {
			return err
		}
		if err := s.exampleChecks(ctx, tx, env.Audit); err != nil {
			return err
		}
		// Before the work orders, whose tickets are in the Jira of one of them.
		if err := s.exampleAlerts(ctx, tx, env.Audit); err != nil {
			return err
		}
		if err := s.exampleWork(ctx, tx, env.Audit); err != nil {
			return err
		}
		if err := s.exampleLeaving(ctx, tx, env.Audit); err != nil {
			return err
		}
		if err := s.exampleLabels(ctx, tx, env.Audit); err != nil {
			return err
		}
		return s.store.SealExampleItems(ctx, tx)
	}
	res, err := s.runImportWith(ctx, env, &d, importer.Options{Mode: "create"}, nil)
	if err != nil {
		return err
	}
	if !res.Applied {
		return fmt.Errorf("the example data was refused: %d problems, the first %+v", len(res.Problems), res.Problems[0])
	}
	return nil
}

// exampleClusters adds the clusters that the example's machines are nodes of. The file of an
// installation has no clusters in it, so they are not in the example's either.
func (s *Server) exampleClusters(ctx context.Context, tx *sql.Tx, note func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error) error {
	if s.cfg.Machines == nil {
		return nil
	}
	login, err := s.store.DeviceIDByName(ctx, store.Seen(tx), "bastion")
	if err != nil && err != store.ErrNotFound {
		return err
	}
	for _, c := range example.Clusters(login) {
		id, err := s.store.CreateCluster(ctx, tx, &c)
		if err != nil {
			return err
		}
		if err := note(tx, "cluster", "create", id, c.Name, nil, c); err != nil {
			return err
		}
	}
	return nil
}

// startMachines has the example's machines say how they are and how they were over the last weeks.
// Setup is done by then: without it the pages fill as the schedule reads the machines, so a
// failure here is told in the log and stops nobody.
func (s *Server) startMachines(ctx context.Context) {
	if s.cfg.Machines == nil {
		return
	}
	var made []model.Cluster
	if s.clusters != nil {
		// Before the machines, whose faults are given the times they would have begun.
		made, _ = s.store.ListClusters(ctx, s.store.Read())
	}
	for _, c := range made {
		if err := s.clusters.ReadNow(ctx, c.ID); err != nil {
			s.log.Error("reading the example's clusters", "error", err)
		}
	}
	devices, _, err := s.store.ListDevices(ctx, s.store.Read(), store.DeviceFilter{NoFields: true})
	if err == nil {
		err = s.cfg.Machines.Load(ctx, s.store, devices, time.Now())
	}
	if err != nil {
		s.log.Error("starting the example's machines", "error", err)
		return
	}
	if err := s.ExampleEnergy(ctx); err != nil {
		s.log.Error("starting the example's energy", "error", err)
	}
	if err := s.ExampleReliability(ctx); err != nil {
		s.log.Error("making up how dependable the example was", "error", err)
	}
	if err := s.ExamplePast(ctx); err != nil {
		s.log.Error("making up the months before the example", "error", err)
	}
	if err := s.ExampleAnalyses(ctx); err != nil {
		s.log.Error("writing down the example's analyses", "error", err)
	}
	// What is wrong with them was told as it happened.
	if s.alerts != nil {
		if err := s.alerts.Rehearse(ctx); err != nil {
			s.log.Error("telling the example's channels", "error", err)
		}
	}
}

func (s *Server) registerSetup(api huma.API) {
	huma.Register(api, op("getSetup", http.MethodGet, "/setup", public, "Where the first run stands", "Setup"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body SetupState }, error) {
			st, err := s.step(ctx, s.store.Read())
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body SetupState }{Body: SetupState{Step: st, CodeRequired: st == "admin", ExampleAvailable: len(s.cfg.Example) > 0}}, nil
		})

	type AdminInput struct {
		Body struct {
			Code        string `json:"code" minLength:"1" maxLength:"200" doc:"The setup code the server printed when it started."`
			Username    string `json:"username" minLength:"1" maxLength:"100" pattern:"^[A-Za-z0-9._@-]+$"`
			DisplayName string `json:"display_name,omitempty" maxLength:"100"`
			Password    string `json:"password" minLength:"1" maxLength:"1024" writeOnly:"true"`
			Locale      string `json:"locale,omitempty" enum:",en,ko"`
		}
	}
	huma.Register(api, op("setupAdmin", http.MethodPost, "/setup/admin", public, "Make the first admin", "Setup"),
		func(ctx context.Context, in *AdminInput) (*SessionOutput, error) {
			ip := request(ctx).IP
			// The code is guessed at like a password, so it is slowed down like one.
			wait, undo := s.limiter.Try("\x00setup", ip)
			if wait > 0 {
				return nil, tooMany(wait)
			}
			s.mu.Lock()
			code := s.setupCode
			s.mu.Unlock()
			// The code may have been typed off a console: case, dashes and look-alikes do not
			// count.
			if code == "" || !auth.SameHash(auth.NormalizeCode(in.Body.Code), auth.NormalizeCode(code)) {
				st, _ := s.step(ctx, s.store.Read())
				if st != "admin" {
					// Nothing was guessed at.
					undo()
					return nil, problem(http.StatusGone, "setup_done", "This installation already has an admin; sign in instead.")
				}
				s.limiter.Fail("\x00setup", ip)
				return nil, fieldProblem("code", "setup_code", "The setup code is wrong. It is printed in the server log and kept in the setup-code file in the data folder.")
			}
			s.limiter.Succeed("\x00setup", ip)
			if err := auth.CheckPassword(in.Body.Password); err != nil {
				return nil, fieldProblem("password", "weak", err.Error())
			}
			hash, err := auth.HashPassword(from(ctx), in.Body.Password)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			var out SessionOutput
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				// Checked inside the write: of two people racing with the code, one wins and the
				// other is told that setup is done.
				if n, err := s.store.CountUsers(ctx, tx); err != nil || n > 0 {
					if err == nil {
						err = problem(http.StatusGone, "setup_done", "This installation already has an admin; sign in instead.")
					}
					return nil, err
				}
				id, err := s.store.CreateUser(ctx, tx, &store.NewUser{Username: in.Body.Username, DisplayName: in.Body.DisplayName,
					PasswordHash: hash, Role: admin, Locale: in.Body.Locale})
				if err != nil {
					return nil, err
				}
				if err := s.store.SetMeta(ctx, tx, setupStepKey, "install"); err != nil {
					return nil, err
				}
				u, err := s.store.GetUser(ctx, store.Seen(tx), id)
				if err != nil {
					return nil, err
				}
				c, csrf, err := s.startSession(ctx, tx, u)
				if err != nil {
					return nil, err
				}
				p, err := s.signedIn(ctx, tx, u, csrf)
				if err != nil {
					return nil, err
				}
				me, err := s.me(ctx, tx, u, p)
				if err != nil {
					return nil, err
				}
				out.SetCookie, out.Body = c, *me
				return &edit{Action: "setup", Entity: "user", ID: id, Summary: u.Username, After: u}, nil
			})
			if err != nil {
				return nil, err
			}
			// The code has done its work; it must not make a second admin later.
			s.mu.Lock()
			s.setupCode = ""
			s.mu.Unlock()
			if s.cfg.SetupCodeUsed != nil {
				s.cfg.SetupCodeUsed()
			}
			s.log.Info("first admin made; setup goes on", "username", in.Body.Username)
			return &out, nil
		})

	type InstallInput struct {
		Body struct {
			Name     string `json:"name" minLength:"1" maxLength:"200"`
			Timezone string `json:"timezone" minLength:"1" maxLength:"64" doc:"An IANA time zone, like Asia/Seoul or UTC."`
		}
	}
	huma.Register(api, op("setupInstall", http.MethodPut, "/setup/install", admin, "Name the installation and set its time zone", "Setup"),
		func(ctx context.Context, in *InstallInput) (*struct{ Body SetupState }, error) {
			name, _ := json.Marshal(in.Body.Name)
			tz, _ := json.Marshal(in.Body.Timezone)
			values := map[string]json.RawMessage{"install.name": name, "install.timezone": tz}
			if err := s.saveSettings(ctx, values, 0); err != nil {
				return nil, err
			}
			_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				st, err := s.step(ctx, tx)
				if err != nil {
					return nil, err
				}
				// Going back to this step later does not undo the steps after it.
				if st == "install" {
					err = s.store.SetMeta(ctx, tx, setupStepKey, "start")
				}
				return &edit{Action: "setup", Entity: "settings", Summary: "install"}, err
			})
			if err != nil {
				return nil, err
			}
			st, _ := s.step(ctx, s.store.Read())
			return &struct{ Body SetupState }{Body: SetupState{Step: st, ExampleAvailable: len(s.cfg.Example) > 0}}, nil
		})

	type FinishInput struct {
		Body struct {
			Start string `json:"start" enum:"empty,example" doc:"Start empty, or with the example data to look around in."`
		}
	}
	finish := op("setupFinish", http.MethodPost, "/setup/finish", admin, "Finish the first run", "Setup")
	finish.Description += " Begun empty, the example can still be asked for while there is no site and no device."
	huma.Register(api, finish,
		func(ctx context.Context, in *FinishInput) (*struct{ Body SetupState }, error) {
			st, err := s.step(ctx, s.store.Read())
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			// Begun empty, and gone back from the first room to look at the example after all.
			back := false
			if st == "done" && in.Body.Start == "example" {
				if back, err = s.store.Bare(ctx, s.store.Read()); err != nil {
					return nil, s.fail(ctx, err)
				}
			}
			if st == "done" && !back {
				return nil, problem(http.StatusGone, "setup_done", "Setup is already finished.")
			}
			if in.Body.Start == "example" {
				if len(s.cfg.Example) == 0 {
					return nil, fieldProblem("start", "invalid", "This build has no example data.")
				}
				// The example data goes in before setup is marked done: if loading fails, the
				// step can be tried again.
				if err := s.loadExample(ctx); err != nil {
					return nil, s.fail(ctx, err)
				}
			}
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				return &edit{Action: "setup", Entity: "settings", Summary: "finish: " + in.Body.Start}, s.store.SetMeta(ctx, tx, setupStepKey, "done")
			})
			if err != nil {
				return nil, err
			}
			if in.Body.Start == "example" {
				s.startMachines(ctx)
			}
			return &struct{ Body SetupState }{Body: SetupState{Step: "done", ExampleAvailable: len(s.cfg.Example) > 0}}, nil
		})
}

// saveSettings checks and stores settings in one write. version is the settings version the
// change was made from; 0 skips the check (setup, which owns these values at that point).
func (s *Server) saveSettings(ctx context.Context, values map[string]json.RawMessage, version int64) error {
	checked := map[string]string{}
	var fields []FieldProblem
	for k, v := range values {
		c, err := settings.Check(k, v)
		if err != nil {
			fields = append(fields, FieldProblem{Field: k, Code: "invalid", Message: err.Error()})
			continue
		}
		checked[k] = c
	}
	if len(fields) > 0 {
		p := problem(http.StatusUnprocessableEntity, "invalid", "Some settings are not right.")
		p.Fields = fields
		return p
	}
	p := principal(ctx)
	by := ""
	if p != nil {
		by = p.Actor()
	}
	_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
		cur, err := s.settingsVersion(ctx, tx)
		if err != nil {
			return nil, err
		}
		if version != 0 && version != cur {
			pr := problem(http.StatusConflict, "version_conflict", "Someone else changed the settings in the meantime. Nothing was saved.")
			pr.Current, _ = s.settingsView(ctx, tx)
			return nil, pr
		}
		before, _ := s.store.GetSettings(ctx, store.Seen(tx))
		for k, err := range settings.CheckTogether(before, checked) {
			fields = append(fields, FieldProblem{Field: k, Code: "limits_crossed", Message: err.Error()})
		}
		if len(fields) > 0 {
			p := problem(http.StatusUnprocessableEntity, "limits_crossed", "A warning limit is over its critical one.")
			p.Fields = fields
			return nil, p
		}
		for k, v := range checked {
			if err := s.store.SetSetting(ctx, tx, k, v, by); err != nil {
				return nil, err
			}
		}
		if err := s.store.SetMeta(ctx, tx, settingsVersionKey, itoa(int(cur+1))); err != nil {
			return nil, err
		}
		after, _ := s.store.GetSettings(ctx, store.Seen(tx))
		return &edit{Action: "update", Entity: "settings", Summary: "settings", Before: before, After: after}, nil
	})
	if err != nil {
		return err
	}
	if err := s.settings.Reload(ctx); err != nil {
		return err
	}
	// An open console may be over with the new ones: all are, once nobody may have any.
	s.consoles.Recheck()
	if _, ok := checked["health.rack_check_days"]; ok {
		// The racks against the new days at once, and not at the next hour.
		if err := s.recheckRacks(ctx); err != nil {
			return err
		}
	}
	for k := range checked {
		if k == "health.rack_check_days" {
			continue
		}
		if strings.HasPrefix(k, "health.") {
			// Against the new limits at once.
			changed, err := s.store.RecheckIssues(ctx)
			if len(changed) > 0 {
				s.events.ChangedAll("device", changed)
				s.events.Changed("issue", 0)
			}
			return err
		}
	}
	return nil
}

// settingsVersionKey counts changes to the settings, for If-Match on them as a whole.
const settingsVersionKey = "settings.version"

// settingsVersion is the current settings version, 1 when nothing was ever saved.
func (s *Server) settingsVersion(ctx context.Context, q store.Querier) (int64, error) {
	v, err := s.store.GetMeta(ctx, q, settingsVersionKey)
	if err == store.ErrNotFound || v == "" {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	var n int64
	json.Unmarshal([]byte(v), &n)
	return max(n, 1), nil
}

// SettingValue is a setting with its value.
type SettingValue struct {
	settings.Setting
	Value     any          `json:"value"`
	IsDefault bool         `json:"is_default"`
	UpdatedAt model.Millis `json:"updated_at,omitempty"`
}

// SettingsView is every setting and the version they are at.
type SettingsView struct {
	Version int64          `json:"version"`
	Items   []SettingValue `json:"items" nullable:"false"`
}

// settingsView lists the settings with their values.
func (s *Server) settingsView(ctx context.Context, q store.Querier) (*SettingsView, error) {
	stored, err := s.store.GetSettings(ctx, q)
	if err != nil {
		return nil, err
	}
	v, err := s.settingsVersion(ctx, q)
	if err != nil {
		return nil, err
	}
	out := &SettingsView{Version: v}
	for _, st := range settings.Catalog {
		item := SettingValue{Setting: st, Value: st.Default, IsDefault: true}
		if raw, ok := stored[st.Key]; ok {
			var val any
			if json.Unmarshal([]byte(raw), &val) == nil {
				if f, ok := val.(float64); ok {
					val = int64(f)
				}
				item.Value, item.IsDefault = val, false
			}
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}
