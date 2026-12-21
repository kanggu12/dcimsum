package store_test

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// release021 is the last migration of release 0.2.1.
const release021 = 4

// example021 is the example data center as release 0.2.1 had it. The example of today may hold what
// 0.2.1 had no tables or values for, so the database of 0.2.1 is filled with this one.
//
//go:embed testdata/example-0.2.1.json
var example021 []byte

// A database that 0.2.1 made, with the example data center it starts with, comes up to date with
// every row it had, and the openDCIMs are there and empty.
//
// The code of today cannot write a database at the schema of 0.2.1: it writes the columns and
// tables that came after. So the example goes into a database of today as a first run puts it in,
// and what of it 0.2.1 kept, its tables and columns, is copied into one at the schema of 0.2.1, the
// way a move between databases copies them. That one is then brought up to date.
func TestUpgradeFrom021(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// The example is written into an SQLite file of today, whatever database the test is for.
	from := sqliteAt(t, filepath.Join(dir, "from.db"), -1)
	putExample(t, from, example021)
	// What tables 0.2.1 had is read from an SQLite file at its schema.
	shape := sqliteAt(t, filepath.Join(dir, "shape.db"), release021)

	path := filepath.Join(dir, "dcimsum.db")
	if !storetest.Server() {
		// An empty file is a database at schema 0.
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := store.OpenAsIs(ctx, storetest.Where(t, path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	store.MigrateTo(t, s, release021)
	store.FillAsOf(t, from, shape, s)

	before, tables := store.Rows(t, s, nil)
	if len(before["devices"]) < 20 || len(before["cables"]) == 0 || len(before["audit"]) == 0 || len(before["example_items"]) == 0 {
		t.Fatalf("the example was not stored: %d devices, %d cables", len(before["devices"]), len(before["cables"]))
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	after, _ := store.Rows(t, s, tables)
	if !reflect.DeepEqual(before, after) {
		for table := range before {
			if !reflect.DeepEqual(before[table], after[table]) {
				t.Errorf("%s was\n%v\nand is\n%v", table, before[table], after[table])
			}
		}
	}
	if v, err := s.ListOpenDCIMs(ctx, s.Read()); err != nil || len(v) != 0 {
		t.Fatalf("%v %v", v, err)
	}
	// And what is new works with what was there.
	err = s.Write(ctx, func(tx *sql.Tx) error {
		id, err := s.CreateOpenDCIM(ctx, tx, &model.OpenDCIMFields{Name: "North", URL: "https://dcim.example.net", User: "reader"})
		if err != nil {
			return err
		}
		return s.SetOpenDCIMSecret(ctx, tx, id, []byte("sealed"))
	})
	if err != nil {
		t.Fatal(err)
	}
}

// sqliteAt opens a new SQLite file at path, brought to the schema of migration n, or to that of today
// when n is negative.
func sqliteAt(t *testing.T, path string, n int) *store.Store {
	t.Helper()
	ctx := context.Background()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := store.OpenAsIs(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if n < 0 {
		err = s.Migrate(ctx)
	} else {
		store.MigrateTo(t, s, n)
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// putExample writes a dcimsum file into s as a first run puts the example in: as the system, every
// change in the audit log, and every thing it made noted as the example's.
func putExample(t *testing.T, s *store.Store, doc []byte) {
	t.Helper()
	ctx := context.Background()
	var d importer.Document
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	sys := store.AsSystem(ctx, "example")
	env := importer.Env{Store: s,
		CheckSecret: func(kind, secret, passphrase string) error { return nil },
		Seal:        func(id int64, secret, passphrase string) ([]byte, error) { return []byte("sealed"), nil },
		Audit: func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error {
			if action == "create" {
				if err := s.AddExampleItem(sys, tx, entity, id); err != nil {
					return err
				}
			}
			return s.AddAudit(sys, tx, &model.AuditEntry{Action: entity + "." + action, Entity: entity, EntityID: &id, Summary: summary, Actor: "example"})
		},
		Finish: func(tx *sql.Tx) error { return s.SealExampleItems(sys, tx) },
	}
	err := s.Write(sys, func(tx *sql.Tx) error {
		res, err := importer.Apply(sys, env, tx, &d, importer.Options{Mode: "create"})
		if err == nil && !res.Applied {
			t.Fatalf("the example was refused: %+v", res.Problems)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
