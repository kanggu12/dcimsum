package store

import (
	"database/sql/driver"
	"errors"
)

// postgres has no server to go to from a browser, and its driver would be half a megabyte more for a visitor of the
// demo to wait for.
func (s *Store) postgres(string) (driver.Connector, error) { return nil, errors.ErrUnsupported }

func checkPostgres(string) error { return errors.ErrUnsupported }
