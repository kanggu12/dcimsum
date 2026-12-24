package importer

// What the devices of each team came to over some time, as a spreadsheet to share the costs of a room by.

import (
	"io"

	"github.com/kanggu12/dcimsum/internal/model"
)

// teamColumns are the columns of a sheet of teams.
var teamColumns = []struct {
	name  string
	width int
	get   func(t *model.TeamUsage) any
}{
	{"team", 28, func(t *model.TeamUsage) any { return t.Name }},
	{"kwh", 12, func(t *model.TeamUsage) any { return t.KWh }},
	{"average_w", 12, func(t *model.TeamUsage) any { return floatOf(t.AverageW) }},
	{"peak_w", 12, func(t *model.TeamUsage) any { return floatOf(t.PeakW) }},
	{"units_average", 14, func(t *model.TeamUsage) any { return floatOf(t.UnitsAverage) }},
	{"devices_average", 16, func(t *model.TeamUsage) any { return floatOf(t.DevicesAverage) }},
	{"hours", 8, func(t *model.TeamUsage) any { return t.Hours }},
}

// WriteTeams writes what teams used as a sheet, "csv" or "xlsx". from and to are the time it is of, as they are written
// in it.
func WriteTeams(w io.Writer, format string, list []model.TeamUsage, from, to string) error {
	names, widths := []string{"from", "to"}, []int{18, 18}
	for _, c := range teamColumns {
		names, widths = append(names, c.name), append(widths, c.width)
	}
	row := func(i int) []any {
		out := []any{from, to}
		for _, c := range teamColumns {
			out = append(out, c.get(&list[i]))
		}
		return out
	}
	if format == "xlsx" {
		return writeXLSX(w, "Teams", names, widths, len(list), row)
	}
	return writeCSV(w, names, len(list), row)
}
