package mcp

import (
	"context"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// definitionTools say how to read the SNMP devices that dcimsum has no list of their maker for: what each object
// is, found by looking at what one answers and tried on it.
func definitionTools() []*tool {
	return []*tool{
		define("list_snmp_definitions", "List how unlisted SNMP devices are read",
			"Lists the definitions of SNMP devices that dcimsum has no list of their maker for, with the devices each is for; or one of them with all of its entries. With facts, also what an object can be in one, its unit and the words of a state.",
			reads, operator, listDefinitions),
		define("walk_snmp", "Look at what a device answers over SNMP",
			"Reads what a device answers below a place in its tree, 200 values at most, and where to go on. 1.3.6.1.4.1 is where makers have what is their own. A device is asked one such thing at a time.",
			reads|outside, admin, walkSNMP),
		define("try_snmp_definition", "Try an SNMP definition on a device",
			"Asks a device for what the entries of a definition name and says what came back and what it was read as, or why it was nothing. Give the name of a stored one or the entries. Nothing is stored.",
			reads|outside, admin, tryDefinition),
		define("save_snmp_definition", "Save an SNMP definition",
			"Adds a definition, or puts new entries, a new sysObjectID or other devices into the one of that name. The devices it is for are read by it from their next collection on.",
			repeats, admin, saveDefinition),
		define("delete_snmp_definition", "Delete an SNMP definition",
			"Deletes a definition. What its devices said stays until their next collection.",
			destroys|repeats, admin, deleteDefinition),
	}
}

func (c *call) definitions(ctx context.Context) ([]model.SNMPDefinition, error) {
	var page paged[model.SNMPDefinition]
	err := c.get(ctx, "/snmp/definitions", nil, &page)
	return page.Items, err
}

// definition finds one by its name or id.
func (c *call) definition(ctx context.Context, name string) (*model.SNMPDefinition, error) {
	all, err := c.definitions(ctx)
	if err != nil {
		return nil, err
	}
	return pick("definition", "definition", name, all, func(d *model.SNMPDefinition) int64 { return d.ID },
		func(d *model.SNMPDefinition) bool { return same(d.Name, strings.TrimSpace(name)) }, func(d *model.SNMPDefinition) string { return d.Name })
}

type listDefinitionsInput struct {
	Definition string `json:"definition,omitempty" doc:"Only this one, by name or id, with its entries."`
	Facts      bool   `json:"facts,omitempty" doc:"Also what an object can be."`
}

func listDefinitions(ctx context.Context, c *call, in *listDefinitionsInput) (any, error) {
	out := map[string]any{}
	if in.Definition != "" {
		d, err := c.definition(ctx, in.Definition)
		if err != nil {
			return nil, err
		}
		out["definition"] = d
	} else {
		all, err := c.definitions(ctx)
		if err != nil {
			return nil, err
		}
		rows := make([]map[string]any, len(all))
		for i, d := range all {
			names := make([]string, len(d.Devices))
			for k, v := range d.Devices {
				names[k] = v.Name
			}
			rows[i] = map[string]any{"name": d.Name, "description": d.Description, "object_id": d.ObjectID, "entries": len(d.Entries), "fits": d.Fits, "picked": names}
		}
		out["definitions"] = rows
	}
	if in.Facts {
		var page paged[map[string]any]
		if err := c.get(ctx, "/snmp/facts", nil, &page); err != nil {
			return nil, err
		}
		out["facts"] = page.Items
	}
	return out, nil
}

type walkSNMPInput struct {
	Device string `json:"device" minLength:"1" doc:"By name or id."`
	OID    string `json:"oid,omitempty" default:"1.3.6.1.4.1" doc:"Where in the tree to look."`
	After  string `json:"after,omitempty" doc:"next of the last answer, to go on after it."`
}

func walkSNMP(ctx context.Context, c *call, in *walkSNMPInput) (any, error) {
	d, err := c.device(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	if in.OID == "" {
		in.OID = "1.3.6.1.4.1"
	}
	var v model.SNMPWalk
	if err := c.post(ctx, "/snmp/walk", map[string]any{"device_id": d.ID, "oid": in.OID, "after": in.After}, &v); err != nil {
		return nil, err
	}
	return map[string]any{"device": d.Name, "values": v.Values, "next": v.Next}, nil
}

type tryDefinitionInput struct {
	Device     string            `json:"device" minLength:"1" doc:"By name or id."`
	Definition string            `json:"definition,omitempty" doc:"A stored one, by name or id."`
	Entries    []model.SNMPEntry `json:"entries,omitempty" nullable:"false" maxItems:"60" doc:"What to try instead of a stored one."`
}

func tryDefinition(ctx context.Context, c *call, in *tryDefinitionInput) (any, error) {
	entries := in.Entries
	if len(entries) == 0 {
		if in.Definition == "" {
			return nil, wrong("entries", "Give the entries, or the name of a stored definition.")
		}
		d, err := c.definition(ctx, in.Definition)
		if err != nil {
			return nil, err
		}
		entries = d.Entries
	}
	d, err := c.device(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	var v model.SNMPTryResult
	if err := c.post(ctx, "/snmp/try", map[string]any{"device_id": d.ID, "entries": entries}, &v); err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(entries))
	for i, e := range v.Entries {
		if i >= len(entries) {
			break
		}
		rows = append(rows, map[string]any{"fact": entries[i].Fact, "oid": entries[i].OID, "rows": e.Rows, "answers": e.Answers, "read_as": e.Read, "problem": e.Problem})
	}
	return map[string]any{"device": d.Name, "entries": rows, "short_values": v.Short, "error": v.Error}, nil
}

type saveDefinitionInput struct {
	Name        string            `json:"name" minLength:"1" maxLength:"100" doc:"Of a new one, or of the one to change."`
	Rename      string            `json:"rename,omitempty" maxLength:"100" doc:"Another name for it."`
	Description *string           `json:"description,omitempty" maxLength:"10000"`
	ObjectID    *string           `json:"object_id,omitempty" doc:"What the sysObjectID of the devices it is for begins with; empty when they are picked by hand alone."`
	Devices     *[]string         `json:"devices,omitempty" doc:"The devices it is for whatever their sysObjectID, by name or id: all of them, as those left out are let go."`
	Entries     []model.SNMPEntry `json:"entries,omitempty" nullable:"false" maxItems:"60" doc:"All of its entries, in place of the ones it had."`
}

func saveDefinition(ctx context.Context, c *call, in *saveDefinitionInput) (any, error) {
	all, err := c.definitions(ctx)
	if err != nil {
		return nil, err
	}
	var was *model.SNMPDefinition
	for i := range all {
		if same(all[i].Name, strings.TrimSpace(in.Name)) {
			was = &all[i]
		}
	}
	body := model.SNMPDefinitionInput{Name: in.Name}
	if was != nil {
		body = was.SNMPDefinitionInput
	}
	if in.Rename != "" {
		body.Name = in.Rename
	}
	if in.Description != nil {
		body.Description = *in.Description
	}
	if in.ObjectID != nil {
		body.ObjectID = *in.ObjectID
	}
	if len(in.Entries) > 0 {
		body.Entries = in.Entries
	}
	if in.Devices != nil {
		body.DeviceIDs = nil
		if len(*in.Devices) > 0 {
			found, err := c.devices(ctx, "devices", *in.Devices)
			if err != nil {
				return nil, err
			}
			for _, d := range found {
				body.DeviceIDs = append(body.DeviceIDs, d.ID)
			}
		}
	}
	if body.Entries == nil {
		body.Entries = []model.SNMPEntry{}
	}
	var got model.SNMPDefinition
	if was == nil {
		err = c.post(ctx, "/snmp/definitions", body, &got)
	} else {
		err = c.send(ctx, "PUT", byID("/snmp/definitions", was.ID), nil, was.Version, body, &got)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"saved": got}, nil
}

type deleteDefinitionInput struct {
	Definition string `json:"definition" minLength:"1" doc:"By name or id."`
}

func deleteDefinition(ctx context.Context, c *call, in *deleteDefinitionInput) (any, error) {
	d, err := c.definition(ctx, in.Definition)
	if err != nil {
		return nil, err
	}
	if err := c.send(ctx, "DELETE", byID("/snmp/definitions", d.ID), nil, d.Version, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": d.Name}, nil
}
