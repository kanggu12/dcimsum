package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// release021 is the last migration of release 0.2.1.
const release021 = 4

// A database that 0.2.1 made, with the example data center it starts with, comes up to date with
// every row it had, and the openDCIMs are there and empty.
func TestUpgradeFrom021(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "dcimsum.db")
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

	// The example goes in as a first run puts it in: as the system, every change in the audit log,
	// and every thing it made noted as the example's.
	var d importer.Document
	if err := json.Unmarshal(examples.Example, &d); err != nil {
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
	err = s.Write(sys, func(tx *sql.Tx) error {
		res, err := importer.Apply(sys, env, tx, &d, importer.Options{Mode: "create"})
		if err == nil && !res.Applied {
			t.Fatalf("the example was refused: %+v", res.Problems)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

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
