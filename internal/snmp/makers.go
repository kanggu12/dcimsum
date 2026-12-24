package snmp

import (
	"slices"
	"strings"
)

// Which maker's own list a device is read by. There is no standard for PDUs, so each maker has a list
// of its own under its own number. The number in sysObjectID says whose it is; units sold under another
// name have that name's number and the list of who made them, so a device that is recorded as a PDU
// and not found by its number is asked once which of the lists it has, in one question for all of them.
//
// A device of a maker that is not here is read by a definition that a person wrote (define.go), and a
// PDU by the standard sensors where it has them.

// list is one maker's list of one kind of device.
type list struct {
	// object is what sysObjectID begins with for its devices, and tree where the list is.
	object, tree string
	// read reads it, and tells whether the device has it.
	read func(r *run) (bool, error)
}

// pduLists are the lists of PDUs, in the order they are tried where the number does not say.
var pduLists = []list{
	{"1.3.6.1.4.1.318", apc + "26", (*run).apcPDU},
	{"1.3.6.1.4.1.318", apc + "12", (*run).apcOldPDU},
	{"1.3.6.1.4.1.13742", raritan + "3.3", (*run).raritanPDU},
	{"1.3.6.1.4.1.21239", geistPDU + "3", (*run).geistPDU},
	{"1.3.6.1.4.1.476", liebertPDU + "30", (*run).liebertRack},
	{"1.3.6.1.4.1.534", epdu + "3", (*run).eatonPDU},
	{"1.3.6.1.4.1.1718.4", sentry4 + "3", (*run).sentry4PDU},
	{"1.3.6.1.4.1.1718.3", sentry3 + "2", (*run).sentry3PDU},
	{"1.3.6.1.4.1.3808", cpsNew + "3", (*run).cpsPDU},
	{"1.3.6.1.4.1.3808", cpsOld + "2", (*run).cpsPDU},
	{"1.3.6.1.4.1.19536", panduit + "2", (*run).panduitPDU},
	{"1.3.6.1.4.1.38446", enlogic + "2", (*run).enlogicPDU},
	{"1.3.6.1.4.1.850", tripp + "3.2", (*run).trippPDU},
	{"1.3.6.1.4.1.2606.7", cmc + "4", (*run).cmcPDU},
}

// byLists reads a device by the lists of its kind: those of its number first, and where recorded says
// that it is of this kind, any other that it has. what names the lists, for the short readings to come,
// which go to the one that was found.
func (r *run) byLists(what string, lists []list, recorded bool) (bool, error) {
	if r.recalling {
		if i, ok := r.memory.lists[what]; ok {
			if i < 0 {
				return false, nil
			}
			found, err := lists[i].read(r)
			r.found = r.found || found
			return found, err
		}
	}
	at, err := r.findList(lists, recorded)
	if err == nil && r.memory != nil {
		r.memory.lists[what] = at
	}
	r.found = r.found || at >= 0
	return at >= 0, err
}

// findList reads a device by the first of some lists that it has, and gives which that is; -1 is none.
func (r *run) findList(lists []list, recorded bool) (int, error) {
	id, _ := r.res.Facts["snmp.object_id"].(string)
	var rest []int
	for i, l := range lists {
		if id != l.object && !strings.HasPrefix(id, l.object+".") {
			rest = append(rest, i)
			continue
		}
		if found, err := l.read(r); err != nil || found {
			return i, err
		}
	}
	// A device that has its maker's number and none of the lists is of another kind of the maker's.
	if !recorded || len(rest) == 0 {
		return -1, nil
	}
	places := make([]string, len(rest))
	for i, n := range rest {
		places[i] = lists[n].tree
	}
	have, err := r.there(places...)
	if err != nil {
		if !lost(err) || !r.alive() {
			return -1, err
		}
		// It answers, and not a question for so many places at once: one after the other.
		have = slices.Repeat([]bool{true}, len(rest))
	}
	for i, n := range rest {
		if !have[i] {
			continue
		}
		if found, err := lists[n].read(r); err != nil || found {
			return n, err
		}
	}
	return -1, nil
}

// pdu reads what a PDU gives.
func (r *run) pdu() error {
	recorded := r.t.Kind == "pdu"
	if !recorded && slices.Contains([]string{"ups", "cooling", "sensor"}, r.t.Kind) {
		// These have lists of their own, some of them under the same makers' numbers.
		return nil
	}
	found, err := r.byLists("pdu", pduLists, recorded)
	if err == nil && !found && recorded {
		if r.memory != nil {
			// One that is read lightly was not asked for the standard sensors before.
			err = r.sensors()
		}
		r.plainPDU()
	}
	if recorded || found || err != nil {
		return r.miss(err, "pdu.power_watts", "pdu.current_amps", "pdu.outlets", "pdu.loads")
	}
	return nil
}
