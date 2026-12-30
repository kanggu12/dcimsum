package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/store"
)

// A number that is none, or one past what an address may ask for, is refused: a graph of NaN hours ended the server, whoever
// asked for it, and one from 1970 to the end of time did too.
func TestNumbersThatAreNone(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	for _, path := range []string{"/graph", "/graph/racks?measure=power", "/issues/graph", "/device-events/graph"} {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		for _, q := range []string{"hours=NaN", "hours=Inf", "hours=-Infinity", "from=1&to=9223372036854775807", "from=1&to=18446744073710"} {
			a.do("GET", path+sep+q, nil).want(t, 422)
		}
	}
	a.do("GET", "/space?weight_kg=NaN", nil).want(t, 422)
	// Hours that have not begun: a sum of times that ran over the end of all numbers asked for the memory of 285 million years.
	for _, path := range []string{"/teams/usage", "/teams/usage/export"} {
		for _, q := range []string{"from=9223372036854775806&to=9223372036854775807", "from=4102444800000&to=4102448400000"} {
			a.do("GET", path+"?"+q, nil).want(t, 422)
		}
	}
	// More months than are kept, and the first after the last.
	for _, q := range []string{"from=0001-01&to=9999-12", "from=2020-01&to=2026-01", "from=2026-05&to=2026-04", "to=2026-13"} {
		for _, path := range []string{"/energy", "/energy/export"} {
			a.do("GET", path+"?"+q, nil).want(t, 422)
		}
	}
	for _, q := range []string{"to=9999-12", "to=0001-01", "from=2026-01&to=2028-12"} {
		a.do("GET", "/energy?"+q, nil).want(t, 200)
	}
	a.do("GET", "/health", nil).want(t, 200)
}

// What works out an answer for all who ask is not in a request, whose fault would end that alone.
func TestKeptOutlivesAFault(t *testing.T) {
	var k kept[int]
	_, err := k.get(t.Context(), "x", time.Minute, func(context.Context) (int, error) { panic("no such slice") })
	if err == nil || !strings.Contains(err.Error(), "no such slice") {
		t.Fatalf("%v", err)
	}
	if v, err := k.get(t.Context(), "x", time.Minute, func(context.Context) (int, error) { return 7, nil }); v != 7 || err != nil {
		t.Errorf("the next one who asks has %d, %v", v, err)
	}
	if _, err := k.get(t.Context(), "y", time.Minute, func(context.Context) (int, error) { return 0, errors.New("busy") }); err == nil {
		t.Error("an error is told")
	}
}

// strange is a value of a fact as firmware may say it: the largest that its type holds for "none", less than nothing, text that is
// none.
func strange(f facts.Fact, num float64, whole int64, str string) any {
	of := func(t facts.Type, key string) any {
		switch {
		case t == facts.String && key == "kind":
			return "temperature"
		case t == facts.String:
			return str
		case t == facts.Integer:
			return whole
		case t == facts.Number:
			return num
		case t == facts.Bool:
			return true
		}
		return []any{str}
	}
	if f.Type != facts.Table {
		return of(f.Type, f.Key)
	}
	row := map[string]any{}
	for _, c := range f.Columns {
		row[c.Key] = of(c.Type, c.Key)
	}
	return []any{row}
}

// Whatever one device says, every page of everybody still has its answer.
func TestStrangeValuesOfADevice(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name, In string
				Required bool
				Schema   struct{ Enum []any }
			}
		}
	}
	b, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	for name, c := range map[string]struct {
		num   float64
		whole int64
		str   string
	}{
		"the most a float has":  {math.MaxFloat32, math.MaxInt64, "x"},
		"the most a double has": {math.MaxFloat64, math.MaxInt64, "x\x00y\xff"},
		"the least":             {-math.MaxFloat64, math.MinInt64, ""},
		"less than nothing":     {-1, -1, strings.Repeat("한", 3000)},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newEnv(t)
			a := e.setup()
			num := func(r reply) int64 { return int64(r.body["id"].(float64)) }
			site := num(a.do("POST", "/sites", map[string]any{"name": "S"}).want(t, 201))
			room := num(a.do("POST", "/rooms", map[string]any{"site_id": site, "name": "R", "width_mm": 10000, "depth_mm": 10000}).want(t, 201))
			rack := num(a.do("POST", "/racks", map[string]any{"room_id": room, "name": "A1", "x_mm": 1000, "y_mm": 1000}).want(t, 201))
			var ids []int64
			for i, kind := range []string{"server", "switch", "pdu", "ups", "cooling", "server"} {
				ids = append(ids, num(a.do("POST", "/devices", map[string]any{"name": fmt.Sprintf("%s-%d", kind, i), "kind": kind, "host_ip": fmt.Sprintf("192.0.2.%d", i+1), "rack_id": rack, "position_u": 3*i + 1}).want(t, 201)))
			}
			// Twice, as what comes at a rate is told from the time before.
			for range 2 {
				for _, id := range ids {
					for _, source := range []string{"ssh", "redfish", "snmp"} {
						got := map[string]any{}
						for _, f := range facts.All() {
							if facts.SourceOf(source) == f.Source || source == "snmp" && f.SNMP {
								got[f.Key] = strange(f, c.num, c.whole, c.str)
							}
						}
						if err := e.st.Write(ctx, func(tx *sql.Tx) error {
							run, err := e.st.StartRun(ctx, tx, id, source, "full", nil)
							if err != nil {
								return err
							}
							return e.st.FinishRun(ctx, tx, run, id, source, &store.Observation{Facts: got}, "ok", "", "", 10)
						}); err != nil {
							t.Fatalf("%s: %v", source, err)
						}
					}
				}
			}
			for path, ops := range spec.Paths {
				op, ok := ops["get"]
				if !ok || path == "/events" || strings.Contains(path, "stream") {
					continue
				}
				q := ""
				for _, p := range op.Parameters {
					if p.In == "query" && p.Required {
						v := "1"
						if len(p.Schema.Enum) > 0 {
							v = fmt.Sprint(p.Schema.Enum[0])
						}
						q += "&" + p.Name + "=" + v
					}
				}
				each := []int64{1}
				if strings.HasPrefix(path, "/devices/{") {
					each = ids
				}
				for _, id := range each {
					asked := param.ReplaceAllString(path, fmt.Sprint(id)) + "?" + strings.TrimPrefix(q, "&")
					res, err := a.http.Get(e.ts.URL + asked)
					if err != nil {
						t.Errorf("%s: no answer: %v", asked, err)
						continue
					}
					body, err := io.ReadAll(res.Body)
					res.Body.Close()
					if err != nil || res.StatusCode >= http.StatusInternalServerError && res.StatusCode != http.StatusServiceUnavailable {
						t.Errorf("%s: %d %v %.300s", asked, res.StatusCode, err, body)
					}
				}
			}
		})
	}
}
