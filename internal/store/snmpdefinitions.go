package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Definitions of devices that no list of a maker fits: what each object is that such a device answers.

// definitionRow is a definition as it is stored, with its entries as JSON.
type definitionRow struct {
	model.Meta
	Name        string `db:"name"`
	Description string `db:"description"`
	ObjectID    string `db:"object_id"`
	Entries     string `db:"entries"`
}

var definitionQuery = selectFrom[definitionRow]("snmp_definitions")

// definition is the row as the API has it.
func (r *definitionRow) definition() (*model.SNMPDefinition, error) {
	d := &model.SNMPDefinition{Meta: r.Meta, Devices: []model.Ref64{}}
	d.Name, d.Description, d.ObjectID, d.DeviceIDs, d.Entries = r.Name, r.Description, r.ObjectID, []int64{}, []model.SNMPEntry{}
	return d, json.Unmarshal([]byte(r.Entries), &d.Entries)
}

// ListSNMPDefinitions are all of them by name, with the devices picked for each and how many each fits.
func (s *Store) ListSNMPDefinitions(ctx context.Context, q querier) ([]model.SNMPDefinition, error) {
	rows, err := queryAll[definitionRow](ctx, q, definitionQuery+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	out := make([]model.SNMPDefinition, 0, len(rows))
	at := map[int64]int{}
	for i := range rows {
		d, err := rows[i].definition()
		if err != nil {
			return nil, err
		}
		at[d.ID] = i
		out = append(out, *d)
	}
	picked := map[int64]bool{}
	list, err := q.QueryContext(ctx, "SELECT p.definition_id, d.id, d.name FROM snmp_definition_devices p JOIN devices d ON d.id = p.device_id ORDER BY d.name, d.id")
	if err != nil {
		return nil, err
	}
	for list.Next() {
		var of int64
		var r model.Ref64
		if err := list.Scan(&of, &r.ID, &r.Name); err != nil {
			list.Close()
			return nil, err
		}
		if i, ok := at[of]; ok {
			out[i].Devices, out[i].DeviceIDs = append(out[i].Devices, r), append(out[i].DeviceIDs, r.ID)
			picked[r.ID] = true
		}
	}
	if err := closeRows(list); err != nil || len(out) == 0 {
		return out, err
	}
	// Which it fits is told from what each device last said it is, as the reading does.
	ids, err := q.QueryContext(ctx, "SELECT device_id, value FROM facts WHERE key = 'snmp.object_id'")
	if err != nil {
		return nil, err
	}
	for ids.Next() {
		var device int64
		var value, id string
		if err := ids.Scan(&device, &value); err != nil {
			ids.Close()
			return nil, err
		}
		if json.Unmarshal([]byte(value), &id) != nil || picked[device] {
			continue
		}
		best := -1
		for i := range out {
			if o := strings.TrimPrefix(out[i].ObjectID, "."); o != "" && (id == o || strings.HasPrefix(id, o+".")) && (best < 0 || len(o) > len(strings.TrimPrefix(out[best].ObjectID, "."))) {
				best = i
			}
		}
		if best >= 0 {
			out[best].Fits++
		}
	}
	return out, closeRows(ids)
}

// GetSNMPDefinition is one of them.
func (s *Store) GetSNMPDefinition(ctx context.Context, q querier, id int64) (*model.SNMPDefinition, error) {
	list, err := s.ListSNMPDefinitions(ctx, q)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

// tidyDefinition puts a definition into the form it is kept in, and gives its row.
func tidyDefinition(in *model.SNMPDefinitionInput) (*definitionStored, error) {
	in.ObjectID = strings.Trim(in.ObjectID, ".")
	if in.Entries == nil {
		in.Entries = []model.SNMPEntry{}
	}
	for i := range in.Entries {
		e := &in.Entries[i]
		e.OID, e.NameOID = strings.Trim(e.OID, "."), strings.Trim(e.NameOID, ".")
	}
	b, err := json.Marshal(in.Entries)
	if err != nil {
		return nil, err
	}
	return &definitionStored{strings.TrimSpace(in.Name), in.Description, in.ObjectID, string(b)}, nil
}

// definitionStored are the columns that are written.
type definitionStored struct {
	Name        string `db:"name"`
	Description string `db:"description"`
	ObjectID    string `db:"object_id"`
	Entries     string `db:"entries"`
}

// CreateSNMPDefinition adds one and returns its id.
func (s *Store) CreateSNMPDefinition(ctx context.Context, tx *sql.Tx, in *model.SNMPDefinitionInput) (int64, error) {
	row, err := tidyDefinition(in)
	if err != nil {
		return 0, err
	}
	id, err := insertRow(ctx, tx, "snmp_definitions", row)
	if err != nil {
		return 0, err
	}
	return id, pickDevices(ctx, tx, id, in.DeviceIDs)
}

// UpdateSNMPDefinition changes one if it is still at version.
func (s *Store) UpdateSNMPDefinition(ctx context.Context, tx *sql.Tx, id, version int64, in *model.SNMPDefinitionInput) error {
	row, err := tidyDefinition(in)
	if err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "snmp_definitions", id, version, row, func() (any, error) { return s.GetSNMPDefinition(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return pickDevices(ctx, tx, id, in.DeviceIDs)
}

// DeleteSNMPDefinition deletes one. Its devices are read as they were before there was one.
func (s *Store) DeleteSNMPDefinition(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "snmp_definitions", id, version, func() (any, error) { return s.GetSNMPDefinition(ctx, seen{tx}, id) })
}

// pickDevices writes which devices a definition is for. One that another definition had is taken from it.
func pickDevices(ctx context.Context, tx *sql.Tx, id int64, devices []int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM snmp_definition_devices WHERE definition_id = ?", id); err != nil {
		return err
	}
	for i, d := range devices {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM devices WHERE id = ?", d).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return &FieldError{Code: "not_found", Field: fmt.Sprintf("device_ids[%d]", i), Detail: fmt.Sprintf("there is no device with id %d", d)}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM snmp_definition_devices WHERE device_id = ?", d); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO snmp_definition_devices (device_id, definition_id) VALUES (?, ?)", d, id); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// SNMPDefinitionsFor are the definitions that a device may be read by: the one it was picked for, whose id is
// given with it, or all that go by a sysObjectID, of which its own decides once it is asked.
func (s *Store) SNMPDefinitionsFor(ctx context.Context, q querier, device int64) ([]model.SNMPDefinition, int64, error) {
	rows, err := queryAll[definitionRow](ctx, q, definitionQuery+" WHERE id IN (SELECT definition_id FROM snmp_definition_devices WHERE device_id = ?)", device)
	if err != nil {
		return nil, 0, err
	}
	picked := int64(0)
	if len(rows) > 0 {
		picked = rows[0].ID
	} else if rows, err = queryAll[definitionRow](ctx, q, definitionQuery+" WHERE object_id <> '' ORDER BY id"); err != nil {
		return nil, 0, err
	}
	var out []model.SNMPDefinition
	for i := range rows {
		d, err := rows[i].definition()
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *d)
	}
	return out, picked, nil
}
