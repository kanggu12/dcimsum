package store

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A cable whose two ends both have the words, as one between a pair of switches, is found once: counted twice, half of them
// took the places of the others.
func TestSearchByPortCountsACableOnce(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	for i := range 10 {
		a, b := add(t, s, fmt.Sprintf("leaf-%02da", i+1), "switch", nil), add(t, s, fmt.Sprintf("leaf-%02db", i+1), "switch", nil)
		write(t, s, func(tx *sql.Tx) error {
			_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: a, Port: "Eth49"}, B: &model.CableEnd{DeviceID: b, Port: "Eth49"}})
			return err
		})
	}
	for limit, want := range map[int]int{5: 5, 20: 10} {
		hits, more, err := s.Search(ctx, s.Read(), "leaf eth49", []string{"cable"}, limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != want || (len(more) > 0) != (want < 10) {
			t.Errorf("limit %d: %d cables, more %v", limit, len(hits), more)
		}
	}
}
