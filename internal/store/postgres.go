//go:build !js

package store

import (
	"cmp"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
)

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

// postgresConfig reads an address such as postgres://user:password@db.example.com/dcimsum?sslmode=require.
func postgresConfig(where string) (*pgx.ConnConfig, error) {
	if _, err := parse(where); err != nil {
		return nil, err
	}
	cfg, err := pgx.ParseConfig(where)
	if err == nil {
		// How many statements each connection keeps prepared. What is asked of many devices at once has their numbers in it and
		// is another statement each time: with 512 of them, as it comes, one connection held 600 MB in the database.
		cfg.StatementCacheCapacity = 64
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

func checkPostgres(where string) error { _, err := postgresConfig(where); return err }
