package redfish

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Leak detectors: the moisture sensors and float switches that a server cooled by liquid, a rack
// or a coolant distribution unit has, as Redfish lists them since 2024 (LeakDetector, linked from
// the chassis). They are those of the chassis whose sensors are read, so that a BMC that has none
// is asked nothing more than before.

// maxLeakDetectors is the most detectors read of one chassis: a rack with a detector under each
// of its units and some to spare.
const maxLeakDetectors = 64

// leakLinks is the chassis' link to its detectors, which gofish keeps to itself.
type leakLinks struct {
	LeakDetectors link `json:"LeakDetectors"`
}

// leakDetector is one detector, with the fields read here.
type leakDetector struct {
	ID               string `json:"Id"`
	Name             string `json:"Name"`
	LeakDetectorType string `json:"LeakDetectorType"`
	DetectorState    string `json:"DetectorState"`
	PhysicalContext  string `json:"PhysicalContext"`
	Location         struct {
		PartLocation struct {
			ServiceLabel string `json:"ServiceLabel"`
		} `json:"PartLocation"`
	} `json:"Location"`
	Status status `json:"Status"`
}

// readLeaks fills bmc.leaks.
func (rd *reading) readLeaks() error {
	if rd.chassis == nil {
		return nil
	}
	var l leakLinks
	if json.Unmarshal(rd.chassis.RawData, &l) != nil || l.LeakDetectors.ID == "" {
		return nil
	}
	var list struct {
		Members []link `json:"Members"`
	}
	if err := rd.getJSON(l.LeakDetectors.ID, &list); err != nil {
		return rd.soft(err, "reading the leak detectors", "bmc.leaks")
	}
	rows := []map[string]any{}
	seen := map[string]int{}
	for i, m := range list.Members {
		if i == maxLeakDetectors {
			break
		}
		var d leakDetector
		if err := rd.getJSON(m.ID, &d); err != nil {
			// What was read of the others is not kept: a list with one left out would say that
			// one is gone, and with it a leak that may be there.
			return rd.soft(err, "reading a leak detector", "bmc.leaks")
		}
		rows = append(rows, map[string]any{
			// Two detectors of one name are told apart as the sensors are.
			"name":  uniqueName(seen, nameOf(d.Name, d.ID, "Leak detector")),
			"kind":  leakKind(d.LeakDetectorType),
			"state": leakState(d),
			"place": firstWord(d.Location.PartLocation.ServiceLabel, d.PhysicalContext),
		})
	}
	// A chassis that links an empty list has no detector, which is something known.
	rd.res.Facts["bmc.leaks"] = rows
	return nil
}

// leakKind is the type of a detector in the words of the facts: moisture or float_switch, and
// the type in lower case for one Redfish adds later.
func leakKind(t string) string {
	switch t {
	case "FloatSwitch":
		return "float_switch"
	case "":
		return "other"
	}
	return strings.ToLower(t)
}

// leakState is ok, warning, critical, unavailable or absent. Warning and critical are a leak; a
// detector that says nothing of its state and is absent is absent.
func leakState(d leakDetector) string {
	if d.DetectorState == "" && strings.EqualFold(d.Status.State, "Absent") {
		return "absent"
	}
	if d.DetectorState == "" {
		return "unavailable"
	}
	return strings.ToLower(d.DetectorState)
}

// uniqueName makes a name that a list has had already tell its row apart: the second is
// "name #2".
func uniqueName(seen map[string]int, name string) string {
	seen[name]++
	if n := seen[name]; n > 1 {
		return uniqueName(seen, fmt.Sprintf("%s #%d", name, n))
	}
	return name
}

// firstWord is the first of the texts that says something.
func firstWord(texts ...string) string {
	for _, t := range texts {
		if t = strings.TrimSpace(t); t != "" {
			return t
		}
	}
	return ""
}
