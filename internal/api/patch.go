package api

// The way a cable takes through patch panels, and labels to print for cables, racks and devices.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/labels"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// LabelsInput says which labels to draw, how large, and with what.
type LabelsInput struct {
	Cable  []int64 `query:"cable" maxItems:"500" uniqueItems:"true" doc:"Cables, a label for each end of each."`
	Rack   []int64 `query:"rack" maxItems:"500" uniqueItems:"true" doc:"Racks, a label each."`
	Device []int64 `query:"device" maxItems:"500" uniqueItems:"true" doc:"Devices, a label each."`
	// Sizes in millimeters, as the labels of a printer or a sheet are sold.
	WidthMM  float64 `query:"width_mm" minimum:"10" maximum:"300" default:"50" doc:"How wide a label is, in millimeters."`
	HeightMM float64 `query:"height_mm" minimum:"10" maximum:"300" default:"25" doc:"How tall a label is, in millimeters."`
	QR       bool    `query:"qr" doc:"Whether each label has a QR code of the page of what it is on."`
	// Base is where people open dcimsum, for the codes: the server's own public address when left
	// out.
	Base string `query:"base" maxLength:"500" doc:"The address dcimsum is opened at, as https://dcim.example.com, for the QR codes; the server's public address when left out."`
	Lang string `query:"lang" enum:"en,ko" default:"en" doc:"The language of the labels' few words of their own."`
	// A choice is kept in an address and lives longer than what was chosen.
	SkipMissing bool `query:"skip_missing" doc:"Leave out what was asked for and is gone, and name it in missing; without it one that is gone is an error and no label is drawn."`
}

// LabelSheet is the labels asked for, in the order asked for: each cable's two ends, then the
// racks, then the devices.
type LabelSheet struct {
	Items   []model.Label  `json:"items" nullable:"false"`
	Missing []LabelMissing `json:"missing,omitempty" doc:"With skip_missing, what was asked for and is not there any more."`
}

// LabelMissing is something a label was asked for that is gone.
type LabelMissing struct {
	Entity string `json:"entity" enum:"cable,rack,device"`
	ID     int64  `json:"id"`
}

// labelWords are the few words of a label that are no names.
var labelWords = map[string]map[string]string{
	"en": {"to": "to", "open": "other end not on record", "no_rack": "not in a rack", "row": "row %s"},
	"ko": {"to": "상대", "open": "상대 미등록", "no_rack": "랙 없음", "row": "%s열"},
}

func (s *Server) registerPatch(api huma.API) {
	type CableTraceInput struct {
		ID int64 `path:"id" minimum:"1"`
	}
	ct := op("traceCable", http.MethodGet, "/cables/{id}/trace", viewer, "Follow a cable through the patch panels it goes through, end to end", "Network")
	ct.Description += " The cables of the way in order, each from its near end to its far end. A patch panel with paired ports takes the way from a port to the other port of its pair; one without stops it."
	huma.Register(api, ct, func(ctx context.Context, in *CableTraceInput) (*One[model.Trace], error) {
		t, err := s.store.TraceCable(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &One[model.Trace]{Body: t}, nil
	})

	type PortTraceInput struct {
		ID   int64  `path:"id" minimum:"1"`
		Port string `query:"port" required:"true" minLength:"1" maxLength:"100" doc:"The port, in any spelling of its name."`
	}
	pt := op("tracePort", http.MethodGet, "/devices/{id}/trace", viewer, "Follow the cable in a port of a device to the far end of its way", "Network")
	pt.Description += " The way starts at the port. For a port of a patch panel with paired ports that has no cable, it is the way from the other port of the pair."
	huma.Register(api, pt, func(ctx context.Context, in *PortTraceInput) (*One[model.Trace], error) {
		t, err := s.store.TraceFrom(ctx, s.store.Read(), in.ID, in.Port)
		if errors.Is(err, store.ErrNotFound) {
			// The device may be there and the port empty: which of the two is said.
			if _, gone := s.store.GetDevice(ctx, s.store.Read(), in.ID); gone != nil {
				return nil, s.fail(ctx, gone)
			}
			return nil, problem(http.StatusNotFound, "not_found", "No cable is plugged into this port.")
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &One[model.Trace]{Body: t}, nil
	})

	lo := op("listLabels", http.MethodGet, "/labels", viewer, "Draw labels for cables, racks and devices, to print", "Network")
	lo.Description += " Each label is an SVG image of the size asked for, black on white. A cable's label says the cable's own label (or its number), and both its ends with the rack, the unit, the device and the port, its own end first."
	huma.Register(api, lo, func(ctx context.Context, in *LabelsInput) (*One[LabelSheet], error) {
		if len(in.Cable)*2+len(in.Rack)+len(in.Device) > 1000 {
			return nil, problem(http.StatusUnprocessableEntity, "too_many", "At most 1000 labels are drawn at once.")
		}
		base := strings.TrimRight(in.Base, "/")
		if in.QR {
			if base == "" {
				base = strings.TrimRight(s.cfg.PublicURL, "/")
			}
			if base == "" {
				return nil, fieldProblem("base", "required", "The server has no public address: say where dcimsum is opened, for the codes.")
			}
			if u, err := url.Parse(base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return nil, fieldProblem("base", "invalid", "An address that starts with http:// or https://.")
			}
		}
		out, err := s.drawLabels(ctx, in, base)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &One[LabelSheet]{Body: out}, nil
	})
}

// drawLabels draws the labels asked for, the codes leading to pages under base when it is set.
func (s *Server) drawLabels(ctx context.Context, in *LabelsInput, base string) (*LabelSheet, error) {
	q := s.store.Read()
	words := labelWords[in.Lang]
	if words == nil {
		words = labelWords["en"]
	}
	size := labels.Size{W: in.WidthMM, H: in.HeightMM}
	code := func(path string) string {
		if !in.QR {
			return ""
		}
		return base + path
	}
	out := &LabelSheet{Items: []model.Label{}}
	// gone notes what is not there any more, when the caller goes on without it.
	gone := func(entity string, id int64, err error) bool {
		if !in.SkipMissing || !errors.Is(err, store.ErrNotFound) {
			return false
		}
		out.Missing = append(out.Missing, LabelMissing{Entity: entity, ID: id})
		return true
	}
	add := func(entity string, id int64, side string, l labels.Label) error {
		svg, err := labels.SVG(l, size)
		if err != nil {
			return err
		}
		out.Items = append(out.Items, model.Label{Entity: entity, ID: id, Side: side, Name: l.Title, SVG: svg})
		return nil
	}
	// Where a device stands: its rack and unit, read once a device; nothing for one in no rack.
	places := map[int64]string{}
	place := func(id int64) (string, error) {
		if p, ok := places[id]; ok {
			return p, nil
		}
		d, err := s.store.GetDevice(ctx, q, id)
		if err != nil {
			return "", err
		}
		p := ""
		if d.RackID != nil {
			p = d.RackName
			if d.PositionU != nil {
				p += " U" + strconv.FormatInt(*d.PositionU, 10)
			}
		}
		places[id] = p
		return p, nil
	}
	for _, id := range in.Cable {
		c, err := s.store.GetCable(ctx, q, id)
		if gone("cable", id, err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		title := c.Label
		if title == "" {
			title = "#" + strconv.FormatInt(c.ID, 10)
		}
		// Each end has its own label, with its own end first and the other one after.
		end := func(e *model.CableEnd) (string, error) {
			p, err := place(e.DeviceID)
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(p + "  " + e.DeviceName + " " + e.Port), nil
		}
		a, err := end(&c.A)
		if err != nil {
			return nil, err
		}
		path := "/cables?cable=" + strconv.FormatInt(c.ID, 10)
		if c.B == nil {
			if err := add("cable", c.ID, "a", labels.Label{Title: title, Lines: []string{a, words["open"]}, QR: code(path)}); err != nil {
				return nil, err
			}
			continue
		}
		b, err := end(c.B)
		if err != nil {
			return nil, err
		}
		if err := add("cable", c.ID, "a", labels.Label{Title: title, Lines: []string{a, words["to"] + " " + b}, QR: code(path)}); err != nil {
			return nil, err
		}
		if err := add("cable", c.ID, "b", labels.Label{Title: title, Lines: []string{b, words["to"] + " " + a}, QR: code(path)}); err != nil {
			return nil, err
		}
	}
	for _, id := range in.Rack {
		r, err := s.store.GetRack(ctx, q, id)
		if gone("rack", id, err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		lines := []string{r.RoomName}
		if r.RowLabel != "" {
			lines[0] += ", " + fmt.Sprintf(words["row"], r.RowLabel)
		}
		lines = append(lines, strconv.FormatInt(r.HeightU, 10)+" U")
		if err := add("rack", r.ID, "", labels.Label{Title: r.Name, Lines: lines, QR: code("/racks/" + strconv.FormatInt(r.ID, 10))}); err != nil {
			return nil, err
		}
	}
	for _, id := range in.Device {
		d, err := s.store.GetDevice(ctx, q, id)
		if gone("device", id, err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		p, err := place(d.ID)
		if err != nil {
			return nil, err
		}
		// A device's own label says where it is, also that it is in no rack.
		if d.RackID == nil {
			p = words["no_rack"]
		} else if d.RoomName != "" {
			p = d.RoomName + "  " + p
		}
		lines := []string{p}
		// What it is: its model and serial as on record, or as collection saw them.
		what := strings.TrimSpace(strings.Join([]string{first(d.RecordedModel, d.Observed.Model), first(d.RecordedSerial, d.Observed.Serial)}, "  "))
		if what != "" {
			lines = append(lines, what)
		}
		if err := add("device", d.ID, "", labels.Label{Title: d.Name, Lines: lines, QR: code("/devices/" + strconv.FormatInt(d.ID, 10))}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// first is the first of some texts that is not empty.
func first(texts ...string) string {
	for _, t := range texts {
		if t != "" {
			return t
		}
	}
	return ""
}
