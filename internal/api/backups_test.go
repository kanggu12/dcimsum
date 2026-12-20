package api

import (
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// An admin makes a copy, downloads it whole and deletes it; each leaves an entry in the audit log,
// and nobody else gets near them.
func TestBackups(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	if l := a.do("GET", "/backups", nil).want(t, 200); len(l.body["items"].([]any)) != 0 || l.body["next_at"] == nil || l.body["failed"] != "" {
		t.Fatalf("at first: %v", l.body)
	}
	name := a.do("POST", "/backups", nil).want(t, 201).body["name"].(string)
	l := a.do("GET", "/backups", nil).want(t, 200)
	f := l.body["items"].([]any)[0].(map[string]any)
	if f["name"] != name || f["automatic"] != false || f["bytes"].(float64) < 4096 || !strings.HasSuffix(l.body["folder"].(string), "backups") {
		t.Fatalf("listed: %v", l.body)
	}
	if d := l.body["database"].(map[string]any); !strings.HasPrefix(l.body["flags"].(string), "--data ") || d["name"] != e.st.Kind().Name() || (d["version"] == "") != (e.st.Kind() == store.SQLite) || d["at"] == "" {
		t.Errorf("what it is a copy of: %v", l.body)
	}

	r := a.do("GET", "/backups/"+name, nil).want(t, 200)
	if int(f["bytes"].(float64)) != len(r.raw) || !strings.HasPrefix(string(r.raw), "SQLite format 3\x00") {
		t.Fatalf("downloaded %d bytes of %v", len(r.raw), f["bytes"])
	}
	if d := r.header.Get("Content-Disposition"); d != `attachment; filename="`+name+`"` {
		t.Errorf("saved as %q", d)
	}
	// No name reaches another file.
	for _, other := range []string{"dcimsum.db", "..%2Fdcimsum.db", "..%2Fbackups%2F" + name, "dcimsum-20200101-000000.db"} {
		a.do("GET", "/backups/"+other, nil).want(t, 404)
		a.do("DELETE", "/backups/"+other, nil).want(t, 404)
	}

	op := e.user(a, "op", "operator")
	for _, c := range [][2]string{{"GET", "/backups"}, {"POST", "/backups"}, {"GET", "/backups/" + name}, {"DELETE", "/backups/" + name}} {
		op.do(c[0], c[1], nil).want(t, 403)
	}

	a.do("DELETE", "/backups/"+name, nil).want(t, 204)
	a.do("GET", "/backups/"+name, nil).want(t, 404)
	var actions []string
	for _, x := range a.do("GET", "/audit?entity=backup", nil).want(t, 200).body["items"].([]any) {
		actions = append(actions, x.(map[string]any)["action"].(string))
	}
	if got := strings.Join(actions, " "); got != "backup.delete backup.download backup.create" {
		t.Errorf("audit: %s", got)
	}
}

// The time of the daily backup is a time of day.
func TestBackupTime(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	for value, code := range map[string]int{"23:59": 200, "00:00": 200, "24:00": 422, "3:00": 422, "soon": 422, "": 422} {
		v := a.do("GET", "/settings", nil).want(t, 200).body["version"]
		a.do("PUT", "/settings", map[string]any{"values": map[string]any{"backup.time": value}}, "If-Match", etag(int64(v.(float64)))).want(t, code)
	}
}
