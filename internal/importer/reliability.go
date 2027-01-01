package importer

// How dependable the devices were, as a spreadsheet for whoever reports it on.

import (
	"io"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// rowColumn is a column of a sheet whose rows are T.
type rowColumn[T any] struct {
	name  string
	width int
	get   func(v *T) any
}

// rowsSheet is the sheet of some rows.
func rowsSheet[T any](title string, columns []rowColumn[T], rows []T) bookSheet {
	names, widths := make([]string, len(columns)), make([]int, len(columns))
	for i, c := range columns {
		names[i], widths[i] = c.name, c.width
	}
	return bookSheet{title, names, widths, len(rows), func(i int) []any {
		out := make([]any, len(columns))
		for k, c := range columns {
			out[k] = c.get(&rows[i])
		}
		return out
	}}
}

// dependable are the columns of the numbers of a place or a month.
func dependable[T any](of func(v *T) *model.ReliabilityNumbers) []rowColumn[T] {
	minutes := func(s int64) any { return float64(s/6) / 10 }
	hours := func(s int64) any { return float64(s/360) / 10 }
	middle := func(l *model.Lasted, get func(l *model.Lasted) int64) any {
		if l == nil {
			return nil
		}
		return minutes(get(l))
	}
	mean, median, p90 := func(l *model.Lasted) int64 { return l.MeanS }, func(l *model.Lasted) int64 { return l.MedianS }, func(l *model.Lasted) int64 { return l.P90S }
	return []rowColumn[T]{
		{"devices", 10, func(v *T) any { return of(v).Devices }},
		{"availability", 14, func(v *T) any { return floatOf(of(v).Availability) }},
		{"target", 10, func(v *T) any { return of(v).Target }},
		{"down_minutes", 14, func(v *T) any { return minutes(of(v).DownS) }},
		{"counted_hours", 14, func(v *T) any { return hours(of(v).CountedS) }},
		{"planned_hours", 14, func(v *T) any { return hours(of(v).PlannedS) }},
		{"off_hours", 12, func(v *T) any { return hours(of(v).OffS) }},
		{"unwatched_hours", 16, func(v *T) any { return hours(of(v).UnwatchedS) }},
		{"issues", 8, func(v *T) any { return of(v).Issues }},
		{"open", 8, func(v *T) any { return of(v).Open }},
		{"brief", 8, func(v *T) any { return of(v).Brief }},
		{"in_planned", 11, func(v *T) any { return of(v).InPlanned }},
		{"unacknowledged", 15, func(v *T) any { return of(v).Unacked }},
		{"mttr_minutes", 14, func(v *T) any { return middle(of(v).Repair, mean) }},
		{"mttr_median", 13, func(v *T) any { return middle(of(v).Repair, median) }},
		{"mttr_p90", 12, func(v *T) any { return middle(of(v).Repair, p90) }},
		{"mtta_minutes", 14, func(v *T) any { return middle(of(v).Ack, mean) }},
		{"mtta_median", 13, func(v *T) any { return middle(of(v).Ack, median) }},
		{"mtbf_hours", 12, func(v *T) any {
			if b := of(v).BetweenS; b != nil {
				return hours(*b)
			}
			return nil
		}},
	}
}

// WriteReliability writes a report, format being "csv" or "xlsx". sheet is the part of it: its places, its months, its
// devices or its outages, the times that one was down. Without one a workbook has all four, and a CSV file its places.
// Times are those of zone.
func WriteReliability(w io.Writer, format, sheet string, r *model.Reliability, zone *time.Location) error {
	all := []string{"places", "months", "devices", "outages"}
	if sheet != "" {
		all = []string{sheet}
	}
	if format != "xlsx" {
		s := reliabilitySheet(all[0], r, zone)
		return writeCSV(w, s.names, s.rows, s.row)
	}
	var book []bookSheet
	for _, name := range all {
		book = append(book, reliabilitySheet(name, r, zone))
	}
	return writeBook(w, book)
}

func reliabilitySheet(sheet string, r *model.Reliability, zone *time.Location) bookSheet {
	at := func(m *model.Millis) any {
		if m == nil {
			return nil
		}
		return m.Time().In(zone).Format("2006-01-02 15:04:05")
	}
	switch sheet {
	case "months":
		columns := append([]rowColumn[model.ReliabilityMonth]{{"month", 10, func(v *model.ReliabilityMonth) any { return v.Month }}},
			dependable(func(v *model.ReliabilityMonth) *model.ReliabilityNumbers { return &v.ReliabilityNumbers })...)
		return rowsSheet("Months", columns, r.Months)
	case "devices":
		type row = model.ReliabilityDevice
		return rowsSheet("Devices", []rowColumn[row]{
			{"name", 22, func(v *row) any { return v.Name }},
			{"kind", 12, func(v *row) any { return v.Kind }},
			{"manufacturer", 18, func(v *row) any { return v.Maker }},
			{"model", 24, func(v *row) any { return v.Model }},
			{"room", 20, func(v *row) any { return v.Room }},
			{"rack", 12, func(v *row) any { return v.Rack }},
			{"availability", 14, func(v *row) any { return floatOf(v.Availability) }},
			{"down_minutes", 14, func(v *row) any { return float64(v.DownS/6) / 10 }},
			{"issues", 8, func(v *row) any { return v.Issues }},
			{"deleted", 9, func(v *row) any { return v.Gone }},
		}, r.Devices)
	case "outages":
		type row = model.ReliabilityOutage
		return rowsSheet("Outages", []rowColumn[row]{
			{"device", 22, func(v *row) any { return v.Device }},
			{"room", 20, func(v *row) any { return v.Room }},
			{"rack", 12, func(v *row) any { return v.Rack }},
			{"issue", 16, func(v *row) any { return v.Code }},
			{"from", 20, func(v *row) any { return at(&v.From) }},
			{"to", 20, func(v *row) any { return at(v.To) }},
			{"counted_minutes", 16, func(v *row) any { return float64(v.Seconds/6) / 10 }},
		}, r.Outages)
	}
	places := append([]model.ReliabilityPlace{{Kind: "all", ReliabilityNumbers: r.All}}, r.Places...)
	columns := append([]rowColumn[model.ReliabilityPlace]{
		{"kind", 8, func(v *model.ReliabilityPlace) any { return v.Kind }},
		{"site", 20, func(v *model.ReliabilityPlace) any { return v.SiteName }},
		{"name", 20, func(v *model.ReliabilityPlace) any { return v.Name }},
	}, dependable(func(v *model.ReliabilityPlace) *model.ReliabilityNumbers { return &v.ReliabilityNumbers })...)
	return rowsSheet("Places", columns, places)
}
