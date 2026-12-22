package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// The lists of the command line are whole, however long: each is read page by page, as large as its
// endpoint gives them. A list cut at its first page said "500 checks" where there were 523.
func TestListsAreReadToTheirEnd(t *testing.T) {
	ownConfig(t)
	// Each list with how many there are and the most its endpoint gives at a time.
	lists := map[string]struct{ total, most int }{
		"/api/v1/rack-checks":  {1203, 500},
		"/api/v1/work-orders":  {2001, 1000},
		"/api/v1/spares/moves": {1100, 500},
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l, ok := lists[r.URL.Path]
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		if !ok || limit < 1 || limit > l.most {
			http.Error(w, "limit", http.StatusUnprocessableEntity)
			return
		}
		// A list read by place begins at offset, one read backwards below before.
		first := l.total
		if n, err := strconv.Atoi(q.Get("offset")); err == nil {
			first -= n
		}
		if n, err := strconv.Atoi(q.Get("before")); err == nil {
			first = n - 1
		}
		items := []map[string]any{}
		for id := first; id > 0 && len(items) < limit; id-- {
			items = append(items, map[string]any{"id": id, "rack_name": fmt.Sprintf("A%d", id), "title": fmt.Sprintf("Work %d", id), "spare": "Fan", "at": "2026-12-01T00:00:00Z"})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "total": l.total})
	}))
	defer s.Close()
	t.Setenv("DCIMSUM_SERVER", s.URL)
	t.Setenv("DCIMSUM_TOKEN", "t")
	for _, c := range []struct {
		args []string
		n    int
		say  string
	}{
		{[]string{"checks", "list"}, 1203, "1203 checks"},
		{[]string{"work", "list"}, 2001, "2001 work orders"},
		{[]string{"spares", "moves"}, 1100, "1100 moves"},
	} {
		_, errs, code := cli(t, "", c.args...)
		if code != 0 || !strings.Contains(errs, c.say) {
			t.Errorf("%q: exit %d, %q; want it to say %q", c.args, code, errs, c.say)
		}
		seen := map[any]bool{}
		for _, it := range jsonItems(t, c.args...) {
			seen[it["id"]] = true
		}
		if len(seen) != c.n {
			t.Errorf("%q --json has %d of %d", c.args, len(seen), c.n)
		}
	}
}
