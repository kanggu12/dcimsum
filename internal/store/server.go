package store

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/sys/unix"

	"github.com/kanggu12/dcimsum/internal/store/dialect"
)

// Kind is which database the data is in.
type Kind string

// The kinds of database.
const (
	SQLite   Kind = "sqlite"
	Postgres Kind = "postgres"
	MySQL    Kind = "mysql"
	MariaDB  Kind = "mariadb"
)

// KindOf is the kind that an address is of: that of a database server by its scheme, and SQLite
// for anything else, which is the path of a file. An address says mysql for both MySQL and
// MariaDB, and which it is shows once it answers.
func KindOf(where string) Kind {
	scheme, _, ok := strings.Cut(where, "://")
	if !ok {
		return SQLite
	}
	switch strings.ToLower(scheme) {
	case "postgres", "postgresql":
		return Postgres
	case "mysql":
		return MySQL
	case "mariadb":
		return MariaDB
	}
	return SQLite
}

// dial connects to a server, and gives the connection up when its machine has answered nothing for as
// long as a statement may wait. The system goes on trying for a quarter of an hour, in which nothing
// is written: a server that is gone in the middle of a write takes the one connection with it. The
// probes tell that of a connection that only waits for an answer.
func dial(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 10 * time.Second, Interval: 5 * time.Second}}
	if strings.HasPrefix(network, "tcp") {
		d.Control = func(_, _ string, c syscall.RawConn) error {
			var err error
			if refused := c.Control(func(fd uintptr) {
				err = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, int(lockWait.Milliseconds()))
			}); refused != nil {
				return refused
			}
			return err
		}
	}
	return d.DialContext(ctx, network, address)
}

// lockWait is how long a statement waits for what another holds. Tests make it shorter.
var lockWait = 30 * time.Second

// openServer opens a database on a server of its own.
func openServer(ctx context.Context, where string, migrate bool) (*Store, error) {
	s := &Store{kind: KindOf(where), shown: Shown(where), id: rand.Text(), scoping: &scoping{}}
	if err := s.newest(); err != nil {
		return nil, err
	}
	var start []string
	many := &hosts{takes: takesWrites(s.kind)}
	for _, one := range eachHost(where) {
		var raw driver.Connector
		var err error
		if s.kind == Postgres {
			raw, err = s.postgres(one)
		} else {
			raw, err = mysqlConnector(one)
		}
		if err != nil {
			return nil, err
		}
		_, at, _ := strings.Cut(Shown(one), "://")
		at, _, _ = strings.Cut(at, "/")
		many.each, many.names = append(many.each, raw), append(many.names, at)
	}
	s.each = many.each
	var raw driver.Connector = many
	if len(many.each) == 1 {
		// What it says itself is what there is to say, and a proxy knows best where it leads.
		raw = many.each[0]
	}
	s.d = dialect.MySQL
	if s.kind == Postgres {
		s.d = dialect.Postgres
		start = []string{fmt.Sprintf("SET lock_timeout = %d", lockWait.Milliseconds()),
			// A write reads what is there now, not what was when it began (see Write), whatever the
			// database is set to.
			"SET default_transaction_isolation = 'read committed'",
			// A server of dcimsum that is gone without a word, as with its machine, holds the writer
			// (see Write) until the database notices or another server of dcimsum ends its connections.
			"SET idle_in_transaction_session_timeout = 60000",
			"SET tcp_keepalives_idle = 5", "SET tcp_keepalives_interval = 3", "SET tcp_keepalives_count = 3"}
	}
	if err := s.meet(ctx, raw); err != nil {
		return nil, err
	}
	if s.kind != Postgres {
		start = []string{"SET NAMES utf8mb4 COLLATE " + s.collations()["{text}"],
			// || joins texts, "..." is a name and \ is a letter, as the standard has it; and a value
			// that does not fit is refused, not cut.
			"SET SESSION sql_mode = 'ANSI_QUOTES,PIPES_AS_CONCAT,NO_BACKSLASH_ESCAPES,STRICT_ALL_TABLES,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION'",
			// A write reads what is there now, not what was when it began (see Write).
			"SET SESSION TRANSACTION ISOLATION LEVEL READ COMMITTED",
			fmt.Sprintf("SET SESSION innodb_lock_wait_timeout = %d, group_concat_max_len = 1048576, wait_timeout = 60", int(lockWait.Seconds()))}
		if s.kind == MySQL {
			// What the next id of a table will be is then what it is and not what it was (see lastID).
			start = append(start, "SET SESSION information_schema_stats_expiry = 0")
		}
		if s.kind == MariaDB {
			// A filter of row ids from a second index, read in reverse order with a limit, gave no rows
			// on MariaDB 13.1.2: the audit log of the NetBoxes that ran, newest first, was empty while
			// two were there. Without it the answer is right and as quick on tables of this size.
			start = append(start, "SET SESSION optimizer_switch = 'rowid_filter=off'",
				// As PostgreSQL's above, and sooner: behind one address for several servers of the
				// database no other server of dcimsum can end the connections of one that is gone.
				"SET SESSION idle_write_transaction_timeout = 20")
		}
	}
	if s.galera {
		// A read waits for what other nodes have stored to be here: what a page stored on one is
		// there when it asks another.
		start = append(start, "SET SESSION wsrep_sync_wait = 1")
	}
	if err := s.nameHere(ctx, raw); err != nil {
		return nil, err
	}
	open := func(conns int, writes bool, met func(context.Context, driver.Conn) error) *sql.DB {
		db := sql.OpenDB(&connector{Connector: raw, d: s.d, start: start, met: met, age: &s.age, scoping: s.scoping, writes: writes})
		db.SetMaxOpenConns(conns)
		db.SetMaxIdleConns(conns)
		// Sooner than the server gives up on one.
		db.SetConnMaxIdleTime(45 * time.Second)
		db.SetConnMaxLifetime(30 * time.Minute)
		return db
	}
	// One writer, as with SQLite. What says that this server is there goes beside it and beside the
	// reads: a large write must not make it look gone.
	s.w, s.r, s.side = open(1, true, s.noteSession), open(min(16, max(4, runtime.NumCPU())), false, nil), open(2, true, nil)
	if migrate {
		if err := s.Migrate(ctx); err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}

// The oldest releases the tests run on.
const (
	oldestPostgres = 14
	oldestMySQL    = "8.0.21"
	oldestMariaDB  = "10.11.0"
)

// meet asks the server what it is, and refuses one that is too old.
func (s *Store) meet(ctx context.Context, c driver.Connector) error {
	db := sql.OpenDB(c)
	defer db.Close()
	if s.kind == Postgres {
		var n int
		var encoding string
		if err := db.QueryRowContext(ctx, "SELECT current_setting('server_version_num')::int, current_setting('server_version'), current_setting('server_encoding')").Scan(&n, &s.version, &encoding); err != nil {
			return plainConnect(err)
		}
		s.version, _, _ = strings.Cut(s.version, " ")
		if n/10000 < oldestPostgres {
			return fmt.Errorf("the server is PostgreSQL %s, and dcimsum needs %d or newer", s.version, oldestPostgres)
		}
		if encoding != "UTF8" {
			return fmt.Errorf("the database keeps its text in %s, and dcimsum needs UTF8: make one with CREATE DATABASE ... ENCODING 'UTF8' TEMPLATE template0", encoding)
		}
		return nil
	}
	var version string
	var name sql.NullString
	if err := db.QueryRowContext(ctx, "SELECT version(), database()").Scan(&version, &name); err != nil {
		return plainConnect(err)
	}
	if !name.Valid {
		return errors.New("the address has no database's name at its end")
	}
	s.version, _, _ = strings.Cut(version, "-")
	kind, oldest := MySQL, oldestMySQL
	// The address may say either name, as the two speak alike.
	if strings.Contains(strings.ToLower(version), "mariadb") {
		kind, oldest = MariaDB, oldestMariaDB
	}
	if s.kind = kind; kind == MariaDB {
		s.d = dialect.MariaDB
	}
	if older(s.version, oldest) {
		return fmt.Errorf("the server is %s %s, and dcimsum needs %s or newer", kind.Name(), s.version, strings.TrimSuffix(oldest, ".0"))
	}
	var said, value string
	switch err := db.QueryRowContext(ctx, "SHOW VARIABLES LIKE 'wsrep_on'").Scan(&said, &value); {
	case err == nil:
		s.galera = strings.EqualFold(value, "ON")
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	if err := db.QueryRowContext(ctx, "SHOW GLOBAL VARIABLES LIKE 'group_replication_group_name'").Scan(&said, &value); err == nil && value != "" {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM performance_schema.replication_group_members").Scan(&n); err != nil {
			slog.Warn("the database is kept by a group of servers that this user may not see, so one that is cut off from the others is not noticed: GRANT SELECT ON performance_schema.replication_group_members", "error", err)
		}
	}
	return nil
}

// eachHost are the addresses of the servers in one that has several, each with all the rest of it.
func eachHost(where string) []string {
	scheme, rest, _ := strings.Cut(where, "://")
	end := strings.IndexAny(rest, "/?")
	if end < 0 {
		end = len(rest)
	}
	who, hosts := "", rest[:end]
	if i := strings.LastIndexByte(hosts, '@'); i >= 0 {
		who, hosts = hosts[:i+1], hosts[i+1:]
	}
	var out []string
	for _, h := range strings.Split(hosts, ",") {
		out = append(out, scheme+"://"+who+h+rest[end:])
	}
	return out
}

// postgres makes connections to a PostgreSQL. The id of this program is in the name they have there,
// by which another server of dcimsum ends them when this one is gone (see evict).
func (s *Store) postgres(where string) (driver.Connector, error) {
	cfg, err := postgresConfig(where)
	if err != nil {
		return nil, err
	}
	cfg.DialFunc = dial
	name := cmp.Or(cfg.RuntimeParams["application_name"], "dcimsum")
	// PostgreSQL cuts a name after 63 bytes.
	cfg.RuntimeParams["application_name"] = name[:min(len(name), 63-1-len(s.id))] + " " + s.id
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = 10 * time.Second
	}
	return stdlib.GetConnector(*cfg), nil
}

// mysqlConnector makes connections to a MySQL or a MariaDB.
func mysqlConnector(where string) (driver.Connector, error) {
	cfg, err := mysqlConfig(where)
	if err != nil {
		return nil, err
	}
	return mysql.NewConnector(cfg)
}

// plainConnect is an error of the first connection without who was signing in, which the drivers
// put before what is wrong.
func plainConnect(err error) error {
	var c *pgconn.ConnectError
	if errors.As(err, &c) {
		if inner := errors.Unwrap(c); inner != nil {
			return &unreachable{inner}
		}
	}
	return err
}

// unreachable is a server that did not answer, or not as a database does.
type unreachable struct{ error }

func (u *unreachable) Unwrap() error { return u.error }

// older is whether a version is before another, number by number.
func older(v, than string) bool {
	a, b := strings.Split(v, "."), strings.Split(than, ".")
	for i := range b {
		if i >= len(a) {
			return true
		}
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x < y
		}
	}
	return false
}

// Name is what the kind is called.
func (k Kind) Name() string {
	switch k {
	case Postgres:
		return "PostgreSQL"
	case MySQL:
		return "MySQL"
	case MariaDB:
		return "MariaDB"
	}
	return "SQLite"
}

// collations are the names that stand for the two collations in MySQL's migrations. The ones they
// stand for tell a space at the end apart, as SQLite does.
func (s *Store) collations() map[string]string {
	if s.kind == MariaDB {
		return map[string]string{"{names}": "uca1400_nopad_as_ci", "{text}": s.d.Text()}
	}
	return map[string]string{"{names}": "utf8mb4_0900_as_ci", "{text}": s.d.Text()}
}

// mysqlConfig reads an address such as mysql://user:password@db.example.com:3306/dcimsum?tls=true.
func mysqlConfig(where string) (*mysql.Config, error) {
	a, err := parse(where)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse("mysql://" + a.hosts + a.path + "?" + a.query)
	if err != nil {
		return nil, errAddress
	}
	cfg := mysql.NewConfig()
	cfg.DialFunc = dial
	cfg.User, cfg.Passwd = a.user, a.password
	cfg.Net, cfg.Addr = "tcp", net.JoinHostPort(cmp.Or(u.Hostname(), "127.0.0.1"), cmp.Or(u.Port(), "3306"))
	cfg.DBName = strings.TrimPrefix(u.Path, "/")
	if cfg.DBName == "" {
		return nil, errors.New("it has no database's name at its end, as in mysql://user:password@db.example.com/dcimsum")
	}
	cfg.Timeout = 10 * time.Second
	// The driver writes the values into the statement itself, with the server's own rules for
	// quotes: one way to the server for each and not two.
	cfg.InterpolateParams = true
	// A row that was found counts as changed, whether its values were other ones or not.
	cfg.ClientFoundRows = true
	// The library writes what it notices to the standard error by itself.
	cfg.Logger = log{}
	var ca string
	for k, v := range u.Query() {
		switch v := v[0]; k {
		case "tls":
			switch v {
			case "true", "false", "preferred", "skip-verify":
				cfg.TLSConfig = v
			default:
				return nil, fmt.Errorf("tls is true, false, preferred or skip-verify, not %q", v)
			}
		case "tls-ca":
			ca = v
		case "socket":
			cfg.Net, cfg.Addr = "unix", v
		default:
			return nil, fmt.Errorf("%s is not a parameter of a MySQL address (tls, tls-ca and socket are)", k)
		}
	}
	if ca != "" {
		pem, err := os.ReadFile(ca)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s has no certificate in it", ca)
		}
		cfg.TLSConfig, cfg.TLS = "", &tls.Config{RootCAs: pool, ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}
	}
	return cfg, nil
}

// log takes what the MySQL driver says: a connection it found closed, which it opens again.
type log struct{}

func (log) Print(v ...any) { slog.Debug("the database's driver", "says", fmt.Sprint(v...)) }

// connector opens connections that take the store's SQL.
type connector struct {
	driver.Connector
	d *dialect.Dialect
	// start is what every connection is told first.
	start []string
	// met is told of each new one, when that is set.
	met func(context.Context, driver.Conn) error
	// age goes up when the server that takes writes is another one: older connections are to the
	// one before, which may go on answering as a copy that falls behind.
	age *atomic.Int64
	// scoping holds what is read to what a person sees; writes is of the connection that writes.
	scoping *scoping
	writes  bool
}

func (c *connector) Connect(ctx context.Context) (driver.Conn, error) {
	// Before the connection is made: one that is made while the servers change is thrown away.
	age := c.age.Load()
	raw, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, plainConnect(err)
	}
	for _, q := range c.start {
		if _, err := raw.(driver.ExecerContext).ExecContext(ctx, q, nil); err != nil {
			raw.Close()
			return nil, err
		}
	}
	if c.met != nil {
		if err := c.met(ctx, raw); err != nil {
			raw.Close()
			return nil, err
		}
	}
	return &conn{Conn: raw, d: c.d, age: age, now: c.age, scoping: c.scoping, writes: c.writes}, nil
}

// conn is a connection of a driver, with each statement put into the database's SQL on its way.
type conn struct {
	driver.Conn
	d *dialect.Dialect
	// failed is the last statement that failed and how: PostgreSQL refuses all that come after it in
	// the transaction, and says of those only that.
	failed string
	// age is the connector's when this was made, and now what that is now.
	age int64
	now *atomic.Int64
	// scoping holds what is read to what a person sees; writes is of the connection that writes.
	scoping *scoping
	writes  bool
}

// old is whether the servers have changed since the connection was made.
func (c *conn) old() bool { return c.now != nil && c.now.Load() != c.age }

func (c *conn) Prepare(query string) (driver.Stmt, error) {
	return c.Conn.Prepare(c.d.SQL(query))
}

func (c *conn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	query, err := c.scoping.sql(ctx, query, c.writes)
	if err != nil {
		return nil, err
	}
	return c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, c.d.SQL(query))
}

// BeginTx gives a transaction that only reads one view of the data from its beginning to its end,
// as SQLite's have.
func (c *conn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if opts.ReadOnly && opts.Isolation == driver.IsolationLevel(sql.LevelDefault) {
		opts.Isolation = driver.IsolationLevel(sql.LevelRepeatableRead)
	}
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	query, err := c.scoping.sql(ctx, query, c.writes)
	if err != nil {
		return nil, err
	}
	query = c.d.SQL(query)
	res, err := c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
	return res, c.explain(err, query)
}

// explain adds the statement to an error about how it is written, which says little without it:
// "could not determine data type of parameter $1".
func (c *conn) explain(err error, query string) error {
	var pe *pgconn.PgError
	var me *mysql.MySQLError
	switch {
	case err == nil:
		return nil
	case demoted(err) && c.now != nil:
		// The one before was the first to be told; whoever was too has the same age.
		c.now.CompareAndSwap(c.age, c.age+1)
		return err
	case errors.As(err, &pe) && pe.Code == "25P02":
		return fmt.Errorf("%w, after: %s", err, c.failed)
	case errors.As(err, &pe):
		c.failed = pe.Error() + ", in: " + query
		if !strings.HasPrefix(pe.Code, "42") {
			return err
		}
	// The state of everything that is wrong in a statement, and of the rights that a user lacks.
	case errors.As(err, &me) && string(me.SQLState[:2]) == "42":
	default:
		return err
	}
	return fmt.Errorf("%w, in: %s", err, query)
}

// demoted is whether err is a server saying that it takes no writes: it was the one that did and is a
// copy now, or it was cut off from the others that keep the same database.
func demoted(err error) bool {
	var pe *pgconn.PgError
	var me *mysql.MySQLError
	switch {
	case errors.As(err, &pe):
		return pe.Code == "25006"
	case errors.As(err, &me):
		return me.Number == 1290 || me.Number == 1836 || me.Number == 1047 || me.Number == 3100
	}
	return false
}

// returning ends an INSERT that answers with the id of its row.
const returning = " RETURNING id"

func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	query, err := c.scoping.sql(ctx, query, c.writes)
	if err != nil {
		return nil, err
	}
	insert, ok := strings.CutSuffix(query, returning)
	if !ok || c.d == dialect.Postgres {
		query = c.d.SQL(query)
		rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
		return rows, c.explain(err, query)
	}
	// MySQL says the id with the answer to the INSERT.
	res, err := c.ExecContext(ctx, insert, args)
	if errors.Is(err, driver.ErrSkip) {
		res, err = c.prepared(ctx, insert, args)
	}
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	return &oneID{id: id}, err
}

// prepared runs a statement that the driver does not take in one go, as with values that are too
// large to write into it.
func (c *conn) prepared(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	st, err := c.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	return st.(driver.StmtExecContext).ExecContext(ctx, args)
}

func (c *conn) Ping(ctx context.Context) error { return c.Conn.(driver.Pinger).Ping(ctx) }

func (c *conn) ResetSession(ctx context.Context) error {
	if c.old() {
		return driver.ErrBadConn
	}
	return c.Conn.(driver.SessionResetter).ResetSession(ctx)
}

func (c *conn) IsValid() bool {
	if c.old() {
		return false
	}
	if v, ok := c.Conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

// CheckNamedValue makes a value one that both servers take where SQLite does: yes and no are the
// numbers 1 and 0, and a text has no byte that is not text.
func (c *conn) CheckNamedValue(v *driver.NamedValue) error {
	var err error
	if v.Value, err = driver.DefaultParameterConverter.ConvertValue(v.Value); err != nil {
		return err
	}
	switch x := v.Value.(type) {
	case bool:
		v.Value = int64(0)
		if x {
			v.Value = int64(1)
		}
	case string:
		// A device can answer with anything.
		if strings.IndexByte(x, 0) >= 0 {
			x = strings.ReplaceAll(x, "\x00", "")
		}
		v.Value = strings.ToValidUTF8(x, "\uFFFD")
	}
	return nil
}

// oneID is the answer with the id of a new row.
type oneID struct {
	id   int64
	read bool
}

func (*oneID) Columns() []string { return []string{"id"} }
func (*oneID) Close() error      { return nil }

func (r *oneID) Next(dest []driver.Value) error {
	if r.read {
		return io.EOF
	}
	r.read, dest[0] = true, r.id
	return nil
}
