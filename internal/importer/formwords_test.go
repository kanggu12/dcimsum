package importer

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// A sheet with the words of the form of a device over its columns, and those of its lists in them, is read
// without a hand: "시작 위치", which the form says, was a column that nobody took, and the devices came into the
// rack and into none of its units.
func TestTheWordsOfTheForm(t *testing.T) {
	files, err := filepath.Glob("../../web/src/i18n/areas/*.ts")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	line := regexp.MustCompile(`(?m)^\s*"([a-z_.]+)": "([^"]*)",?$`)
	said := map[string][]string{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range line.FindAllStringSubmatch(string(raw), -1) {
			said[m[1]] = append(said[m[1]], m[2])
		}
	}
	for key, field := range map[string]string{
		"device.name": "name", "device.kind": "kind", "device.role": "role", "device.status": "status", "device.rack": "rack",
		"device.position": "position_u", "device.height": "height_u", "device.face": "face", "device.weight": "weight_kg",
		"device.power_inlets": "power_inlets", "device.panel_ports": "panel_ports", "device.host_ip": "host_ip", "device.bmc_address": "bmc_address",
		"device.manufacturer": "manufacturer", "device.model": "model", "device.serial": "serial", "device.hostname": "hostname", "device.asset_tag": "asset_tag",
		"device.tags": "tags", "device.description": "description",
		"life.bought": "bought_on", "life.warranty": "warranty_ends", "life.contract": "support_contract", "life.contract_number": "support_number",
	} {
		if len(said[key]) != 2 {
			t.Errorf("%s has the words %q, want one in each language", key, said[key])
		}
		for _, w := range said[key] {
			// Beside another column of names, which a list without one takes the hostname for.
			if m := GuessMapping([]string{"node name", w}); field != "name" && m[field] != 1 || field == "name" && GuessMapping([]string{w})["name"] != 0 {
				t.Errorf("the column %q is not taken for %s: %v", w, field, m)
			}
		}
	}
	// With the part in brackets left out, as people do.
	for _, w := range []string{"시작 위치", "Start position"} {
		if m := GuessMapping([]string{"name", w}); m["position_u"] != 1 {
			t.Errorf("the column %q is not taken for the unit: %v", w, m)
		}
	}
	for list, words := range map[string]map[string]string{"status.": statusWords, "kind.": kindWords} {
		for _, v := range slices.Compact(slices.Sorted(maps.Values(words))) {
			for _, w := range said[list+v] {
				if words[fold(w)] != v {
					t.Errorf("%q is read as %q, and it is %s of the form", w, words[fold(w)], v)
				}
			}
		}
	}
}
