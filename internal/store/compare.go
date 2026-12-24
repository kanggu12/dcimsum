package store

import (
	"context"
	"errors"

	"github.com/kanggu12/dcimsum/internal/drift"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Comparison is a few devices beside each other.
type Comparison struct {
	Devices []model.Device `json:"devices" nullable:"false" doc:"In the order asked for."`
	Gone    []int64        `json:"gone" nullable:"false" doc:"The ids of those asked for that there are no more."`
	// Same and Different count the lines that count: what every machine has of its own is in neither.
	Same      int                `json:"same" doc:"In how many lines the devices are alike."`
	Different int                `json:"different" doc:"In how many they are not."`
	Rows      []drift.CompareRow `json:"rows" nullable:"false" doc:"Line by line, in the groups of a device's pages."`
}

// Compare holds devices beside each other. Without private, the columns that can hold a secret are
// left out before anything is compared, so that not even a difference in them is told.
func (s *Store) Compare(ctx context.Context, q querier, ids []int64, private bool) (*Comparison, error) {
	out := &Comparison{Devices: []model.Device{}, Gone: []int64{}, Rows: []drift.CompareRow{}}
	var sides []drift.CompareSide
	for _, id := range ids {
		d, err := s.GetDevice(ctx, q, id)
		if errors.Is(err, ErrNotFound) {
			out.Gone = append(out.Gone, id)
			continue
		}
		if err != nil {
			return nil, err
		}
		out.Devices = append(out.Devices, *d)
		side := drift.CompareSide{Record: recordOf(d), Facts: map[string][]byte{}, Missing: map[string]string{}, Read: map[string]bool{}, Fields: d.Fields}
		seen, err := s.ListFacts(ctx, q, id)
		if err != nil {
			return nil, err
		}
		for _, f := range seen {
			v := []byte(f.Value)
			if !private {
				v = facts.WithoutPrivate(f.Key, v)
			}
			side.Facts[f.Key] = v
			side.Read[f.Source] = true
		}
		missing, err := s.ListMissing(ctx, q, id)
		if err != nil {
			return nil, err
		}
		for _, m := range missing {
			side.Missing[m.Key] = m.Reason
		}
		sides = append(sides, side)
	}
	fields, err := listFields(ctx, q)
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(fields))
	for i, f := range fields {
		keys[i] = f.Key
	}
	out.Rows = append(out.Rows, drift.Compare(sides, naturalCompare, keys...)...)
	for _, r := range out.Rows {
		switch {
		case r.Differs:
			out.Different++
		case !r.Own:
			out.Same++
		}
	}
	return out, nil
}

// recordOf is what is recorded of a device by the names of drift.CompareRecord.
func recordOf(d *model.Device) map[string]any {
	tags := make([]any, len(d.Tags))
	for i, t := range d.Tags {
		tags[i] = t
	}
	r := map[string]any{
		"kind": d.Kind, "status": d.Status, "role": d.RoleName, "team": teamName(d), "manufacturer": d.RecordedManufacturer, "model": d.RecordedModel,
		"serial": d.RecordedSerial, "asset_tag": d.AssetTag, "hostname": d.RecordedHostname, "height_u": d.HeightU, "tags": tags,
		"access_path": d.AccessPathName, "bmc_protocol": d.BMCProtocol, "bmc_access_path": d.BMCAccessPathName,
		"snmp_enabled": d.SNMPEnabled, "collect_enabled": d.CollectEnabled, "serial_log": d.SerialLog, "description": d.Description,
	}
	r["support_contract"], r["support_number"] = d.SupportContract, d.SupportNumber
	for key, v := range map[string]*string{"host_ip": d.HostIP, "bmc_address": d.BMCAddress, "bought_on": d.BoughtOn, "warranty_ends": d.WarrantyEnds} {
		if v != nil {
			r[key] = *v
		}
	}
	if d.WeightKG != nil {
		r["weight_kg"] = *d.WeightKG
	}
	numbers := map[string]*int64{"collect_interval_min": d.CollectIntervalMin, "panel_ports": d.PanelPorts, "bmc_ssh_port": d.BMCSSHPort, "power_inlets": d.PowerInlets}
	// What a PDU gives has a value on every device, and means something on a PDU alone.
	if d.Kind == "pdu" {
		numbers["pdu_volts"], numbers["pdu_amps"], numbers["pdu_phases"], numbers["pdu_outlets"] = d.PDUVolts, d.PDUAmps, &d.PDUPhases, d.PDUOutlets
	}
	for key, v := range numbers {
		if v != nil {
			r[key] = *v
		}
	}
	return r
}

// teamName is the name of the team a device is of, empty for none.
func teamName(d *model.Device) string {
	if d.Team == nil {
		return ""
	}
	return d.Team.Name
}
