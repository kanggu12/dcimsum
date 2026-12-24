package importer

import (
	"errors"
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// A list of devices seldom has a column for how high and how heavy each is. A new device gets what is known
// of its model (store.ModelFacts), and what it got is said in the result.

// Filled is what the new devices of one model got.
type Filled struct {
	Manufacturer string   `json:"manufacturer,omitempty"`
	Model        string   `json:"model"`
	Devices      int      `json:"devices"`
	Fields       []string `json:"fields" nullable:"false" enum:"kind,height_u,full_depth,weight_kg,power_inlets,pdu_outlets,panel_ports"`
	// Units and WeightKG are the two that change how a rack looks, for the page to say.
	HeightU  *int64   `json:"height_u,omitempty"`
	WeightKG *float64 `json:"weight_kg,omitempty"`
}

// rackOf is the rack of a device as the sheet has it.
func (v *Device) rackOf() string { return nocase(v.Site + "\x00" + v.Room + "\x00" + v.Rack) }

// noteUnits keeps which units the rows of a sheet name.
func (a *applier) noteUnits(list []Device) {
	a.units = map[string]map[int64]bool{}
	for i := range list {
		v := &list[i]
		if v.row == 0 || v.PositionU == nil {
			continue
		}
		at := v.rackOf()
		if a.units[at] == nil {
			a.units[at] = map[int64]bool{}
		}
		a.units[at][*v.PositionU] = true
	}
}

// covers tells whether a device of the height of its model would lie over the unit another row names: the
// sheet has them one over the other, and the one that names its unit goes there.
func (a *applier) covers(v *Device, height int64) bool {
	if v.PositionU == nil {
		return false
	}
	for u := *v.PositionU + 1; u < *v.PositionU+height; u++ {
		if a.units[v.rackOf()][u] {
			return true
		}
	}
	return false
}

// fillModel puts what is known of a new device's model into what the sheet does not say.
func (a *applier) fillModel(v *Device, in *model.DeviceInput) ([]string, error) {
	if in.RecordedModel == "" {
		return nil, nil
	}
	if a.book == nil {
		b, err := a.st.ModelBook(a.ctx, a.tx)
		if err != nil {
			return nil, err
		}
		a.book = b
	}
	f := a.book.Facts(in.RecordedManufacturer, in.RecordedModel)
	// A device that the sheet has in a unit is not one that stands along the rack.
	tight := f.HeightU != nil && (*f.HeightU == 0 && in.PositionU != nil || a.covers(v, *f.HeightU))
	return store.FillFrom(in, f, func(field string) bool {
		switch field {
		case "kind":
			return v.Kind != ""
		case "height_u":
			return v.HeightU != nil || tight
		case "full_depth":
			return v.FullDepth != nil
		case "weight_kg":
			return v.WeightKG != nil
		case "power_inlets":
			return v.PowerInlets != nil
		case "pdu_outlets":
			return v.PDUOutlets != nil
		case "panel_ports":
			return v.PanelPorts != nil
		}
		return true
	}), nil
}

// noRoom tells whether a device was refused for where it stands.
func noRoom(err error) bool {
	var fe *store.FieldError
	return errors.As(err, &fe) && slices.Contains([]string{"overlap", "out_of_rack", "reserved"}, fe.Code)
}

// noteFilled counts what a new device got from its model.
func (a *applier) noteFilled(in *model.DeviceInput, fields []string) {
	if len(fields) == 0 {
		return
	}
	at := slices.IndexFunc(a.res.Filled, func(f Filled) bool {
		return nocase(f.Manufacturer) == nocase(in.RecordedManufacturer) && nocase(f.Model) == nocase(in.RecordedModel)
	})
	if at < 0 {
		at = len(a.res.Filled)
		a.res.Filled = append(a.res.Filled, Filled{Manufacturer: in.RecordedManufacturer, Model: in.RecordedModel, Fields: []string{}})
	}
	f := &a.res.Filled[at]
	f.Devices++
	for _, x := range fields {
		if !slices.Contains(f.Fields, x) {
			f.Fields = append(f.Fields, x)
		}
		switch x {
		case "height_u":
			f.HeightU = &in.HeightU
		case "weight_kg":
			f.WeightKG = in.WeightKG
		}
	}
}
