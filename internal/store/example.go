package store

import (
	"context"
	"database/sql"
)

// The record of what the example installation created, so that it can be taken out again by
// id: deleting by name would take a thing someone made later under the same name.

// ExampleItem is one thing the example created.
type ExampleItem struct {
	Entity string
	ID     int64
}

// AddExampleItem records one thing the example created, in the write that created it.
func (s *Store) AddExampleItem(ctx context.Context, tx *sql.Tx, entity string, id int64) error {
	_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO example_items (entity, id) VALUES (?, ?)", entity, id)
	return err
}

// ExampleItems are the things the example created, in no order (removal puts them in one).
func (s *Store) ExampleItems(ctx context.Context, q querier) ([]ExampleItem, error) {
	rows, err := q.QueryContext(ctx, "SELECT entity, id FROM example_items")
	if err != nil {
		return nil, err
	}
	var out []ExampleItem
	for rows.Next() {
		var it ExampleItem
		if err := rows.Scan(&it.Entity, &it.ID); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, it)
	}
	return out, closeRows(rows)
}

// ClearExampleItems forgets the record, once the example is gone.
func (s *Store) ClearExampleItems(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM example_items")
	return err
}
