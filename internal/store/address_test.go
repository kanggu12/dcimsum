package store

import (
	"strings"
	"testing"
)

// What the databases' own programs take as an address is taken, and what is shown of one has neither
// who signs in nor a password.
func TestAddressesAsWritten(t *testing.T) {
	for _, c := range []struct{ where, user, password, shown string }{
		{"postgres://u:pw@db.example.com/dcim", "u", "pw", "postgres://db.example.com/dcim"},
		{"postgresql://u:pw@db.example.com:5433/dcim?sslmode=disable", "u", "pw", "postgresql://db.example.com:5433/dcim"},
		{"postgres://u:pw^{}[]|\"<>\u00e4@db/dcim", "u", "pw^{}[]|\"<>\u00e4", "postgres://db/dcim"},
		{"postgres://u%40realm:pw%2F%25@db/dcim", "u@realm", "pw/%", "postgres://db/dcim"},
		{"postgres://u:pw@%2Frun%2Fpostgresql/dcim", "u", "pw", "postgres://%2Frun%2Fpostgresql/dcim"},
		{"postgres://u:pw@one:5432,two/dcim", "u", "pw", "postgres://one:5432,two/dcim"},
		{"postgres://u:pw@[2001:db8::1]:5432,[2001:db8::2]/dcim", "u", "pw", "postgres://[2001:db8::1]:5432,[2001:db8::2]/dcim"},
		{"postgres:///dcim?host=/run/postgresql&user=u@realm&password=pw@", "u@realm", "pw@", "postgres:///dcim"},
		{"mysql://u:pw^|@db.example.com:3307/dcim?tls=true", "u", "pw^|", "mysql://db.example.com:3307/dcim"},
		{"mariadb://u:pw%40@[2001:db8::1]/dcim", "u", "pw@", "mariadb://[2001:db8::1]/dcim"},
	} {
		var user, password string
		if KindOf(c.where) == Postgres {
			cfg, err := postgresConfig(c.where)
			if err != nil {
				t.Errorf("%s: %v", c.where, err)
				continue
			}
			user, password = cfg.User, cfg.Password
		} else {
			cfg, err := mysqlConfig(c.where)
			if err != nil {
				t.Errorf("%s: %v", c.where, err)
				continue
			}
			user, password = cfg.User, cfg.Passwd
		}
		if user != c.user || password != c.password {
			t.Errorf("%s: %q and %q sign in", c.where, user, password)
		}
		if got := Shown(c.where); got != c.shown {
			t.Errorf("%s is shown as %s, want %s", c.where, got, c.shown)
		}
	}
	for _, where := range []string{
		"postgres://u:12/secret@db/dcim", "postgres://u:12@secret@db/dcim", "postgres://u:12?secret@db/dcim", "postgres://u:12@34?secret@db/dcim",
		"postgres://u:12#secret@db/dcim", "postgres://u:12%secret@db/dcim", "postgres://u:secret", "mysql://u:secret/12@db/dcim", "mysql://u:12^secret%@db/dcim",
		"postgres://u:12@db/dcim\nsecret", "postgres://u:secret@db:secret/dcim", "postgres://u:secret@db/dcim?sslmode=perhaps", "mysql://u:secret@db/",
	} {
		err := CheckAddress(where)
		if err == nil {
			t.Errorf("%q is taken", where)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v", where, err)
		}
		if got := Shown(where); strings.Contains(got, "secret") {
			t.Errorf("%q is shown as %s", where, got)
		}
	}
}
