package alerts

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/kanggu12/dcimsum/internal/health"
)

// The dashboard for Grafana names every kind of issue as an alert does: a kind that it does not know stands there by its
// code, as life.warranty_ending did.
func TestDashboardNamesEveryKind(t *testing.T) {
	const file = "../../deploy/grafana/dcimsum.json"
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Panels []struct {
			Title       string
			FieldConfig struct {
				Overrides []struct {
					Properties []struct {
						ID    string
						Value json.RawMessage
					}
				}
			}
		}
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	named := map[string]string{}
	for _, p := range d.Panels {
		if p.Title != "Open issues by kind" {
			continue
		}
		for _, o := range p.FieldConfig.Overrides {
			for _, x := range o.Properties {
				var maps []struct {
					Options map[string]struct{ Text string }
				}
				if x.ID == "mappings" && json.Unmarshal(x.Value, &maps) == nil {
					for _, m := range maps {
						for code, v := range m.Options {
							named[code] = v.Text
						}
					}
				}
			}
		}
	}
	for _, code := range health.Kinds() {
		if named[code] != faultNames["en"][code] || named[code] == "" {
			t.Errorf("%s is %q on the dashboard and %q in an alert", code, named[code], faultNames["en"][code])
		}
	}
}
