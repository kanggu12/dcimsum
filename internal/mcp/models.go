package mcp

import (
	"context"
	"maps"
	"net/http"
	"strings"
)

// modelTools read what is known of device models, in use here or in the library in the server, enter what
// one is like, and put it into its devices.
func modelTools() []*tool {
	return []*tool{
		define("list_models", "List models",
			"Lists the models devices are recorded with, the most used first, with how many devices are of each, its height, weight and power, the days it is sold and supported until, and what its devices lack. With library it looks in the library of models that comes with dcimsum instead, for one that no device here is of.",
			reads, viewer, listModels),
		define("get_model", "Get a model",
			"Gives all that is known of one model, by the name people or the machine itself use for it: height in units, depth, weight, the most power it draws and the most its devices here drew in the last 30 days, power inlets and ports. from says where each value is from: own (entered here), devices (as most of its devices are) or library. When it is not known, likely has the models of the library that it may be.",
			reads, viewer, getModel),
		define("update_model", "Enter what a model is like",
			"Enters what a model is like, once for all its devices: height, weight, power, ports, and the days it is sold and supported until. What is left out stays as it was entered. What is entered goes before the library. From the day its support ends every device of it has an issue. An empty text takes a day away, and 0 a weight, a power or a number of inlets.",
			repeats, operator, updateModel),
		define("fill_model_devices", "Put a model's values into its devices",
			"Puts what is known of a model into the devices of it that lack it or have it otherwise, as fields says. With dry_run it says which devices would change and changes nothing. A new height is left out where the device would not fit.",
			repeats, operator, fillModelDevices),
	}
}

// modelPort is a line of a model's ports.
type modelPort struct {
	Group string `json:"group" enum:"network,console,inlet,outlet,front,rear" doc:"What they are for: network, console, inlet (power in), outlet (power out), or front and rear of a patch panel."`
	Names string `json:"names" minLength:"1" doc:"Their names, those that count on in one: Ethernet1/[1-48]."`
	Type  string `json:"type,omitempty" doc:"What plugs in, by NetBox's name for it, such as 10gbase-t."`
}

// modelFacts is all that is known of a model, as the API has it.
type modelFacts struct {
	Manufacturer string            `json:"manufacturer"`
	Model        string            `json:"model"`
	PartNumber   string            `json:"part_number"`
	Devices      int64             `json:"devices"`
	Kind         string            `json:"kind"`
	HeightU      *int64            `json:"height_u"`
	FullDepth    *bool             `json:"full_depth"`
	Bays         int64             `json:"bays"`
	WeightKG     *float64          `json:"weight_kg"`
	MaxWatts     *int64            `json:"max_watts"`
	SeenWatts    *int64            `json:"seen_watts"`
	PowerInlets  *int64            `json:"power_inlets"`
	PDUOutlets   *int64            `json:"pdu_outlets"`
	PanelPorts   *int64            `json:"panel_ports"`
	Airflow      string            `json:"airflow"`
	Ports        []modelPort       `json:"ports"`
	From         map[string]string `json:"from"`
	Library      *libraryModel     `json:"library"`
	Likely       []libraryModel    `json:"likely"`
	EndOfSale    *string           `json:"end_of_sale"`
	EndOfSupport *string           `json:"end_of_support"`
}

// libraryModel is a model of the library.
type libraryModel struct {
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
	PartNumber   string   `json:"part_number"`
	Kind         string   `json:"kind"`
	HeightU      *int64   `json:"height_u"`
	WeightKG     *float64 `json:"weight_kg"`
	MaxWatts     *int64   `json:"max_watts"`
	PowerInlets  *int64   `json:"power_inlets"`
}

// fill puts what is known of a new device's model into the record of it. What was given for the device is
// written over it after.
func (m *modelFacts) fill(it map[string]any, bays int64) {
	it["recorded_manufacturer"] = m.Manufacturer
	if m.Kind != "" {
		it["kind"] = m.Kind
	}
	if m.HeightU != nil {
		it["height_u"] = *m.HeightU
	}
	if m.FullDepth != nil {
		it["full_depth"] = *m.FullDepth
	}
	if m.Bays > 1 && bays == 0 {
		it["bays"] = m.Bays
	}
	if m.WeightKG != nil {
		it["weight_kg"] = *m.WeightKG
	}
	for name, v := range map[string]*int64{"power_inlets": m.PowerInlets, "pdu_outlets": m.PDUOutlets, "panel_ports": m.PanelPorts} {
		if v != nil {
			it[name] = *v
		}
	}
}

// modelRow is a model as the list has it. Own is what was entered here for it, kept as it came: a change of
// one field sends the rest back as it was.
type modelRow struct {
	ID           int64          `json:"id,omitempty"`
	Version      int64          `json:"version,omitempty"`
	Manufacturer string         `json:"manufacturer"`
	Model        string         `json:"model"`
	Kind         string         `json:"kind"`
	Devices      int64          `json:"devices"`
	HeightU      *int64         `json:"height_u"`
	WeightKG     *float64       `json:"weight_kg"`
	MaxWatts     *int64         `json:"max_watts"`
	SeenWatts    *int64         `json:"seen_watts"`
	PowerInlets  *int64         `json:"power_inlets"`
	EndOfSale    *string        `json:"end_of_sale"`
	EndOfSupport *string        `json:"end_of_support"`
	Unweighed    int64          `json:"unweighed"`
	OtherWeight  int64          `json:"other_weight"`
	OtherHeight  int64          `json:"other_height"`
	NoInlets     int64          `json:"no_inlets"`
	Unrecorded   int64          `json:"unrecorded"`
	Own          map[string]any `json:"own,omitempty"`
	// From is only looked at: one unit stands in the list for a height that nobody knows.
	From map[string]string `json:"from,omitempty"`
}

type listModelsInput struct {
	Query   string `json:"query,omitempty" maxLength:"200" doc:"Words in the maker, the model or the part number."`
	Kind    string `json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other"`
	Gaps    bool   `json:"gaps,omitempty" doc:"Only the models whose devices lack something that is known of the model, or have it otherwise."`
	Seen    bool   `json:"seen,omitempty" doc:"Also the models that devices with none on record say they are of; unrecorded counts them."`
	Library bool   `json:"library,omitempty" doc:"Look in the library of models instead of those in use. It needs a query."`
	Pages
}

func listModels(ctx context.Context, c *call, in *listModelsInput) (any, error) {
	if in.Library {
		if strings.TrimSpace(in.Query) == "" {
			return nil, wrong("query", "The library is looked in by a few letters of the model.")
		}
		var page paged[libraryModel]
		if err := c.get(ctx, "/device-models/library", query("q", in.Query, "limit", "200"), &page); err != nil {
			return nil, err
		}
		return &list{total: int64(len(page.Items)), rows: rows(cutTo(&in.Pages, page.Items)), offset: in.Offset, narrow: "limit and query"}, nil
	}
	var page paged[modelRow]
	if err := c.get(ctx, "/device-models", query("q", in.Query, "kind", in.Kind, "gaps", yes(in.Gaps), "seen", yes(in.Seen)), &page); err != nil {
		return nil, err
	}
	for i := range page.Items {
		m := &page.Items[i]
		if m.From["height_u"] == "" {
			m.HeightU = nil
		}
		m.Own, m.From = nil, nil
	}
	return &list{total: int64(len(page.Items)), rows: rows(cutTo(&in.Pages, page.Items)), offset: in.Offset, narrow: "limit and query"}, nil
}

type getModelInput struct {
	Model        string `json:"model" minLength:"1" maxLength:"255" doc:"The model, as people or the machine itself call it."`
	Manufacturer string `json:"manufacturer,omitempty" maxLength:"255" doc:"Its maker, in any of the names it goes by."`
}

func getModel(ctx context.Context, c *call, in *getModelInput) (any, error) {
	var f modelFacts
	if err := c.get(ctx, "/device-models/facts", query("model", in.Model, "manufacturer", in.Manufacturer), &f); err != nil {
		return nil, err
	}
	return f, nil
}

type updateModelInput struct {
	Model        string       `json:"model" minLength:"1" doc:"The model, as list_models names it."`
	Manufacturer string       `json:"manufacturer,omitempty" doc:"Its maker, where two makers have a model of the name."`
	Kind         *string      `json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other"`
	PartNumber   *string      `json:"part_number,omitempty"`
	HeightU      *int64       `json:"height_u,omitempty" minimum:"0" maximum:"100" doc:"The units one takes; 0 for one that stands along the rack."`
	FullDepth    *bool        `json:"full_depth,omitempty" doc:"Whether one takes both faces of the rack."`
	WeightKG     *float64     `json:"weight_kg,omitempty" minimum:"0" doc:"What one weighs, in kilograms; 0 for none entered."`
	MaxWatts     *int64       `json:"max_watts,omitempty" minimum:"0" doc:"The most power one draws, in watts; 0 for none entered."`
	PowerInlets  *int64       `json:"power_inlets,omitempty" minimum:"0" maximum:"32" doc:"How many power supplies with a cable of their own one has; 0 for none entered."`
	Airflow      *string      `json:"airflow,omitempty" enum:"front-to-rear,rear-to-front,left-to-right,right-to-left,side-to-rear,rear-to-side,bottom-to-top,top-to-bottom,passive,mixed"`
	Ports        *[]modelPort `json:"ports,omitempty" doc:"Its ports, in place of those entered before; an empty list for those of the library."`
	Library      *string      `json:"library,omitempty" doc:"The model of the library that it is, as Dell/PowerEdge R760, when its own names do not lead there; empty for none."`
	EndOfSale    *string      `json:"end_of_sale,omitempty" doc:"The day its maker stops selling it, as 2027-03-31; empty for none."`
	EndOfSupport *string      `json:"end_of_support,omitempty" doc:"The last day its maker supports it, as 2027-03-31; empty for none."`
}

// set is what was given, by the names of the API; nil is a value to take away.
func (in *updateModelInput) set() (map[string]any, error) {
	out := map[string]any{}
	for name, v := range map[string]*string{"kind": in.Kind, "part_number": in.PartNumber, "airflow": in.Airflow, "end_of_sale": in.EndOfSale, "end_of_support": in.EndOfSupport} {
		if v != nil {
			if out[name] = strings.TrimSpace(*v); out[name] == "" {
				out[name] = nil
			}
		}
	}
	// No units is a height, and nothing weighs nothing.
	if in.HeightU != nil {
		out["height_u"] = *in.HeightU
	}
	if in.FullDepth != nil {
		out["full_depth"] = *in.FullDepth
	}
	if in.WeightKG != nil {
		if out["weight_kg"] = *in.WeightKG; *in.WeightKG == 0 {
			out["weight_kg"] = nil
		}
	}
	for name, v := range map[string]*int64{"max_watts": in.MaxWatts, "power_inlets": in.PowerInlets} {
		if v != nil {
			if out[name] = *v; *v == 0 {
				out[name] = nil
			}
		}
	}
	if in.Ports != nil {
		out["ports"] = *in.Ports
	}
	if in.Library != nil {
		maker, name, ok := strings.Cut(*in.Library, "/")
		switch {
		case strings.TrimSpace(*in.Library) == "":
			out["library_manufacturer"], out["library_model"] = nil, nil
		case !ok:
			return nil, wrong("library", "The maker and the model are written with a slash between them, as Dell/PowerEdge R760.")
		default:
			out["library_manufacturer"], out["library_model"] = strings.TrimSpace(maker), strings.TrimSpace(name)
		}
	}
	return out, nil
}

// modelNamed is a model of the list by its name, or a new one that nothing was entered of yet.
func (c *call) modelNamed(ctx context.Context, maker, name string) (*modelRow, error) {
	var page paged[modelRow]
	if err := c.get(ctx, "/device-models", nil, &page); err != nil {
		return nil, err
	}
	maker, name = strings.TrimSpace(maker), strings.TrimSpace(name)
	var found []*modelRow
	for i := range page.Items {
		if m := &page.Items[i]; same(m.Model, name) && (maker == "" || same(m.Manufacturer, maker)) {
			found = append(found, m)
		}
	}
	switch len(found) {
	case 0:
		return &modelRow{Manufacturer: maker, Model: name}, nil
	case 1:
		return found[0], nil
	}
	return nil, wrong("manufacturer", name+" is a model of more than one maker: say which.")
}

func updateModel(ctx context.Context, c *call, in *updateModelInput) (any, error) {
	set, err := in.set()
	if err != nil {
		return nil, err
	}
	if len(set) == 0 {
		return nil, wrong("", "Nothing to change was given.")
	}
	one, err := c.modelNamed(ctx, in.Manufacturer, in.Model)
	if err != nil {
		return nil, err
	}
	// What was entered before, with what was given over it.
	body := map[string]any{"end_of_sale": one.EndOfSale, "end_of_support": one.EndOfSupport}
	maps.Copy(body, one.Own)
	maps.Copy(body, set)
	maps.DeleteFunc(body, func(_ string, v any) bool { return v == nil })
	body["manufacturer"], body["model"] = one.Manufacturer, one.Model
	var out map[string]any
	if one.ID == 0 {
		err = c.post(ctx, "/device-models", body, &out)
	} else {
		err = c.send(ctx, http.MethodPut, byID("/device-models", one.ID), nil, one.Version, body, &out)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

type fillModelInput struct {
	Model        string   `json:"model" minLength:"1" doc:"The model, as list_models names it."`
	Manufacturer string   `json:"manufacturer,omitempty" doc:"Its maker, where two makers have a model of the name."`
	Fields       []string `json:"fields" minItems:"1" enum:"weight,other_weight,height,inlets,model" doc:"weight: into devices with none; other_weight: into those with another; height: into those with another; inlets: the number of power inlets, into devices with none; model: the maker and the model, into devices with none on record that say they are of it."`
	DryRun       bool     `json:"dry_run,omitempty" doc:"Change nothing, and say what would change."`
}

// filledModel is what became of the devices of a model.
type filledModel struct {
	Items []filledDevice `json:"changed"`
	Left  []filledDevice `json:"left,omitempty"`
}

type filledDevice struct {
	Name      string `json:"name"`
	RackName  string `json:"rack_name,omitempty"`
	PositionU *int64 `json:"position_u,omitempty"`
	Changes   []struct {
		Field string `json:"field"`
		From  string `json:"from,omitempty"`
		To    string `json:"to"`
	} `json:"changes"`
	Why string `json:"why,omitempty"`
}

func fillModelDevices(ctx context.Context, c *call, in *fillModelInput) (any, error) {
	one, err := c.modelNamed(ctx, in.Manufacturer, in.Model)
	if err != nil {
		return nil, err
	}
	var out struct {
		Items []filledDevice `json:"items"`
		Left  []filledDevice `json:"left"`
	}
	if err := c.post(ctx, "/device-models/fill", map[string]any{"manufacturer": one.Manufacturer, "model": one.Model, "fields": in.Fields, "dry_run": in.DryRun}, &out); err != nil {
		return nil, err
	}
	return filledModel{out.Items, out.Left}, nil
}
