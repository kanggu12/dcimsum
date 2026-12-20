package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// With the key they were sealed with lost, the tokens of the NetBoxes go with the other secrets, and
// what came from them is still known to have.
func TestForgetNetBoxTokens(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if id, err = s.CreateNetBox(ctx, tx, &model.NetBoxFields{Name: "Main", URL: "https://netbox.example.net"}); err != nil {
			return err
		}
		if _, err = s.CreateNetBox(ctx, tx, &model.NetBoxFields{Name: "Without one", URL: "https://netbox.example.net"}); err != nil {
			return err
		}
		if err := s.SaveNetBoxItems(ctx, tx, id, []*SourceItem{{Ref: "device/7", Entity: "device", ItemID: 1, Key: "cn01", Fields: map[string]SourceField{}}}, nil); err != nil {
			return err
		}
		return s.SetNetBoxSecret(ctx, tx, id, []byte("sealed"))
	})
	if n, err := s.GetNetBox(ctx, s.Read(), id); err != nil || !n.HasSecret {
		t.Fatalf("%+v (%v)", n, err)
	}
	write(t, s, func(tx *sql.Tx) error {
		n, err := s.ForgetSecrets(ctx, tx)
		if n != (Forgotten{NetBoxes: 1}) {
			t.Errorf("forgotten: %+v", n)
		}
		return err
	})
	if n, _ := s.GetNetBox(ctx, s.Read(), id); n.HasSecret || n.Version != 2 {
		t.Errorf("%+v", n)
	}
	if b, err := s.NetBoxSecret(ctx, s.Read(), id); err != nil || len(b) != 0 {
		t.Errorf("%q, %v", b, err)
	}
	if items, err := s.NetBoxItems(ctx, s.Read(), id); err != nil || items["device/7"] == nil {
		t.Errorf("%v, %v", items, err)
	}
}
