package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Secret stores: where the secrets of credentials are that are not kept here.

var secretStoreQuery = selectFrom[model.SecretStore]("secret_stores")

// ListSecretStores lists the stores by name, with how many credentials are in each.
func (s *Store) ListSecretStores(ctx context.Context, q querier) ([]model.SecretStore, error) {
	out, err := queryAll[model.SecretStore](ctx, q, secretStoreQuery+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	used, err := countBy(ctx, q, "SELECT store_id, count(*) FROM credentials WHERE store_id IS NOT NULL GROUP BY store_id")
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].UsedBy = used[out[i].ID]
	}
	return out, nil
}

// GetSecretStore is one store.
func (s *Store) GetSecretStore(ctx context.Context, q querier, id int64) (*model.SecretStore, error) {
	v, err := queryOne[model.SecretStore](ctx, q, secretStoreQuery+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	return v, q.QueryRowContext(ctx, "SELECT count(*) FROM credentials WHERE store_id = ?", id).Scan(&v.UsedBy)
}

// tidySecretStore puts a store's fields into the form they are kept in.
func tidySecretStore(in *model.SecretStoreFields) {
	in.Namespace, in.AuthMount, in.RoleID = strings.Trim(strings.TrimSpace(in.Namespace), "/"), strings.Trim(strings.TrimSpace(in.AuthMount), "/"), strings.TrimSpace(in.RoleID)
	if in.Auth != "approle" {
		in.AuthMount, in.RoleID = "", ""
	}
}

// CreateSecretStore adds a store and returns its id.
func (s *Store) CreateSecretStore(ctx context.Context, tx *sql.Tx, in *model.SecretStoreFields) (int64, error) {
	tidySecretStore(in)
	return insertRow(ctx, tx, "secret_stores", in)
}

// UpdateSecretStore changes a store if it is still at version. How its last reading went is of what it was
// before, and goes.
func (s *Store) UpdateSecretStore(ctx context.Context, tx *sql.Tx, id, version int64, in *model.SecretStoreFields) error {
	tidySecretStore(in)
	if err := updateRow(ctx, tx, "secret_stores", id, version, in, func() (any, error) { return s.GetSecretStore(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE secret_stores SET asked_at = NULL, answered_at = NULL, error = '', detail = '' WHERE id = ?", id)
	return err
}

// DeleteSecretStore deletes a store that no credential is in.
func (s *Store) DeleteSecretStore(ctx context.Context, tx *sql.Tx, id, version int64) error {
	blockers, err := s.CredentialsIn(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &InUseError{Detail: "credentials still have their secret in this store", Blockers: blockers}
	}
	return deleteRow(ctx, tx, "secret_stores", id, version, func() (any, error) { return s.GetSecretStore(ctx, seen{tx}, id) })
}

// CredentialsIn are the credentials whose secret is in a store, as what keeps it from being deleted.
func (s *Store) CredentialsIn(ctx context.Context, q querier, id int64) ([]Ref, error) {
	return refs(ctx, q, "credential", "SELECT id, name FROM credentials WHERE store_id = ? ORDER BY name", id)
}

// SecretStoreSecret is what signs in to a store, sealed; nil when there is nothing.
func (s *Store) SecretStoreSecret(ctx context.Context, q querier, id int64) ([]byte, error) {
	var b []byte
	err := q.QueryRowContext(ctx, "SELECT sealed FROM store_secrets WHERE store_id = ?", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// SetSecretStoreSecret keeps what signs in to a store, sealed; nil takes it away.
func (s *Store) SetSecretStoreSecret(ctx context.Context, tx *sql.Tx, id int64, sealed []byte) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM store_secrets WHERE store_id = ?", id); err != nil {
		return err
	}
	if sealed != nil {
		if _, err := tx.ExecContext(ctx, "INSERT INTO store_secrets (store_id, sealed) VALUES (?, ?)", id, sealed); err != nil {
			return mapError(err)
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE secret_stores SET has_secret = ? WHERE id = ?", sealed != nil, id)
	return err
}

// StoredElsewhere are the credentials whose secret is in a store.
func (s *Store) StoredElsewhere(ctx context.Context, q querier) ([]model.Credential, error) {
	return queryAll[model.Credential](ctx, q, credentialQuery+" WHERE store_id IS NOT NULL ORDER BY store_id, id")
}

// NoteSecretStore notes how a reading of a store went; works is whether it answered, also when something of what
// was asked for is not there. changed says whether that is another state than before, which the pages are told.
func (s *Store) NoteSecretStore(ctx context.Context, tx *sql.Tx, id int64, class, detail string, works bool) (changed bool, err error) {
	var was string
	if err := tx.QueryRowContext(ctx, "SELECT error FROM secret_stores WHERE id = ?", id).Scan(&was); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	now := model.Now()
	if works {
		_, err = tx.ExecContext(ctx, "UPDATE secret_stores SET asked_at = ?, answered_at = ?, error = ?, detail = ? WHERE id = ?", now, now, class, detail, id)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE secret_stores SET asked_at = ?, error = ?, detail = ? WHERE id = ?", now, class, detail, id)
	}
	return was != class, err
}

// NoteSecretChanged notes when a store says that a credential's secret was last changed, and releases the
// credential where it was refused: the new one is tried without somebody collecting by hand.
func (s *Store) NoteSecretChanged(ctx context.Context, tx *sql.Tx, id int64, at model.Millis, strikes int) (changed bool, err error) {
	r, err := tx.ExecContext(ctx, "UPDATE credentials SET secret_at = ? WHERE id = ? AND store_id IS NOT NULL AND (secret_at IS NULL OR secret_at <> ?)", at, id, at)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	_, err = s.ReleaseCredential(ctx, tx, id, nil, strikes)
	return true, err
}

// CredentialUse is a device that a credential is used for.
type CredentialUse struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Purposes []string `json:"purposes" nullable:"false" doc:"What it is used for there: ssh, bmc, snmp, snmp_write."`
	// Via is whether the device names the credential itself or a rule gives it.
	Via string `json:"via" enum:"device,rule"`
}

// CredentialUses is all that uses a credential.
type CredentialUses struct {
	Devices []CredentialUse `json:"devices" nullable:"false" doc:"The devices that it is used for, by name; at most as many as were asked for."`
	Total   int64           `json:"total" doc:"How many devices there are."`
	Rules   []Ref           `json:"rules" nullable:"false" doc:"The rules that give it."`
	Paths   []Ref           `json:"paths" nullable:"false" doc:"The access paths with a host that it signs in to."`
}

// CredentialUses finds what a credential is used for: with the devices that a rule gives it to, for which
// the number of rules says nothing.
func (s *Store) CredentialUses(ctx context.Context, q querier, id int64, limit int) (*CredentialUses, error) {
	if _, err := s.GetCredential(ctx, q, id); err != nil {
		return nil, err
	}
	out := &CredentialUses{Devices: []CredentialUse{}}
	var err error
	if out.Rules, err = refs(ctx, q, "credential_rule", `SELECT r.id, `+ruleLabel+` FROM credential_rules r WHERE r.credential_id = ? ORDER BY r.purpose, r.priority DESC, r.id`, id); err != nil {
		return nil, err
	}
	if out.Paths, err = refs(ctx, q, "access_path", "SELECT DISTINCT p.id, p.name FROM access_path_hops h JOIN access_paths p ON p.id = h.path_id WHERE h.credential_id = ? ORDER BY p.name", id); err != nil {
		return nil, err
	}
	if out.Rules == nil {
		out.Rules = []Ref{}
	}
	if out.Paths == nil {
		out.Paths = []Ref{}
	}
	stored, err := s.ListCredentialRules(ctx, q)
	if err != nil {
		return nil, err
	}
	type own struct {
		device  int64
		purpose string
	}
	chosen := map[own]int64{}
	rows, err := q.QueryContext(ctx, "SELECT device_id, purpose, credential_id FROM device_credentials")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var o own
		var c int64
		if err := rows.Scan(&o.device, &o.purpose, &c); err != nil {
			rows.Close()
			return nil, err
		}
		chosen[o] = c
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	rules := map[string][]model.CredentialRule{}
	for _, r := range stored {
		rules[r.Purpose] = append(rules[r.Purpose], r)
	}
	rows, err = q.QueryContext(ctx, `SELECT d.id, d.name, d.role_id, d.rack_id, r.room_id, d.tags, d.host_ip, d.bmc_address, d.snmp_address, d.snmp_enabled
		FROM devices d LEFT JOIN racks r ON r.id = d.rack_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d model.Device
		if err := rows.Scan(&d.ID, &d.Name, &d.RoleID, &d.RackID, &d.RoomID, &d.Tags, &d.HostIP, &d.BMCAddress, &d.SNMPAddress, &d.SNMPEnabled); err != nil {
			return nil, err
		}
		use := CredentialUse{ID: d.ID, Name: d.Name, Via: "rule"}
		for _, purpose := range []string{"ssh", "bmc", "snmp", "snmp_write"} {
			// Where it has no address for it nothing is ever sent.
			if purposeAddress(purpose, &d) == "" || purpose == "snmp" && !d.SNMPEnabled {
				continue
			}
			got, named := chosen[own{d.ID, purpose}]
			if !named {
				if i := slices.IndexFunc(rules[purpose], func(r model.CredentialRule) bool { return RuleMatches(r.CredentialRuleInput, &d) }); i >= 0 {
					got = rules[purpose][i].CredentialID
				}
			}
			if got == id {
				use.Purposes = append(use.Purposes, purpose)
				if named {
					use.Via = "device"
				}
			}
		}
		if len(use.Purposes) > 0 {
			out.Devices = append(out.Devices, use)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.Total = int64(len(out.Devices))
	slices.SortFunc(out.Devices, func(a, b CredentialUse) int { return naturalCompare(a.Name, b.Name) })
	out.Devices = out.Devices[:min(limit, len(out.Devices))]
	return out, nil
}
