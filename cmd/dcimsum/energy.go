package main

// The electricity of each month: what the devices drew, what the whole facility took, the PUE, the cost and the carbon
// dioxide; and where it is known from what a facility takes, its meters or its bills.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/kanggu12/dcimsum/internal/model"
)

const energyUsage = `Usage:
  dcimsum energy [--month 2027-03 | --from 2027-01 --to 2027-12] [--site SITE] [--room ROOM]
                 [--json | --csv] [--out FILE.csv|FILE.xlsx]
                                        what everything, each site and each room took over a month,
                                        or month by month from one to another; the month under way
                                        when none is given
  dcimsum energy bills [PLACE] [--json] the months that were typed in off bills
  dcimsum energy bill PLACE MONTH --kwh N [--cost N] [--note TEXT]
                                        what the bill of a month says; --kwh 0 takes it away
  dcimsum energy meters [PLACE] [--json]
                                        the meters that say what whole sites and rooms take
  dcimsum energy meter add|remove PLACE DEVICE... [--since now|always]
                                        choose them: a UPS, a PDU or a power meter that is read over
                                        SNMP. --since always is for all hours, and now for those
                                        from now on

PLACE is a site, a room, or SITE/ROOM. A month with a bill goes by it, whatever the meters say.
The price of a kilowatt-hour, the currency and the grams of CO2 are settings (energy.price,
energy.currency, energy.co2).
`

// energyCmd prints the electricity of some months, and says where that of a facility is known from.
func energyCmd(args []string, stdout, stderr io.Writer) error {
	if asksHelp(args) {
		fmt.Fprint(stderr, energyUsage)
		return flag.ErrHelp
	}
	what := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "bills", "bill", "meters", "meter":
			what, args = args[0], args[1:]
		default:
			return fmt.Errorf("energy takes bills, bill, meters or meter, and not %q", args[0])
		}
	}
	fs := flag.NewFlagSet(strings.TrimSpace("dcimsum energy "+what), flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "bills":
		return listBills(fs, args, stdout)
	case "bill":
		return typeBill(fs, args, stdout)
	case "meters":
		return listMeters(fs, args, stdout)
	case "meter":
		return chooseMeters(fs, args, stdout)
	}
	return energyReport(fs, args, stdout, stderr)
}

// placeNamed is a site, or a room by its own name or with that of its site before it.
func (c *apiClient) placeNamed(name string) (of model.EnergyOf, is string, err error) {
	sites, _, err := listOf[struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}](c, "/sites")
	if err != nil {
		return of, "", err
	}
	name = strings.TrimSpace(name)
	for _, s := range sites {
		if strings.EqualFold(s.Name, name) {
			return model.EnergyOf{SiteID: &s.ID}, s.Name, nil
		}
	}
	r, err := findRoom(c, name)
	if err != nil {
		return of, "", err
	}
	return model.EnergyOf{RoomID: &r.ID}, r.SiteName + "/" + r.Name, nil
}

// placeQuery narrows a list to a place, or leaves it as it is.
func (c *apiClient) placeQuery(names []string) (string, error) {
	switch len(names) {
	case 0:
		return "", nil
	case 1:
	default:
		return "", errors.New("name one place")
	}
	of, _, err := c.placeNamed(names[0])
	if err != nil {
		return "", err
	}
	if of.SiteID != nil {
		return "?site=" + strconv.FormatInt(*of.SiteID, 10), nil
	}
	return "?room=" + strconv.FormatInt(*of.RoomID, 10), nil
}

// energyReport prints what each place took, a line for each month of it.
func energyReport(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) error {
	month := fs.String("month", "", "the month, as 2027-03; the one under way when not given")
	from := fs.String("from", "", "the first of some months, as 2027-01")
	to := fs.String("to", "", "the last of them")
	site := fs.String("site", "", "only this site and its rooms")
	roomName := fs.String("room", "", "only this room, as ROOM or SITE/ROOM")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	asCSV := fs.Bool("csv", false, "print it as a spreadsheet, a row for each month of each place")
	out := fs.String("out", "", "write the spreadsheet into this file, .csv or .xlsx")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	narrow := *site != "" || *roomName != ""
	sheet := *asCSV || *out != ""
	switch {
	case *month != "" && *from+*to != "":
		return errors.New("give --month, or --from and --to")
	case *asJSON && sheet:
		return errors.New("give --json, or --csv and --out")
	case narrow && sheet:
		// The file is made by the server, which writes all of the places.
		return errors.New("a spreadsheet has every place: leave --site and --room out")
	case *site != "" && *roomName != "":
		return errors.New("give --site or --room")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	set := func(name, v string) {
		if v = strings.TrimSpace(v); v != "" {
			q.Set(name, v)
		}
	}
	if *from+*to == "" {
		// One month: without a word it is the one that is under way, which the server knows by its own calendar.
		if *month == "" {
			var now model.EnergyReport
			if _, err := c.do(http.MethodGet, "/energy", nil, &now); err != nil {
				return err
			}
			*month = now.To
		}
		*from, *to = *month, *month
	}
	set("from", *from)
	set("to", *to)
	if sheet {
		q.Set("format", "csv")
		if strings.HasSuffix(strings.ToLower(*out), ".xlsx") {
			q.Set("format", "xlsx")
		}
		return download(c, "/energy/export?"+q.Encode(), *out, stdout, stderr, func(b []byte) []byte { return []byte(visibleText(string(b))) })
	}
	var r model.EnergyReport
	if _, err := c.do(http.MethodGet, "/energy?"+q.Encode(), nil, &r); err != nil {
		return err
	}
	if narrow {
		if err := c.onlyOf(&r, *site, *roomName); err != nil {
			return err
		}
	}
	if *asJSON {
		return printJSON(stdout, &r)
	}
	return printEnergy(&r, stdout, stderr)
}

// onlyOf leaves the places of one site or one room in a report.
func (c *apiClient) onlyOf(r *model.EnergyReport, site, roomName string) error {
	of, _, err := c.placeNamed(site + roomName)
	if err != nil {
		return err
	}
	if site != "" && of.SiteID == nil {
		return fmt.Errorf("no site is named %q", site)
	}
	if roomName != "" && of.RoomID == nil {
		// A site of the same name comes before the room of it.
		at, err := findRoom(c, roomName)
		if err != nil {
			return err
		}
		of = model.EnergyOf{RoomID: &at.ID}
	}
	r.Places = slices.DeleteFunc(r.Places, func(p model.EnergyPlace) bool {
		if of.RoomID != nil {
			return p.Kind != "room" || *p.RoomID != *of.RoomID
		}
		return p.SiteID == nil || *p.SiteID != *of.SiteID
	})
	return nil
}

// printEnergy writes a report as a table, with the columns that there is something for.
func printEnergy(r *model.EnergyReport, stdout, stderr io.Writer) error {
	number := func(v *float64, decimals int) string {
		if v == nil {
			return ""
		}
		return strconv.FormatFloat(*v, 'f', decimals, 64)
	}
	many, cost, carbon := r.From != r.To, false, false
	for _, p := range r.Places {
		cost, carbon = cost || p.Cost != nil, carbon || p.CO2KG != nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	head := []string{"PLACE", "IT KWH", "AVERAGE KW", "PEAK KW", "READ", "FACILITY KWH", "FROM", "PUE"}
	if many {
		head = slices.Insert(head, 1, "MONTH")
	}
	if cost {
		head = append(head, strings.TrimSpace("COST "+visible(r.Currency)))
	}
	if carbon {
		head = append(head, "CO2 KG")
	}
	fmt.Fprintln(w, strings.Join(head, "\t"))
	partly := false
	for _, p := range r.Places {
		name := map[string]string{"all": "everything", "site": p.SiteName, "room": p.SiteName + "/" + p.RoomName, "rest": "in no room"}[p.Kind]
		line := func(month string, u *model.EnergyUse) {
			read := ""
			if u.HoursOf > 0 {
				// Down, so that a month with a gap is never written as whole.
				read = strconv.FormatInt(100*u.Hours/u.HoursOf, 10) + "%"
			}
			source := u.FacilityFrom
			if u.FacilityKWh != nil && u.RoomsKnown < u.Rooms {
				source += fmt.Sprintf(", %d of %d rooms", u.RoomsKnown, u.Rooms)
			}
			cells := []string{visible(name), number(&u.ITKWh, 0), kw(u.AverageW), kw(u.PeakW), read, number(u.FacilityKWh, 0), source, number(u.PUE, 2)}
			if many {
				cells = slices.Insert(cells, 1, month)
			}
			if cost {
				sum := number(u.Cost, 2)
				if u.CostPartly {
					sum, partly = sum+"*", true
				}
				cells = append(cells, sum)
			}
			if carbon {
				cells = append(cells, number(u.CO2KG, 0))
			}
			fmt.Fprintln(w, strings.Join(cells, "\t"))
		}
		if !many {
			line("", &p.EnergyUse)
			continue
		}
		for i := range p.Months {
			if m := &p.Months[i]; m.ITKWh > 0 || m.Hours > 0 || m.FacilityKWh != nil {
				line(m.Month, &m.EnergyUse)
			}
		}
		line("together", &p.EnergyUse)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	span := visible(r.From)
	if many {
		span += " to " + visible(r.To)
	}
	fmt.Fprintf(stderr, "%s, months of %s. READ is the share of the hours in which the power of the devices was read.\n", span, visible(r.Zone))
	if partly {
		fmt.Fprintln(stderr, "* the cost of a part: the bill of the rest says none, and there is no energy.price.")
	}
	return nil
}

// listBills prints the months that were typed in.
func listBills(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q, err := c.placeQuery(names)
	if err != nil {
		return err
	}
	list, raw, err := listOf[model.EnergyBill](c, "/energy/bills"+q)
	if err != nil {
		return err
	}
	if *asJSON {
		return printItems(stdout, raw)
	}
	called, err := c.placeNames()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PLACE\tMONTH\tKWH\tCOST\tNOTE")
	for _, b := range list {
		cost := ""
		if b.Cost != nil {
			cost = strconv.FormatFloat(*b.Cost, 'f', 2, 64)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", visible(called(b.EnergyOf)), b.Month, strconv.FormatFloat(b.KWh, 'f', -1, 64), cost, visible(b.Note))
	}
	return w.Flush()
}

// placeNames tells the names of sites and rooms by their ids.
func (c *apiClient) placeNames() (func(model.EnergyOf) string, error) {
	sites, _, err := listOf[struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}](c, "/sites")
	if err != nil {
		return nil, err
	}
	rooms, _, err := listOf[room](c, "/rooms")
	if err != nil {
		return nil, err
	}
	return func(of model.EnergyOf) string {
		for _, s := range sites {
			if of.SiteID != nil && s.ID == *of.SiteID {
				return s.Name
			}
		}
		for _, r := range rooms {
			if of.RoomID != nil && r.ID == *of.RoomID {
				return r.SiteName + "/" + r.Name
			}
		}
		return ""
	}, nil
}

// typeBill writes what the bill of one month says.
func typeBill(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	kwh := fs.Float64("kwh", 0, "the kilowatt-hours of the bill; 0 takes the bill of the month away")
	cost := fs.Float64("cost", 0, "what it cost, in the currency of the settings")
	note := fs.String("note", "", "a few words on it, as the number of the bill")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if len(names) != 2 {
		return errors.New("name a place and a month, as Main 2027-03")
	}
	if !given["kwh"] {
		return errors.New("say how much it was with --kwh")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	of, is, err := c.placeNamed(names[0])
	if err != nil {
		return err
	}
	b := model.EnergyBillInput{Month: strings.TrimSpace(names[1]), KWh: kwh, Note: strings.TrimSpace(*note)}
	if given["cost"] {
		b.Cost = cost
	}
	body := struct {
		model.EnergyOf
		Bills []model.EnergyBillInput `json:"bills"`
	}{of, []model.EnergyBillInput{b}}
	if _, err := c.do(http.MethodPut, "/energy/bills", body, nil); err != nil {
		return err
	}
	if *kwh == 0 {
		fmt.Fprintf(stdout, "%s has no bill for %s now.\n", visible(is), visible(b.Month))
		return nil
	}
	fmt.Fprintf(stdout, "The bill of %s for %s is %s kWh.\n", visible(is), visible(b.Month), strconv.FormatFloat(*kwh, 'f', -1, 64))
	return nil
}

// listMeters prints the meters of the facilities.
func listMeters(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q, err := c.placeQuery(names)
	if err != nil {
		return err
	}
	list, raw, err := listOf[model.EnergyMeter](c, "/energy/meters"+q)
	if err != nil {
		return err
	}
	if *asJSON {
		return printItems(stdout, raw)
	}
	called, err := c.placeNames()
	if err != nil {
		return err
	}
	day := func(m *model.Millis) string {
		if m == nil {
			return ""
		}
		return m.Time().Local().Format("2006-01-02")
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PLACE\tMETER\tREADS\tKW NOW\tSINCE\tUNTIL")
	for _, m := range list {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", visible(called(m.EnergyOf)), visible(m.Name), m.Reads, kw(m.Watts), day(m.From), day(m.Until))
	}
	return w.Flush()
}

// chooseMeters adds devices to the meters of a place, or takes some from them.
func chooseMeters(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	since := fs.String("since", "", "always, for all hours; or now, for those from now on. Left out, it is always for the first meters of a place")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) < 3 || names[0] != "add" && names[0] != "remove" {
		return errors.New("say add or remove, the place, and the devices")
	}
	if *since != "" && *since != "now" && *since != "always" {
		return fmt.Errorf("--since is now or always, and not %q", *since)
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	of, is, err := c.placeNamed(names[1])
	if err != nil {
		return err
	}
	q, err := c.placeQuery(names[1:2])
	if err != nil {
		return err
	}
	list, _, err := listOf[model.EnergyMeter](c, "/energy/meters"+q)
	if err != nil {
		return err
	}
	was := []int64{}
	called := map[int64]string{}
	for _, m := range list {
		if m.Until == nil && m.DeviceID != nil {
			was = append(was, *m.DeviceID)
			called[*m.DeviceID] = m.Name
		}
	}
	devs, err := c.devicesNamed(names[2:])
	if err != nil {
		return err
	}
	want := slices.Clone(was)
	for _, d := range devs {
		at := slices.Index(want, d.ID)
		if names[0] == "add" && at < 0 {
			want = append(want, d.ID)
			called[d.ID] = d.Name
		}
		if names[0] == "remove" {
			if at < 0 {
				return fmt.Errorf("%s is no meter of %s", visible(d.Name), visible(is))
			}
			want = slices.Delete(want, at, at+1)
		}
	}
	in := model.EnergyMetersInput{EnergyOf: of, Devices: want, Since: *since, Was: &was}
	if _, err := c.do(http.MethodPut, "/energy/meters", in, nil); err != nil {
		return err
	}
	if len(want) == 0 {
		fmt.Fprintf(stdout, "%s has no meter now.\n", visible(is))
		return nil
	}
	left := make([]string, len(want))
	for i, id := range want {
		left[i] = visible(called[id])
	}
	fmt.Fprintf(stdout, "What %s takes is read from %s.\n", visible(is), strings.Join(left, ", "))
	return nil
}
