package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/store"
)

// readsAgo is how many whole minutes before the last read of a database the others were, and how many of them.
func readsAgo(t *testing.T, database []byte) map[int64]int {
	t.Helper()
	at := filepath.Join(t.TempDir(), dbFile)
	if err := store.Put(at, database); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rows, err := st.Read().QueryContext(t.Context(), "SELECT ((SELECT MAX(started_at) FROM runs) - started_at) / 60000, COUNT(*) FROM runs GROUP BY 1")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	ages := map[int64]int{}
	for rows.Next() {
		var ago int64
		var n int
		if err := rows.Scan(&ago, &n); err != nil {
			t.Fatal(err)
		}
		ages[ago] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ages
}

// The server of the demo, as a page asks it: the same on this machine as in a browser, but for what is in the files
// ending in _js.go.
func TestDemo(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	database, err := MakeDemo(t.Context(), t.TempDir(), quiet)
	if err != nil {
		t.Fatal(err)
	}
	// Some of the machines are due already, and the others one after the other: it is alive from the first moment. That is
	// how the database is made: whose turn it is, the server reads as it starts, before anybody asks.
	ages := readsAgo(t, database)
	for minute := range int64(5) {
		if ages[minute] < 20 {
			t.Errorf("%d reads are of the minute that is %d before the last", ages[minute], minute)
		}
	}
	d, err := NewDemo(t.Context(), t.TempDir(), older(t, database), "Asia/Seoul", quiet)
	if err != nil {
		t.Fatal(err)
	}
	csrf := ""
	ask := func(method, path string, body any, into any) int {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		r := httptest.NewRequest(method, "/api/v1"+path, &b)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		if got := w.Header().Values("Set-Cookie"); len(got) > 0 {
			t.Errorf("%s %s passes the session's cookie on, which a page cannot keep", method, path)
		}
		if into != nil {
			if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
				t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
			}
		}
		return w.Code
	}

	var info struct {
		Demo     bool   `json:"demo"`
		Setup    bool   `json:"setup_done"`
		Timezone string `json:"timezone"`
	}
	if ask("GET", "/info", nil, &info); !info.Demo || !info.Setup || info.Timezone != "Asia/Seoul" {
		t.Errorf("%+v", info)
	}
	// Whoever comes is signed in and may do everything.
	var me struct{ Role, CSRF string }
	if ask("GET", "/auth/me", nil, &me); me.Role != "admin" || me.CSRF == "" {
		t.Fatalf("%+v", me)
	}
	csrf = me.CSRF
	var all struct{ Total int }
	if ask("GET", "/devices?limit=1", nil, &all); all.Total < 100 {
		t.Errorf("%d devices in it", all.Total)
	}

	// The weeks before come after, and a graph that was asked for meanwhile is not kept.
	graph := func() (n int) {
		var g struct{ Watts []*float64 }
		ask("GET", "/graph?hours=168", nil, &g)
		for _, v := range g.Watts {
			if v != nil && *v > 40_000 {
				n++
			}
		}
		return n
	}
	graph()
	select {
	case <-d.Whole:
	case <-time.After(2 * time.Minute):
		t.Fatal("the weeks before did not come")
	}
	if n := graph(); n < 150 {
		t.Errorf("%d hours of the week have the power of all racks", n)
	}

	// Every month that is over has its bill, and what the meter and the devices said over the weeks makes a PUE. The
	// weeks are of two months, or of one.
	var energy struct {
		Places []struct {
			Months []struct {
				Facility *float64 `json:"facility_kwh"`
				PUE      *float64
			}
		}
	}
	ask("GET", "/energy", nil, &energy)
	if len(energy.Places) == 0 || len(energy.Places[0].Months) != 12 {
		t.Fatalf("the energy: %+v", energy)
	}
	divided := 0
	for i, m := range energy.Places[0].Months {
		if m.Facility == nil {
			t.Errorf("month %d of the last twelve has no energy", i+1)
		}
		if m.PUE != nil && *m.PUE > 1.2 && *m.PUE < 1.5 {
			divided++
		}
	}
	if divided == 0 {
		t.Errorf("no month has a PUE: %+v", energy.Places[0].Months)
	}

	// What needs a file is refused as what it is.
	var p struct{ Code string }
	if status := ask("POST", "/backups", nil, &p); status != http.StatusNotImplemented || p.Code != "demo" {
		t.Errorf("a backup: %d %+v", status, p)
	}
	var backups struct{ Items []any }
	if status := ask("GET", "/backups", nil, &backups); status != 200 || len(backups.Items) != 0 {
		t.Errorf("the backups: %d %+v", status, backups)
	}

	// Who signs out is out, and comes in again as the sign-in page has it filled in.
	if status := ask("POST", "/auth/logout", nil, nil); status >= 300 {
		t.Fatalf("signing out: %d", status)
	}
	if status := ask("GET", "/auth/me", nil, nil); status != http.StatusUnauthorized {
		t.Errorf("signed out, and /auth/me answers %d", status)
	}
	if status := ask("POST", "/auth/login", map[string]string{"username": DemoUser, "password": DemoPassword}, nil); status != 200 {
		t.Errorf("signing in: %d", status)
	}
	if status := ask("GET", "/auth/me", nil, nil); status != 200 {
		t.Errorf("signed in again, and /auth/me answers %d", status)
	}
}

// older is the demo's database without the bills of the last three months, as one is that was made that long ago.
func older(t *testing.T, database []byte) []byte {
	t.Helper()
	path, out := filepath.Join(t.TempDir(), dbFile), filepath.Join(t.TempDir(), "older.db")
	if err := store.Put(path, database); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Write(t.Context(), func(tx *sql.Tx) error {
		res, err := tx.Exec("DELETE FROM energy_months WHERE month > ?", time.Now().AddDate(0, -4, 0).Format("2006-01"))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n < 2 {
			t.Errorf("%d bills were there of the last months", n)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Backup(t.Context(), out); err != nil {
		t.Fatal(err)
	}
	older, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return older
}

// Everything in the demo's database moves on with the time since it was made: a column with times that is called
// otherwise than the others, or a time that is written in another way, would show the visitor the day of the release.
func TestDemoIsOfNow(t *testing.T) {
	ctx := t.Context()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	database, err := MakeDemo(ctx, t.TempDir(), quiet)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), dbFile)
	if err := store.Put(path, database); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	made := time.Now()
	columns := map[string][]string{}
	rows, err := st.Read().QueryContext(ctx, `SELECT m.name, c.name, c.type FROM sqlite_schema m JOIN pragma_table_info(m.name) c WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var table, column, kind string
		if err := rows.Scan(&table, &column, &kind); err != nil {
			t.Fatal(err)
		}
		if kind == "TEXT" || kind == "INTEGER" {
			columns[kind] = append(columns[kind], fmt.Sprintf(`SELECT '%s.%s', "%s" FROM "%s" WHERE "%s"`, table, column, column, table, column))
		}
	}
	rows.Close()
	// near finds what is of the days around the time that it was made, by column.
	near := func() map[string]string {
		found := map[string]string{}
		from, until := made.AddDate(0, 0, -40).UnixMilli(), made.AddDate(0, 0, 40).UnixMilli()
		var q []string
		for _, c := range columns["INTEGER"] {
			q = append(q, fmt.Sprintf("%s BETWEEN %d AND %d", c, from, until))
		}
		for _, c := range columns["TEXT"] {
			for _, month := range []time.Time{made.AddDate(0, 0, -28), made} {
				q = append(q, fmt.Sprintf("%s GLOB '*%s[0-9][0-9]T*'", c, month.UTC().Format("2006-01-")))
			}
		}
		for _, q := range q {
			rows, err := st.Read().QueryContext(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var column, value string
				if err := rows.Scan(&column, &value); err != nil {
					t.Fatal(err)
				}
				found[column] = value
			}
			rows.Close()
		}
		return found
	}
	if n := len(near()); n < 30 {
		t.Fatalf("only %d columns have a time in them: the look at them went wrong", n)
	}
	if err := moveDemo(ctx, st, "UTC", made.AddDate(0, 0, 500)); err != nil {
		t.Fatal(err)
	}
	for column, value := range near() {
		// The time zone was set just now, and the clock of this machine is not that of the test.
		if column != "settings.updated_at" {
			t.Errorf("%s is as it was: %.200s", column, value)
		}
	}
}

// Whatever an operation answers when it wanted the network, a page of the demo hears that this is the demo. What was
// stored all the same is answered as it is.
func TestDemoWantsNoNetwork(t *testing.T) {
	for name, c := range map[string]struct {
		method string
		wants  bool
		status int
		demo   bool
	}{
		"a test that failed":                       {"POST", true, 200, true},
		"a refusal":                                {"POST", true, 422, true},
		"a read that needs a machine":              {"GET", true, 502, true},
		"a thing that was made":                    {"POST", true, 201, false},
		"a thing that was changed":                 {"PUT", true, 200, false},
		"a refusal that has nothing to do with it": {"POST", false, 422, false},
	} {
		d := &Demo{turns: &turns{}, handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c.wants {
				_ = outbound.NoWay(r.Context())
			}
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(`{"code":"other"}`))
		})}
		w := httptest.NewRecorder()
		d.ServeHTTP(w, httptest.NewRequest(c.method, "/api/v1/x", nil))
		var p struct{ Code string }
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Errorf("%s: %s %v", name, w.Body, err)
		}
		if (p.Code == "demo") != c.demo || (w.Code == c.status) == c.demo {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// The sign-in page fills in the one account there is.
func TestDemoAccountOnThePage(t *testing.T) {
	b, err := os.ReadFile("../../web/src/pages/Start.tsx")
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, v := range []string{DemoUser, DemoPassword} {
		if !strings.Contains(page, `info?.demo ? "`+v+`" : ""`) {
			t.Errorf("the sign-in page does not fill in %q", v)
		}
	}
}
