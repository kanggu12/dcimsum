package store

import (
	"context"
	"database/sql"
	"testing"
)

// A job that is an order to one device is named with it, in a list and alone; one to several and one
// of another kind are not, nor is one whose device is gone.
func TestJobsNameTheirDevice(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var one, two, order, many, collect int64
	write(t, s, func(tx *sql.Tx) (err error) {
		for name, id := range map[string]*int64{"cn001": &one, "cn002": &two} {
			in := device(name)
			if *id, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
		}
		if order, err = s.CreateJob(ctx, tx, "power", nil, "ana", 1, map[string]any{"device_ids": []int64{one}, "action": "shutdown"}); err != nil {
			return err
		}
		if many, err = s.CreateJob(ctx, tx, "power", nil, "ana", 2, map[string]any{"device_ids": []int64{one, two}, "action": "on"}); err != nil {
			return err
		}
		collect, err = s.CreateJob(ctx, tx, "collect", nil, "ana", 1, map[string]any{"devices": []int64{one}})
		return err
	})
	named := func() map[int64]string {
		t.Helper()
		list, err := s.ListJobs(ctx, s.Read(), 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]string{}
		for _, j := range list {
			out[j.ID] = j.Device
		}
		return out
	}
	if got := named(); got[order] != "cn001" || got[many] != "" || got[collect] != "" {
		t.Fatalf("%v", got)
	}
	if j, err := s.GetJob(ctx, s.Read(), order); err != nil || j.Device != "cn001" {
		t.Fatalf("%+v %v", j, err)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM devices WHERE id = ?", one)
		return err
	})
	if got := named(); got[order] != "" {
		t.Fatalf("a device that is gone: %v", got)
	}
}
