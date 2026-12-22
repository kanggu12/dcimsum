package store

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// CheckAddress tells whether an address of a database server can be read, without connecting.
func CheckAddress(where string) error {
	switch KindOf(where) {
	case Postgres:
		_, err := postgresConfig(where)
		return err
	case MySQL, MariaDB:
		_, err := mysqlConfig(where)
		return err
	}
	return errors.New("the address begins with postgres://, mysql:// or mariadb://")
}

// Shown is an address as it may be shown: the server and the name of the database, without who
// signs in and the parameters, as either may hold the password.
func Shown(where string) string {
	if KindOf(where) == SQLite {
		return where
	}
	a, err := parse(where)
	if err != nil {
		return string(KindOf(where))
	}
	scheme, _, _ := strings.Cut(where, "://")
	return strings.ToLower(scheme) + "://" + a.hosts + a.path
}

// address is one of a database server, taken apart and as it is written.
type address struct {
	user, password     string
	hosts, path, query string
}

// errAddress says what is wrong with an address without any of its text. A password with a character
// that means something in an address is cut there, and the rest of it stands where the server's name
// or the database's would.
var errAddress = errors.New("it does not read as postgres://USER:PASSWORD@HOST/DATABASE does, or with mysql or mariadb at its beginning. " +
	"In a password, every character but letters, digits and - . _ ~ is written with its number, as %40 for @, %2F for /, %3A for :, %3F for ?, %23 for # and %25 for %")

// parse takes an address apart. net/url is stricter than the databases' own programs: it refuses
// several servers in one address, and a ^ in a password.
func parse(where string) (*address, error) {
	if strings.ContainsFunc(where, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return nil, errors.New("it has a space or a line break in it, which an address has not")
	}
	_, rest, _ := strings.Cut(where, "://")
	if strings.Contains(rest, "#") || !escaped(rest) {
		return nil, errAddress
	}
	var a address
	rest, a.query, _ = strings.Cut(rest, "?")
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest, a.path = rest[:i], rest[i:]
	}
	a.hosts = rest
	if who, hosts, named := strings.Cut(rest, "@"); named {
		a.hosts = hosts
		a.user, a.password, _ = strings.Cut(who, ":")
	}
	if strings.Contains(a.hosts, "@") || strings.Contains(a.path, "@") {
		return nil, errAddress
	}
	for _, p := range strings.Split(a.query, "&") {
		if name, _, _ := strings.Cut(p, "="); strings.Contains(name, "@") {
			return nil, errAddress
		}
	}
	for _, h := range strings.Split(a.hosts, ",") {
		i := strings.LastIndexByte(h, ':')
		if i <= strings.LastIndexByte(h, ']') || i == len(h)-1 {
			continue
		}
		if n, err := strconv.ParseUint(h[i+1:], 10, 16); err != nil || n == 0 {
			return nil, errors.New("the port after the server's name is not a number from 1 to 65535")
		}
	}
	// Both were looked through above.
	a.user, _ = url.PathUnescape(a.user)
	a.password, _ = url.PathUnescape(a.password)
	return &a, nil
}

// escaped tells whether every % in a text begins a character written with its number.
func escaped(s string) bool {
	for {
		i := strings.IndexByte(s, '%')
		if i < 0 {
			return true
		}
		if len(s) < i+3 {
			return false
		}
		if _, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err != nil {
			return false
		}
		s = s[i+3:]
	}
}

// postgresConfig reads an address such as postgres://user:password@db.example.com/dcimsum?sslmode=require.
func postgresConfig(where string) (*pgx.ConnConfig, error) {
	if _, err := parse(where); err != nil {
		return nil, err
	}
	cfg, err := pgx.ParseConfig(where)
	if err == nil {
		return cfg, nil
	}
	if u := (*url.Error)(nil); errors.As(err, &u) {
		return nil, errAddress
	}
	says := err.Error()
	// Its message begins with the address, and what is wrong comes after.
	if bad := (*pgconn.ParseConfigError)(nil); errors.As(err, &bad) {
		says = says[strings.LastIndex(says, "`: ")+1:]
		says = strings.TrimPrefix(says, ": ")
	}
	return nil, fmt.Errorf("it cannot be used: %s", says)
}

// HostsOf are the servers in an address, each with its port, for a file none.
func HostsOf(where string) []string {
	if KindOf(where) == SQLite {
		return nil
	}
	a, err := parse(where)
	if err != nil {
		return nil
	}
	port := "3306"
	if KindOf(where) == Postgres {
		port = "5432"
	}
	var out []string
	for _, h := range strings.Split(a.hosts, ",") {
		u, err := url.Parse("tcp://" + h)
		if err != nil || u.Hostname() == "" {
			// A socket on this machine.
			continue
		}
		out = append(out, net.JoinHostPort(u.Hostname(), cmp.Or(u.Port(), port)))
	}
	return out
}
