package store

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The audit log is searched by the words an entry holds and narrowed to what was done.
func TestAuditSearch(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	write(t, s, func(tx *sql.Tx) error {
		for _, e := range []model.AuditEntry{
			{Actor: "Riley", Action: "device.create", Entity: "device", Summary: "cn_01", IP: "192.0.2.10", RequestID: "req-1"},
			{Actor: "Riley", Action: "device.update", Entity: "device", Summary: "cnx01", IP: "192.0.2.10", RequestID: "req-2"},
			{Actor: "Avery", Action: "rack.update", Entity: "rack", Summary: "A01", IP: "192.0.2.11", RequestID: "req-3"},
			{Actor: "Avery", Action: "device.drift_accept", Entity: "device", Summary: "cn_02", IP: "192.0.2.11", RequestID: "req-4"},
		} {
			if err := s.AddAudit(ctx, tx, &e); err != nil {
				return err
			}
		}
		return nil
	})
	for _, c := range []struct {
		f    AuditFilter
		want string
	}{
		{AuditFilter{Q: "cn_"}, "cn_02 cn_01"},
		{AuditFilter{Q: "riley CN"}, "cnx01 cn_01"},
		{AuditFilter{Q: "192.0.2.11"}, "cn_02 A01"},
		{AuditFilter{Q: "req-3"}, "A01"},
		{AuditFilter{Q: "req"}, ""},
		{AuditFilter{Q: "cn riley nobody"}, ""},
		{AuditFilter{Action: "update"}, "A01 cnx01"},
		{AuditFilter{Action: "device.update"}, "cnx01"},
		{AuditFilter{Action: "drift_accept"}, "cn_02"},
		{AuditFilter{Action: "accept"}, ""},
		{AuditFilter{Action: "update", Q: "a01"}, "A01"},
	} {
		list, err := s.ListAudit(ctx, s.Read(), c.f)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, e := range list {
			got = append(got, e.Summary)
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%+v: %q, want %q", c.f, g, c.want)
		}
	}
}
