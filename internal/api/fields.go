package api

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// FieldFilters narrow a list of devices or racks by their custom fields.
type FieldFilters struct {
	Field []string `query:"field,explode" maxItems:"20" maxLength:"300" nullable:"false" doc:"Only those whose custom field is so, as cost_center=4711: the key of the field (/fields), then = for the value in any case, != for any other or none, ~ for text that has it in it, or >= and <= for a number or a day. cost_center= is those without a value and cost_center!= those with one. Given several times, all have to hold."`
}

// CustomFieldChange is a replaced definition of a custom field.
type CustomFieldChange struct {
	ID         int64  `path:"id" minimum:"1"`
	IfMatch    string `header:"If-Match" doc:"The version the change is made from. Required."`
	WithValues bool   `query:"with_values" doc:"Take the values away that the field cannot have any more: those of a choice that is left out, and of devices or racks that have the field no more. Without it a change that would do so is refused, with how many there are."`
	Body       model.CustomFieldWrite
}

// CustomFieldDelete is a deletion of one.
type CustomFieldDelete struct {
	ID         int64  `path:"id" minimum:"1"`
	IfMatch    string `header:"If-Match" doc:"The version being deleted. Required."`
	WithValues bool   `query:"with_values" doc:"Delete its values too. Without it a field that a device or a rack has a value in is not deleted."`
}

// registerFields declares the custom fields: what a company writes down of its devices and racks beside what there is
// a field for. Everyone reads what the fields are, as their values are on every device; an admin says what there are.
func (s *Server) registerFields(api huma.API) {
	type FieldsInput struct {
		Counts bool `query:"counts" doc:"With each how many devices and racks have a value in it."`
	}
	huma.Register(api, op("listCustomFields", http.MethodGet, "/fields", viewer, "List the custom fields of devices and racks, in their order", "Custom fields"),
		func(ctx context.Context, in *FieldsInput) (*List[model.CustomField], error) {
			v, err := s.store.ListCustomFields(ctx, s.store.Read(), in.Counts)
			return listOf(s, ctx, v, err)
		})
	(&resource[model.CustomFieldWrite, model.CustomField]{
		entity: "custom_field", noun: "CustomField", path: "/fields", tag: "Custom fields",
		get: s.store.GetCustomField, create: s.store.CreateCustomField,
		name:    func(f *model.CustomField) string { return f.Name },
		version: func(f *model.CustomField) int64 { return f.Version },
		read:    viewer, write: admin,
	}).register(s, api)

	// The devices and racks whose values went with a change are at another version, and open pages read them again.
	tell := func(t *store.FieldTouched) {
		s.events.ChangedAll("device", t.Devices)
		s.events.ChangedAll("rack", t.Racks)
	}
	up := op("updateCustomField", http.MethodPut, "/fields/{id}", admin, "Replace a custom field", "Custom fields")
	up.Description += " Its key never changes, and what it is only while nothing has a value in it. The devices and racks that have a choice with a new name (renamed) get that name."
	huma.Register(api, up, func(ctx context.Context, in *CustomFieldChange) (*One[model.CustomField], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.CustomField
		var touched *store.FieldTouched
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetCustomField(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			if touched, err = s.store.UpdateCustomField(ctx, tx, in.ID, version, &in.Body, in.WithValues); err != nil {
				return nil, err
			}
			if out, err = s.store.GetCustomField(ctx, tx, in.ID); err != nil {
				return nil, err
			}
			return &edit{Action: "update", Entity: "custom_field", ID: in.ID, Summary: out.Name, Before: before, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		tell(touched)
		return &One[model.CustomField]{ETag: etag(out.Version), Body: out}, nil
	})

	del := op("deleteCustomField", http.MethodDelete, "/fields/{id}", admin, "Delete a custom field", "Custom fields")
	del.DefaultStatus = http.StatusNoContent
	huma.Register(api, del, func(ctx context.Context, in *CustomFieldDelete) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var touched *store.FieldTouched
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			// With how many had a value in it, which the log says then.
			before, err := s.store.GetCustomField(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			if touched, err = s.store.DeleteCustomField(ctx, tx, in.ID, version, in.WithValues); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "custom_field", ID: in.ID, Summary: before.Name, Before: before}, nil
		})
		if err != nil {
			return nil, err
		}
		tell(touched)
		return nil, nil
	})

	type OrderInput struct {
		Body struct {
			IDs []int64 `json:"ids" minItems:"1" maxItems:"60" uniqueItems:"true" nullable:"false" doc:"The id of every custom field, in the order they are to stand in."`
		}
	}
	huma.Register(api, op("orderCustomFields", http.MethodPost, "/fields/order", admin, "Put the custom fields in another order", "Custom fields"),
		func(ctx context.Context, in *OrderInput) (*List[model.CustomField], error) {
			var out []model.CustomField
			_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				names := func() (all []string, err error) {
					if out, err = s.store.ListCustomFields(ctx, tx, false); err != nil {
						return nil, err
					}
					for _, f := range out {
						all = append(all, f.Name)
					}
					return all, nil
				}
				before, err := names()
				if err != nil {
					return nil, err
				}
				if err := s.store.OrderCustomFields(ctx, tx, in.Body.IDs); err != nil {
					return nil, err
				}
				after, err := names()
				if err != nil {
					return nil, err
				}
				return &edit{Action: "order", Entity: "custom_field", Summary: fewNames(after, "custom fields"),
					Before: map[string][]string{"order": before}, After: map[string][]string{"order": after}}, nil
			})
			return listOf(s, ctx, out, err)
		})
}
