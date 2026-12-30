package importer

// The electricity of each month as a spreadsheet, for whoever adds it up with something else.

import (
	"io"

	"github.com/kanggu12/dcimsum/internal/model"
)

// energyColumns are the columns of a sheet of energy, after the month.
var energyColumns = []struct {
	name  string
	width int
	get   func(p *model.EnergyPlace, u *model.EnergyUse) any
}{
	{"kind", 8, func(p *model.EnergyPlace, _ *model.EnergyUse) any { return p.Kind }},
	{"site", 20, func(p *model.EnergyPlace, _ *model.EnergyUse) any { return p.SiteName }},
	{"room", 20, func(p *model.EnergyPlace, _ *model.EnergyUse) any { return p.RoomName }},
	{"it_kwh", 14, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return u.ITKWh }},
	{"average_w", 12, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return floatOf(u.AverageW) }},
	{"peak_w", 12, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return floatOf(u.PeakW) }},
	{"hours", 8, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return u.Hours }},
	{"hours_of", 9, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return u.HoursOf }},
	{"facility_kwh", 14, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return floatOf(u.FacilityKWh) }},
	{"facility_from", 14, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return u.FacilityFrom }},
	{"facility_hours", 14, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return someOf(u.FacilityHours) }},
	{"rooms_known", 12, func(_ *model.EnergyPlace, u *model.EnergyUse) any {
		if u.Rooms == 0 {
			return nil
		}
		return u.RoomsKnown
	}},
	{"rooms", 8, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return someOf(u.Rooms) }},
	{"pue", 8, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return floatOf(u.PUE) }},
	{"total_kwh", 14, func(_ *model.EnergyPlace, u *model.EnergyUse) any { return u.TotalKWh }},
}

// someOf is a number of things, nothing for none.
func someOf(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

// WriteEnergy writes a report as a sheet, "csv" or "xlsx": a row for each month of each place that anything is known of.
// Cost and carbon dioxide have columns when there is something in them.
func WriteEnergy(w io.Writer, format string, r *model.EnergyReport) error {
	names, widths := []string{"month"}, []int{10}
	for _, c := range energyColumns {
		names, widths = append(names, c.name), append(widths, c.width)
	}
	type row struct {
		place *model.EnergyPlace
		month *model.EnergyMonth
	}
	var rows []row
	cost, carbon := false, false
	// Month by month, each as the report has its places.
	for m := range len(r.Places[0].Months) {
		for i := range r.Places {
			p := &r.Places[i]
			u := &p.Months[m]
			if u.Hours == 0 && u.ITKWh == 0 && u.FacilityKWh == nil {
				continue
			}
			rows = append(rows, row{p, u})
			cost, carbon = cost || u.Cost != nil, carbon || u.CO2KG != nil
		}
	}
	if cost {
		names, widths = append(names, "cost", "cost_partly", "currency"), append(widths, 12, 12, 10)
	}
	if carbon {
		names, widths = append(names, "co2_kg"), append(widths, 12)
	}
	get := func(i int) []any {
		u := &rows[i].month.EnergyUse
		out := []any{rows[i].month.Month}
		for _, c := range energyColumns {
			out = append(out, c.get(rows[i].place, u))
		}
		if cost {
			out = append(out, floatOf(u.Cost), u.CostPartly, r.Currency)
		}
		if carbon {
			out = append(out, floatOf(u.CO2KG))
		}
		return out
	}
	if format == "xlsx" {
		return writeXLSX(w, "Energy", names, widths, len(rows), get)
	}
	return writeCSV(w, names, len(rows), get)
}
