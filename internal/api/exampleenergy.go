package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// ExamplePast gives the rooms of the example what they drew in the months of its bills, once its machines have said what
// they do now.
func (s *Server) ExamplePast(ctx context.Context) error {
	now := time.Now().In(s.zone())
	return s.store.FillExamplePast(ctx, time.Date(now.Year(), now.Month()-11, 1, 0, 0, 0, 0, now.Location()), s.cfg.Machines.Drew)
}

// ExampleReliability has the machines of the example watched for the year before, for the numbers of reliability.
func (s *Server) ExampleReliability(ctx context.Context) error {
	now := time.Now().In(s.zone())
	return s.store.FillExampleReliability(ctx, time.Date(now.Year(), now.Month()-11, 1, 0, 0, 0, 0, now.Location()), now, func(d *model.Device) [][2]time.Time { return s.cfg.Machines.Serviced(d, now) })
}

// zone is the time zone of the installation.
func (s *Server) zone() *time.Location {
	if z, err := time.LoadLocation(s.settings.String("install.timezone")); err == nil {
		return z
	}
	return time.UTC
}

// ExampleEnergy gives the site of the example its main meter and the bills of the months before, with a price for its
// electricity. After the machines have begun to talk: a device that has said nothing cannot be a meter. The bills and
// the meter are the site's and go with it, and the settings go when the example does. Done again on the database of a
// demo that was made months ago, it adds the bills of the months since.
func (s *Server) ExampleEnergy(ctx context.Context) error {
	id, err := s.store.DeviceIDByName(ctx, s.store.Read(), s.cfg.Machines.MainMeter())
	if err == store.ErrNotFound {
		// Another example, without one.
		return nil
	}
	if err != nil {
		return err
	}
	sites, err := s.store.ListSites(ctx, s.store.Read())
	if err != nil || len(sites) == 0 {
		return err
	}
	of := model.EnergyOf{SiteID: &sites[0].ID}
	var bills []model.EnergyBillInput
	for _, b := range s.cfg.Machines.Bills(time.Now().In(s.zone())) {
		bills = append(bills, model.EnergyBillInput{Month: b.Month, KWh: &b.KWh, Cost: &b.Cost, Note: b.Note})
	}
	err = s.store.Write(ctx, func(tx *sql.Tx) error {
		if _, _, _, err := s.store.SetEnergyMeters(ctx, tx, &model.EnergyMetersInput{EnergyOf: of, Devices: []int64{id}}); err != nil {
			return err
		}
		if _, _, _, err := s.store.SetEnergyBills(ctx, tx, of, bills); err != nil {
			return err
		}
		has, err := s.store.GetSettings(ctx, store.Seen(tx))
		if err != nil {
			return err
		}
		for k, v := range map[string]string{"energy.price": example.Price, "energy.currency": example.Currency, "energy.co2": example.Carbon} {
			if _, set := has[k]; set {
				continue
			}
			text, _ := json.Marshal(v)
			if err := s.store.SetSetting(ctx, tx, k, string(text), store.ByExample); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.settings.Reload(ctx)
}
