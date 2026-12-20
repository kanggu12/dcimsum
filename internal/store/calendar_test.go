package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// A user has one calendar address, which ends with all the ways to end what works without a sign-in.
func TestCalendarKey(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO users (username, password_hash, role, created_at, updated_at) VALUES ('admin', 'x', 'admin', 1, 1), ('look', 'x', 'viewer', 1, 1)")
		return err
	})
	set := func(user int64, hash, locale, name string) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error { return s.SetCalendarKey(ctx, tx, user, hash, locale, name) })
	}
	whose := func(hash string) string {
		t.Helper()
		u, err := s.CalendarUser(ctx, s.Read(), hash)
		if errors.Is(err, ErrNotFound) {
			return ""
		}
		if err != nil {
			t.Fatal(err)
		}
		return u.Username + "/" + u.Locale
	}
	if v, err := s.Calendar(ctx, s.Read(), 2); err != nil || v.CreatedAt != nil || v.UsedAt != nil {
		t.Fatalf("%v, %v", v, err)
	}
	set(1, "one", "", "first")
	set(2, "two", "ko", "second")
	if a, b := whose("one"), whose("two"); a != "admin/" || b != "look/ko" {
		t.Fatal(a, b)
	}
	// The name that the events carry is the first one, whoever makes an address later.
	if n, err := s.Installation(ctx, s.Read()); err != nil || n != "first" {
		t.Fatalf("%q, %v", n, err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.TouchCalendar(ctx, tx, 2) })
	if v, err := s.Calendar(ctx, s.Read(), 2); err != nil || v.CreatedAt == nil || v.UsedAt == nil {
		t.Fatalf("%v, %v", v, err)
	}
	// Another one takes its place, and nobody has read that yet.
	set(2, "three", "", "x")
	if v, err := s.Calendar(ctx, s.Read(), 2); err != nil || v.UsedAt != nil {
		t.Fatalf("%v, %v", v, err)
	}
	if a, b := whose("two"), whose("three"); a != "" || b != "look/" {
		t.Fatal(a, b)
	}
	for name, end := range map[string]func(tx *sql.Tx) error{
		"a new password":      func(tx *sql.Tx) error { return s.SetPassword(ctx, tx, 2, "y", "") },
		"no role any more":    func(tx *sql.Tx) error { return s.ShutOut(ctx, tx, 2) },
		"taken away":          func(tx *sql.Tx) error { return s.DropCalendarKey(ctx, tx, 2) },
		"the user is deleted": func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM users WHERE id = 3"); return err },
	} {
		user := int64(2)
		if name == "the user is deleted" {
			user = 3
			write(t, s, func(tx *sql.Tx) error {
				_, err := tx.Exec("INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES (3, 'gone', 'x', 'viewer', 1, 1)")
				return err
			})
		}
		set(user, name, "", "x")
		if whose(name) == "" {
			t.Fatalf("%s: there is none to end", name)
		}
		write(t, s, end)
		if got := whose(name); got != "" {
			t.Errorf("%s: it is still that of %s", name, got)
		}
	}
	if whose("one") == "" {
		t.Error("the address of someone else ended as well")
	}
}
