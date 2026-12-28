package redfish

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// Some BMCs give the speed of a drive as text, against the standard: the drive is read all the same, and so are those
// beside it.
func TestDriveSpeedsAsText(t *testing.T) {
	const system = "/redfish/v1/Systems/437XR1138R2"
	f := newFixture(t, "rackmount1.json")
	for uri, r := range f.responses {
		if strings.HasPrefix(uri, "/redfish/v1/Systems?") {
			r.Body = bytes.Replace(r.Body, []byte(`"SimpleStorage"`), []byte(`"Storage":{"@odata.id":"`+system+`/Storage"},"SimpleStorage"`), 1)
			f.responses[uri] = r
		}
	}
	drive := func(id, speed string) string {
		return `{"@odata.id":"` + system + `/Storage/1/Drives/` + id + `","Id":"` + id + `","Name":"Bay ` + id + `","SerialNumber":"SN` + id +
			`","MediaType":"SSD","CapableSpeedGbs":` + speed + `,"NegotiatedSpeedGbs":` + speed + `,"Status":{"State":"Enabled","Health":"OK"}}`
	}
	storage := `{"@odata.id":"` + system + `/Storage/1","Id":"1","Name":"RAID","Drives":[{"@odata.id":"` + system + `/Storage/1/Drives/1"},{"@odata.id":"` + system + `/Storage/1/Drives/2"},{"@odata.id":"` + system + `/Storage/1/Drives/3"}]}`
	answers := map[string]string{
		"/Storage":            `{"@odata.id":"` + system + `/Storage","Members@odata.count":1,"Members":[` + storage + `]}`,
		"/Storage/1":          storage,
		"/Storage/1/Drives/1": drive("1", `"12"`),
		"/Storage/1/Drives/2": drive("2", `12`),
		"/Storage/1/Drives/3": drive("3", `"unknown"`),
	}
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		body, ok := answers[strings.TrimPrefix(r.URL.Path, system)]
		if !ok || r.Method != http.MethodGet {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
		return true
	}
	res := read(t, f.target(), collect.Full)
	rows, _ := res.Facts["bmc.drives"].([]map[string]any)
	var serials []string
	for _, r := range rows {
		s, _ := r["serial"].(string)
		serials = append(serials, s)
	}
	if got := strings.Join(serials, " "); got != "SN1 SN2 SN3" || res.Missing["bmc.drives"] != "" {
		t.Errorf("drives %q, missing %v", got, res.Missing)
	}
}
