package importer

import (
	"io"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Root cause analyses as a spreadsheet: a sheet of the reports, one of their causes, one of what is to be done, and of a
// single one its timeline.

// WriteRCAs writes reports, format being "csv" or "xlsx". sheet is the part of them: reports, causes, actions or timeline.
// Without one a workbook has all of them and a CSV file the reports, or of one alone its timeline. Times are those of zone.
func WriteRCAs(w io.Writer, format, sheet string, list []model.RCA, one bool, zone *time.Location) error {
	all := []string{"reports", "causes", "actions"}
	if one {
		all = append(all, "timeline")
	}
	switch {
	case sheet != "":
		all = []string{sheet}
	case format != "xlsx" && one:
		all = []string{"timeline"}
	}
	if format != "xlsx" {
		s := rcaSheet(all[0], list, zone)
		return writeCSV(w, s.names, s.rows, s.row)
	}
	var book []bookSheet
	for _, name := range all {
		book = append(book, rcaSheet(name, list, zone))
	}
	return writeBook(w, book)
}

// ofRCA is a part of a report with the report.
type ofRCA[T any] struct {
	of *model.RCA
	it *T
}

func partsOf[T any](list []model.RCA, of func(r *model.RCA) []T) []ofRCA[T] {
	var out []ofRCA[T]
	for i := range list {
		parts := of(&list[i])
		for j := range parts {
			out = append(out, ofRCA[T]{&list[i], &parts[j]})
		}
	}
	return out
}

func rcaSheet(sheet string, list []model.RCA, zone *time.Location) bookSheet {
	at := func(m *model.Millis) any {
		if m == nil {
			return nil
		}
		return m.Time().In(zone).Format("2006-01-02 15:04:05")
	}
	minutes := func(s int64) any { return float64(s/6) / 10 }
	switch sheet {
	case "causes":
		type row = ofRCA[model.RCACause]
		return rowsSheet("Causes", []rowColumn[row]{
			{"report", 8, func(v *row) any { return v.of.ID }},
			{"title", 36, func(v *row) any { return v.of.Title }},
			{"role", 10, func(v *row) any { return v.it.Role }},
			{"kind", 12, func(v *row) any { return v.it.Kind }},
			{"cause", 48, func(v *row) any { return v.it.Text }},
			{"whys", 48, func(v *row) any { return strings.Join(v.it.Whys, "\n") }},
		}, partsOf(list, func(r *model.RCA) []model.RCACause { return r.Causes }))
	case "actions":
		type row = ofRCA[model.RCAAction]
		link := func(l *model.RCALink) any {
			if l == nil {
				return nil
			}
			return l.Name
		}
		return rowsSheet("Actions", []rowColumn[row]{
			{"report", 8, func(v *row) any { return v.of.ID }},
			{"title", 36, func(v *row) any { return v.of.Title }},
			{"kind", 10, func(v *row) any { return v.it.Kind }},
			{"action", 48, func(v *row) any { return v.it.Text }},
			{"owner", 18, func(v *row) any { return v.it.Owner }},
			{"due_on", 12, func(v *row) any { return deref(v.it.DueOn) }},
			{"done_on", 12, func(v *row) any { return deref(v.it.DoneOn) }},
			{"late", 8, func(v *row) any { return v.it.Late }},
			{"work_order", 28, func(v *row) any { return link(v.it.Work) }},
			{"rma", 20, func(v *row) any { return link(v.it.RMA) }},
		}, partsOf(list, func(r *model.RCA) []model.RCAAction { return r.Actions }))
	case "timeline":
		type row = ofRCA[model.RCAEntry]
		return rowsSheet("Timeline", []rowColumn[row]{
			{"at", 20, func(v *row) any { return at(&v.it.At) }},
			{"kind", 14, func(v *row) any { return v.it.Kind }},
			{"device", 20, func(v *row) any { return v.it.DeviceName }},
			{"level", 10, func(v *row) any { return v.it.Level }},
			{"text", 64, func(v *row) any { return v.it.Line() }},
			{"times", 8, func(v *row) any {
				if v.it.Said == nil || v.it.Said.Times == 0 {
					return nil
				}
				return v.it.Said.Times
			}},
			{"by", 16, func(v *row) any { return v.it.Actor }},
			{"pinned", 8, func(v *row) any { return v.it.Pinned }},
			{"hidden", 8, func(v *row) any { return v.it.Hidden }},
		}, partsOf(list, func(r *model.RCA) []model.RCAEntry { return r.Entries }))
	}
	type row = model.RCA
	names := func(r *row) string {
		var out []string
		for _, t := range r.Things {
			if t.Name != "" {
				out = append(out, t.Name)
			} else {
				out = append(out, t.Place)
			}
		}
		return strings.Join(out, ", ")
	}
	return rowsSheet("Reports", []rowColumn[row]{
		{"id", 6, func(v *row) any { return v.ID }},
		{"title", 40, func(v *row) any { return v.Title }},
		{"state", 9, func(v *row) any { return v.State }},
		{"severity", 10, func(v *row) any { return v.Severity }},
		{"started_at", 20, func(v *row) any { return at(v.StartedAt) }},
		{"noticed_at", 20, func(v *row) any { return at(v.NoticedAt) }},
		{"ended_at", 20, func(v *row) any { return at(v.EndedAt) }},
		{"lasted_minutes", 15, func(v *row) any { return minutes(v.Numbers.LastedS) }},
		{"down_minutes", 14, func(v *row) any { return minutes(v.Numbers.DownS) }},
		{"devices", 9, func(v *row) any { return v.Numbers.Devices }},
		{"issues", 8, func(v *row) any { return len(v.Issues) }},
		{"of", 40, func(v *row) any { return names(v) }},
		{"summary", 48, func(v *row) any { return v.Summary }},
		{"impact", 40, func(v *row) any { return v.Impact }},
		{"lessons", 40, func(v *row) any { return v.Lessons }},
		{"actions_open", 13, func(v *row) any { return v.Numbers.Open }},
		{"actions_late", 13, func(v *row) any { return v.Numbers.Late }},
		{"by", 16, func(v *row) any { return v.By }},
	}, list)
}
