package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// edit is one change to record: what was done to what, and the thing before and after.
type edit struct {
	// Action is create, update, delete, or a word of the entity's own (accept, revoke, run).
	Action string
	Entity string
	ID     int64
	// Summary names the thing in the audit log, so that a deleted device still has a name there.
	Summary string
	Before  any
	After   any
}

// change runs fn in one write, records what it did in the audit log in the same write, and
// after the write is committed tells open pages what changed. Every write of the API goes
// through here, so that none can skip the audit log.
func (s *Server) change(ctx context.Context, fn func(tx *sql.Tx) (*edit, error)) (*edit, error) {
	var e *edit
	err := s.store.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if e, err = fn(tx); err != nil {
			return err
		}
		return s.audit(ctx, tx, e)
	})
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	s.events.Changed(e.Entity, e.ID)
	s.audited()
	return e, nil
}

// audited tells open pages that an entry was written to the audit log, once the write that
// holds it is committed. The log has its own event: pages refetched it on every change, and
// collection, which writes no entry, changes devices many times a second.
func (s *Server) audited() { s.events.Changed("audit", 0) }

// audit writes an entry for each edit, with who made the request.
func (s *Server) audit(ctx context.Context, tx *sql.Tx, edits ...*edit) error {
	p, ri := principal(ctx), request(ctx)
	entries := make([]*model.AuditEntry, len(edits))
	for i, e := range edits {
		entry := &model.AuditEntry{
			Action: e.Entity + "." + e.Action, Entity: e.Entity, Summary: e.Summary,
			RequestID: ri.ID, IP: ri.IP, Before: jsonOf(e.Before), After: jsonOf(e.After),
		}
		if e.ID != 0 {
			entry.EntityID = &e.ID
		}
		if p != nil {
			entry.UserID, entry.Actor = &p.UserID, p.Actor()
			if p.TokenID != 0 {
				entry.TokenID = &p.TokenID
			}
		}
		entries[i] = entry
	}
	return s.store.AddAudit(ctx, tx, entries...)
}

// jsonOf is v as JSON for the audit log; nothing is null.
func jsonOf(v any) model.RawJSON {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return nil
	}
	return b
}

// changedFields is a thing before and after with only the fields that differ, for an entry of
// the audit log about many things at once (a bulk edit, a save of a plan). Every field of each
// thing twice made the entry of a bulk edit of 5000 devices 12 MB, and the log read it whole.
// The fields that say which thing it is stay in both; updated_at is left out, as the entry has
// its own time.
func changedFields(before, after any) (map[string]json.RawMessage, map[string]json.RawMessage) {
	b, a := fieldsOf(before), fieldsOf(after)
	ob, oa := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	for k, v := range a {
		if k == "updated_at" {
			continue
		}
		w, had := b[k]
		if names[k] || !had || !bytes.Equal(v, w) {
			oa[k] = v
			if had {
				ob[k] = w
			}
		}
	}
	// A field the thing no longer has is a change too.
	for k, w := range b {
		if _, ok := a[k]; !ok && k != "updated_at" {
			ob[k] = w
		}
	}
	return ob, oa
}

// names are the fields that say which thing an entry of many things is about.
var names = map[string]bool{"id": true, "name": true, "label": true, "kind": true}

// fieldsOf is v as its JSON fields, each as the API writes it.
func fieldsOf(v any) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if b, err := json.Marshal(v); err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

// IDInput is a thing's id in the path.
type IDInput struct {
	ID int64 `path:"id" minimum:"1"`
}

// WriteInput is a change to a thing: its id, the version it is made from and the new fields.
type WriteInput[In any] struct {
	ID      int64  `path:"id" minimum:"1"`
	IfMatch string `header:"If-Match" doc:"The version the change is made from: the ETag the thing was read with. Required; without it the answer is 428."`
	Body    In
}

// DeleteInput is a deletion of a thing at a version.
type DeleteInput struct {
	ID      int64  `path:"id" minimum:"1"`
	IfMatch string `header:"If-Match" doc:"The version being deleted: the ETag the thing was read with. Required."`
}

// CreateInput is a new thing.
type CreateInput[In any] struct {
	Body In
}

// One is a thing with its version as the ETag.
type One[T any] struct {
	ETag string `header:"ETag"`
	Body *T
}

// List is a list of things; Total is how many there are in all, for paging.
type List[T any] struct {
	Body Page[T]
}

// Page is items and how many there are in all.
type Page[T any] struct {
	Items []T   `json:"items" nullable:"false"`
	Total int64 `json:"total"`
}

// Empty is an answer with no body.
type Empty struct{}

// aThing names an entity in a sentence: "an access path" for access_path.
func aThing(entity string) string {
	article := "a "
	if strings.ContainsRune("aeio", rune(entity[0])) {
		article = "an "
	}
	return article + strings.ReplaceAll(entity, "_", " ")
}

// pageOf answers with a part of a list that was worked out whole.
func pageOf[T any](s *Server, ctx context.Context, items []T, err error, limit, offset int) (*List[T], error) {
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	from := min(offset, len(items))
	out := page(items[from:min(from+limit, len(items))])
	out.Body.Total = int64(len(items))
	return out, nil
}

// page makes a Page of all the items.
func page[T any](items []T) *List[T] {
	if items == nil {
		items = []T{}
	}
	return &List[T]{Body: Page[T]{Items: items, Total: int64(len(items))}}
}

// resource is the plain operations of one kind of thing: read one, create, replace, delete.
// The list and anything special are written for each kind.
type resource[In, Out any] struct {
	// entity is the name in events and the audit log ("rack"); noun is the name in operation ids
	// ("Rack"); path is the collection's path ("/racks").
	entity, noun, path, tag string
	get                     func(ctx context.Context, q store.Querier, id int64) (*Out, error)
	create                  func(ctx context.Context, tx *sql.Tx, in *In) (int64, error)
	update                  func(ctx context.Context, tx *sql.Tx, id, version int64, in *In) error
	remove                  func(ctx context.Context, tx *sql.Tx, id, version int64) error
	name                    func(*Out) string
	version                 func(*Out) int64
	// in is get within a write, where that is another: who may change a thing reads all of it. logged is what the audit log
	// has of a thing, where that is not all of it.
	in     func(ctx context.Context, tx *sql.Tx, id int64) (*Out, error)
	logged func(*Out) any
	// after is what has to be done once a change is committed, before it is answered: before is nil for a new thing, and
	// after for one that is deleted.
	after func(ctx context.Context, before, after *Out)
	// Roles for reading, for creating and replacing, and for deleting.
	read, write, del string
}

// within reads a thing within a write.
func (r *resource[In, Out]) within(ctx context.Context, tx *sql.Tx, id int64) (*Out, error) {
	if r.in != nil {
		return r.in(ctx, tx, id)
	}
	return r.get(ctx, store.Seen(tx), id)
}

// log is what the audit log has of a thing.
func (r *resource[In, Out]) log(v *Out) any {
	if r.logged != nil {
		return r.logged(v)
	}
	return v
}

// register declares the operations the resource has functions for.
func (r *resource[In, Out]) register(s *Server, api huma.API) {
	if r.get != nil {
		huma.Register(api, op("get"+r.noun, http.MethodGet, r.path+"/{id}", r.read, "Get "+aThing(r.entity), r.tag),
			func(ctx context.Context, in *IDInput) (*One[Out], error) {
				v, err := r.get(ctx, s.store.Read(), in.ID)
				if err != nil {
					return nil, s.fail(ctx, err)
				}
				return &One[Out]{ETag: etag(r.version(v)), Body: v}, nil
			})
	}
	if r.create != nil {
		o := op("create"+r.noun, http.MethodPost, r.path, r.write, "Create "+aThing(r.entity), r.tag)
		o.DefaultStatus = http.StatusCreated
		huma.Register(api, o, func(ctx context.Context, in *CreateInput[In]) (*One[Out], error) {
			var out *Out
			_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				id, err := r.create(ctx, tx, &in.Body)
				if err != nil {
					return nil, err
				}
				// The answer is read back from the database, so that it shows what was stored
				// (defaults, normalised values), not what was sent.
				if out, err = r.within(ctx, tx, id); err != nil {
					return nil, err
				}
				return &edit{Action: "create", Entity: r.entity, ID: id, Summary: r.name(out), After: r.log(out)}, nil
			})
			if err != nil {
				return nil, err
			}
			if r.after != nil {
				r.after(ctx, nil, out)
			}
			return &One[Out]{ETag: etag(r.version(out)), Body: out}, nil
		})
	}
	if r.update != nil {
		huma.Register(api, op("update"+r.noun, http.MethodPut, r.path+"/{id}", r.write, "Replace "+aThing(r.entity), r.tag),
			func(ctx context.Context, in *WriteInput[In]) (*One[Out], error) {
				version, err := ifMatch(in.IfMatch)
				if err != nil {
					return nil, err
				}
				var before, out *Out
				_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
					var err error
					if before, err = r.within(ctx, tx, in.ID); err != nil {
						return nil, err
					}
					if err := r.update(ctx, tx, in.ID, version, &in.Body); err != nil {
						return nil, err
					}
					if out, err = r.within(ctx, tx, in.ID); err != nil {
						return nil, err
					}
					return &edit{Action: "update", Entity: r.entity, ID: in.ID, Summary: r.name(out), Before: r.log(before), After: r.log(out)}, nil
				})
				if err != nil {
					return nil, err
				}
				if r.after != nil {
					r.after(ctx, before, out)
				}
				return &One[Out]{ETag: etag(r.version(out)), Body: out}, nil
			})
	}
	if r.remove != nil {
		o := op("delete"+r.noun, http.MethodDelete, r.path+"/{id}", r.del, "Delete "+aThing(r.entity), r.tag)
		o.DefaultStatus = http.StatusNoContent
		huma.Register(api, o, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			var before *Out
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				var err error
				if before, err = r.within(ctx, tx, in.ID); err != nil {
					return nil, err
				}
				if err := r.remove(ctx, tx, in.ID, version); err != nil {
					return nil, err
				}
				return &edit{Action: "delete", Entity: r.entity, ID: in.ID, Summary: r.name(before), Before: r.log(before)}, nil
			})
			if err == nil && r.after != nil {
				r.after(ctx, before, nil)
			}
			return nil, err
		})
	}
}
