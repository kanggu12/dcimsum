package mcp

import (
	"context"
	"strings"
)

// energyTools tell the electricity of each month, and take what the bills and the meters of a facility say.
func energyTools() []*tool {
	return []*tool{
		define("energy_report", "Electricity of each month",
			"Tells the electricity of everything, of each site and of each room over some months: what the devices drew, what the whole facility took with its cooling and its losses, the PUE, the cost and the carbon dioxide. "+
				"Beside each number is in how many hours it was read, and of how many rooms the facility side is known.",
			reads, viewer, energyReport),
		define("save_energy", "Write energy bills and choose meters",
			"Says what the whole facility of a site or a room takes: by the bills of its months, by the meters that are read there, or both. A month with a bill goes by the bill.",
			repeats, operator, saveEnergy),
	}
}

// energyUse is the electricity of a place in an answer.
type energyUse struct {
	Month         string   `json:"month,omitempty"`
	ITKWh         float64  `json:"it_kwh"`
	AverageW      *float64 `json:"average_w,omitempty"`
	PeakW         *float64 `json:"peak_w,omitempty"`
	Hours         int64    `json:"hours"`
	HoursOf       int64    `json:"hours_of"`
	FacilityKWh   *float64 `json:"facility_kwh,omitempty"`
	FacilityFrom  string   `json:"facility_from,omitempty"`
	FacilityHours int64    `json:"facility_hours,omitempty"`
	Rooms         int64    `json:"rooms,omitempty"`
	RoomsKnown    int64    `json:"rooms_known,omitempty"`
	PUE           *float64 `json:"pue,omitempty"`
	TotalKWh      float64  `json:"total_kwh"`
	Cost          *float64 `json:"cost,omitempty"`
	CostPartly    bool     `json:"cost_partly,omitempty"`
	CO2KG         *float64 `json:"co2_kg,omitempty"`
}

// energyPlace is a place of the report.
type energyPlace struct {
	Kind     string `json:"kind"`
	SiteName string `json:"site_name"`
	RoomName string `json:"room_name"`
	energyUse
	Months []energyUse `json:"months"`
}

type energyReportInput struct {
	Month string `json:"month,omitempty" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"One month, as 2027-03. Without it and from, the twelve months up to now."`
	From  string `json:"from,omitempty" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"The first of some months, 36 at most."`
	To    string `json:"to,omitempty" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"The last of them; the month under way when left out."`
	Place string `json:"place,omitempty" doc:"Only this site with its rooms, or this room, by name or SITE/ROOM."`
}

func energyReport(ctx context.Context, c *call, in *energyReportInput) (any, error) {
	from, to := in.From, in.To
	if in.Month != "" {
		if from+to != "" {
			return nil, wrong("month", "Give month, or from and to.")
		}
		from, to = in.Month, in.Month
	}
	var r struct {
		From     string        `json:"from"`
		To       string        `json:"to"`
		Zone     string        `json:"zone"`
		Price    *float64      `json:"price"`
		Currency string        `json:"currency"`
		CO2      *float64      `json:"co2"`
		Places   []energyPlace `json:"places"`
	}
	if err := c.get(ctx, "/energy", query("from", from, "to", to), &r); err != nil {
		return nil, err
	}
	// What the numbers of a place are: over all of the months, with each of them after it when there are more than one.
	type row struct {
		Place string `json:"place"`
		Kind  string `json:"kind"`
		energyUse
		Months []energyUse `json:"months,omitempty"`
	}
	out := []row{}
	wanted := strings.TrimSpace(in.Place)
	for _, p := range r.Places {
		name := map[string]string{"all": "everything", "site": p.SiteName, "room": p.SiteName + "/" + p.RoomName, "rest": "in no room"}[p.Kind]
		if wanted != "" && !same(name, wanted) && !same(p.SiteName, wanted) && !same(p.RoomName, wanted) {
			continue
		}
		one := row{Place: name, Kind: p.Kind, energyUse: p.energyUse}
		if r.From != r.To {
			for _, m := range p.Months {
				// A month of which nothing is known says so by not being there.
				if m.ITKWh > 0 || m.Hours > 0 || m.FacilityKWh != nil {
					one.Months = append(one.Months, m)
				}
			}
		}
		out = append(out, one)
	}
	if wanted != "" && len(out) == 0 {
		return nil, wrong("place", "There is no site or room "+wanted+".")
	}
	head := []any{"from", r.From, "to", r.To, "zone", r.Zone}
	if r.Price != nil {
		head = append(head, "price", *r.Price)
	}
	if r.Currency != "" {
		head = append(head, "currency", r.Currency)
	}
	if r.CO2 != nil {
		head = append(head, "co2_g_per_kwh", *r.CO2)
	}
	return &list{head: head, total: int64(len(out)), rows: rows(out), narrow: "month, place"}, nil
}

type energyBill struct {
	Month string   `json:"month" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"The month, as 2027-03."`
	KWh   float64  `json:"kwh" minimum:"0" doc:"The kilowatt-hours of the bill; 0 takes the bill of the month away."`
	Cost  *float64 `json:"cost,omitempty" minimum:"0" doc:"What it cost, in the currency of the settings."`
	Note  string   `json:"note,omitempty" maxLength:"500"`
}

type saveEnergyInput struct {
	Place  string       `json:"place" minLength:"1" doc:"The site, or the room as ROOM or SITE/ROOM."`
	Bills  []energyBill `json:"bills,omitempty" maxItems:"120" doc:"Months of bills. Those that are not named stay as they are."`
	Meters *[]string    `json:"meters,omitempty" maxItems:"200" doc:"The devices whose power added up is what the place takes, by name or id: all of them, in place of those there are. UPSs, PDUs and power meters that are read over SNMP."`
	Since  string       `json:"since,omitempty" enum:"now,always" doc:"With meters: now leaves the hours until now with the meters there were, always is for all hours. Left out, it is always for the first meters of a place, and now after that."`
}

func saveEnergy(ctx context.Context, c *call, in *saveEnergyInput) (any, error) {
	if len(in.Bills) == 0 && in.Meters == nil {
		return nil, wrong("bills", "Give bills, meters or both.")
	}
	of, err := c.siteOrRoom(ctx, "place", in.Place)
	if err != nil {
		return nil, err
	}
	with := func(kv ...any) map[string]any {
		body := map[string]any{}
		for k, v := range of {
			body[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			body[kv[i].(string)] = kv[i+1]
		}
		return body
	}
	answer := map[string]any{"place": in.Place}
	// The meters first: they can be refused for what they are, and then nothing is written.
	if in.Meters != nil {
		ids := []int64{}
		if len(*in.Meters) > 0 {
			devs, err := c.devices(ctx, "meters", *in.Meters)
			if err != nil {
				return nil, err
			}
			for _, d := range devs {
				ids = append(ids, d.ID)
			}
		}
		body := with("devices", ids)
		if in.Since != "" {
			body["since"] = in.Since
		}
		var after paged[map[string]any]
		if err := c.send(ctx, "PUT", "/energy/meters", nil, 0, body, &after); err != nil {
			return nil, err
		}
		answer["meters"] = after.Items
	}
	if len(in.Bills) > 0 {
		var after paged[map[string]any]
		if err := c.send(ctx, "PUT", "/energy/bills", nil, 0, with("bills", in.Bills), &after); err != nil {
			return nil, err
		}
		answer["bills"] = after.Items
	}
	return answer, nil
}

// siteOrRoom finds a site by its name, or else a room, as the body of a request names it.
func (c *call) siteOrRoom(ctx context.Context, field, name string) (map[string]any, error) {
	var sites paged[named]
	if err := c.get(ctx, "/sites", nil, &sites); err != nil {
		return nil, err
	}
	for _, s := range sites.Items {
		if same(s.Name, strings.TrimSpace(name)) {
			return map[string]any{"site_id": s.ID}, nil
		}
	}
	r, err := c.room(ctx, field, name)
	if err != nil {
		return nil, err
	}
	return map[string]any{"room_id": r.ID}, nil
}
