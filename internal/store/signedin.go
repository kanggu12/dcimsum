package store

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
)

// SignedIn is who was signed in to each of these devices when it was last collected, in the order
// asked for. A device that has not told, or that nobody could ask, is left out.
func (s *Store) SignedIn(ctx context.Context, q querier, ids []int64) ([]model.SignedIn, error) {
	found := map[int64]model.SignedIn{}
	for chunk := range slices.Chunk(ids, fillChunk) {
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		facts, err := queryAll[model.Fact](ctx, q, selectFrom[model.Fact]("facts")+" WHERE key = 'sessions.signed_in' AND device_id IN ("+marks(len(chunk))+")", args...)
		if err != nil {
			return nil, err
		}
		for _, f := range facts {
			var sessions []struct {
				User string `json:"user"`
			}
			if json.Unmarshal(f.Value, &sessions) != nil {
				continue
			}
			w := model.SignedIn{DeviceID: f.DeviceID, Users: []string{}, Sessions: len(sessions), ObservedAt: f.ObservedAt}
			// Someone with three terminals open is one person.
			for _, x := range sessions {
				if !slices.Contains(w.Users, x.User) {
					w.Users = append(w.Users, x.User)
				}
			}
			slices.Sort(w.Users)
			found[f.DeviceID] = w
		}
	}
	out := []model.SignedIn{}
	for _, id := range ids {
		if w, ok := found[id]; ok {
			out = append(out, w)
		}
	}
	return out, nil
}
