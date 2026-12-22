package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestCompareCommand: two GPU servers beside each other, by their names.
func TestCompareCommand(t *testing.T) {
	signedIn(t)
	out := want(t, []string{"compare", "gpu01", "GPU08"}, "gpu01", "gpu08", "* staged")
	// The columns are as wide as the widest line of them, which is not this one.
	if !strings.Contains(strings.Join(strings.Fields(out), " "), "status active * staged") {
		t.Errorf("the status of both:\n%s", out)
	}
	if strings.Contains(out, "serial") || strings.Contains(out, "kind") {
		t.Errorf("lines that are alike or every machine's own:\n%s", out)
	}
	want(t, []string{"compare", "gpu01", "gpu08", "--all"}, "kind", "serial")
	var got struct {
		Devices []struct{ Name string }
		Rows    []struct {
			Key     string
			Differs bool
		}
	}
	if err := json.Unmarshal([]byte(want(t, []string{"compare", "gpu08", "cn001", "gpu01", "--json"})), &got); err != nil || len(got.Devices) != 3 || got.Devices[1].Name != "cn001" || len(got.Rows) == 0 {
		t.Errorf("%+v, %v", got, err)
	}
	for _, r := range got.Rows {
		if !r.Differs {
			t.Errorf("%s is alike and was not asked for", r.Key)
		}
	}
	wantError(t, []string{"compare", "gpu01"}, "two to eight")
	wantError(t, []string{"compare", "gpu01", "gpu01"}, "one device")
	wantError(t, []string{"compare", "gpu01", "nowhere"}, "nowhere")
}

// What was collected, from a server that answers with a few lines of it.
func TestCompareFacts(t *testing.T) {
	ownConfig(t)
	answers := map[string]string{
		"/api/v1/devices": `{"items":[{"id":7,"name":"gpu-01"},{"id":8,"name":"gpu-02"}],"total":2}`,
		"/api/v1/devices/compare": `{"devices":[{"name":"gpu-01"},{"name":"gpu-02"}],"gone":[],"same":12,"different":3,"rows":[
			{"group":"software","key":"kernel.cmdline","differs":true,"cells":[{"value":"root=/dev/mapper/system-root ro quiet console=ttyS0,115200"},{"value":"ro","odd":true}]},
			{"group":"memory","key":"memory.dimms","part":"A1","differs":true,"cells":[{"value":{"part_number":"M321","size_bytes":68719476736}},{"value":null,"odd":true,"why":"none"}]},
			{"group":"memory","key":"memory.max_bytes","differs":false,"cells":[{"value":1099511627776},{"value":null,"why":"needs_root"}]}]}`,
		"/api/v1/facts": `{"items":[{"key":"memory.max_bytes","unit":"bytes"},{"key":"memory.dimms","columns":[{"key":"slot"},{"key":"size_bytes","unit":"bytes"},{"key":"part_number"}]}],"total":2}`,
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, answers[r.URL.Path])
	}))
	t.Cleanup(s.Close)
	t.Setenv("DCIMSUM_SERVER", s.URL)
	t.Setenv("DCIMSUM_TOKEN", "dcs_made_up")
	out, errs, code := cli(t, "", "compare", "gpu-01", "gpu-02", "--all")
	if wanted := `                  gpu-01                                          gpu-02
kernel.cmdline    root=/dev/mapper/system-root ro quiet conso...  * ro
memory.dimms A1   64 GiB M321                                     * -
memory.max_bytes  1 TiB                                           (needs root)
`; code != 0 || out != wanted || !strings.HasPrefix(errs, "3 different, 12 the same; *") {
		t.Errorf("exit %d, %q\n%s\nwant\n%s", code, errs, out, wanted)
	}
	want(t, []string{"compare", "gpu-01", "gpu-02", "--fact", "memory.dimms", "--json"}, `"part": "A1"`)
}
