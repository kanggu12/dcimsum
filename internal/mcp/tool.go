package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// tool is one thing a client can call.
type tool struct {
	Name string
	// part is what it is about, for a client that asks for some of the tools.
	part string
	// reads is a tool that changes nothing: the ones offered to a caller who may only read.
	reads bool
	// role is the least role whose token the tool works with.
	role string
	// listed is how tools/list shows the tool, and listedReading how it does to a caller who may
	// only read. They are written once, as the list is asked for again and again.
	listed, listedReading json.RawMessage
	call                  func(ctx context.Context, c *call, args json.RawMessage) (any, error)
}

// hints tell a client what calling a tool means, for it to ask its user first or not.
type hints int

const (
	// reads changes nothing.
	reads hints = 1 << iota
	// destroys takes something away or stops something that runs.
	destroys
	// repeats does nothing more when it is done twice.
	repeats
	// outside talks to the machines themselves or to another service, not to the records alone.
	outside
)

// annotations write the hints as the protocol has them. All are written out, as what is left out
// means yes for some of them.
func (h hints) annotations(title string) map[string]any {
	return map[string]any{
		"title":           title,
		"readOnlyHint":    h&reads != 0,
		"destructiveHint": h&destroys != 0,
		"idempotentHint":  h&(repeats|reads) != 0,
		"openWorldHint":   h&outside != 0,
	}
}

// The roles, as the API names them.
const (
	viewer   = "viewer"
	operator = "operator"
	admin    = "admin"
	// orders is the role that may give orders to devices, which is a setting.
	orders = "orders"
)

// nothing is the arguments of a tool that takes none.
type nothing struct{}

// define makes a tool whose arguments are the fields of In. The schema that the client sees and
// the check of what it sends come from the same struct.
func define[In any](name, title, text string, h hints, role string, run func(ctx context.Context, c *call, in *In) (any, error)) *tool {
	reg := huma.NewMapRegistry("#/", huma.DefaultSchemaNamer)
	schema := huma.SchemaFromType(reg, reflect.TypeFor[In]())
	for schema.Ref != "" {
		schema = reg.SchemaFromRef(schema.Ref)
	}
	switch role {
	case viewer:
	case orders:
		// The API takes operators when the installation lets them, and says no to them otherwise.
		text += " Needs the admin role, or operator where the setting power.role says so."
		role = operator
	default:
		text += " Needs the " + role + " role."
	}
	b, err := marshal(map[string]any{
		"name": name, "title": title, "description": text,
		"inputSchema": plainSchema(reg, schema), "annotations": h.annotations(title),
	})
	if err != nil {
		panic(err)
	}
	return &tool{
		Name: name, reads: h&reads != 0, role: role, listed: b, listedReading: b,
		call: func(ctx context.Context, c *call, args json.RawMessage) (any, error) {
			in := new(In)
			if err := take(reg, schema, args, in); err != nil {
				var e *argError
				if errors.As(err, &e) && len(e.Fields) > 0 {
					e.Message = "The arguments are not right. " + takes(name, schema)
				}
				return nil, err
			}
			return run(ctx, c, in)
		},
	}
}

// takes says what a tool takes, for a model that called it by guess: which arguments it cannot do without, and the others.
func takes(name string, s *huma.Schema) string {
	must := slices.Sorted(slices.Values(s.Required))
	var may []string
	for p := range s.Properties {
		if !slices.Contains(must, p) {
			may = append(may, p)
		}
	}
	slices.Sort(may)
	switch {
	case len(must)+len(may) == 0:
		return name + " takes none."
	case len(must) == 0:
		return name + " may take " + strings.Join(may, ", ") + "."
	case len(may) == 0:
		return name + " takes " + strings.Join(must, ", ") + "."
	}
	return name + " takes " + strings.Join(must, ", ") + ", and may take " + strings.Join(may, ", ") + "."
}

// take checks the arguments of a call and reads them into in.
func take(reg huma.Registry, schema *huma.Schema, args json.RawMessage, in any) error {
	var v any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &v); err != nil {
			return wrong("", "The arguments are not JSON.")
		}
	}
	if v == nil {
		v = map[string]any{}
	}
	v = loosen(reg, schema, v)
	var res huma.ValidateResult
	huma.Validate(reg, schema, huma.NewPathBuffer(nil, 0), huma.ModeWriteToServer, v, &res)
	if len(res.Errors) > 0 {
		e := &argError{Message: "The arguments are not right."}
		for _, err := range res.Errors {
			f := argField{Message: err.Error()}
			if d, ok := err.(*huma.ErrorDetail); ok {
				f = argField{Field: d.Location, Message: d.Message}
			}
			e.Fields = append(e.Fields, f)
		}
		return e
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, in); err != nil {
		return wrong("", "The arguments are not right: "+err.Error()+".")
	}
	return nil
}

// loosen takes what a model means for what it wrote where there is no doubt: an id as a number
// where a name or an id goes, a number in quotes, and one value where a list goes.
func loosen(reg huma.Registry, s *huma.Schema, v any) any {
	for s.Ref != "" {
		s = reg.SchemaFromRef(s.Ref)
	}
	switch s.Type {
	case huma.TypeString:
		if n, ok := v.(float64); ok {
			return strconv.FormatFloat(n, 'f', -1, 64)
		}
	case huma.TypeInteger, huma.TypeNumber:
		if t, ok := v.(string); ok {
			if n, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
				return n
			}
		}
	case huma.TypeBoolean:
		if t, ok := v.(string); ok && (t == "true" || t == "false") {
			return t == "true"
		}
	case huma.TypeArray:
		if v == nil {
			return v
		}
		items, ok := v.([]any)
		if !ok {
			items = []any{v}
		}
		for i := range items {
			items[i] = loosen(reg, s.Items, items[i])
		}
		return items
	case huma.TypeObject:
		if m, ok := v.(map[string]any); ok {
			for k, of := range s.Properties {
				if x, ok := m[k]; ok && x != nil {
					m[k] = loosen(reg, of, x)
				}
			}
		}
	}
	return v
}

// plainSchema writes a schema for a client: without references, which some clients do not follow,
// and without what only a programming language needs to know.
func plainSchema(reg huma.Registry, s *huma.Schema) map[string]any {
	text := s.Description
	for s.Ref != "" {
		s = reg.SchemaFromRef(s.Ref)
	}
	out := map[string]any{}
	if text == "" {
		text = s.Description
	}
	if text != "" {
		out["description"] = text
	}
	if out["type"] = s.Type; s.Type == "" {
		// Of any type as far as Go knows: a body for the API, all of which are objects.
		out["type"] = huma.TypeObject
	}
	if len(s.Enum) > 0 {
		out["enum"] = s.Enum
	}
	if s.Default != nil {
		out["default"] = s.Default
	}
	for name, v := range map[string]*float64{"minimum": s.Minimum, "maximum": s.Maximum} {
		if v != nil {
			out[name] = *v
		}
	}
	for name, v := range map[string]*int{"minItems": s.MinItems, "maxItems": s.MaxItems} {
		if v != nil {
			out[name] = *v
		}
	}
	switch s.Type {
	case huma.TypeArray:
		out["items"] = plainSchema(reg, s.Items)
	case huma.TypeObject:
		props := map[string]any{}
		for k, p := range s.Properties {
			props[k] = plainSchema(reg, p)
		}
		if _, ok := s.AdditionalProperties.(*huma.Schema); ok {
			// Values by names that only the API knows.
			out["additionalProperties"] = true
		} else {
			out["properties"] = props
			out["additionalProperties"] = false
		}
		if len(s.Required) > 0 {
			out["required"] = s.Required
		}
	}
	return out
}
