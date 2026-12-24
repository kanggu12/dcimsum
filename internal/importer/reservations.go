package importer

// The units of racks that are reserved, into a file and back, and as a spreadsheet.

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// RackReservation is units of a rack that are reserved for something.
type RackReservation struct {
	// Site and Room may be left out when the rack's name is the only one of its name.
	Site         string   `json:"site,omitempty"`
	Room         string   `json:"room,omitempty"`
	Rack         string   `json:"rack"`
	Name         string   `json:"name" doc:"What the units are reserved for."`
	PositionU    int64    `json:"position_u" doc:"The lowest unit."`
	HeightU      int64    `json:"height_u,omitempty" doc:"How many units; 1 when left out."`
	Face         string   `json:"face,omitempty"`
	FullDepth    *bool    `json:"full_depth,omitempty" doc:"Both faces of the units; left out, it is so."`
	Devices      int64    `json:"devices,omitempty" doc:"How many devices are to come."`
	DeviceU      int64    `json:"device_u,omitempty" doc:"How many units high each of them is."`
	DeviceBays   int64    `json:"device_bays,omitempty" doc:"How many of them share their units side by side."`
	DeviceName   string   `json:"device_name,omitempty" doc:"The name of the first of them; the others count on from it."`
	Kind         string   `json:"kind,omitempty"`
	Manufacturer string   `json:"manufacturer,omitempty"`
	Model        string   `json:"model,omitempty"`
	PowerW       *int64   `json:"power_w,omitempty" doc:"What they draw together, in watts."`
	WeightKG     *float64 `json:"weight_kg,omitempty" doc:"What they weigh together, in kilograms."`
	Until        string   `json:"until,omitempty" doc:"The last day it is reserved for, as 2027-03-31."`
	Note         string   `json:"note,omitempty"`
	KeptBy       string   `json:"kept_by,omitempty" doc:"Whom it is reserved for."`
}

func (r *RackReservation) key() string {
	return strings.Trim(r.Site+"/"+r.Room+"/"+r.Rack+" U"+strconv.FormatInt(r.PositionU, 10)+" "+r.Name, "/ ")
}

// rackReservations keeps the reservations of the file, each in its rack. They come after the devices: one that a part
// of its devices came for already is taken as it is. No source that is followed has them.
func (a *applier) rackReservations(d *Document) error {
	if a.f != nil {
		return nil
	}
	for i := range d.RackReservations {
		r := &d.RackReservations[i]
		key := r.key()
		rack, err := a.st.RackIDByName(a.ctx, a.tx, r.Site, r.Room, r.Rack)
		if err != nil {
			a.unknown("rack_reservation", key, "rack", "rack", r.Rack, err)
			continue
		}
		in := model.RackReservationInput{RackID: rack, Name: r.Name, PositionU: r.PositionU, HeightU: max(r.HeightU, 1), Face: r.Face, FullDepth: r.FullDepth == nil || *r.FullDepth,
			Devices: r.Devices, DeviceU: r.DeviceU, DeviceBays: max(r.DeviceBays, 1), DeviceName: r.DeviceName, Kind: r.Kind, Manufacturer: r.Manufacturer, Model: r.Model,
			PowerW: r.PowerW, WeightKG: r.WeightKG, Until: orNil(r.Until), Note: r.Note, KeptBy: r.KeptBy}
		if in.Face == "" {
			in.Face = "front"
		}
		if in.Kind == "" {
			in.Kind = "server"
		}
		_, _, err = a.put("rack_reservation", key, source{},
			func() (int64, error) { return a.st.RackReservationID(a.ctx, a.tx, rack, r.PositionU, r.Name) },
			func() (int64, error) { return a.st.CreateRackReservation(a.ctx, a.tx, &in, true) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetRackReservation(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.RackReservationInput, nil
			},
			func(id, version int64) error { return a.st.UpdateRackReservation(a.ctx, a.tx, id, version, &in) }, &in)
		if err != nil {
			return err
		}
	}
	return nil
}

// reservationsOf are reservations as a file has them, by room and rack and from the bottom up.
func reservationsOf(list []model.RackReservation, sites map[int64]string) []RackReservation {
	out := make([]RackReservation, len(list))
	for i := range list {
		r := &list[i]
		out[i] = RackReservation{Site: sites[r.RoomID], Room: r.RoomName, Rack: r.RackName, Name: r.Name, PositionU: r.PositionU, HeightU: r.HeightU, Face: r.Face, FullDepth: &r.FullDepth,
			Devices: r.Devices, DeviceU: r.DeviceU, DeviceBays: r.DeviceBays, DeviceName: r.DeviceName, Kind: r.Kind, Manufacturer: r.Manufacturer, Model: r.Model,
			PowerW: r.PowerW, WeightKG: r.WeightKG, Until: deref(r.Until), Note: r.Note, KeptBy: r.KeptBy}
	}
	return out
}

// exportReservations writes the reservations into the file, or those of one room.
func exportReservations(ctx context.Context, st *store.Store, q store.Querier, d *Document, roomID int64) error {
	list, err := st.ListRackReservations(ctx, q, store.ReservationFilter{RoomID: roomID})
	if err != nil {
		return err
	}
	sites, err := st.SiteNames(ctx, q)
	if err != nil {
		return err
	}
	d.RackReservations = reservationsOf(list, sites)
	// Where they are, and not when they end, so that two exports of the same are the same file.
	slices.SortStableFunc(d.RackReservations, func(x, y RackReservation) int {
		if c := cmpText(x.Site+"\x00"+x.Room+"\x00"+x.Rack, y.Site+"\x00"+y.Room+"\x00"+y.Rack); c != 0 {
			return c
		}
		return int(x.PositionU - y.PositionU)
	})
	return nil
}

// reservationColumns are the columns of a sheet of reservations.
var reservationColumns = []struct {
	name  string
	width int
	get   func(r *model.RackReservation, site string) any
}{
	{"name", 28, func(r *model.RackReservation, _ string) any { return r.Name }},
	{"site", 16, func(_ *model.RackReservation, site string) any { return site }},
	{"room", 16, func(r *model.RackReservation, _ string) any { return r.RoomName }},
	{"rack", 12, func(r *model.RackReservation, _ string) any { return r.RackName }},
	{"position_u", 11, func(r *model.RackReservation, _ string) any { return r.PositionU }},
	{"height_u", 9, func(r *model.RackReservation, _ string) any { return r.HeightU }},
	{"open_u", 9, func(r *model.RackReservation, _ string) any { return r.OpenU }},
	{"face", 7, func(r *model.RackReservation, _ string) any {
		if r.FullDepth {
			return "both"
		}
		return r.Face
	}},
	{"devices", 9, func(r *model.RackReservation, _ string) any { return r.Devices }},
	{"device_u", 9, func(r *model.RackReservation, _ string) any { return r.DeviceU }},
	{"device_name", 16, func(r *model.RackReservation, _ string) any { return r.DeviceName }},
	{"manufacturer", 16, func(r *model.RackReservation, _ string) any { return r.Manufacturer }},
	{"model", 20, func(r *model.RackReservation, _ string) any { return r.Model }},
	{"power_w", 9, func(r *model.RackReservation, _ string) any {
		if r.PowerW == nil {
			return nil
		}
		return *r.PowerW
	}},
	{"weight_kg", 10, func(r *model.RackReservation, _ string) any { return floatOf(r.WeightKG) }},
	{"until", 12, func(r *model.RackReservation, _ string) any { return deref(r.Until) }},
	{"kept_by", 16, func(r *model.RackReservation, _ string) any { return r.KeptBy }},
	{"note", 32, func(r *model.RackReservation, _ string) any { return r.Note }},
}

// WriteReservations writes reservations as a sheet, "csv" or "xlsx", or with "json" as a dcimsum file that has them
// alone, which an import takes back. sites names the site of each room.
func WriteReservations(w io.Writer, format string, list []model.RackReservation, sites map[int64]string, now time.Time) error {
	if format == "json" {
		e := json.NewEncoder(w)
		e.SetIndent("", "  ")
		return e.Encode(&Document{Format: Format, Version: Version, ExportedAt: now.UTC().Format(time.RFC3339), RackReservations: reservationsOf(list, sites)})
	}
	names, widths := make([]string, len(reservationColumns)), make([]int, len(reservationColumns))
	for i, c := range reservationColumns {
		names[i], widths[i] = c.name, c.width
	}
	row := func(i int) []any {
		out := make([]any, len(reservationColumns))
		for j, c := range reservationColumns {
			out[j] = c.get(&list[i], sites[list[i].RoomID])
		}
		return out
	}
	if format == "xlsx" {
		return writeXLSX(w, "Reservations", names, widths, len(list), row)
	}
	return writeCSV(w, names, len(list), row)
}
