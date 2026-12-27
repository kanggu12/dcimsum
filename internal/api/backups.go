package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Database is the database that the server keeps its data in.
type Database struct {
	Name    string `json:"name" doc:"SQLite, PostgreSQL, MySQL or MariaDB."`
	Version string `json:"version" doc:"The version of its server; empty for SQLite."`
	// At is the file or the address, without who signs in to it.
	At string `json:"at" doc:"The file on the server, or the address of the database, without the user and the password."`
}

// Backups is the copies of the database there are, and how the daily one goes.
type Backups struct {
	Database Database        `json:"database"`
	Items    []backup.Backup `json:"items" nullable:"false"`
	// Folder is where they are, for the restore, which is done on the server itself.
	Folder string `json:"folder" doc:"The folder on the server that they are in; on the one that leads where there are several."`
	Flags  string `json:"flags" doc:"The flags with which a command on the server, such as dcimsum restore, works on the server's own data; where there are several servers, on the one that has the newest copy."`
	// NextAt is null when the daily backup is off.
	NextAt *model.Millis `json:"next_at" doc:"When the next daily backup is due; null when it is off."`
	// Failed is empty unless the last daily backup could not be made.
	Failed   string        `json:"failed" doc:"Why the last daily backup was not made; empty when it was."`
	FailedAt *model.Millis `json:"failed_at"`
	// Away are the servers that were not heard: what they have is not in the list.
	Away []string `json:"away,omitempty" doc:"The servers that did not answer, or that nothing was heard of for up to an hour: their copies are not in the list."`
}

// errNoBackups is of a server that has nowhere to keep a copy, as the demo.
var errNoBackups = fmt.Errorf("no backups are kept here: %w", errors.ErrUnsupported)

const typeSQLite = "application/vnd.sqlite3"

// registerBackups declares the operations on the copies of the database. They are for admins: a
// copy holds everything, the users' password hashes and the sealed secrets too.
func (s *Server) registerBackups(api huma.API) {
	ls := op("listBackups", http.MethodGet, "/backups", admin, "The copies of the database, newest first", "Backups")
	ls.Description += " Where several servers work on one database each keeps in its own data folder what it made while it led, and the list has those of all of them."
	huma.Register(api, ls,
		func(ctx context.Context, _ *struct{}) (*struct{ Body Backups }, error) {
			ri := request(ctx)
			if s.cfg.Peers == nil || ri.Passed {
				out, err := s.ownBackups()
				if err != nil {
					return nil, s.fail(ctx, err)
				}
				return &struct{ Body Backups }{Body: out}, nil
			}
			all, err := s.cfg.Peers.Servers(ctx)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out, err := s.everyBackup(ctx, ri.raw, all)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body Backups }{Body: out}, nil
		})

	mk := op("createBackup", http.MethodPost, "/backups", admin, "Make a copy of the database now", "Backups")
	mk.Description += " The server goes on working meanwhile. A copy made this way stays until it is deleted; the daily ones are kept up to the number in the settings."
	mk.DefaultStatus = http.StatusCreated
	huma.Register(api, mk, func(ctx context.Context, _ *struct{}) (*struct{ Body backup.Backup }, error) {
		if s.backups == nil {
			return nil, s.fail(ctx, errNoBackups)
		}
		f, err := s.backups.Make(ctx, backup.Kind{})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		// The entry comes after the copy, which takes its time: inside the one write, every other
		// write would wait for it.
		if _, err := s.change(ctx, func(*sql.Tx) (*edit, error) {
			return &edit{Action: "create", Entity: "backup", Summary: f.Name}, nil
		}); err != nil {
			return nil, err
		}
		if s.cfg.Peers != nil {
			if all, err := s.cfg.Peers.Servers(ctx); err == nil {
				f.Server = calledIn(all, this(all))
			}
		}
		return &struct{ Body backup.Backup }{Body: f}, nil
	})

	type NameInput struct {
		Name   string `path:"name" maxLength:"100" doc:"The file's name, from listBackups."`
		Server string `query:"server" maxLength:"255" doc:"The server that has it, from listBackups. Without it: the one that is asked, or else the first that has one of this name."`
	}
	get := fileOp(op("getBackup", http.MethodGet, "/backups/{name}", admin, "Download a copy of the database", "Backups"), typeSQLite)
	get.Description += " The secret key is not in it: the credentials in the copy open only with the server's secret.key."
	huma.Register(api, get, func(ctx context.Context, in *NameInput) (*huma.StreamResponse, error) {
		if s.backups == nil {
			return nil, s.fail(ctx, errNoBackups)
		}
		f, r, err := s.backups.Open(in.Name)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		// Who took a copy of everything away is written down before the first byte goes.
		err = s.store.Write(ctx, func(tx *sql.Tx) error {
			return s.audit(ctx, tx, &edit{Action: "download", Entity: "backup", Summary: f.Name})
		})
		if err != nil {
			r.Close()
			return nil, s.fail(ctx, err)
		}
		s.audited()
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer r.Close()
			hc.SetHeader("Content-Type", typeSQLite)
			hc.SetHeader("Content-Disposition", `attachment; filename="`+f.Name+`"`)
			// With its length, a browser shows how far it is and tells a cut-off file from a whole one.
			hc.SetHeader("Content-Length", strconv.FormatInt(f.Bytes, 10))
			// Said before the first byte: a fault after it cuts the connection, and no answer of an error is put at the end (caught).
			hc.SetStatus(http.StatusOK)
			if _, err := io.Copy(hc.BodyWriter(), r); err != nil && ctx.Err() == nil {
				s.log.Warn("a backup was not sent whole", "file", f.Name, "error", err)
			}
		}}, nil
	})

	huma.Register(api, op("deleteBackup", http.MethodDelete, "/backups/{name}", admin, "Delete a copy of the database", "Backups"),
		func(ctx context.Context, in *NameInput) (*Empty, error) {
			if s.backups == nil {
				return nil, s.fail(ctx, errNoBackups)
			}
			_, err := s.change(ctx, func(*sql.Tx) (*edit, error) {
				// Last in the write: a file that cannot be deleted leaves no entry.
				if err := s.backups.Delete(in.Name); err != nil {
					return nil, err
				}
				return &edit{Action: "delete", Entity: "backup", Summary: in.Name}, nil
			})
			return nil, err
		})
}

// ownBackups are the copies in the data folder of this server.
func (s *Server) ownBackups() (Backups, error) {
	if s.backups == nil {
		return Backups{Items: []backup.Backup{}, Database: Database{Name: s.store.Kind().Name(), At: s.store.Shown()}}, nil
	}
	files, err := s.backups.List()
	if err != nil {
		return Backups{}, err
	}
	out := Backups{Items: files, Folder: s.backups.Folder(), Flags: s.backups.Flags()}
	out.Database = Database{Name: s.store.Kind().Name(), Version: s.store.ServerVersion(), At: s.store.Shown()}
	next, failed, at := s.backups.Status()
	out.NextAt, out.Failed, out.FailedAt = millisOrNil(next), failed, millisOrNil(at)
	return out, nil
}

// everyBackup are the copies of all servers, for whoever sent r. How the daily one goes is what the
// one that leads says.
func (s *Server) everyBackup(ctx context.Context, r *http.Request, all []model.Server) (Backups, error) {
	each, errs := make([]Backups, len(all)), make([]error, len(all))
	var asked sync.WaitGroup
	for i, v := range all {
		if v.Alive && !v.Self {
			asked.Go(func() { errs[i] = s.cfg.Peers.Ask(ctx, r, request(ctx).IP, v, "/backups", &each[i]) })
		}
	}
	out, err := s.ownBackups()
	asked.Wait()
	if err != nil {
		return out, err
	}
	items := out.Items
	// The flags of each server, of which those are given that go with the newest copy.
	flags := map[string]string{calledIn(all, this(all)): out.Flags}
	for i := range items {
		items[i].Server = calledIn(all, this(all))
	}
	for i, v := range all {
		switch {
		case v.Self:
			continue
		case !v.Alive:
			// One that is back under its name is asked as that.
			if !slices.ContainsFunc(all, func(o model.Server) bool { return o.Alive && o.Name == v.Name }) {
				out.Away = append(out.Away, v.Name)
			}
			continue
		case errs[i] != nil:
			s.log.Warn("another server does not say which backups it has", "server", v.Name, "address", v.Address, "error", errs[i])
			out.Away = append(out.Away, calledIn(all, v))
			continue
		case v.Leads:
			out.NextAt, out.Failed, out.FailedAt, out.Folder = each[i].NextAt, each[i].Failed, each[i].FailedAt, each[i].Folder
		}
		flags[calledIn(all, v)] = each[i].Flags
		for _, f := range each[i].Items {
			f.Server = calledIn(all, v)
			items = append(items, f)
		}
	}
	slices.SortStableFunc(items, func(a, b backup.Backup) int { return b.At.Compare(a.At) })
	out.Items = items
	if len(items) > 0 {
		out.Flags = flags[items[0].Server]
	}
	return out, nil
}

// this is the server among all of them that answers.
func this(all []model.Server) model.Server {
	for _, v := range all {
		if v.Self {
			return v
		}
	}
	return model.Server{}
}

// calledIn is what a server is called among all of them: its name, or its address where another has
// the same name, as two on one machine do.
func calledIn(all []model.Server, s model.Server) string {
	for _, v := range all {
		if v.Alive && v.ID != s.ID && v.Name == s.Name {
			return s.Address
		}
	}
	return s.Name
}
