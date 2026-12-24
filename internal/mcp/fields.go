package mcp

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// fieldTools read and define the custom fields of devices and racks. Their values are arguments of the tools for those.
func fieldTools() []*tool {
	return []*tool{
		define("list_fields", "List custom fields",
			"Lists the fields that this installation has of its own for its devices and racks, such as a cost center: the key that fields and field take, the name people read, what a value is, its unit or its choices, and how many devices and racks have one.",
			reads, viewer, listFields),
		define("save_field", "Define a custom field",
			"Adds a custom field for devices, racks or both, or changes the one with this key: what is left out stays. rename gives a choice another name, on everything that has it too. A change that would take values away, by leaving out a choice or a target, says how many there are and changes nothing, unless with_values is set.",
			repeats, admin, saveField),
		define("delete_field", "Delete a custom field",
			"Deletes a custom field. When devices or racks have a value in it, it says how many and deletes nothing, unless with_values is set.",
			destroys, admin, deleteField),
	}
}

// FieldFilter narrows a list by custom fields.
type FieldFilter struct {
	Field []string `json:"field,omitempty" maxItems:"20" doc:"Only those whose custom field is so, as cost_center=4711, by the keys of list_fields: = for the value, != for any other or none, ~ for text in it, >= and <= for numbers and days; cost_center= is those without a value. All have to hold."`
}

type listFieldsInput struct{}

func listFields(ctx context.Context, c *call, _ *listFieldsInput) (any, error) {
	all, err := c.fields(ctx)
	if err != nil {
		return nil, err
	}
	return &list{total: int64(len(all)), rows: rows(all)}, nil
}

// customField is a field as the API has it.
type customField struct {
	ID          int64    `json:"id"`
	Version     int64    `json:"version"`
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Unit        string   `json:"unit,omitempty"`
	Description string   `json:"description,omitempty"`
	Targets     []string `json:"targets"`
	Choices     []string `json:"choices,omitempty"`
	Devices     int64    `json:"devices"`
	Racks       int64    `json:"racks"`
}

func (c *call) fields(ctx context.Context) ([]customField, error) {
	var page paged[customField]
	err := c.get(ctx, "/fields", query("counts", "true"), &page)
	return page.Items, err
}

// field finds one by its key or its name.
func (c *call) field(ctx context.Context, at, name string) (*customField, error) {
	all, err := c.fields(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(f customField) bool { return f.Key == strings.TrimSpace(name) })
	if i < 0 {
		i = slices.IndexFunc(all, func(f customField) bool { return same(f.Name, strings.TrimSpace(name)) })
	}
	if i < 0 {
		return nil, wrong(at, "There is no custom field "+strings.TrimSpace(name)+"; list_fields has them all.")
	}
	return &all[i], nil
}

type saveFieldInput struct {
	Key         string            `json:"key" minLength:"1" maxLength:"40" pattern:"^[a-z][a-z0-9_]*$" doc:"What scripts and files call it, in lower-case letters, digits and underscores. It never changes."`
	Name        *string           `json:"name,omitempty" maxLength:"100" doc:"What people read; a new field takes its key when it is left out."`
	Kind        *string           `json:"kind,omitempty" enum:"text,number,date,choice,boolean,link" doc:"What a value is; text for a new field when it is left out. It changes only while nothing has a value."`
	Unit        *string           `json:"unit,omitempty" maxLength:"20" doc:"What a number is of, as kW."`
	Description *string           `json:"description,omitempty" maxLength:"500" doc:"What goes in."`
	Targets     []string          `json:"targets,omitempty" enum:"device,rack" doc:"What has it; devices for a new field when it is left out."`
	Choices     []string          `json:"choices,omitempty" maxItems:"200" doc:"For a choice: all the values there are to pick, in their order."`
	Rename      map[string]string `json:"rename,omitempty" doc:"Choices that get another name: the old name and the new one. The new one may be left out of choices."`
	WithValues  bool              `json:"with_values,omitempty" doc:"Take the values away that the field cannot have any more."`
}

func saveField(ctx context.Context, c *call, in *saveFieldInput) (any, error) {
	all, err := c.fields(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(f customField) bool { return f.Key == in.Key })
	f := customField{Key: in.Key, Name: in.Key, Kind: "text", Targets: []string{"device"}}
	if i >= 0 {
		f = all[i]
	}
	for to, v := range map[*string]*string{&f.Name: in.Name, &f.Kind: in.Kind, &f.Unit: in.Unit, &f.Description: in.Description} {
		if v != nil {
			*to = *v
		}
	}
	if in.Targets != nil {
		f.Targets = in.Targets
	}
	if in.Choices != nil {
		f.Choices = in.Choices
	} else {
		// Where the choices are not all said, one that gets another name keeps its place.
		f.Choices = slices.Clone(f.Choices)
		for i, c := range f.Choices {
			if to := in.Rename[c]; to != "" {
				f.Choices[i] = to
			}
		}
	}
	body := map[string]any{"key": f.Key, "name": f.Name, "kind": f.Kind, "unit": f.Unit, "description": f.Description, "targets": f.Targets, "choices": append([]string{}, f.Choices...), "renamed": in.Rename}
	var out customField
	if i < 0 {
		delete(body, "renamed")
		if err := c.post(ctx, "/fields", body, &out); err != nil {
			return nil, err
		}
		return map[string]any{"added": out}, nil
	}
	if err := c.send(ctx, http.MethodPut, byID("/fields", f.ID), query("with_values", yes(in.WithValues)), f.Version, body, &out); err != nil {
		return nil, err
	}
	return map[string]any{"changed": out}, nil
}

type deleteFieldInput struct {
	Field      string `json:"field" doc:"The field, by its key or name."`
	WithValues bool   `json:"with_values,omitempty" doc:"Delete its values with it."`
}

func deleteField(ctx context.Context, c *call, in *deleteFieldInput) (any, error) {
	f, err := c.field(ctx, "field", in.Field)
	if err != nil {
		return nil, err
	}
	if err := c.send(ctx, http.MethodDelete, byID("/fields", f.ID), query("with_values", yes(in.WithValues)), f.Version, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": f.Name, "devices": f.Devices, "racks": f.Racks}, nil
}

// mergedFields are the custom fields of a record with some of them set: the API takes those of a record for all it has.
func mergedFields(record map[string]any, set model.FieldValues) {
	if set == nil {
		return
	}
	out := map[string]any{}
	if have, ok := record["fields"].(map[string]any); ok {
		for k, v := range have {
			out[k] = v
		}
	}
	for k, v := range set {
		out[k] = v
	}
	record["fields"] = out
}
