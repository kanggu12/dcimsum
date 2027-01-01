package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Users

// ListUsers lists everyone who can sign in, by username.
func (s *Store) ListUsers(ctx context.Context, q querier) ([]model.User, error) {
	return queryAll[model.User](ctx, q, selectFrom[model.User]("users")+" ORDER BY username")
}

// GetUser is one user.
func (s *Store) GetUser(ctx context.Context, q querier, id int64) (*model.User, error) {
	return queryOne[model.User](ctx, q, selectFrom[model.User]("users")+" WHERE id = ?", id)
}

// UserByName is the user with a username, in any case.
func (s *Store) UserByName(ctx context.Context, q querier, username string) (*model.User, error) {
	u, err := queryOne[model.User](ctx, q, selectFrom[model.User]("users")+" WHERE username = ?", username)
	// A database server finds a name also by one with characters in it that do not show. The limit
	// on wrong passwords counts each way to write a name for itself, but for capitals, which it
	// takes as ToLower does and EqualFold does not: so there is one way only.
	asked := strings.ToLower(username)
	if err == nil && strings.ToLower(u.Username) != asked {
		return nil, ErrNotFound
	}
	return u, err
}

// CountUsers counts the users; none means the installation is not set up yet.
func (s *Store) CountUsers(ctx context.Context, q querier) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n)
	return n, err
}

// Bare is whether the installation has nothing of a server room in it yet: no site and no device.
func (s *Store) Bare(ctx context.Context, q querier) (bare bool, err error) {
	err = q.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM sites) + (SELECT count(*) FROM devices) = 0").Scan(&bare)
	return bare, err
}

// CountAdmins counts the admins who can sign in with a password here, so that the last one cannot
// be removed. Those of an identity provider do not count: with that one gone nobody could sign in.
func (s *Store) CountAdmins(ctx context.Context, q querier) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE role = 'admin' AND disabled = 0 AND provider_id IS NULL").Scan(&n)
	return n, err
}

// NewUser is a user to add, with the password already hashed.
type NewUser struct {
	Username     string `db:"username"`
	DisplayName  string `db:"display_name"`
	PasswordHash string `db:"password_hash"`
	Role         string `db:"role"`
	Locale       string `db:"locale"`
	// Narrow is somebody who is given some places and not everything (scope.go).
	Narrow bool `db:"-"`
	// ProviderID and Subject are for a user of an identity provider, who has no password.
	ProviderID *int64 `db:"provider_id"`
	Subject    string `db:"subject"`
}

// CreateUser adds a user.
func (s *Store) CreateUser(ctx context.Context, tx *sql.Tx, u *NewUser) (int64, error) {
	return insertRow(ctx, tx, "users", &struct {
		NewUser
		Everywhere bool `db:"everywhere"`
	}{*u, everywhere(u.Role, u.Narrow)})
}

// UserChange is what an admin may change about a user.
type UserChange struct {
	DisplayName string `db:"display_name"`
	Role        string `db:"role"`
	Disabled    bool   `db:"disabled"`
	Narrow      bool   `db:"-"`
}

// everywhere is whether a role holds in every place, as that of an admin always does.
func everywhere(role string, narrow bool) bool { return role == "admin" || !narrow }

// UpdateUser changes a user if it is still at version.
func (s *Store) UpdateUser(ctx context.Context, tx *sql.Tx, id, version int64, c *UserChange) error {
	return updateRow(ctx, tx, "users", id, version, &struct {
		UserChange
		Everywhere bool `db:"everywhere"`
	}{*c, everywhere(c.Role, c.Narrow)}, func() (any, error) { return s.GetUser(ctx, seen{tx}, id) })
}

// UserPrefs are what people change about themselves.
type UserPrefs struct {
	DisplayName string `db:"display_name"`
	Locale      string `db:"locale"`
	Theme       string `db:"theme"`
}

// UpdatePrefs changes a user's own preferences if the user is still at version.
func (s *Store) UpdatePrefs(ctx context.Context, tx *sql.Tx, id, version int64, p *UserPrefs) error {
	return updateRow(ctx, tx, "users", id, version, p, func() (any, error) { return s.GetUser(ctx, seen{tx}, id) })
}

// SetPassword stores a new password hash, ends the user's other sessions, revokes their tokens and
// ends their calendar address, so that a changed password locks out whoever knew the old one: a token
// made with the old password would otherwise keep the account open to them.
func (s *Store) SetPassword(ctx context.Context, tx *sql.Tx, id int64, hash, keepSession string) error {
	res, err := tx.ExecContext(ctx, "UPDATE users SET password_hash = ?, version = version + 1, updated_at = ? WHERE id = ?", hash, model.Now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := s.endKeys(ctx, tx, id); err != nil {
		return err
	}
	return s.EndSessions(ctx, tx, id, keepSession)
}

// endKeys ends what a user has that works without a sign-in: their tokens and their calendar address.
func (s *Store) endKeys(ctx context.Context, tx *sql.Tx, id int64) error {
	if _, err := tx.ExecContext(ctx, "UPDATE tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL", model.Now(), id); err != nil {
		return err
	}
	return s.DropCalendarKey(ctx, tx, id)
}

// EndSessions ends a user's sessions but the one whose hash is keepSession (none when empty).
func (s *Store) EndSessions(ctx context.Context, tx *sql.Tx, id int64, keepSession string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?", id, keepSession)
	return err
}

// DeleteUser deletes a user, with their sessions and tokens.
func (s *Store) DeleteUser(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "users", id, version, func() (any, error) { return s.GetUser(ctx, seen{tx}, id) })
}

// NoteLogin records when a user last signed in.
func (s *Store) NoteLogin(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE users SET last_login_at = ? WHERE id = ?", model.Now(), id)
	return err
}

// Sessions

// Session is a signed-in browser.
type Session struct {
	TokenHash  string       `db:"token_hash"`
	UserID     int64        `db:"user_id"`
	CSRF       string       `db:"csrf"`
	CreatedAt  model.Millis `db:"created_at"`
	LastSeenAt model.Millis `db:"last_seen_at"`
	ExpiresAt  model.Millis `db:"expires_at"`
	IP         string       `db:"ip"`
	UserAgent  string       `db:"user_agent"`
}

// CreateSession stores a session.
func (s *Store) CreateSession(ctx context.Context, tx *sql.Tx, sess *Session) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, csrf, created_at, last_seen_at, expires_at, ip, user_agent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, sess.TokenHash, sess.UserID, sess.CSRF, sess.CreatedAt, sess.LastSeenAt, sess.ExpiresAt, sess.IP, sess.UserAgent)
	return err
}

// GetSession is the session with a token hash, if it has not expired.
func (s *Store) GetSession(ctx context.Context, q querier, hash string) (*Session, error) {
	return queryOne[Session](ctx, q, selectFrom[Session]("sessions")+" WHERE token_hash = ? AND expires_at > ?", hash, model.Now())
}

// TouchSession moves a session's end further out; done at most once a minute per session by the
// caller, so that every request does not write.
func (s *Store) TouchSession(ctx context.Context, tx *sql.Tx, hash string, expires model.Millis) error {
	_, err := tx.ExecContext(ctx, "UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ?", model.Now(), expires, hash)
	return err
}

// DeleteSession ends a session.
func (s *Store) DeleteSession(ctx context.Context, tx *sql.Tx, hash string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", hash)
	return err
}

// DeleteExpiredSessions clears sessions that have ended.
func (s *Store) DeleteExpiredSessions(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", model.Now())
	return err
}

// Tokens

// tokenQuery selects tokens with the username of their owner.
const tokenQuery = `SELECT t.id, t.user_id, t.name, t.prefix, t.secret_hash, t.scope, t.created_at, t.last_used_at, t.expires_at, t.revoked_at, u.username
	FROM tokens t JOIN users u ON u.id = t.user_id`

// scanTokens reads rows of tokenQuery.
func scanTokens(rows *sql.Rows, err error) ([]model.Token, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Token{}
	for rows.Next() {
		var t model.Token
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Prefix, &t.SecretHash, &t.Scope, &t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt, &t.RevokedAt, &t.Username); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListTokens lists tokens, of one user when userID is not 0, the newest first.
func (s *Store) ListTokens(ctx context.Context, q querier, userID int64) ([]model.Token, error) {
	if userID != 0 {
		return scanTokens(q.QueryContext(ctx, tokenQuery+" WHERE t.user_id = ? ORDER BY t.id DESC", userID))
	}
	return scanTokens(q.QueryContext(ctx, tokenQuery+" ORDER BY t.id DESC"))
}

// TokenByPrefix is the token with a prefix, revoked or not; the caller decides.
func (s *Store) TokenByPrefix(ctx context.Context, q querier, prefix string) (*model.Token, error) {
	all, err := scanTokens(q.QueryContext(ctx, tokenQuery+" WHERE t.prefix = ?", prefix))
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, ErrNotFound
	}
	return &all[0], nil
}

// GetToken is one token.
func (s *Store) GetToken(ctx context.Context, q querier, id int64) (*model.Token, error) {
	all, err := scanTokens(q.QueryContext(ctx, tokenQuery+" WHERE t.id = ?", id))
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, ErrNotFound
	}
	return &all[0], nil
}

// CreateToken stores a token.
func (s *Store) CreateToken(ctx context.Context, tx *sql.Tx, t *model.Token) (int64, error) {
	return insertID(ctx, tx, `INSERT INTO tokens (user_id, name, prefix, secret_hash, scope, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		t.UserID, t.Name, t.Prefix, t.SecretHash, t.Scope, model.Now(), t.ExpiresAt)
}

// RevokeToken stops a token from working; it stays listed for the audit log.
func (s *Store) RevokeToken(ctx context.Context, tx *sql.Tx, id int64) error {
	res, err := tx.ExecContext(ctx, "UPDATE tokens SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL", model.Now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchToken notes when a token was last used.
func (s *Store) TouchToken(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE tokens SET last_used_at = ? WHERE id = ?", model.Now(), id)
	return err
}

// Meta and settings

// GetMeta reads a value about the database itself; a missing one is "".
func (s *Store) GetMeta(ctx context.Context, q querier, key string) (string, error) {
	var v string
	err := q.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// SetMeta writes a value about the database itself.
func (s *Store) SetMeta(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, setMeta, key, value)
	return err
}

const setMeta = "INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value"

// GetSettings reads every setting as JSON text by key.
func (s *Store) GetSettings(ctx context.Context, q querier) (map[string]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT key, value FROM settings")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSetting writes one setting as JSON text.
func (s *Store) SetSetting(ctx context.Context, tx *sql.Tx, key, value, by string) error {
	if key == "install.timezone" {
		was, err := zoneOf(ctx, tx)
		if err != nil {
			return err
		}
		var name string
		if json.Unmarshal([]byte(value), &name) == nil {
			if zone, err := time.LoadLocation(name); err == nil && zone.String() != was.String() {
				if err := s.moveQuietTimes(ctx, tx, was, zone); err != nil {
					return err
				}
			}
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at, updated_by) VALUES (?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		key, value, model.Now(), by)
	return err
}

// Audit

// AuditFilter narrows the audit log.
type AuditFilter struct {
	Entity   string
	EntityID int64
	UserID   int64
	// Q is words that must all be found in what was changed, who did it, from where, or the
	// request.
	Q string
	// Action is what was done: "update" to anything, or "device.update".
	Action string
	Before int64
	// Since and Until bound the time; 0 is no bound.
	Since model.Millis
	Until model.Millis
	Limit int
	// Hidden lists entities whose entries are left out.
	Hidden []string
}

// AddAudit records a change. Of a change that nothing was asked about yet it asks whether the person may make it, by
// what the entry says that it is of.
func (s *Store) AddAudit(ctx context.Context, tx *sql.Tx, entries ...*model.AuditEntry) error {
	b := batch{tx: tx, into: "INSERT INTO audit (at, user_id, token_id, actor, action, entity, entity_id, summary, before, after, request_id, ip)"}
	now := model.Now()
	for _, e := range entries {
		if limited(ctx) && !accessingOf(ctx).write.is() && e.EntityID != nil {
			if (e.Entity == "user" || e.Entity == "calendar") && *e.EntityID == AccessOf(ctx).User {
				Theirs(ctx)
			} else if table, ok := entityTables[e.Entity]; ok {
				if err := mayChange(ctx, tx, table, *e.EntityID); err != nil {
					return err
				}
			}
		}
		if err := b.add(ctx, now, e.UserID, e.TokenID, e.Actor, e.Action, e.Entity, e.EntityID, e.Summary, e.Before, e.After, e.RequestID, e.IP); err != nil {
			return err
		}
	}
	return b.write(ctx)
}

// auditDetailInList is the most that before and after of one entry may hold together, in bytes,
// and still come with the history of one thing. Each is one row of the thing, a few kilobytes;
// a save of a plan with its moves is the largest that names one thing.
const auditDetailInList = 64 << 10

// ListAudit lists the newest changes first, before the entry id Before when it is not 0.
//
// The list leaves before and after out (nil): GetAudit has them. A bulk edit of 5000 devices
// wrote an entry of 12 MB, and with them a page of 100 entries was 60 MB, and twenty such pages
// at once took a server of 4 GiB down. The history of one thing (Entity and EntityID both set)
// keeps them, as a device's page shows what each edit changed, unless an entry holds more than
// auditDetailInList.
func (s *Store) ListAudit(ctx context.Context, q querier, f AuditFilter) ([]model.AuditEntry, error) {
	before, after := "NULL", "NULL"
	if f.Entity != "" && f.EntityID != 0 {
		// octet_length reads the size from the row's header, not the text itself.
		fits := "ifnull(octet_length(before), 0) + ifnull(octet_length(after), 0) <= " + itoa(auditDetailInList)
		before, after = "CASE WHEN "+fits+" THEN before END", "CASE WHEN "+fits+" THEN after END"
	}
	cols := []string{}
	for _, c := range columnsOf(typeFor[model.AuditEntry]()) {
		switch c.name {
		case "before":
			cols = append(cols, before)
		case "after":
			cols = append(cols, after)
		case "items":
			cols = append(cols, auditItems)
		default:
			cols = append(cols, c.name)
		}
	}
	query := "SELECT " + strings.Join(cols, ", ") + " FROM audit WHERE 1 = 1"
	var args []any
	if f.Entity != "" {
		query, args = query+" AND entity = ?", append(args, f.Entity)
	}
	if f.EntityID != 0 {
		query, args = query+" AND entity_id = ?", append(args, f.EntityID)
	}
	if f.UserID != 0 {
		query, args = query+" AND user_id = ?", append(args, f.UserID)
	}
	if f.Action != "" {
		// Every action is the thing and what was done to it, with a dot between. What was done is
		// in the index audit_verb, written the same way.
		_, verb, whole := strings.Cut(f.Action, ".")
		if whole {
			query, args = query+" AND action = ?", append(args, f.Action)
		} else {
			verb = f.Action
		}
		query, args = query+" AND verb = ?", append(args, verb)
	}
	for _, w := range strings.Fields(f.Q) {
		like := "%" + likeEscape(w) + "%"
		query += ` AND (summary LIKE ? ESCAPE '\' OR actor LIKE ? ESCAPE '\' OR ip LIKE ? ESCAPE '\' OR request_id = ?)`
		args = append(args, like, like, like, w)
	}
	if f.Before != 0 {
		query, args = query+" AND id < ?", append(args, f.Before)
	}
	if f.Since != 0 {
		query, args = query+" AND at >= ?", append(args, f.Since)
	}
	if f.Until != 0 {
		query, args = query+" AND at < ?", append(args, f.Until)
	}
	for _, e := range f.Hidden {
		query, args = query+" AND entity <> ?", append(args, e)
	}
	list, err := queryAll[model.AuditEntry](ctx, q, query+" ORDER BY id DESC LIMIT "+itoa(pageLimit(f.Limit, 100)), args...)
	if err != nil {
		return nil, err
	}
	return list, nameEntries(ctx, q, list)
}

// GetAudit is one audit entry.
func (s *Store) GetAudit(ctx context.Context, q querier, id int64) (*model.AuditEntry, error) {
	cols := []string{}
	for _, c := range columnsOf(typeFor[model.AuditEntry]()) {
		if c.name == "items" {
			cols = append(cols, auditItems)
		} else {
			cols = append(cols, c.name)
		}
	}
	v, err := queryOne[model.AuditEntry](ctx, q, "SELECT "+strings.Join(cols, ", ")+" FROM audit WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.AuditEntry{*v}
	return &one[0], nameEntries(ctx, q, one)
}

// presentNames are the ids and names, as they are now, of the things whose entries name more than the thing itself: the
// ends that a cable had, the device that a part went into, the rack that units were reserved in.
var presentNames = map[string]string{
	"cable":            "SELECT c.id, coalesce(group_concat(d.name || ':' || e.port, ' - ' ORDER BY e.side), '') FROM cables c JOIN cable_ends e ON e.cable_id = c.id JOIN devices d ON d.id = e.device_id WHERE c.id IN (%s) GROUP BY c.id",
	"spare":            "SELECT p.id, p.name || ' (' || m.name || ')' FROM spares p JOIN rooms m ON m.id = p.room_id WHERE p.id IN (%s)",
	"photo":            "SELECT p.id, coalesce(d.name, k.name, '') || iif(p.caption <> '', ': ' || p.caption, '') FROM photos p LEFT JOIN devices d ON d.id = p.device_id LEFT JOIN racks k ON k.id = p.rack_id WHERE p.id IN (%s)",
	"rack_reservation": "SELECT v.id, v.name || ' (' || k.name || ')' FROM rack_reservations v JOIN racks k ON k.id = v.rack_id WHERE v.id IN (%s)",
	"room_object":      "SELECT o.id, o.kind || iif(o.label <> '', ' ' || o.label, '') FROM room_objects o WHERE o.id IN (%s)",
	"power_circuit":    "SELECT c.id, p.name || ' ' || c.name FROM power_circuits c JOIN power_panels p ON p.id = c.panel_id WHERE c.id IN (%s)",
	"rack_check":       "SELECT c.id, k.name FROM rack_checks c JOIN racks k ON k.id = c.rack_id WHERE c.id IN (%s)",
	"disposal":         "SELECT t.id, t.name FROM disposals t WHERE t.id IN (%s)",
	"rma":              "SELECT t.id, t.vendor || ' ' || CASE WHEN t.rma_number <> '' THEN t.rma_number WHEN t.case_number <> '' THEN t.case_number ELSE '#' || t.id END FROM rmas t WHERE t.id IN (%s)",
	"rca":              "SELECT id, title FROM rcas WHERE id IN (%s)",
	"reservation":      "SELECT a.id, a.address FROM ip_reservations a WHERE a.id IN (%s)",
	"work_order":       "SELECT w.id, w.title FROM work_orders w WHERE w.id IN (%s)",
	"quiet_time": "SELECT t.id, CASE WHEN t.many = 1 THEN 'many' WHEN t.device_id IS NOT NULL THEN 'device ' || ifnull(d.name, '') WHEN t.rack_id IS NOT NULL THEN 'rack ' || ifnull(k.name, '')" +
		" WHEN t.room_id IS NOT NULL THEN 'room ' || ifnull(m.name, '') ELSE 'all' END FROM quiet_times t LEFT JOIN devices d ON d.id = t.device_id LEFT JOIN racks k ON k.id = t.rack_id LEFT JOIN rooms m ON m.id = t.room_id WHERE t.id IN (%s)",
}

// nameEntries calls what others did to these by the thing's name now, for somebody who is not told what the entry said
// then: it can name another place (see the rule for audit).
func nameEntries(ctx context.Context, q querier, list []model.AuditEntry) error {
	if scopeOf(ctx) == nil {
		return nil
	}
	of := map[string][]int64{}
	for _, e := range list {
		if e.Summary == "" && e.EntityID != nil && presentNames[e.Entity] != "" && !slices.Contains(of[e.Entity], *e.EntityID) {
			of[e.Entity] = append(of[e.Entity], *e.EntityID)
		}
	}
	names := map[string]map[int64]string{}
	for entity, ids := range of {
		var err error
		if names[entity], err = namesBy(ctx, q, fmt.Sprintf(presentNames[entity], inList(ids))); err != nil {
			return err
		}
	}
	for i := range list {
		if e := &list[i]; e.Summary == "" && e.EntityID != nil {
			e.Summary = names[e.Entity][*e.EntityID]
		}
	}
	return nil
}

// auditItems counts the moves of a saved plan, the one kind of entry whose after is a list. Only
// those rows are read for it (CASE stops at the action): the after of a large bulk edit is
// megabytes, which the list does not read.
const auditItems = "CASE WHEN action = 'room.layout' AND after IS NOT NULL THEN json_array_length(after) END AS items"
