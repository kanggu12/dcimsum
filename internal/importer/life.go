package importer

// The days of models and the spare parts of rooms, into a file and back, and the days and the
// support contract of a device.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Model is what was entered of a model of device, once for all the devices of it. Its maker and its
// name are as the devices record them.
type Model struct {
	Ref          string `json:"-"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model"`
	EndOfSale    string `json:"end_of_sale,omitempty" doc:"The last day it is sold, written as 2027-03-31."`
	EndOfSupport string `json:"end_of_support,omitempty" doc:"The last day its maker supports it, written as 2027-03-31."`
	// What it is like itself. A model there already keeps what the file does not say of these.
	Kind                string             `json:"kind,omitempty"`
	PartNumber          string             `json:"part_number,omitempty"`
	HeightU             *int64             `json:"height_u,omitempty" doc:"The units one takes; 0 for one that stands along the rack."`
	FullDepth           *bool              `json:"full_depth,omitempty"`
	WeightKG            *float64           `json:"weight_kg,omitempty" doc:"In kilograms."`
	MaxWatts            *int64             `json:"max_watts,omitempty" doc:"The most one draws, in watts."`
	PowerInlets         *int64             `json:"power_inlets,omitempty"`
	Airflow             string             `json:"airflow,omitempty"`
	Ports               []model.ModelPorts `json:"ports,omitempty" nullable:"false" doc:"Its ports, those that count on in one line: Ethernet1/[1-48]."`
	LibraryManufacturer string             `json:"library_manufacturer,omitempty" doc:"The model of the library in the binary that it is, where somebody said so."`
	LibraryModel        string             `json:"library_model,omitempty"`
}

// spec puts what the file says of a model itself into what is kept of it.
func (m *Model) spec(in *model.ModelSpec) {
	for _, t := range []struct {
		to *string
		v  string
	}{{&in.Kind, m.Kind}, {&in.PartNumber, m.PartNumber}, {&in.Airflow, m.Airflow}} {
		if t.v != "" {
			*t.to = t.v
		}
	}
	in.HeightU, in.FullDepth, in.WeightKG = cmp.Or(m.HeightU, in.HeightU), cmp.Or(m.FullDepth, in.FullDepth), cmp.Or(m.WeightKG, in.WeightKG)
	in.MaxWatts, in.PowerInlets = cmp.Or(m.MaxWatts, in.MaxWatts), cmp.Or(m.PowerInlets, in.PowerInlets)
	if len(m.Ports) > 0 {
		in.Ports = m.Ports
	}
	if m.LibraryModel != "" {
		in.LibraryManufacturer, in.LibraryModel = m.LibraryManufacturer, m.LibraryModel
	}
}

// key names a model in problems and in the audit log, as people write it.
func (m *Model) key() string { return strings.TrimSpace(m.Manufacturer + " " + m.Model) }

// Spare is a spare part kept in a room.
type Spare struct {
	// Site may be left out when the room's name is the only one of its name.
	Site         string `json:"site,omitempty"`
	Room         string `json:"room"`
	Name         string `json:"name"`
	Manufacturer string `json:"manufacturer,omitempty"`
	PartNumber   string `json:"part_number,omitempty"`
	Quantity     int64  `json:"quantity" doc:"How many are kept."`
	Minimum      int64  `json:"minimum,omitempty" doc:"The fewest to keep."`
	Location     string `json:"location,omitempty" doc:"Where in the room they are kept."`
	Description  string `json:"description,omitempty"`
}

func (p *Spare) key() string { return strings.Trim(p.Site+"/"+p.Room+"/"+p.Name, "/") }

// life puts the days and the support contract the file has of a device into in. A day the file
// leaves empty is none, as for an address.
func (v *Device) life(in *model.DeviceLife, has func(string) bool) {
	if has("bought_on") {
		in.BoughtOn = orNil(v.BoughtOn)
	}
	if has("warranty_ends") {
		in.WarrantyEnds = orNil(v.WarrantyEnds)
	}
	if has("support_contract") {
		in.SupportContract = v.SupportContract
	}
	if has("support_number") {
		in.SupportNumber = v.SupportNumber
	}
}

// MoveDaysTo moves every day of the file by as many days as lie between the day it was written and
// today, a day written 2027-03-31. The example is written as of one day and loaded on another: a
// warranty that ends in six weeks in the file ends six weeks after it is loaded.
func (d *Document) MoveDaysTo(today string) {
	written, err := time.Parse(time.RFC3339, d.ExportedAt)
	if err != nil {
		return
	}
	by, ok := model.DaysBetween(written.UTC().Format(time.DateOnly), today)
	if !ok || by == 0 {
		return
	}
	move := func(day *string) {
		if t, err := time.Parse(time.DateOnly, *day); err == nil {
			*day = t.AddDate(0, 0, by).Format(time.DateOnly)
		}
	}
	for i := range d.Devices {
		move(&d.Devices[i].BoughtOn)
		move(&d.Devices[i].WarrantyEnds)
	}
	for i := range d.Models {
		move(&d.Models[i].EndOfSale)
		move(&d.Models[i].EndOfSupport)
	}
	for i := range d.RackReservations {
		move(&d.RackReservations[i].Until)
	}
}

// Excel counts days from 1899-12-30: a day typed into a cell of a workbook is stored as that count.
var excelEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

// dayOf reads a day of a sheet: 2027-03-31, with dots or slashes as in 2027.03.31 or 2027. 3. 31.,
// 20270331, or the count of days a workbook stores for a day cell. Day and month first, as in
// 03/31/2027, are refused: which is which cannot be told.
func dayOf(s string) (string, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "."))
	if n, err := strconv.ParseFloat(s, 64); err == nil && !strings.ContainsAny(s, "-/") {
		switch {
		case len(s) == 8 && n >= 19000101 && n <= 22001231:
			t, err := time.Parse("20060102", s)
			return t.Format(time.DateOnly), err == nil
		case n >= 1 && n < 110000:
			// Up to the year 2201; the hours of a day and time are dropped.
			return excelEpoch.AddDate(0, 0, int(n)).Format(time.DateOnly), true
		}
		return "", false
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '/' || r == '.' || r == ' ' })
	if len(parts) != 3 || len(parts[0]) != 4 {
		return "", false
	}
	var num [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return "", false
		}
		num[i] = n
	}
	t := time.Date(num[0], time.Month(num[1]), num[2], 0, 0, 0, 0, time.UTC)
	// A day that does not exist, as 2027-02-30, would come out as another one.
	if t.Year() != num[0] || int(t.Month()) != num[1] || t.Day() != num[2] {
		return "", false
	}
	return t.Format(time.DateOnly), true
}

// tableLife reads the days and the support contract of a device from a row of a sheet.
func tableLife(v *Device, set func(string, func(string) bool), bad func(field, value, message string)) {
	for field, dst := range map[string]*string{"bought_on": &v.BoughtOn, "warranty_ends": &v.WarrantyEnds} {
		set(field, func(s string) bool {
			day, ok := dayOf(s)
			if !ok {
				bad(field, s, fmt.Sprintf("%s is not a day: write it as 2027-03-31", short(s)))
				return false
			}
			*dst = day
			return true
		})
	}
	set("support_contract", func(s string) bool { v.SupportContract = s; return true })
	set("support_number", func(s string) bool { v.SupportNumber = s; return true })
}

// models keeps what the file says of each model. A model it says nothing of that is not kept here is
// passed over: there is nothing of it to keep. A source that is followed lists every model it has,
// so that a day it no longer has is taken away here too.
func (a *applier) models(d *Document) error {
	return each(a, d.Models, func(m Model) (bool, error) { return a.settled("device_model", m.key(), m.Ref, m) }, func(m Model) error {
		key := m.key()
		in := model.DeviceModelInput{Manufacturer: m.Manufacturer, Model: m.Model, EndOfSale: orNil(m.EndOfSale), EndOfSupport: orNil(m.EndOfSupport)}
		find := func() (int64, error) {
			return a.lookup("device_model", key, m.Ref, func() (int64, error) { return a.st.StoredModelID(a.ctx, a.tx, m.Manufacturer, m.Model) })
		}
		m.spec(&in.ModelSpec)
		if in.EndOfSale == nil && in.EndOfSupport == nil && !in.Said() {
			// Also one whose days were deleted here: there is nothing to say of it either.
			if _, err := find(); errors.Is(err, store.ErrNotFound) || errors.Is(err, errDeletedHere) {
				return nil
			}
		}
		// A file that is taken in once says nothing of what it leaves out.
		if a.f == nil {
			if id, err := find(); err == nil {
				was, err := a.st.GetStoredModel(a.ctx, a.tx, id)
				if err != nil {
					return err
				}
				in.ModelSpec = was.ModelSpec
				m.spec(&in.ModelSpec)
			}
		}
		src := source{ref: m.Ref, doc: m, said: says("manufacturer", m.Manufacturer, "model", m.Model, "end_of_sale", m.EndOfSale, "end_of_support", m.EndOfSupport,
			"part_number", m.PartNumber, "height_u", m.HeightU, "full_depth", m.FullDepth, "weight_kg", m.WeightKG, "airflow", m.Airflow)}
		_, _, err := a.put("device_model", key, src, find,
			func() (int64, error) { return a.st.CreateStoredModel(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetStoredModel(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.DeviceModelInput, nil
			},
			func(id, version int64) error { return a.st.UpdateStoredModel(a.ctx, a.tx, id, version, &in) }, &in)
		return err
	})
}

// spares keeps the spare parts of the file, each in its room. No source that is followed has them.
func (a *applier) spares(d *Document) error {
	if a.f != nil {
		return nil
	}
	for _, p := range d.Spares {
		key := p.key()
		roomID, err := a.roomID("spare", key, p.Site, p.Room)
		if err != nil {
			return err
		}
		if roomID == 0 {
			continue
		}
		in := model.SpareInput{RoomID: roomID, Name: p.Name, Manufacturer: p.Manufacturer, PartNumber: p.PartNumber, Quantity: p.Quantity,
			Minimum: p.Minimum, Location: p.Location, Description: p.Description}
		_, _, err = a.put("spare", key, source{},
			func() (int64, error) { return a.st.SpareIDByName(a.ctx, a.tx, roomID, p.Name) },
			func() (int64, error) { return a.st.CreateSpare(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetSpare(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.SpareInput, nil
			},
			func(id, version int64) error { return a.st.UpdateSpare(a.ctx, a.tx, id, version, &in) }, &in)
		if err != nil {
			return err
		}
	}
	return nil
}

// exportLife writes what was entered of models and the spare parts of the rooms into the file. Of one
// room, its spare parts, and the models of its devices.
func exportLife(ctx context.Context, st *store.Store, q store.Querier, d *Document, roomID int64) error {
	models, err := st.ListStoredModels(ctx, q)
	if err != nil {
		return err
	}
	ofRoom := map[string]bool{}
	for _, v := range d.Devices {
		ofRoom[strings.ToLower(v.Manufacturer+"\x00"+v.Model)] = true
	}
	for _, m := range models {
		if roomID != 0 && !ofRoom[strings.ToLower(m.Manufacturer+"\x00"+m.Model)] {
			continue
		}
		d.Models = append(d.Models, Model{Manufacturer: m.Manufacturer, Model: m.Model, EndOfSale: deref(m.EndOfSale), EndOfSupport: deref(m.EndOfSupport),
			Kind: m.Kind, PartNumber: m.PartNumber, HeightU: m.HeightU, FullDepth: m.FullDepth, WeightKG: m.WeightKG, MaxWatts: m.MaxWatts, PowerInlets: m.PowerInlets,
			Airflow: m.Airflow, Ports: m.Ports, LibraryManufacturer: m.LibraryManufacturer, LibraryModel: m.LibraryModel})
	}
	spares, err := st.ListSpares(ctx, q, store.SpareFilter{RoomID: roomID})
	if err != nil {
		return err
	}
	for _, p := range spares {
		d.Spares = append(d.Spares, Spare{Site: p.SiteName, Room: p.RoomName, Name: p.Name, Manufacturer: p.Manufacturer, PartNumber: p.PartNumber,
			Quantity: p.Quantity, Minimum: p.Minimum, Location: p.Location, Description: p.Description})
	}
	// In the order people look for them, so that two exports of the same are the same file.
	slices.SortStableFunc(d.Models, func(x, y Model) int {
		return cmpText(x.Model+"\x00"+x.Manufacturer, y.Model+"\x00"+y.Manufacturer)
	})
	return nil
}

// cmpText compares two texts without case, then with it.
func cmpText(x, y string) int {
	if c := strings.Compare(strings.ToLower(x), strings.ToLower(y)); c != 0 {
		return c
	}
	return strings.Compare(x, y)
}
