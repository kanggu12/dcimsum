package store

import (
	"context"
	"database/sql"
	"net/url"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// maxViews is how many views one person keeps. A row of names to press is of no use long before
// that; the limit keeps a script that went wrong from filling the table.
const maxViews = 200

// viewQuery puts the filters of a view in the one form they are stored in: without the "?" of an
// address, without what is not a filter (the page number, which view it was, a form that opens), and
// with the keys in the order of their names, so that the same filters are the same text.
func viewQuery(s string) (string, error) {
	bad := &FieldError{Code: "invalid", Field: "query", Detail: "not what stands after the ? in an address"}
	s = strings.TrimPrefix(strings.TrimSpace(s), "?")
	if strings.ContainsAny(s, "# \t\r\n") || len(s) > 2000 {
		return "", bad
	}
	v, err := url.ParseQuery(s)
	if err != nil {
		return "", bad
	}
	for _, k := range []string{"offset", "view", "add"} {
		v.Del(k)
	}
	for k, list := range v {
		if list = slices.DeleteFunc(list, func(x string) bool { return x == "" }); len(list) == 0 {
			v.Del(k)
		} else {
			v[k] = list
		}
	}
	if len(v) == 0 {
		return "", &FieldError{Code: "required", Field: "query", Detail: "a view needs a search, a filter or an order"}
	}
	return v.Encode(), nil
}

// ListViews is the views a person has in their lists: their own, and those the others share. With a
// page, only those of that page.
func (s *Store) ListViews(ctx context.Context, q querier, userID int64, page string) ([]model.SavedView, error) {
	where, args := " WHERE (user_id = ? OR shared = 1)", []any{userID}
	if page != "" {
		where, args = where+" AND page = ?", append(args, page)
	}
	// One's own come first, as they are the ones one named.
	out, err := queryAll[model.SavedView](ctx, q, selectFrom[model.SavedView]("saved_views")+where+" ORDER BY page, iif(user_id = ?, 0, 1), name, id", append(args, userID)...)
	if err != nil {
		return nil, err
	}
	return out, fillOwners(ctx, q, out)
}

// GetView is one view, when this person has it in their lists. Somebody else's own one is not there
// for them, as it is not in the list.
func (s *Store) GetView(ctx context.Context, q querier, userID, id int64) (*model.SavedView, error) {
	v, err := queryOne[model.SavedView](ctx, q, selectFrom[model.SavedView]("saved_views")+" WHERE id = ? AND (user_id = ? OR shared = 1)", id, userID)
	if err != nil {
		return nil, err
	}
	one := []model.SavedView{*v}
	if err := fillOwners(ctx, q, one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// fillOwners adds the name of who saved each.
func fillOwners(ctx context.Context, q querier, list []model.SavedView) error {
	if len(list) == 0 {
		return nil
	}
	names, err := namesBy(ctx, q, "SELECT id, iif(display_name <> '', display_name, username) FROM users WHERE id IN (SELECT user_id FROM saved_views)")
	if err != nil {
		return err
	}
	for i := range list {
		list[i].Owner = names[list[i].UserID]
	}
	return nil
}

// CreateView saves a view for a person.
func (s *Store) CreateView(ctx context.Context, tx *sql.Tx, userID int64, in *model.SavedViewInput) (int64, error) {
	var err error
	if in.Query, err = viewQuery(in.Query); err != nil {
		return 0, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM saved_views WHERE user_id = ?", userID).Scan(&n); err != nil {
		return 0, err
	}
	if n >= maxViews {
		return 0, &FieldError{Code: "too_many", Field: "name", Detail: "there are " + itoa(maxViews) + " views already, which is as many as one person can keep"}
	}
	return insertRow(ctx, tx, "saved_views", &struct {
		model.SavedViewInput
		UserID int64 `db:"user_id"`
	}{*in, userID})
}

// UpdateView replaces a view that is in the person's lists, if it is still at version. It stays the
// one of who saved it. Whether they may is for the caller to say.
func (s *Store) UpdateView(ctx context.Context, tx *sql.Tx, userID, id, version int64, in *model.SavedViewInput) error {
	var err error
	if in.Query, err = viewQuery(in.Query); err != nil {
		return err
	}
	return updateRow(ctx, tx, "saved_views", id, version, in, func() (any, error) { return s.GetView(ctx, seen{tx}, userID, id) })
}

// DeleteView deletes a view.
func (s *Store) DeleteView(ctx context.Context, tx *sql.Tx, userID, id, version int64) error {
	return deleteRow(ctx, tx, "saved_views", id, version, func() (any, error) { return s.GetView(ctx, seen{tx}, userID, id) })
}

// KeepSharedViews gives the views that these users share with everybody to another person, before the
// users are deleted and what is theirs with them: they are in the lists of all. where is a condition
// on the users.
func (s *Store) KeepSharedViews(ctx context.Context, tx *sql.Tx, to int64, where string, args ...any) error {
	type shared struct {
		ID   int64  `db:"id"`
		Page string `db:"page"`
		Name string `db:"name"`
		Of   string `db:"username"`
	}
	list, err := queryAll[shared](ctx, tx, `SELECT v.id, v.page, v.name, u.username FROM saved_views v JOIN (SELECT id, username FROM users WHERE `+where+`) u ON u.id = v.user_id
		WHERE v.shared = 1 ORDER BY v.id`, args...)
	if err != nil {
		return err
	}
	for _, v := range list {
		// A person has each name once on a page. The second one says whose it was.
		name := v.Name
		for n := 1; ; n++ {
			var taken int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM saved_views WHERE user_id = ? AND page = ? AND name = ?", to, v.Page, name).Scan(&taken); err != nil {
				return err
			}
			if taken == 0 {
				break
			}
			tail := " (" + v.Of + ")"
			if n > 1 {
				tail = " (" + v.Of + " " + itoa(n) + ")"
			}
			name = firstLetters(v.Name, maxViewName-len([]rune(tail))) + tail
		}
		if _, err := tx.ExecContext(ctx, "UPDATE saved_views SET user_id = ?, name = ?, version = version + 1, updated_at = ? WHERE id = ?", to, name, model.Now(), v.ID); err != nil {
			return err
		}
	}
	return nil
}

// maxViewName is how many letters the name of a view has at most, as its input says.
const maxViewName = 80

// firstLetters is the first n letters of a text, and one at least.
func firstLetters(s string, n int) string {
	if r := []rune(s); len(r) > max(1, n) {
		return string(r[:max(1, n)])
	}
	return s
}
