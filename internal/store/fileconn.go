package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
)

// fileConnector opens connections to an SQLite file that hold what they read to what a person sees (scope.go), as those
// to a server do.
type fileConnector struct {
	of      driver.Driver
	where   string
	scoping *scoping
	// writes is of the connection that writes (see scoping.sql).
	writes bool
}

func (c *fileConnector) Connect(context.Context) (driver.Conn, error) {
	raw, err := c.of.Open(c.where)
	if err != nil {
		return nil, err
	}
	return &fileConn{sqliteConn: raw.(sqliteConn), scoping: c.scoping, writes: c.writes}, nil
}

func (c *fileConnector) Driver() driver.Driver { return c.of }

// openFile is sql.Open for a file, with the rules of what a person sees.
func openFile(where string, rules *scoping, writes bool) (*sql.DB, error) {
	// The driver as it is registered, with what the package has given it.
	db, err := sql.Open("sqlite", where)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return sql.OpenDB(&fileConnector{of: db.Driver(), where: where, scoping: rules, writes: writes}), nil
}

// sqliteConn is what a connection of the driver can do, in a file and in a browser (sqlite.go, sqlite_js.go).
type sqliteConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.SessionResetter
	driver.Validator
}

type fileConn struct {
	sqliteConn
	scoping *scoping
	writes  bool
}

func (c *fileConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	query, err := c.scoping.sql(ctx, query, c.writes)
	if err != nil {
		return nil, err
	}
	return c.sqliteConn.PrepareContext(ctx, query)
}

func (c *fileConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	query, err := c.scoping.sql(ctx, query, c.writes)
	if err != nil {
		return nil, err
	}
	return c.sqliteConn.ExecContext(ctx, query, args)
}

func (c *fileConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	of, ok := c.sqliteConn.(driver.QueryerContext)
	if !ok {
		// The statement is prepared first, which comes by PrepareContext.
		return nil, driver.ErrSkip
	}
	query, err := c.scoping.sql(ctx, query, c.writes)
	if err != nil {
		return nil, err
	}
	return of.QueryContext(ctx, query, args)
}

func (c *fileConn) Ping(ctx context.Context) error {
	if of, ok := c.sqliteConn.(driver.Pinger); ok {
		return of.Ping(ctx)
	}
	return nil
}
