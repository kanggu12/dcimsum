package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The conditions of alert channels by custom fields, as team=Operations: whose machine it is decides who is told.

// fieldRule is the values of one field that a condition names.
type fieldRule struct {
	key    string
	values []string
}

// fieldRules puts the conditions of a list together by their fields, in their order.
func fieldRules(list []string) []fieldRule {
	var out []fieldRule
	for _, s := range list {
		key, value, _ := strings.Cut(s, "=")
		i := slices.IndexFunc(out, func(r fieldRule) bool { return r.key == key })
		if i < 0 {
			i, out = len(out), append(out, fieldRule{key: key})
		}
		out[i].values = append(out[i].values, wordsOf(value))
	}
	return out
}

// cond is the rule as SQL for a fault with its device d and its rack r. A device that has no value has that of its rack.
func (r fieldRule) cond(args *[]any) string {
	of := func(column, id string) string {
		*args = append(*args, r.key)
		return "(SELECT v.words FROM field_values v JOIN custom_fields f ON f.id = v.field_id WHERE v." + column + " = " + id + " AND f.field_key = ?)"
	}
	return oneOf("coalesce("+of("device_id", "d.id")+", "+of("rack_id", "r.id")+", '')", r.values, args)
}

// tidyFieldRules puts the conditions of a channel by custom fields in the form they are kept in, each value as its
// field has it. One of a field that is gone is refused in a new channel, and stays in one that is there.
func tidyFieldRules(ctx context.Context, q querier, list *[]string, at string, there bool) error {
	if len(*list) == 0 {
		return nil
	}
	fields, err := listFields(ctx, q)
	if err != nil {
		return err
	}
	out := []string{}
	for _, s := range *list {
		f, err := ParseFieldFilter(s)
		if err != nil || f.Op != "=" {
			return &FieldError{Code: "invalid", Field: at, Detail: fmt.Sprintf("%q is not a key, = and a value, as team=Operations", s)}
		}
		i := slices.IndexFunc(fields, func(c model.CustomField) bool { return c.Key == f.Key })
		if i < 0 {
			if !there {
				return &FieldError{Code: "not_found", Field: at, Detail: fmt.Sprintf("there is no custom field with the key %q", f.Key)}
			}
			out = append(out, f.Key+"="+f.Value)
			continue
		}
		v, wrong := fields[i].FromText(f.Value)
		if wrong != "" {
			return &FieldError{Code: "invalid", Field: at, Detail: fields[i].Name + " " + wrong}
		}
		out = append(out, f.Key+"="+model.FieldString(v))
	}
	slices.Sort(out)
	*list = slices.Compact(out)
	return nil
}

// inRules refuses a change that would leave channels with a condition that nothing fits any more: those that pick by a
// value of the field for which gone holds.
func (s *Store) inRules(ctx context.Context, tx *sql.Tx, key string, gone func(value string) bool, why string) error {
	channels, err := s.ListAlertChannels(ctx, tx)
	if err != nil {
		return err
	}
	var blockers []Ref
	for _, c := range channels {
		if slices.ContainsFunc(slices.Concat(c.Only.Fields, c.Except.Fields), func(r string) bool {
			k, value, _ := strings.Cut(r, "=")
			return k == key && gone(value)
		}) {
			blockers = append(blockers, Ref{Entity: "alert_channel", ID: c.ID, Name: c.Name})
		}
	}
	if len(blockers) > 0 {
		return &InUseError{Detail: why, Blockers: blockers}
	}
	return nil
}

// renameInRules gives the conditions of channels the new names of a field's choices.
func (s *Store) renameInRules(ctx context.Context, tx *sql.Tx, was *model.CustomField, in *model.CustomFieldWrite, renamed map[string]string) error {
	gone := func(value string) bool {
		return slices.Contains(was.Choices, value) && renamed[value] == "" && !slices.Contains(in.Choices, value)
	}
	if err := s.inRules(ctx, tx, was.Key, gone, "alert channels pick by a choice that is left out"); err != nil {
		return err
	}
	if len(renamed) == 0 {
		return nil
	}
	channels, err := s.ListAlertChannels(ctx, tx)
	if err != nil {
		return err
	}
	for _, c := range channels {
		changed := false
		for _, l := range []*[]string{&c.Only.Fields, &c.Except.Fields} {
			next := slices.Clone(*l)
			for i, r := range next {
				if k, value, _ := strings.Cut(r, "="); k == was.Key && renamed[value] != "" {
					next[i], changed = k+"="+renamed[value], true
				}
			}
			slices.Sort(next)
			*l = slices.Compact(next)
		}
		if !changed {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE alert_channels SET match_only = ?, match_except = ?, version = version + 1, updated_at = ? WHERE id = ?", c.Only, c.Except, model.Now(), c.ID); err != nil {
			return err
		}
	}
	return nil
}
