package mcp

import (
	"strings"
	"testing"
)

// The chain of the example, a failure of a part of it, and a device's feeds, as a viewer may ask.
func TestPowerChainTools(t *testing.T) {
	l := newLab(t)
	l.works(viewer, "get_power_chain", obj{}, `"name":"UPS-A"`, `"under":"PP-A1"`, `"devices_on_one_part":1`, `"pdus_on_no_circuit":0`)
	l.works(viewer, "get_power_chain", obj{"rack": "A02"}, `"name":"pdu-a02-b"`, `"rack":"A02"`)
	l.works(viewer, "what_if_power_fails", obj{"level": "source", "name": "UPS-A"}, `"failed":"source UPS-A"`, `"device":"cn020"`, `"cords_left":0`, `"rack":"A01"`)
	// Nothing goes dark, and an empty list is left out of the answer.
	text := l.works(viewer, "what_if_power_fails", obj{"level": "circuit", "name": "PP-B1/B1-02"}, `"failed":"circuit B1-02"`, `"one_way":10`)
	if strings.Contains(text, `"dark":[`) {
		t.Errorf("%s", text)
	}
	l.works(viewer, "what_if_power_fails", obj{"level": "pdu", "name": "pdu-a02-a"}, `"device":"cn020"`)
	l.fails(viewer, "what_if_power_fails", obj{"level": "panel", "name": "PP-Z"}, `"field":"name"`)
	l.fails(viewer, "what_if_power_fails", obj{"level": "rack", "name": "A01"}, `"field":"level"`)
	l.works(viewer, "get_power_feeds", obj{"device": "cn020"}, `"all_through":"pdu pdu-a02-a"`, `"source":"UPS-A"`)
	l.works(viewer, "get_power_feeds", obj{"device": "cn001"}, `"side":"B"`)
}

// A room's chain is made in one go, by an operator, and what is there stays.
func TestBuildPowerChainTool(t *testing.T) {
	l := newLab(t)
	args := func(more obj) obj {
		v := obj{"room": "Hall B", "sides": []obj{{"side": "C"}, {"side": "D", "source": "Mains", "kind": "utility", "panel": "MDP-D"}}, "volts": 230, "amps": 32}
		for k, x := range more {
			v[k] = x
		}
		return v
	}
	l.works(operator, "build_power_chain", args(obj{"dry_run": true}), `"dry_run":true`, `"UPS-C"`, `"MDP-D"`)
	l.fails(operator, "what_if_power_fails", obj{"level": "source", "name": "UPS-C"}, `"field":"name"`)
	l.works(operator, "build_power_chain", args(nil), `"sources":["UPS-C","Mains"]`, `"new":true`)
	l.works(viewer, "what_if_power_fails", obj{"level": "source", "name": "Mains"}, `"failed":"source Mains"`)
	l.works(operator, "build_power_chain", args(nil), `"circuits":0`, `"new":false`)
	l.fails(operator, "build_power_chain", args(obj{"racks": []string{"Z99"}}), `"field":"racks"`)
	l.fails(operator, "build_power_chain", args(obj{"racks": []string{}}), `racks`)
	l.fails(viewer, "build_power_chain", args(nil), `only reads`)
}

// The UPSes and cooling units of the example as they answer: the sources' UPSes on the utility,
// and the one cooling unit with a filter to change.
func TestPlantTool(t *testing.T) {
	l := livingLab(t)
	l.works(viewer, "get_plant", obj{}, `"device":"ups-a"`, `"power_sources":["UPS-A"]`, `"on_battery":false`, `"alarms":["Air filter clogged"]`)
	l.works(viewer, "get_plant", obj{"room": "Hall B"}, `"device":"inrow-1"`)
	l.fails(viewer, "get_plant", obj{"room": "Hall Z"}, `"field":"room"`)
}
