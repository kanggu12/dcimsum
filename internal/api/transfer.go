package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/plandraw"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// The largest files the server takes in. A dcimsum file of ten thousand devices is around
// 10 MB; a spreadsheet goes in base64, a third larger than the file.
const (
	maxImportBytes = 32 << 20
	maxTableBytes  = 16 << 20
)

// importWait is how long an import waits for the one before it.
const importWait = 20 * time.Second

// oneImport has imports wait for each other before their body is read: JSON of 30 MB can take
// thirty times that in memory until it is known to be wrong, and each holds the database's only
// writer as long as it works.
func (s *Server) oneImport(ctx huma.Context, next func(huma.Context)) {
	t := time.NewTimer(importWait)
	defer t.Stop()
	select {
	case s.importing <- struct{}{}:
		defer func() { <-s.importing }()
		next(ctx)
	case <-ctx.Context().Done():
	case <-t.C:
		p := problem(http.StatusServiceUnavailable, "busy", "Another import is at work; try again when it is done.")
		p.retryAfter = int(importWait / time.Second)
		writeProblem(s.api, ctx, p)
	}
}

// errNotApplied rolls an import back: it had problems, or it was a dry run.
var errNotApplied = errors.New("not applied")

// ImportOptions are how a file is taken in, in the query.
type ImportOptions struct {
	Mode          string `query:"mode" enum:"create,update" default:"create" doc:"create adds what is new and leaves what exists alone; update also changes what exists to what the file says."`
	DryRun        bool   `query:"dry_run" doc:"Work it all out and store nothing: the answer says what would happen."`
	CreateMissing bool   `query:"create_missing" doc:"Make the sites, rooms, racks and roles that things name but that neither the file nor this installation has."`
}

func (o ImportOptions) options() importer.Options {
	return importer.Options{Mode: o.Mode, DryRun: o.DryRun, CreateMissing: o.CreateMissing}
}

// TableInput is a spreadsheet of devices.
type TableInput struct {
	Body struct {
		Filename string `json:"filename" maxLength:"255" doc:"The file's name; its ending tells an old .xls apart."`
		File     []byte `json:"file" doc:"The file, CSV or XLSX."`
		Sheet    string `json:"sheet,omitempty" doc:"The sheet of a workbook to read; the first when left out."`
		// Mapping, when given, is what each field is filled from; without it the answer only
		// shows the sheet and the guess, and nothing is imported.
		Mapping importer.Mapping `json:"mapping,omitempty" doc:"For each device field, the index of the column that fills it. Leave it out to see the sheet and the guessed mapping first."`
		importer.Place
		NewRoomSite   string `json:"new_room_site,omitempty" doc:"With create_missing: the site of the rooms to make for rows that name a room and no site. It has to be there. Needed when there are several sites."`
		Mode          string `json:"mode,omitempty" enum:"create,update" default:"create"`
		DryRun        bool   `json:"dry_run,omitempty"`
		CreateMissing bool   `json:"create_missing,omitempty"`
		SkipProblems  bool   `json:"skip_problems,omitempty" doc:"Leave out the rows that cannot be taken in, and take in the rest. Without it, any such row stops the import."`
	}
}

// TablePreview is the sheet as read, a few rows of it, and how its columns would be mapped.
type TablePreview struct {
	Sheets   []string   `json:"sheets,omitempty" nullable:"false"`
	Sheet    string     `json:"sheet,omitempty"`
	Columns  []string   `json:"columns" nullable:"false"`
	Rows     [][]string `json:"rows" nullable:"false" doc:"The first rows, to check the mapping against."`
	RowCount int        `json:"row_count" doc:"How many rows the sheet has under its names, blank rows included."`
	FirstRow int        `json:"first_row" doc:"The row number the spreadsheet shows on the first row."`
	// Fields are the device fields a column can fill; Guess is the mapping made from the
	// column names.
	Fields []string         `json:"fields" nullable:"false" doc:"The fields of a device that a column can fill; field. and the key is a custom one."`
	Guess  importer.Mapping `json:"guess"`
}

// TableResult is the preview, and with a mapping what the import did.
type TableResult struct {
	Preview TablePreview `json:"preview"`
	// Unused are the columns that nothing is read from, with the mapping given or else the guess.
	Unused []int            `json:"unused" nullable:"false" doc:"The columns, by their index, that fill no field with the mapping given, or with the guess when none is: what is in them is not taken in."`
	Result *importer.Result `json:"result,omitempty"`
	// LeftOut are the rows that were left out, as skip_problems says.
	LeftOut []importer.Problem `json:"left_out" nullable:"false" doc:"With skip_problems, what is wrong with the rows left out. Without it that is among result.problems, and stops the import."`
}

// previewRows is how many rows a preview shows, and previewCell how many characters of each
// cell and column name: a preview is to check the mapping by, and a sheet of long cells made an
// answer of 268 MB.
const (
	previewRows = 20
	previewCell = 200
)

func (s *Server) registerTransfer(api huma.API) {
	type ExportOutput struct {
		ContentDisposition string `header:"Content-Disposition"`
		Body               *importer.Document
	}
	type ExportInput struct {
		RoomID   int64 `query:"room_id" minimum:"1" doc:"Only this room: its plan, its racks with their devices, the roles of those and the cables between them. Credentials, access paths and networks are left out."`
		Pictures bool  `query:"pictures" default:"true" doc:"Whether the pictures under the plans go into the file. They are most of its size; a file larger than 64 MiB is not taken in again."`
	}
	huma.Register(api, op("exportInventory", http.MethodGet, "/export", operator,
		"Write the inventory, or one room of it, as a dcimsum file, by name, without secrets", "Transfer"),
		func(ctx context.Context, in *ExportInput) (*ExportOutput, error) {
			// One read, so that the file is the inventory at one moment: a device saved halfway
			// through is in it whole or not at all.
			tx, err := s.store.Read().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			defer tx.Rollback()
			now := time.Now()
			d, err := importer.Export(ctx, s.store, tx, now, importer.ExportOptions{Pictures: in.Pictures, RoomID: in.RoomID})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			name := "dcimsum"
			if in.RoomID != 0 {
				name += "-" + plandraw.FileName(d.Rooms[0].Name)
			}
			return &ExportOutput{
				ContentDisposition: "attachment; filename*=UTF-8''" + url.PathEscape(name+"-"+now.UTC().Format("2006-01-02")+".json"),
				Body:               d,
			}, nil
		})

	s.registerDeviceFiles(api)

	type ImportInput struct {
		ImportOptions
		Body importer.Document
	}
	imp := op("importInventory", http.MethodPost, "/import", admin,
		"Take in a dcimsum file: all of it or, on any problem, none of it", "Transfer")
	takesUpTo(&imp, maxImportBytes)
	imp.Middlewares = huma.Middlewares{s.oneImport}
	imp.Description += " Things are matched by name. Every problem is listed at once, and with any problem nothing is stored."
	huma.Register(api, imp, func(ctx context.Context, in *ImportInput) (*struct{ Body *importer.Result }, error) {
		if err := importer.CheckFormat(&in.Body); err != nil {
			return nil, fieldProblem("format", "invalid", "This is not a dcimsum file of a version this server reads (format dcimsum, version 1).")
		}
		res, err := s.runImport(ctx, &in.Body, in.options(), nil)
		if err != nil {
			return nil, err
		}
		return &struct{ Body *importer.Result }{Body: res}, nil
	})

	// The example a first run can start with, and taking it out again. Reading says what taking
	// it out would delete; nothing when it is not there.
	huma.Register(api, op("getExample", http.MethodGet, "/example", admin,
		"What removing the example installation would delete", "Transfer"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body *importer.Result }, error) {
			if len(s.cfg.Example) == 0 {
				return nil, problem(http.StatusNotFound, "not_found", "This build has no example data.")
			}
			res, err := s.runRemove(ctx, true)
			if err != nil {
				return nil, err
			}
			return &struct{ Body *importer.Result }{Body: res}, nil
		})
	huma.Register(api, op("removeExample", http.MethodPost, "/example/remove", admin,
		"Delete the example installation: all of it or, when something of your own is in the way, none of it", "Transfer"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body *importer.Result }, error) {
			if len(s.cfg.Example) == 0 {
				return nil, problem(http.StatusNotFound, "not_found", "This build has no example data.")
			}
			res, err := s.runRemove(ctx, false)
			if err != nil {
				return nil, err
			}
			return &struct{ Body *importer.Result }{Body: res}, nil
		})

	tbl := op("importTable", http.MethodPost, "/import/table", operator,
		"Read a spreadsheet of devices (CSV or XLSX), and with a mapping take its rows in", "Transfer")
	takesUpTo(&tbl, maxTableBytes)
	tbl.Middlewares = huma.Middlewares{s.oneImport}
	huma.Register(api, tbl, func(ctx context.Context, in *TableInput) (*struct{ Body TableResult }, error) {
		t, err := importer.ReadTable(ctx, in.Body.Filename, in.Body.File, in.Body.Sheet)
		if err != nil {
			return nil, fieldProblem("file", "invalid", errText(err))
		}
		custom, err := s.store.ListCustomFields(ctx, s.store.Read(), false)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := TableResult{Preview: preview(t, custom), LeftOut: []importer.Problem{}}
		if in.Body.Mapping == nil {
			out.Unused = out.Preview.Guess.Unused(t)
			return &struct{ Body TableResult }{Body: out}, nil
		}
		for field, col := range in.Body.Mapping {
			if !slices.Contains(out.Preview.Fields, field) {
				return nil, fieldProblem("mapping."+field, "invalid", "There is no device field of this name.")
			}
			if col < 0 || col >= len(t.Columns) {
				return nil, fieldProblem("mapping."+field, "invalid", "The sheet has no column with this number.")
			}
		}
		out.Unused = in.Body.Mapping.Unused(t)
		d, problems := importer.FromTable(t, in.Body.Mapping, in.Body.Place, custom...)
		opts := importer.Options{Mode: in.Body.Mode, DryRun: in.Body.DryRun, CreateMissing: in.Body.CreateMissing, NewRoomSite: strings.TrimSpace(in.Body.NewRoomSite), Partly: in.Body.SkipProblems}
		if in.Body.SkipProblems && in.Body.Mapping.Has("name") {
			// A row with something wrong is left out whole, and not taken in without that value.
			d.WithoutRows(problems)
			out.LeftOut, problems = problems, nil
		}
		if out.Result, err = s.runImport(ctx, d, opts, problems); err != nil {
			return nil, err
		}
		if len(problems) == 0 && in.Body.SkipProblems {
			// And so are those that the installation refused, such as two devices in one place.
			out.LeftOut, out.Result.Problems = append(out.LeftOut, out.Result.Problems...), []importer.Problem{}
		}
		return &struct{ Body TableResult }{Body: out}, nil
	})
}

// runRemove takes out what the example file names, or with dryRun says what that would take.
func (s *Server) runRemove(ctx context.Context, dryRun bool) (*importer.Result, error) {
	var res *importer.Result
	err := s.store.Write(ctx, func(tx *sql.Tx) error {
		// Only what the example itself created goes, by id, never by name.
		recorded, err := s.store.ExampleItems(ctx, tx)
		if err != nil {
			return err
		}
		items := make([]importer.Item, len(recorded))
		for i, it := range recorded {
			items[i] = importer.Item{Entity: it.Entity, ID: it.ID, Version: it.Version}
		}
		if res, err = importer.Remove(ctx, s.importEnv(ctx, "example removed"), tx, items); err != nil {
			return err
		}
		if dryRun {
			res.Applied = false
		}
		if !res.Applied {
			return errNotApplied
		}
		return s.store.ClearExampleItems(ctx, tx)
	})
	if err != nil && !errors.Is(err, errNotApplied) {
		return nil, s.fail(ctx, err)
	}
	if res.Applied {
		// The price of its electricity went with it.
		if err := s.settings.Reload(ctx); err != nil {
			return nil, s.fail(ctx, err)
		}
		s.events.Publish(events.Event{Type: "resync"})
	}
	return res, nil
}

// runImport applies d in one write. The write is kept only when there is no problem (with the
// problems found before, in reading a sheet) and it is not a dry run; then open pages are told
// to fetch everything again.
func (s *Server) runImport(ctx context.Context, d *importer.Document, opts importer.Options, before []importer.Problem) (*importer.Result, error) {
	return s.runImportWith(ctx, s.importEnv(ctx, "import"), d, opts, before)
}

func (s *Server) runImportWith(ctx context.Context, env importer.Env, d *importer.Document, opts importer.Options, before []importer.Problem) (*importer.Result, error) {
	if len(before) > 0 {
		// A sheet with rows that cannot be read stores nothing, but the rest is still worked
		// out, so that every problem shows at once.
		opts.DryRun = true
	}
	var res *importer.Result
	err := s.store.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if res, err = importer.Apply(ctx, env, tx, d, opts); err != nil {
			return err
		}
		if !res.Applied {
			return errNotApplied
		}
		return nil
	})
	if err != nil && !errors.Is(err, errNotApplied) {
		return nil, s.fail(ctx, err)
	}
	if len(before) > 0 {
		res.Problems = append(before, res.Problems...)
		res.Applied = false
	}
	if res.Applied {
		s.events.Publish(events.Event{Type: "resync"})
	}
	return res, nil
}

func preview(t *importer.Table, custom []model.CustomField) TablePreview {
	p := TablePreview{Sheets: t.Sheets, Sheet: t.Sheet, Columns: make([]string, len(t.Columns)), RowCount: len(t.Rows),
		FirstRow: t.FirstRow, Guess: t.Guess(custom...), Rows: [][]string{}}
	for i, c := range t.Columns {
		p.Columns[i] = cut(c)
	}
	// The rows of a table stop at their last value; the preview's are as long as the names.
	for _, row := range t.Rows[:min(len(t.Rows), previewRows)] {
		cells := make([]string, len(t.Columns))
		for i := range min(len(row), len(cells)) {
			cells[i] = cut(row[i])
		}
		p.Rows = append(p.Rows, cells)
	}
	for _, f := range importer.TableFields {
		p.Fields = append(p.Fields, f.Name)
	}
	p.Fields = append(p.Fields, importer.CustomColumns(custom)...)
	return p
}

// cut is a cell for a preview: its first previewCell characters, and "..." when there are more.
func cut(s string) string {
	if utf8.RuneCountInString(s) <= previewCell {
		return s
	}
	return string([]rune(s)[:previewCell]) + "..."
}

// errText is an error's message written as a sentence.
func errText(err error) string {
	r := []rune(err.Error())
	if len(r) == 0 {
		return ""
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r) + "."
}

// importEnv is what an import or a removal needs from the server: checking and sealing
// secrets, and the audit log, with who asked; what says which of the two made the entry.
func (s *Server) importEnv(ctx context.Context, what string) importer.Env {
	return importer.Env{
		Store: s.store,
		CheckSecret: func(kind, secret, passphrase string) error {
			return checkSecret(&model.CredentialInput{Kind: kind, Secret: secret, Passphrase: passphrase})
		},
		Seal: func(id int64, secret, passphrase string) ([]byte, error) {
			return s.vault.SealSecret(id, vault.Secret{Secret: secret, Passphrase: passphrase})
		},
		CheckStore: func(v *model.SecretStoreFields) (field, wrong string) {
			err := s.checkSecretStore(v)
			var p *Problem
			switch {
			case err == nil:
				return "", ""
			case errors.As(err, &p) && len(p.Fields) > 0:
				return p.Fields[0].Field, p.Fields[0].Message
			}
			return "url", err.Error()
		},
		Audit: func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error {
			return s.audit(ctx, tx, &edit{Action: action, Entity: entity, ID: id, Summary: what + ": " + summary, Before: before, After: after})
		},
	}
}
