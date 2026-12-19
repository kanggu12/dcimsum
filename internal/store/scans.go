package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// CreateScan stores a scan in the place of the one there was, with what that one found.
func (s *Store) CreateScan(ctx context.Context, tx *sql.Tx, v *model.Scan) (int64, error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM scans"); err != nil {
		return 0, err
	}
	return insertPlain(ctx, tx, "scans", v)
}

// insertPlain inserts every stored field of v but its id, for tables that keep no version.
func insertPlain(ctx context.Context, tx *sql.Tx, table string, v any) (int64, error) {
	all, args := values(v)
	var cols []column
	var kept []any
	for i, c := range all {
		if c.name != "id" {
			cols, kept = append(cols, c), append(kept, args[i])
		}
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
	res, err := tx.ExecContext(ctx, "INSERT INTO "+table+" ("+names(cols)+") VALUES ("+marks+")", kept...)
	if err != nil {
		return 0, mapError(err)
	}
	return res.LastInsertId()
}

// SetScanUnresolved keeps the names of a scan's targets that turned out to have no address.
func (s *Store) SetScanUnresolved(ctx context.Context, tx *sql.Tx, id int64, names model.Tags) error {
	_, err := tx.ExecContext(ctx, "UPDATE scans SET unresolved = ? WHERE id = ?", names, id)
	return err
}

// LastScan is the scan there is, with its job's state and the names of what it was given; nil
// when nothing was scanned.
func (s *Store) LastScan(ctx context.Context, q querier) (*model.Scan, error) {
	v, err := queryOne[model.Scan](ctx, q, selectFrom[model.Scan]("scans")+" ORDER BY id DESC LIMIT 1")
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	j, err := queryOne[model.Job](ctx, q, selectFrom[model.Job]("jobs")+" WHERE id = ?", v.JobID)
	if err != nil {
		return nil, err
	}
	v.State, v.Actor, v.CreatedAt, v.FinishedAt, v.Done = j.State, j.Actor, j.CreatedAt, j.FinishedAt, j.Done
	if j.State == "failed" {
		// A job that fails says why in its summary.
		var why struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(j.Summary, &why)
		v.Error = why.Error
	}
	for _, n := range []struct {
		id    *int64
		table string
		name  *string
	}{
		{v.AccessPathID, "access_paths", &v.AccessPathName},
		{v.SSHCredentialID, "credentials", &v.SSHCredentialName},
		{v.BMCCredentialID, "credentials", &v.BMCCredentialName},
	} {
		if n.id == nil {
			continue
		}
		if err := q.QueryRowContext(ctx, "SELECT name FROM "+n.table+" WHERE id = ?", *n.id).Scan(n.name); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// AddFind stores what answered at an address and gives it its id.
func (s *Store) AddFind(ctx context.Context, tx *sql.Tx, f *model.ScanFind) error {
	id, err := insertPlain(ctx, tx, "scan_finds", f)
	f.ID = id
	return err
}

// UpdateFind stores what signing in to a find taught. A find of a scan that was replaced in the
// meantime is gone, and nothing is written.
func (s *Store) UpdateFind(ctx context.Context, tx *sql.Tx, f *model.ScanFind) error {
	all, args := values(f)
	var set []string
	var kept []any
	for i, c := range all {
		if c.name != "id" {
			set, kept = append(set, c.name+" = ?"), append(kept, args[i])
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE scan_finds SET "+strings.Join(set, ", ")+" WHERE id = ?", append(kept, f.ID)...)
	return err
}

// ListFinds are what a scan found, in the order it found them.
func (s *Store) ListFinds(ctx context.Context, q querier, scan int64) ([]model.ScanFind, error) {
	return queryAll[model.ScanFind](ctx, q, selectFrom[model.ScanFind]("scan_finds")+" WHERE scan_id = ? ORDER BY id", scan)
}

// Known is a recorded device as a scan compares what it found with: where it is reached, and
// what is recorded and was seen of who it is.
type Known struct {
	ID              int64   `db:"id"`
	Version         int64   `db:"version"`
	Name            string  `db:"name"`
	HostIP          *string `db:"host_ip"`
	SSHPort         int64   `db:"ssh_port"`
	AccessPathID    *int64  `db:"access_path_id"`
	BMCAddress      *string `db:"bmc_address"`
	BMCAccessPathID *int64  `db:"bmc_access_path_id"`
	RecordedSerial  string  `db:"recorded_serial"`
	// Serials and UUIDs are what SSH and the BMC each said.
	Serials []string `db:"-"`
	UUIDs   []string `db:"-"`
	// Addresses and MACs are those of its interfaces and of its BMC.
	Addresses []string `db:"-"`
	MACs      []string `db:"-"`
}

// ListKnown reads every device the way a scan compares with.
func (s *Store) ListKnown(ctx context.Context, q querier) ([]Known, error) {
	out, err := queryAll[Known](ctx, q, "SELECT "+names(columnsOf(reflect.TypeFor[Known]()))+" FROM devices ORDER BY id")
	if err != nil {
		return nil, err
	}
	at := make(map[int64]*Known, len(out))
	for i := range out {
		at[out[i].ID] = &out[i]
	}
	rows, err := q.QueryContext(ctx, `SELECT device_id, key, value FROM facts
		WHERE key IN ('system.serial', 'bmc.system.serial', 'system.uuid', 'bmc.system.uuid')`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var key string
		var raw []byte
		if err := rows.Scan(&id, &key, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		var v string
		k := at[id]
		// A fact is JSON; these are strings, and anything else says nothing of who it is.
		if k == nil || json.Unmarshal(raw, &v) != nil || v == "" {
			continue
		}
		if strings.HasSuffix(key, ".uuid") {
			k.UUIDs = append(k.UUIDs, v)
		} else {
			k.Serials = append(k.Serials, v)
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, "SELECT device_id, address, mac FROM observed_addresses")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var address, mac string
		if err := rows.Scan(&id, &address, &mac); err != nil {
			rows.Close()
			return nil, err
		}
		if k := at[id]; k != nil {
			if address != "" {
				k.Addresses = append(k.Addresses, address)
			}
			if mac != "" {
				k.MACs = append(k.MACs, mac)
			}
		}
	}
	return out, closeRows(rows)
}

// TrustedKey is a host key or a certificate that is trusted somewhere.
type TrustedKey struct {
	Via         string
	Address     string
	Port        int64
	KeyType     string
	Fingerprint string
}

// TrustedKeys are the host keys that are trusted, or with bmc the certificates of BMCs.
func (s *Store) TrustedKeys(ctx context.Context, q querier, bmc bool) ([]TrustedKey, error) {
	query := "SELECT via, address, port, key_type, fingerprint FROM host_keys"
	if bmc {
		query = "SELECT via, address, port, '', fingerprint FROM tls_pins"
	}
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	var out []TrustedKey
	for rows.Next() {
		var k TrustedKey
		if err := rows.Scan(&k.Via, &k.Address, &k.Port, &k.KeyType, &k.Fingerprint); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, k)
	}
	return out, closeRows(rows)
}

// ForgetKeysAt forgets the host keys trusted at an address, or with bmc its certificate, for a
// machine that moved there with a key of its own.
func (s *Store) ForgetKeysAt(ctx context.Context, tx *sql.Tx, via, address string, port int64, bmc bool) error {
	table := "host_keys"
	if bmc {
		table = "tls_pins"
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE via = ? AND address = ? AND port = ?", via, address, port)
	return err
}

// FreeAddresses takes the addresses of devices that are about to be given others off the record,
// so that two that changed places are not in each other's way. It is for the write that then
// gives them their new ones.
func (s *Store) FreeAddresses(ctx context.Context, tx *sql.Tx, id int64, host, bmc bool) error {
	for column, on := range map[string]bool{"host_ip": host, "bmc_address": bmc} {
		if !on {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE devices SET "+column+" = NULL WHERE id = ?", id); err != nil {
			return err
		}
	}
	return nil
}
