package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
)

// registerPlant is the UPSes, cooling units and sensors as they say they are doing. What stands for one on
// the plan is set on the room object (device_id), with the other fields of it.
func (s *Server) registerPlant(api huma.API) {
	type PlantInput struct {
		RoomID int64 `query:"room_id" minimum:"0" doc:"Only those in this room: in its racks, or standing for a room object of it."`
	}
	huma.Register(api, op("listPlant", http.MethodGet, "/plant", viewer,
		"The UPSes, the cooling units and the sensors of the room, with what each says while it answers: on battery, charge and minutes left; the air it gives and takes back, its fans, a leak and its alarms; temperatures, humidity, water, smoke and doors", "Power chain"),
		func(ctx context.Context, in *PlantInput) (*struct{ Body model.PlantList }, error) {
			v, err := s.store.Plant(ctx, s.store.Read(), in.RoomID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body model.PlantList }{Body: *v}, nil
		})
}
