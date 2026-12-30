package api

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
)

// EnergySpan is the months that a report of the energy is asked for.
type EnergySpan struct {
	From string `query:"from" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"The first month, as 2027-01; eleven months before the last when left out."`
	To   string `query:"to" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"The last month; the one that is under way when left out."`
}

// mostEnergyMonths is how many months a report has at most: the hours of three years are kept.
const mostEnergyMonths = 36

// energyMonths are the first and the last month of a report, by the calendar of the installation.
func (s *Server) energyMonths(in *EnergySpan) (from, to time.Time, err error) {
	zone, err := time.LoadLocation(s.settings.String("install.timezone"))
	if err != nil {
		zone = time.UTC
	}
	now := time.Now().In(zone)
	// By their years and months alone, in a zone in which every month begins at midnight.
	to = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	read := func(field, month string, into *time.Time) error {
		if month == "" {
			return nil
		}
		t, err := time.Parse("2006-01", month)
		if err != nil {
			return fieldProblem(field, "invalid", "A month is written as 2027-03.")
		}
		*into = t
		return nil
	}
	if err := read("to", in.To, &to); err != nil {
		return from, to, err
	}
	from = to.AddDate(0, -11, 0)
	if err := read("from", in.From, &from); err != nil {
		return from, to, err
	}
	if from.After(to) {
		return from, to, fieldProblem("from", "invalid", "The first month has to be no later than the last.")
	}
	if !from.AddDate(0, mostEnergyMonths, 0).After(to) {
		return from, to, fieldProblem("from", "invalid", "It covers "+strconv.Itoa(mostEnergyMonths)+" months at most.")
	}
	return from, to, nil
}

// energyRate is a number of the settings that may be left empty.
func (s *Server) energyRate(key string) *float64 {
	v, err := strconv.ParseFloat(s.settings.String(key), 64)
	if err != nil {
		return nil
	}
	return &v
}

// energyReport is the report of some months with what the settings say of its cost.
func (s *Server) energyReport(ctx context.Context, in *EnergySpan) (*model.EnergyReport, error) {
	from, to, err := s.energyMonths(in)
	if err != nil {
		return nil, err
	}
	r, err := s.store.EnergyReport(ctx, s.store.Read(), from, to, time.Now(), s.energyRate("energy.price"), s.energyRate("energy.co2"))
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	r.Currency = s.settings.String("energy.currency")
	return r, nil
}

// EnergyPlaceInput names a site or a room in a query.
type EnergyPlaceInput struct {
	Site int64 `query:"site" minimum:"0" doc:"Only those of this site."`
	Room int64 `query:"room" minimum:"0" doc:"Only those of this room."`
}

func (in *EnergyPlaceInput) of() (model.EnergyOf, error) {
	if in.Site != 0 && in.Room != 0 {
		return model.EnergyOf{}, fieldProblem("site", "invalid", "Name a site or a room, not both.")
	}
	return model.EnergyOf{SiteID: zeroNil(in.Site), RoomID: zeroNil(in.Room)}, nil
}

// editOf is an entry of the audit log about the energy of a site or a room.
func editOf(action string, of model.EnergyOf, name string, before, after any) *edit {
	if of.SiteID != nil {
		return &edit{Action: action, Entity: "site", ID: *of.SiteID, Summary: name, Before: before, After: after}
	}
	return &edit{Action: action, Entity: "room", ID: *of.RoomID, Summary: name, Before: before, After: after}
}

// registerEnergy declares the report of the energy, and what says of a site or a room what its whole facility took.
func (s *Server) registerEnergy(api huma.API) {
	const tag = "Energy"
	type ReportOutput struct{ Body *model.EnergyReport }
	get := op("getEnergy", http.MethodGet, "/energy", viewer, "The electricity of each month: what the devices drew, what the facility took, the PUE, the cost and the carbon dioxide", tag)
	get.Description += " Of everything, of each site and of each room, by the hours that are over. Months are those of the installation's time zone. " +
		"A PUE sets what the facility took against what the devices drew in the same places and the same time; beside every number is in how many hours it was read."
	huma.Register(api, get, func(ctx context.Context, in *EnergySpan) (*ReportOutput, error) {
		r, err := s.energyReport(ctx, in)
		if err != nil {
			return nil, err
		}
		return &ReportOutput{r}, nil
	})

	type ExportInput struct {
		EnergySpan
		Format string `query:"format" enum:"csv,xlsx" default:"csv"`
	}
	ex := fileOp(op("exportEnergy", http.MethodGet, "/energy/export", viewer, "Write the electricity of each month as a spreadsheet, a row for each month of each place", tag, "Transfer"), typeCSV, typeXLSX)
	huma.Register(api, ex, func(ctx context.Context, in *ExportInput) (*FileOutput, error) {
		r, err := s.energyReport(ctx, &in.EnergySpan)
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		if err := importer.WriteEnergy(&b, in.Format, r); err != nil {
			return nil, s.fail(ctx, err)
		}
		name := "energy-" + r.From
		if r.To != r.From {
			name += "-to-" + r.To
		}
		kind := map[string]string{"csv": typeCSV, "xlsx": typeXLSX}[in.Format]
		return &FileOutput{ContentType: kind, ContentDisposition: `attachment; filename="` + name + "." + in.Format + `"`, Body: b.Bytes()}, nil
	})

	lm := op("listEnergyMeters", http.MethodGet, "/energy/meters", viewer, "The meters that say what whole sites and rooms take, those that were replaced as well", tag)
	huma.Register(api, lm, func(ctx context.Context, in *EnergyPlaceInput) (*List[model.EnergyMeter], error) {
		of, err := in.of()
		if err != nil {
			return nil, err
		}
		v, err := s.store.ListEnergyMeters(ctx, s.store.Read(), of)
		return listOf(s, ctx, v, err)
	})
	ld := op("listMeterDevices", http.MethodGet, "/energy/meters/devices", viewer, "The devices that can be such a meter: those that say over SNMP what power goes through them", tag)
	huma.Register(api, ld, func(ctx context.Context, _ *struct{}) (*List[model.MeterDevice], error) {
		v, err := s.store.ListMeterDevices(ctx, s.store.Read())
		return listOf(s, ctx, v, err)
	})
	type MetersInput struct{ Body model.EnergyMetersInput }
	sm := op("setEnergyMeters", http.MethodPut, "/energy/meters", operator, "Choose the meters whose power added up is what a site or a room takes", tag)
	sm.Description += " A site with meters of its own goes by them, and one without by its rooms. A device that is fed by another of them, or that is a meter of another site or room already, is refused: its power would count twice."
	huma.Register(api, sm, func(ctx context.Context, in *MetersInput) (*List[model.EnergyMeter], error) {
		var after []model.EnergyMeter
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			name, before, now, err := s.store.SetEnergyMeters(ctx, tx, &in.Body)
			if err != nil {
				return nil, err
			}
			after = now
			return editOf("energy_meters", in.Body.EnergyOf, name, before, after), nil
		})
		if err != nil {
			return nil, err
		}
		return page(after), nil
	})

	lb := op("listEnergyBills", http.MethodGet, "/energy/bills", viewer, "The months that were typed in off the bills of sites and rooms", tag)
	huma.Register(api, lb, func(ctx context.Context, in *EnergyPlaceInput) (*List[model.EnergyBill], error) {
		of, err := in.of()
		if err != nil {
			return nil, err
		}
		v, err := s.store.ListEnergyBills(ctx, s.store.Read(), of)
		return listOf(s, ctx, v, err)
	})
	type BillsInput struct {
		Body struct {
			model.EnergyOf
			Bills []model.EnergyBillInput `json:"bills" nullable:"false" minItems:"1" maxItems:"120" doc:"The months to write or to take away. Those that are not named stay as they are."`
		}
	}
	sb := op("setEnergyBills", http.MethodPut, "/energy/bills", operator, "Write what the bills of a site or a room say, one month or a year of them at once", tag)
	sb.Description += " All of the months are written or none. A month with a bill goes by it, whatever the meters say."
	huma.Register(api, sb, func(ctx context.Context, in *BillsInput) (*List[model.EnergyBill], error) {
		var after []model.EnergyBill
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			name, before, now, err := s.store.SetEnergyBills(ctx, tx, in.Body.EnergyOf, in.Body.Bills)
			if err != nil {
				return nil, err
			}
			after = now
			return editOf("energy_bills", in.Body.EnergyOf, name, before, after), nil
		})
		if err != nil {
			return nil, err
		}
		return page(after), nil
	})
}
