package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Found is what a search found.
type Found struct {
	Items []model.Hit `json:"items" nullable:"false" doc:"What was found, by kind: rooms, racks, devices, cables, power sources, panels and circuits, work orders, spare parts, reservations."`
	// More are the kinds that have others than those given.
	More []string `json:"more" nullable:"false" doc:"The kinds of which there are more than the limit."`
}

// registerSearch declares the search over everything with a name or a label on it. The list of each
// kind finds more of it, by all of its fields.
func (s *Server) registerSearch(api huma.API) {
	type SearchInput struct {
		Q     string   `query:"q" required:"true" minLength:"1" maxLength:"200" doc:"Words that are each in the name: of a cable its label (or # and its number) or, together, a device and a port that it is plugged into, of a circuit its name, breaker or panel, of a spare part its name, part number or maker, of a work order its title, its ticket or a device of its steps, of a reservation what and whom it is for or the name of the first device to come. Racks and devices are found by all of their fields, as in their lists."`
		Kind  []string `query:"kind" enum:"room,team,rack,device,cable,power_source,power_panel,power_circuit,work_order,spare,rack_reservation,disposal,rma,rca" doc:"Only these kinds; all of them when left out."`
		Limit int      `query:"limit" minimum:"1" maximum:"50" default:"5" doc:"How many of each kind at most."`
	}
	huma.Register(api, op("search", http.MethodGet, "/search", viewer, "Find things of every kind by their names, labels and numbers", "System"),
		func(ctx context.Context, in *SearchInput) (*struct{ Body Found }, error) {
			items, more, err := s.store.Search(ctx, s.store.Read(), in.Q, in.Kind, in.Limit)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body Found }{Body: Found{Items: items, More: more}}, nil
		})
}
