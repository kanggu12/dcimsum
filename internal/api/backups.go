package api

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"strconv"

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
	Folder string `json:"folder" doc:"The folder on the server that they are in."`
	Flags  string `json:"flags" doc:"The flags with which a command on the server, such as dcimsum restore, works on the server's own data."`
	// NextAt is null when the daily backup is off.
	NextAt *model.Millis `json:"next_at" doc:"When the next daily backup is due; null when it is off."`
	// Failed is empty unless the last daily backup could not be made.
	Failed   string        `json:"failed" doc:"Why the last daily backup was not made; empty when it was."`
	FailedAt *model.Millis `json:"failed_at"`
}

const typeSQLite = "application/vnd.sqlite3"

// registerBackups declares the operations on the copies of the database. They are for admins: a
// copy holds everything, the users' password hashes and the sealed secrets too.
func (s *Server) registerBackups(api huma.API) {
	huma.Register(api, op("listBackups", http.MethodGet, "/backups", admin, "The copies of the database, newest first", "Backups"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Backups }, error) {
			files, err := s.backups.List()
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := Backups{Items: files, Folder: s.backups.Folder(), Flags: s.backups.Flags()}
			out.Database = Database{Name: s.store.Kind().Name(), Version: s.store.ServerVersion(), At: s.store.Shown()}
			next, failed, at := s.backups.Status()
			out.NextAt, out.Failed, out.FailedAt = millisOrNil(next), failed, millisOrNil(at)
			return &struct{ Body Backups }{Body: out}, nil
		})

	mk := op("createBackup", http.MethodPost, "/backups", admin, "Make a copy of the database now", "Backups")
	mk.Description += " The server goes on working meanwhile. A copy made this way stays until it is deleted; the daily ones are kept up to the number in the settings."
	mk.DefaultStatus = http.StatusCreated
	huma.Register(api, mk, func(ctx context.Context, _ *struct{}) (*struct{ Body backup.Backup }, error) {
		f, err := s.backups.Make(ctx, false)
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
		return &struct{ Body backup.Backup }{Body: f}, nil
	})

	type NameInput struct {
		Name string `path:"name" maxLength:"100" doc:"The file's name, from listBackups."`
	}
	get := fileOp(op("getBackup", http.MethodGet, "/backups/{name}", admin, "Download a copy of the database", "Backups"), typeSQLite)
	get.Description += " The secret key is not in it: the credentials in the copy open only with the server's secret.key."
	huma.Register(api, get, func(ctx context.Context, in *NameInput) (*huma.StreamResponse, error) {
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
			if _, err := io.Copy(hc.BodyWriter(), r); err != nil && ctx.Err() == nil {
				s.log.Warn("a backup was not sent whole", "file", f.Name, "error", err)
			}
		}}, nil
	})

	huma.Register(api, op("deleteBackup", http.MethodDelete, "/backups/{name}", admin, "Delete a copy of the database", "Backups"),
		func(ctx context.Context, in *NameInput) (*Empty, error) {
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
