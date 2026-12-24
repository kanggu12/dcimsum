package examples

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The example goes into an empty installation whole, with nothing refused: a first run that
// starts with it must not fail on a field that has since changed.
func TestExampleImports(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "dcimsum.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var d importer.Document
	if err := json.Unmarshal(Example, &d); err != nil {
		t.Fatal(err)
	}
	if err := importer.CheckFormat(&d); err != nil {
		t.Fatal(err)
	}
	env := importer.Env{
		Store:       s,
		CheckSecret: func(string, string, string) error { return nil },
		Seal:        func(int64, string, string) ([]byte, error) { return nil, errors.New("the example has no secrets") },
		Audit:       func(*sql.Tx, string, string, int64, string, any, any) error { return nil },
	}
	var res *importer.Result
	err = s.Write(ctx, func(tx *sql.Tx) error {
		res, err = importer.Apply(ctx, env, tx, &d, importer.Options{})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || len(res.Problems) != 0 {
		b, _ := json.MarshalIndent(res.Problems, "", " ")
		t.Fatalf("%s", b)
	}
	if res.Counts["device"].Created != len(d.Devices) || res.Counts["cable"].Created != len(d.Cables) {
		t.Fatalf("%+v", res.Counts)
	}
	// Units that are reserved, one of them past its day for the issues to show.
	if res.Counts["rack_reservation"].Created != 3 {
		t.Fatalf("%+v", res.Counts["rack_reservation"])
	}
	// Every PDU is on a circuit of side A or B, and one server has both its cords in one PDU on
	// purpose, for the power page to show.
	if res.Counts["power_source"].Created != 2 || res.Counts["power_circuit"].Created != 12 || res.Counts["pdu_circuit"].Created != 12 {
		t.Fatalf("%+v", res.Counts)
	}
	if _, err := s.RecheckPower(ctx); err != nil {
		t.Fatal(err)
	}
	issues, _, err := s.ListIssues(ctx, s.Read(), store.IssueFilter{Code: health.PowerSingleSource})
	if err != nil || len(issues) != 1 || issues[0].DeviceName != "cn020" || issues[0].Subject != "pdu-a02-a" {
		t.Fatalf("%+v %v", issues, err)
	}
}
