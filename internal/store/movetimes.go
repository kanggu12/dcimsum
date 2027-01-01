package store

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// isTime tells whether a column holds times, in milliseconds since 1970: each that does is called at, since,
// something_at or something_since.
func isTime(column string) bool {
	return column == "at" || column == "since" || strings.HasSuffix(column, "_at") || strings.HasSuffix(column, "_since")
}

// timeInText finds the times in a text, and the days that are the whole of it or of a value in JSON: another day in a
// text may be part of a name.
var timeInText = regexp.MustCompile(`(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(\.\d+)?(Z|[+-]\d\d:?\d\d)|(^|")(\d{4}-\d\d-\d\d)("|$)`)

// TimedText is a value of a column of text that has times or days in it, by its row's primary key.
type TimedText struct {
	Table  string `json:"t"`
	Column string `json:"c"`
	Key    []any  `json:"k"`
}

// TimedTexts finds them, for MoveTimes: a look at every text there is, which takes a processor some seconds in a
// browser.
func (s *Store) TimedTexts(ctx context.Context) ([]TimedText, error) {
	tables, err := s.tables(ctx)
	if err != nil {
		return nil, err
	}
	var out []TimedText
	for _, t := range tables {
		for i, c := range t.columns {
			if t.types[i] != "TEXT" {
				continue
			}
			rows, err := s.r.QueryContext(ctx, `SELECT "`+strings.Join(t.key, `", "`)+`", "`+c+`" FROM "`+t.name+`" WHERE "`+c+`" IS NOT NULL`)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var text string
				key, into := make([]any, len(t.key)), make([]any, 0, len(t.key)+1)
				for i := range key {
					into = append(into, &key[i])
				}
				if err := rows.Scan(append(into, &text)...); err != nil {
					rows.Close()
					return nil, err
				}
				if timeInText.MatchString(text) {
					out = append(out, TimedText{t.name, c, key})
				}
			}
			if err := closeRows(rows); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// MoveTimes has everything that is in the file happen later by as long, and its days by as many days, as if it had
// been made that much later: for the database that the demo comes with, which is as old as its release. texts are the
// ones to look for times in. The readings by the hour have no such time and stay behind; the demo has none in the
// database that it comes with.
func (s *Store) MoveTimes(ctx context.Context, texts []TimedText, by time.Duration, days int) error {
	tables, err := s.tables(ctx)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		var read, write *sql.Stmt
		for i, x := range texts {
			// They stand by table and column, and what is done with each of one is written once.
			if i == 0 || x.Table != texts[i-1].Table || x.Column != texts[i-1].Column {
				at := slices.IndexFunc(tables, func(t copied) bool { return t.name == x.Table })
				if at < 0 {
					return fmt.Errorf("there is no table %s", x.Table)
				}
				where := ` WHERE "` + strings.Join(tables[at].key, `" = ? AND "`) + `" = ?`
				var err error
				if read, err = tx.PrepareContext(ctx, `SELECT "`+x.Column+`" FROM "`+x.Table+`"`+where); err != nil {
					return err
				}
				defer read.Close()
				if write, err = tx.PrepareContext(ctx, `UPDATE "`+x.Table+`" SET "`+x.Column+`" = ?`+where); err != nil {
					return err
				}
				defer write.Close()
			}
			var text string
			if err := read.QueryRowContext(ctx, x.Key...).Scan(&text); err != nil {
				return fmt.Errorf("%s.%s: %w", x.Table, x.Column, err)
			}
			if _, err := write.ExecContext(ctx, append([]any{movedText(text, by, days)}, x.Key...)...); err != nil {
				return fmt.Errorf("%s.%s: %w", x.Table, x.Column, err)
			}
		}
		for _, t := range tables {
			var set []string
			for i, c := range t.columns {
				if t.types[i] == "INTEGER" && isTime(c) {
					// Nothing is 0 where nothing happened yet.
					set = append(set, fmt.Sprintf(`"%s" = "%s" + (CASE WHEN "%s" > 0 THEN %d ELSE 0 END)`, c, c, c, by.Milliseconds()))
				}
			}
			if len(set) == 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE "`+t.name+`" SET `+strings.Join(set, ", ")); err != nil {
				return fmt.Errorf("%s: %w", t.name, err)
			}
		}
		return nil
	})
}

// SpreadReads has the devices have been read one after the other over a time until now, as they are where the schedule
// has gone on for a while, and not all in the moment that the example was loaded: they would all be due at once again.
// The BMC of a device was read half of that time after its operating system, and so is each from then on.
func (s *Store) SpreadReads(ctx context.Context, over time.Duration) error {
	// i is 50 for a BMC, by hundredths of the time.
	earlier := func(i string) string {
		return fmt.Sprintf("((device_id * 37 + %s) %% 100) * %d", i, over.Milliseconds()/100)
	}
	system, bmc := earlier("0"), earlier("50")
	run := earlier("CASE WHEN source IN ('ssh', 'snmp') THEN 0 ELSE 50 END")
	return s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			"UPDATE runs SET started_at = started_at - " + run + ", finished_at = finished_at - " + run,
			"UPDATE device_now SET ssh_seen_at = ssh_seen_at - " + system + ", snmp_seen_at = snmp_seen_at - " + system + ", bmc_seen_at = bmc_seen_at - " + bmc +
				", power_seen_at = power_seen_at - (CASE WHEN power_from = 'bmc' THEN " + bmc + " ELSE " + system + " END)",
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
}

// movedText is a text with the times in it later by as long, and the days by as many days.
func movedText(text string, by time.Duration, days int) string {
	return timeInText.ReplaceAllStringFunc(text, func(m string) string {
		p := timeInText.FindStringSubmatch(m)
		if p[5] != "" {
			day, err := time.Parse(time.DateOnly, p[5])
			if err != nil {
				return m
			}
			return p[4] + day.AddDate(0, 0, days).Format(time.DateOnly) + p[6]
		}
		// It keeps its zone, and as many digits after the second as it had.
		at, err := time.Parse("2006-01-02T15:04:05", p[1])
		if err != nil {
			return m
		}
		fraction, _ := time.ParseDuration("0" + p[2] + "s")
		return at.Add(fraction+by).Format("2006-01-02T15:04:05"+strings.Map(func(r rune) rune {
			if r == '.' {
				return r
			}
			return '0'
		}, p[2])) + p[3]
	})
}
