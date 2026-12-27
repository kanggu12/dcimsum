package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Credentials. The store keeps the sealed secret; sealing and opening is the vault's, so that the
// key never comes near SQL.

// credentialQuery selects credentials without their secrets.
var credentialQuery = selectFrom[model.Credential]("credentials")

// fillCredentials says for each credential whether it has a secret and how much names it.
func fillCredentials(ctx context.Context, q querier, creds []model.Credential) error {
	// By the devices, the rules and the paths that name it.
	var used [3]map[int64]int64
	for i, table := range []string{"device_credentials", "credential_rules", "access_path_hops"} {
		var err error
		if used[i], err = countBy(ctx, q, "SELECT credential_id, count(*) FROM "+table+" WHERE credential_id IS NOT NULL GROUP BY credential_id"); err != nil {
			return err
		}
	}
	secret, err := countBy(ctx, q, "SELECT id, length(secret) FROM credentials")
	if err != nil {
		return err
	}
	stores := map[int64]string{}
	if slices.ContainsFunc(creds, func(c model.Credential) bool { return c.StoreID != nil }) {
		rows, err := q.QueryContext(ctx, "SELECT id, name FROM secret_stores")
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return err
			}
			stores[id] = name
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	for i := range creds {
		id := creds[i].ID
		creds[i].UsedByRules, creds[i].UsedByPaths = used[1][id], used[2][id]
		creds[i].UsedBy = used[0][id] + used[1][id] + used[2][id]
		creds[i].HasSecret = secret[creds[i].ID] > 0 || creds[i].StoreID != nil
		if creds[i].StoreID != nil {
			creds[i].StoreName = stores[*creds[i].StoreID]
		}
	}
	return nil
}

// ListCredentials lists credentials by name, without their secrets.
func (s *Store) ListCredentials(ctx context.Context, q querier) ([]model.Credential, error) {
	out, err := queryAll[model.Credential](ctx, q, credentialQuery+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	return out, fillCredentials(ctx, q, out)
}

// GetCredential is one credential, without its secret.
func (s *Store) GetCredential(ctx context.Context, q querier, id int64) (*model.Credential, error) {
	v, err := queryOne[model.Credential](ctx, q, credentialQuery+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Credential{*v}
	err = fillCredentials(ctx, q, one)
	return &one[0], err
}

// CredentialSecret is the sealed secret of a credential.
func (s *Store) CredentialSecret(ctx context.Context, q querier, id int64) ([]byte, error) {
	var b []byte
	err := q.QueryRowContext(ctx, "SELECT secret FROM credentials WHERE id = ?", id).Scan(&b)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return b, err
}

// credentialRow is the stored part of a credential that the API sends in.
type credentialRow struct {
	Name        string `db:"name"`
	Kind        string `db:"kind"`
	Username    string `db:"username"`
	Sudo        string `db:"sudo"`
	Description string `db:"description"`
	// How an SNMPv3 user's messages are signed and encrypted.
	AuthProtocol string `db:"auth_protocol"`
	PrivProtocol string `db:"priv_protocol"`
	model.SecretPlace
}

// credentialRowOf is what of a credential goes into its row: all but the secret.
func credentialRowOf(in *model.CredentialInput) credentialRow {
	return credentialRow{Name: in.Name, Kind: in.Kind, Username: in.Username, Sudo: in.Sudo, Description: in.Description,
		AuthProtocol: in.AuthProtocol, PrivProtocol: in.PrivProtocol, SecretPlace: in.SecretPlace}
}

// CreateCredential adds a credential with an empty secret and returns its id; the caller seals
// the secret with the id bound in and stores it with SetCredentialSecret in the same write.
func (s *Store) CreateCredential(ctx context.Context, tx *sql.Tx, in *model.CredentialInput) (int64, error) {
	row := credentialRowOf(in)
	// The name as insertRow would have it, which is not used here for the secret's sake.
	cols, args := values(&row)
	if err := tidyName(cols, args); err != nil {
		return 0, err
	}
	now := model.Now()
	return insertID(ctx, tx, "INSERT INTO credentials ("+names(cols)+", secret, version, created_at, updated_at) VALUES ("+
		strings.Repeat("?, ", len(cols))+"?, 1, ?, ?)", append(args, []byte{}, now, now)...)
}

// UpdateCredential replaces a credential's fields (not its secret) if it is still at version.
func (s *Store) UpdateCredential(ctx context.Context, tx *sql.Tx, id, version int64, in *model.CredentialInput) error {
	row := credentialRowOf(in)
	// A community goes over the network as it is written: a password stored for the kind the
	// credential was before does not become one.
	if in.Kind == "snmp_v2c" {
		if _, err := tx.ExecContext(ctx, "UPDATE credentials SET secret = ? WHERE id = ? AND kind <> 'snmp_v2c'", []byte{}, id); err != nil {
			return err
		}
	}
	return updateRow(ctx, tx, "credentials", id, version, &row, func() (any, error) { return s.GetCredential(ctx, seen{tx}, id) })
}

// SetCredentialSecret stores a sealed secret, and that it was changed now.
func (s *Store) SetCredentialSecret(ctx context.Context, tx *sql.Tx, id int64, sealed []byte) error {
	_, err := tx.ExecContext(ctx, "UPDATE credentials SET secret = ?, secret_at = ? WHERE id = ?", sealed, model.Now(), id)
	return err
}

// ForgetCredentialSecret takes the secret that is stored here away, for one that is in a store from now on:
// when that was changed is what the store says.
func (s *Store) ForgetCredentialSecret(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE credentials SET secret = ?, secret_at = NULL WHERE id = ?", []byte{}, id)
	return err
}

// TouchCredential notes that a credential was used now.
func (s *Store) TouchCredential(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE credentials SET last_used_at = ? WHERE id = ?", model.Now(), id)
	return err
}

// DeleteCredential deletes a credential nothing uses: a device, a rule or an access path that
// names it would otherwise stop working without anyone having said so.
func (s *Store) DeleteCredential(ctx context.Context, tx *sql.Tx, id, version int64) error {
	blockers, err := refs(ctx, tx, "device", `SELECT d.id, d.name FROM device_credentials c JOIN devices d ON d.id = c.device_id WHERE c.credential_id = ? ORDER BY d.name`, id)
	if err != nil {
		return err
	}
	rules, err := refs(ctx, tx, "credential_rule", `SELECT r.id, `+ruleLabel+`
		FROM credential_rules r WHERE r.credential_id = ? ORDER BY r.purpose, r.priority DESC, r.id`, id)
	if err != nil {
		return err
	}
	paths, err := refs(ctx, tx, "access_path", `SELECT DISTINCT p.id, p.name FROM access_path_hops h JOIN access_paths p ON p.id = h.path_id WHERE h.credential_id = ?`, id)
	if err != nil {
		return err
	}
	if blockers = append(append(blockers, rules...), paths...); len(blockers) > 0 {
		return &InUseError{Detail: "devices, rules or access paths still use this credential", Blockers: blockers}
	}
	return deleteRow(ctx, tx, "credentials", id, version, func() (any, error) { return s.GetCredential(ctx, seen{tx}, id) })
}

// Credential rules

// ListCredentialRules lists the rules, the strongest first.
func (s *Store) ListCredentialRules(ctx context.Context, q querier) ([]model.CredentialRule, error) {
	out, err := queryAll[model.CredentialRule](ctx, q, selectFrom[model.CredentialRule]("credential_rules")+" ORDER BY purpose, priority DESC, id")
	if err != nil {
		return nil, err
	}
	names, err := namesBy(ctx, q, "SELECT id, name FROM credentials")
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].CredentialName = names[out[i].CredentialID]
	}
	return out, nil
}

// GetCredentialRule is one rule.
func (s *Store) GetCredentialRule(ctx context.Context, q querier, id int64) (*model.CredentialRule, error) {
	v, err := queryOne[model.CredentialRule](ctx, q, selectFrom[model.CredentialRule]("credential_rules")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	err = q.QueryRowContext(ctx, "SELECT name FROM credentials WHERE id = ?", v.CredentialID).Scan(&v.CredentialName)
	return v, err
}

// ruleLabel names a rule r in SQL: a rule has no name, so it is named by what it does, with a
// role or a room by its name.
const ruleLabel = `r.purpose || ' ' || CASE r.match
	WHEN 'all' THEN 'all'
	WHEN 'role' THEN 'role ' || ifnull((SELECT name FROM device_roles WHERE id = CAST(r.value AS INTEGER)), r.value)
	WHEN 'room' THEN 'room ' || ifnull((SELECT name FROM rooms WHERE id = CAST(r.value AS INTEGER)), r.value)
	ELSE r.match || ' ' || r.value END`

// rulesNaming are the rules that match on a role or a room (match) by its id.
func rulesNaming(ctx context.Context, q querier, match string, id int64) ([]Ref, error) {
	return refs(ctx, q, "credential_rule", `SELECT r.id, `+ruleLabel+`
		FROM credential_rules r WHERE r.match = ? AND CAST(r.value AS INTEGER) = ? ORDER BY r.purpose, r.priority DESC, r.id`, match, id)
}

// checkRule makes sure a rule's value means something for its kind of match, and that the role
// or room it names is there.
func checkRule(ctx context.Context, q querier, in *model.CredentialRuleInput) error {
	bad := func(d string) error { return &FieldError{Code: "invalid", Field: "value", Detail: d} }
	switch in.Match {
	case "all":
		in.Value = ""
	case "role", "room":
		n, err := strconv.ParseInt(in.Value, 10, 64)
		if err != nil || n < 1 {
			return bad("the value is the id of the " + in.Match)
		}
		// Kept as the number reads, so that 007 and 7 are one rule's value.
		in.Value = strconv.FormatInt(n, 10)
		table := map[string]string{"role": "device_roles", "room": "rooms"}[in.Match]
		var one int
		switch err := q.QueryRowContext(ctx, "SELECT 1 FROM "+table+" WHERE id = ?", n).Scan(&one); {
		case errors.Is(err, sql.ErrNoRows):
			return &FieldError{Code: "not_found", Field: "value", Detail: fmt.Sprintf("there is no %s with id %d", in.Match, n)}
		case err != nil:
			return err
		}
	case "tag", "name_glob":
		if strings.TrimSpace(in.Value) == "" {
			return bad("the value cannot be empty")
		}
		if in.Match == "name_glob" {
			if _, err := path.Match(in.Value, ""); err != nil {
				return bad("the pattern is not valid: " + err.Error())
			}
		}
	case "cidr":
		if _, _, err := net.ParseCIDR(in.Value); err != nil {
			return bad("the value is a network as 10.0.0.0/24")
		}
	}
	return nil
}

// mustServe refuses a credential that there is not, and one of a kind that is not for the purpose, which would only have come out
// at the next collection.
func mustServe(ctx context.Context, q querier, id int64, field, purpose string) error {
	var name, kind string
	switch err := q.QueryRowContext(ctx, "SELECT name, kind FROM credentials WHERE id = ?", id).Scan(&name, &kind); {
	case errors.Is(err, sql.ErrNoRows):
		return &FieldError{Code: "not_found", Field: field, Detail: fmt.Sprintf("there is no credential with id %d", id)}
	case err != nil:
		return err
	}
	// ssh_password and ssh_key are for ssh; snmp_v2c and snmp_v3 for snmp and for snmp_write.
	of, _, _ := strings.Cut(kind, "_")
	if to, _, _ := strings.Cut(purpose, "_"); of != to {
		return &FieldError{Code: "invalid", Field: field, Detail: fmt.Sprintf("%s is a credential for %s, and not for %s", name, of, purpose)}
	}
	return nil
}

// CreateCredentialRule adds a rule.
func (s *Store) CreateCredentialRule(ctx context.Context, tx *sql.Tx, in *model.CredentialRuleInput) (int64, error) {
	if err := checkRule(ctx, tx, in); err != nil {
		return 0, err
	}
	if err := mustServe(ctx, tx, in.CredentialID, "credential_id", in.Purpose); err != nil {
		return 0, err
	}
	return insertRow(ctx, tx, "credential_rules", in)
}

// UpdateCredentialRule replaces a rule if it is still at version.
func (s *Store) UpdateCredentialRule(ctx context.Context, tx *sql.Tx, id, version int64, in *model.CredentialRuleInput) error {
	if err := checkRule(ctx, tx, in); err != nil {
		return err
	}
	if err := mustServe(ctx, tx, in.CredentialID, "credential_id", in.Purpose); err != nil {
		return err
	}
	return updateRow(ctx, tx, "credential_rules", id, version, in, func() (any, error) { return s.GetCredentialRule(ctx, seen{tx}, id) })
}

// DeleteCredentialRule deletes a rule.
func (s *Store) DeleteCredentialRule(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "credential_rules", id, version, func() (any, error) { return s.GetCredentialRule(ctx, seen{tx}, id) })
}

// SetDeviceCredential gives a device its own credential for a purpose, or takes it away (id 0),
// after which the rules decide.
func (s *Store) SetDeviceCredential(ctx context.Context, tx *sql.Tx, deviceID int64, purpose string, credentialID int64) error {
	if credentialID == 0 {
		_, err := tx.ExecContext(ctx, "DELETE FROM device_credentials WHERE device_id = ? AND purpose = ?", deviceID, purpose)
		return err
	}
	if err := mustServe(ctx, tx, credentialID, "credential_id", purpose); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO device_credentials (device_id, purpose, credential_id) VALUES (?, ?, ?)
		ON CONFLICT (device_id, purpose) DO UPDATE SET credential_id = excluded.credential_id`, deviceID, purpose, credentialID)
	return mapError(err)
}

// OwnCredentials are the credentials that devices name themselves for a purpose, by device; those that follow the rules are
// not in it.
func (s *Store) OwnCredentials(ctx context.Context, q querier, purpose string, deviceIDs []int64) (map[int64]int64, error) {
	out := make(map[int64]int64, len(deviceIDs))
	for part := range slices.Chunk(deviceIDs, 500) {
		args := []any{purpose}
		for _, id := range part {
			args = append(args, id)
		}
		rows, err := q.QueryContext(ctx, "SELECT device_id, credential_id FROM device_credentials WHERE purpose = ? AND device_id IN ("+marks(len(part))+")", args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var device, credential int64
			if err := rows.Scan(&device, &credential); err != nil {
				rows.Close()
				return nil, err
			}
			out[device] = credential
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ResolvedCredential is the credential a device uses for a purpose, and where that came from.
type ResolvedCredential struct {
	Purpose      string `json:"purpose" enum:"ssh,bmc,snmp,snmp_write"`
	CredentialID int64  `json:"credential_id"`
	Name         string `json:"name"`
	// Via is "device" when the device names it itself, "rule" when a rule gave it, "" for none.
	Via    string `json:"via" enum:"device,rule,"`
	RuleID int64  `json:"rule_id,omitempty"`
}

// ResolveCredentials works out a device's credential for each purpose: the device's own choice
// first, then the rule with the highest priority that matches it (the older rule when two are
// equal). This is the only place the order is decided.
func (s *Store) ResolveCredentials(ctx context.Context, q querier, deviceID int64) (map[string]ResolvedCredential, error) {
	d, err := s.GetDevice(ctx, q, deviceID)
	if err != nil {
		return nil, err
	}
	out := map[string]ResolvedCredential{}
	rows, err := q.QueryContext(ctx, `SELECT c.purpose, c.credential_id, k.name FROM device_credentials c JOIN credentials k ON k.id = c.credential_id WHERE c.device_id = ?`, deviceID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r ResolvedCredential
		if err := rows.Scan(&r.Purpose, &r.CredentialID, &r.Name); err != nil {
			rows.Close()
			return nil, err
		}
		r.Via = "device"
		out[r.Purpose] = r
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	rules, err := s.ListCredentialRules(ctx, q)
	if err != nil {
		return nil, err
	}
	// ListCredentialRules sorts by priority, highest first, then by id: the first match wins.
	for _, rule := range rules {
		if _, done := out[rule.Purpose]; done {
			continue
		}
		if RuleMatches(rule.CredentialRuleInput, d) {
			out[rule.Purpose] = ResolvedCredential{Purpose: rule.Purpose, CredentialID: rule.CredentialID, Name: rule.CredentialName, Via: "rule", RuleID: rule.ID}
		}
	}
	return out, nil
}

// RuleMatches tells whether a rule applies to a device.
func RuleMatches(r model.CredentialRuleInput, d *model.Device) bool {
	switch r.Match {
	case "all":
		return true
	case "role":
		return d.RoleID != nil && strconv.FormatInt(*d.RoleID, 10) == r.Value
	case "room":
		// The room of its rack alone. That of a unit on the floor is the plan's it is drawn on, and
		// whoever may draw could so have the room's credential sent to it, with no admin asked: only
		// a write of the device or its rack is looked at for that (noteCredentials).
		return d.RackID != nil && d.RoomID != nil && strconv.FormatInt(*d.RoomID, 10) == r.Value
	case "tag":
		for _, t := range d.Tags {
			if strings.EqualFold(t, r.Value) {
				return true
			}
		}
	case "name_glob":
		ok, _ := path.Match(strings.ToLower(r.Value), strings.ToLower(d.Name))
		return ok
	case "cidr":
		_, n, err := net.ParseCIDR(r.Value)
		if err != nil {
			return false
		}
		ip := net.ParseIP(addressHost(purposeAddress(r.Purpose, d)))
		return ip != nil && n.Contains(ip)
	}
	return false
}

// purposeAddress is where a purpose's secret goes: the host's address, or the BMC's for the purpose
// bmc. SNMP, read or write, goes to an address of its own where the device has one. Empty when
// there is none.
func purposeAddress(purpose string, d *model.Device) string {
	addr := d.HostIP
	switch {
	case purpose == "bmc":
		addr = d.BMCAddress
	case (purpose == "snmp" || purpose == "snmp_write") && d.SNMPAddress != nil && strings.TrimSpace(*d.SNMPAddress) != "":
		addr = d.SNMPAddress
	}
	if addr == nil {
		return ""
	}
	return *addr
}

// addressHost is the host part of an address as a device form takes it: an address, an address
// and port, or for a BMC a URL ("https://[2001:db8::5]:8443/").
func addressHost(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "://") {
		// A URL: its host, without the brackets of an IPv6 address.
		if u, err := url.Parse(s); err == nil {
			return u.Hostname()
		}
		return ""
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		return h
	}
	// An IPv6 address in brackets without a port.
	return strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
}

// Access paths

// ListAccessPaths lists access paths by name, with their hops and how many devices use each.
func (s *Store) ListAccessPaths(ctx context.Context, q querier) ([]model.AccessPath, error) {
	out, err := queryAll[model.AccessPath](ctx, q, selectFrom[model.AccessPath]("access_paths")+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	return out, fillAccessPaths(ctx, q, out)
}

// GetAccessPath is one access path.
func (s *Store) GetAccessPath(ctx context.Context, q querier, id int64) (*model.AccessPath, error) {
	v, err := queryOne[model.AccessPath](ctx, q, selectFrom[model.AccessPath]("access_paths")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.AccessPath{*v}
	err = fillAccessPaths(ctx, q, one)
	return &one[0], err
}

// fillAccessPaths adds the hops and the device counts.
func fillAccessPaths(ctx context.Context, q querier, paths []model.AccessPath) error {
	gateways, err := namesBy(ctx, q, "SELECT id, name FROM gateways")
	if err != nil {
		return err
	}
	pos := map[int64]int{}
	for i := range paths {
		pos[paths[i].ID] = i
		paths[i].Hops = []model.Hop{}
		if g := paths[i].GatewayID; g != nil {
			paths[i].GatewayName = gateways[*g]
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT h.path_id, h.host, h.port, h.credential_id, c.name FROM access_path_hops h
		JOIN credentials c ON c.id = h.credential_id ORDER BY h.path_id, h.seq`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var h model.Hop
		if err := rows.Scan(&id, &h.Host, &h.Port, &h.CredentialID, &h.CredentialName); err != nil {
			rows.Close()
			return err
		}
		if i, ok := pos[id]; ok {
			paths[i].Hops = append(paths[i].Hops, h)
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	// A device whose system and whose BMC are reached on it is one device.
	counts, err := countBy(ctx, q, `SELECT p, count(*) FROM (SELECT id, access_path_id AS p FROM devices WHERE access_path_id IS NOT NULL
		UNION SELECT id, bmc_access_path_id FROM devices WHERE bmc_access_path_id IS NOT NULL) used GROUP BY p`)
	if err != nil {
		return err
	}
	for i := range paths {
		paths[i].Devices = counts[paths[i].ID]
	}
	return nil
}

// accessPathRow is the stored part of an access path; the hops are a table of their own.
type accessPathRow struct {
	Name        string `db:"name"`
	Description string `db:"description"`
	GatewayID   *int64 `db:"gateway_id"`
}

// pathRow is what of a path goes into its row. One that leads nowhere is refused: its devices would be read straight
// from this server, which nobody asked for.
func pathRow(ctx context.Context, tx *sql.Tx, in *model.AccessPathInput) (*accessPathRow, error) {
	if in.GatewayID == nil && len(in.Hops) == 0 {
		return nil, &FieldError{Code: "required", Field: "hops", Detail: "a path has a gateway, a host to go through, or both"}
	}
	if err := mustExist(ctx, tx, "gateways", in.GatewayID, "gateway_id"); err != nil {
		return nil, err
	}
	return &accessPathRow{Name: in.Name, Description: in.Description, GatewayID: in.GatewayID}, nil
}

// writeHops replaces the hops of a path.
func writeHops(ctx context.Context, tx *sql.Tx, id int64, hops []model.Hop) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM access_path_hops WHERE path_id = ?", id); err != nil {
		return err
	}
	for i, h := range hops {
		if err := mustServe(ctx, tx, h.CredentialID, fmt.Sprintf("hops[%d].credential_id", i), "ssh"); err != nil {
			return err
		}
		port := h.Port
		if port == 0 {
			port = 22
		}
		// An empty host would be this server itself, and no file with it could be imported.
		host := strings.TrimSpace(h.Host)
		if host == "" {
			return &FieldError{Code: "invalid", Field: fmt.Sprintf("hops[%d].host", i), Detail: "the host is empty"}
		}
		if !model.CleanHost(host) {
			return &FieldError{Code: "invalid", Field: fmt.Sprintf("hops[%d].host", i), Detail: "not an IP address or a host name"}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO access_path_hops (path_id, seq, host, port, credential_id) VALUES (?, ?, ?, ?, ?)",
			id, i, host, port, h.CredentialID); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// CreateAccessPath adds an access path with its hops.
func (s *Store) CreateAccessPath(ctx context.Context, tx *sql.Tx, in *model.AccessPathInput) (int64, error) {
	row, err := pathRow(ctx, tx, in)
	if err != nil {
		return 0, err
	}
	id, err := insertRow(ctx, tx, "access_paths", row)
	if err != nil {
		return 0, err
	}
	return id, writeHops(ctx, tx, id, in.Hops)
}

// UpdateAccessPath replaces an access path and its hops if it is still at version.
func (s *Store) UpdateAccessPath(ctx context.Context, tx *sql.Tx, id, version int64, in *model.AccessPathInput) error {
	row, err := pathRow(ctx, tx, in)
	if err != nil {
		return err
	}
	was, err := viaOf(ctx, tx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := updateRow(ctx, tx, "access_paths", id, version, row, func() (any, error) { return s.GetAccessPath(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	if err := writeHops(ctx, tx, id, in.Hops); err != nil {
		return err
	}
	return s.carryPath(ctx, tx, id, was)
}

// DeleteAccessPath deletes an access path no device goes through.
func (s *Store) DeleteAccessPath(ctx context.Context, tx *sql.Tx, id, version int64) error {
	blockers, err := refs(ctx, tx, "device", "SELECT id, name FROM devices WHERE access_path_id = ? OR bmc_access_path_id = ? ORDER BY name", id, id)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &InUseError{Detail: "devices are still reached through this path", Blockers: blockers}
	}
	return deleteRow(ctx, tx, "access_paths", id, version, func() (any, error) { return s.GetAccessPath(ctx, seen{tx}, id) })
}

// Host keys and TLS pins

// gatewayNames are the names of the gateways, for the ways that keys are kept under.
func gatewayNames(ctx context.Context, q querier) (map[int64]string, error) {
	return namesBy(ctx, q, "SELECT id, name FROM gateways")
}

// ListHostKeys lists the SSH host keys, the changed ones first.
func (s *Store) ListHostKeys(ctx context.Context, q querier) ([]model.HostKey, error) {
	out, err := queryAll[model.HostKey](ctx, q, selectFrom[model.HostKey]("host_keys")+" ORDER BY state = 'changed' DESC, address, port, via")
	if err != nil {
		return nil, err
	}
	names, err := gatewayNames(ctx, q)
	for i := range out {
		out[i].Gateway = names[model.ChainGateway(out[i].Via)]
	}
	return out, err
}

// GetHostKey is one host key.
func (s *Store) GetHostKey(ctx context.Context, q querier, id int64) (*model.HostKey, error) {
	v, err := queryOne[model.HostKey](ctx, q, selectFrom[model.HostKey]("host_keys")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	names, err := gatewayNames(ctx, q)
	v.Gateway = names[model.ChainGateway(v.Via)]
	return v, err
}

// HostKeysFor are the keys kept for an address and port reached through via (the jump hosts in
// front, empty when straight).
func (s *Store) HostKeysFor(ctx context.Context, q querier, via, address string, port int64) ([]model.HostKey, error) {
	return queryAll[model.HostKey](ctx, q, selectFrom[model.HostKey]("host_keys")+" WHERE via = ? AND address = ? AND port = ?", via, address, port)
}

// TrustHostKey keeps a key seen for the first time.
func (s *Store) TrustHostKey(ctx context.Context, tx *sql.Tx, via, address string, port int64, keyType, fingerprint string, key []byte) error {
	now := model.Now()
	_, err := tx.ExecContext(ctx, `INSERT INTO host_keys (via, address, port, key_type, fingerprint, public_key, first_seen_at, last_seen_at, state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'trusted') ON CONFLICT (via, address, port, key_type) DO NOTHING`, via, address, port, keyType, fingerprint, key, now, now)
	return err
}

// SeenHostKey notes that a trusted key was seen again.
func (s *Store) SeenHostKey(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE host_keys SET last_seen_at = ? WHERE id = ?", model.Now(), id)
	return err
}

// OfferHostKey keeps a key that differs from the trusted one beside it, and marks the trusted
// one changed, for an admin to look at.
func (s *Store) OfferHostKey(ctx context.Context, tx *sql.Tx, id int64, fingerprint string, key []byte) error {
	_, err := tx.ExecContext(ctx, "UPDATE host_keys SET state = 'changed', offered_key = ?, offered_fingerprint = ?, offered_at = ? WHERE id = ?",
		key, fingerprint, model.Now(), id)
	return err
}

// AcceptHostKey makes the offered key the trusted one.
// seen is the offered fingerprint the admin looked at: a host that offers yet another key by
// the time they accept is not trusted on their word for the earlier one.
func (s *Store) AcceptHostKey(ctx context.Context, tx *sql.Tx, id int64, seen string) error {
	res, err := tx.ExecContext(ctx, `UPDATE host_keys SET public_key = offered_key, fingerprint = offered_fingerprint, state = 'trusted',
		offered_key = NULL, offered_fingerprint = NULL, offered_at = NULL, first_seen_at = ?, last_seen_at = ?
		WHERE id = ? AND state = 'changed' AND offered_key IS NOT NULL AND offered_fingerprint = ?`, model.Now(), model.Now(), id, seen)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notAccepted(ctx, tx, "host_keys", id, "no other key is waiting for this host", "the host offers another key than the one you saw; look at it again")
	}
	return nil
}

// notAccepted says why an accept changed nothing: no offer is waiting, or the one waiting is
// not the one the admin saw. table is one of the two trust tables, never a value from outside.
func notAccepted(ctx context.Context, tx *sql.Tx, table string, id int64, none, other string) error {
	var waiting sql.NullString
	err := tx.QueryRowContext(ctx, "SELECT offered_fingerprint FROM "+table+" WHERE id = ? AND state = 'changed'", id).Scan(&waiting)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if waiting.Valid {
		return &FieldError{Code: "offer_changed", Field: "fingerprint", Detail: other}
	}
	return &FieldError{Code: "not_changed", Detail: none}
}

// DeleteHostKey forgets a key: the next connection trusts whatever key the host shows.
func (s *Store) DeleteHostKey(ctx context.Context, tx *sql.Tx, id int64) error {
	res, err := tx.ExecContext(ctx, "DELETE FROM host_keys WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListTLSPins lists the BMC certificate pins, the changed ones first.
func (s *Store) ListTLSPins(ctx context.Context, q querier) ([]model.TLSPin, error) {
	out, err := queryAll[model.TLSPin](ctx, q, selectFrom[model.TLSPin]("tls_pins")+" ORDER BY state = 'changed' DESC, address, port, via")
	if err != nil {
		return nil, err
	}
	names, err := gatewayNames(ctx, q)
	for i := range out {
		out[i].Gateway = names[model.ChainGateway(out[i].Via)]
	}
	return out, err
}

// TLSPinFor is the pin for an address and port reached through via, or nil.
func (s *Store) TLSPinFor(ctx context.Context, q querier, via, address string, port int64) (*model.TLSPin, error) {
	v, err := queryOne[model.TLSPin](ctx, q, selectFrom[model.TLSPin]("tls_pins")+" WHERE via = ? AND address = ? AND port = ?", via, address, port)
	if err == ErrNotFound {
		return nil, nil
	}
	return v, err
}

// TrustTLSPin keeps a certificate seen for the first time.
func (s *Store) TrustTLSPin(ctx context.Context, tx *sql.Tx, via, address string, port int64, fingerprint, subject string) error {
	now := model.Now()
	_, err := tx.ExecContext(ctx, `INSERT INTO tls_pins (via, address, port, fingerprint, subject, first_seen_at, last_seen_at, state)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'trusted') ON CONFLICT (via, address, port) DO NOTHING`, via, address, port, fingerprint, subject, now, now)
	return err
}

// SeenTLSPin notes that a trusted certificate was seen again.
func (s *Store) SeenTLSPin(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE tls_pins SET last_seen_at = ? WHERE id = ?", model.Now(), id)
	return err
}

// OfferTLSPin keeps a certificate that differs from the trusted one beside it.
func (s *Store) OfferTLSPin(ctx context.Context, tx *sql.Tx, id int64, fingerprint, subject string) error {
	_, err := tx.ExecContext(ctx, "UPDATE tls_pins SET state = 'changed', offered_fingerprint = ?, offered_subject = ?, offered_at = ? WHERE id = ?",
		fingerprint, subject, model.Now(), id)
	return err
}

// AcceptTLSPin makes the offered certificate the trusted one.
// seen is the offered fingerprint the admin looked at, as for AcceptHostKey.
func (s *Store) AcceptTLSPin(ctx context.Context, tx *sql.Tx, id int64, seen string) error {
	res, err := tx.ExecContext(ctx, `UPDATE tls_pins SET fingerprint = offered_fingerprint, subject = offered_subject, state = 'trusted',
		offered_fingerprint = NULL, offered_subject = NULL, offered_at = NULL, first_seen_at = ?, last_seen_at = ?
		WHERE id = ? AND state = 'changed' AND offered_fingerprint = ?`, model.Now(), model.Now(), id, seen)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notAccepted(ctx, tx, "tls_pins", id, "no other certificate is waiting for this BMC", "the BMC offers another certificate than the one you saw; look at it again")
	}
	return nil
}

// DeleteTLSPin forgets a pin.
func (s *Store) DeleteTLSPin(ctx context.Context, tx *sql.Tx, id int64) error {
	res, err := tx.ExecContext(ctx, "DELETE FROM tls_pins WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
