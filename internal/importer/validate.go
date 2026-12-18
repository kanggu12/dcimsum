package importer

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"
)

// The rules a value has to meet are the API's own: the same schema the API checks a request
// against checks each thing in a file, so that an import cannot store what the API would refuse.
var (
	registryOnce sync.Once
	registry     huma.Registry
)

func schemaRegistry() huma.Registry {
	registryOnce.Do(func() {
		registry = huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	})
	return registry
}

// check validates v (a model input) against its schema and returns what is wrong, by field.
func check(v any) []fieldError {
	reg := schemaRegistry()
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	schema := reg.Schema(t, true, "")
	// The validator reads JSON-shaped values, the same as from a request body.
	b, err := json.Marshal(v)
	if err != nil {
		return []fieldError{{Field: "", Message: err.Error()}}
	}
	var value any
	if err := json.Unmarshal(b, &value); err != nil {
		return []fieldError{{Field: "", Message: err.Error()}}
	}
	res := &huma.ValidateResult{}
	pb := huma.NewPathBuffer(make([]byte, 0, 128), 0)
	huma.Validate(reg, schema, pb, huma.ModeWriteToServer, value, res)
	var out []fieldError
	for _, e := range res.Errors {
		if d, ok := e.(*huma.ErrorDetail); ok {
			out = append(out, fieldError{Field: strings.TrimPrefix(d.Location, "body."), Message: d.Message, Value: d.Value})
			continue
		}
		out = append(out, fieldError{Message: e.Error()})
	}
	return out
}

type fieldError struct {
	Field   string
	Message string
	// Value is what was at the field, for the problem to show.
	Value any
}
