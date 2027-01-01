package main

// How dependable the devices were: for how much of the time they were there, how long it took until somebody knew of an
// issue and until it was over; and for how much of the time they are to be there.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

const reliabilityUsage = `Usage:
  dcimsum reliability [--month 2027-03 [--months N] | --days N] [--site SITE | --room ROOM | --team TEAM]
                      [--kind KIND] [--level critical|all] [--json]
                                        how dependable the devices were over a month, some months or
                                        the last days, of everything and of each site, room and team;
                                        the last 30 days when no time is given
  dcimsum reliability ... --csv | --out FILE.csv|FILE.xlsx [--sheet places|months|devices|outages]
                                        the same as a spreadsheet
  dcimsum reliability targets [--json]  the targets that places have of their own
  dcimsum reliability target PLACE PERCENT|none
                                        give a site, a room or a team a target, as 99.95, or take it
                                        away

A device counts for the time that it was watched, without quiet times and without the time that it
was turned off on purpose. What counts as down, the target of everything and the hours of work are
settings (reliability.measure, reliability.target, reliability.hours and the others of reliability).
`

// reliabilityCmd prints how dependable the devices were, and sets what they are to be.
func reliabilityCmd(args []string, stdout, stderr io.Writer) error {
	if asksHelp(args) {
		fmt.Fprint(stderr, reliabilityUsage)
		return flag.ErrHelp
	}
	what := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "targets", "target":
			what, args = args[0], args[1:]
		default:
			return fmt.Errorf("reliability takes targets or target, and not %q", args[0])
		}
	}
	fs := flag.NewFlagSet(strings.TrimSpace("dcimsum reliability "+what), flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "targets":
		return listTargets(fs, args, stdout)
	case "target":
		return setTarget(fs, args, stdout)
	}
	return reliabilityReport(fs, args, stdout, stderr)
}

// targetPlace is a site, a room or a team by its name, in that order.
func (c *apiClient) targetPlace(name string) (of model.ReliabilityTargetInput, is string, err error) {
	place, is, err := c.placeNamed(name)
	if err == nil {
		return model.ReliabilityTargetInput{SiteID: place.SiteID, RoomID: place.RoomID}, is, nil
	}
	team, terr := c.teamNamed(name)
	if terr != nil {
		return of, "", fmt.Errorf("no site, room or team is named %q", name)
	}
	return model.ReliabilityTargetInput{TeamID: &team.ID}, team.Name, nil
}

func reliabilityReport(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) error {
	month := fs.String("month", "", "a month, as 2027-03")
	months := fs.Int("months", 1, "how many months up to it")
	days := fs.Int("days", 0, "the last days, today among them; 30 when no time is given")
	site := fs.String("site", "", "only the devices of this site")
	roomName := fs.String("room", "", "only those of this room, as ROOM or SITE/ROOM")
	team := fs.String("team", "", "only those of this team")
	kind := fs.String("kind", "", "only devices of this kind, as server")
	level := fs.String("level", "critical", "which issues count: critical, or all")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	asCSV := fs.Bool("csv", false, "print it as a spreadsheet")
	out := fs.String("out", "", "write the spreadsheet into this file, .csv or .xlsx")
	sheet := fs.String("sheet", "", "what the spreadsheet has a row for: places, months, devices or outages; all four in an .xlsx, each on a sheet, when left out")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	given := 0
	for _, v := range []string{*site, *roomName, *team} {
		if v != "" {
			given++
		}
	}
	switch {
	case *month != "" && *days != 0:
		return errors.New("give --month or --days")
	case *asJSON && (*asCSV || *out != ""):
		return errors.New("give --json, or --csv and --out")
	case given > 1:
		return errors.New("give one of --site, --room and --team")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"level": {*level}}
	if *month != "" {
		q.Set("month", *month)
	}
	if *months != 1 {
		q.Set("months", strconv.Itoa(*months))
	}
	if *days != 0 {
		q.Set("days", strconv.Itoa(*days))
	}
	if *kind != "" {
		q.Set("kind", *kind)
	}
	switch {
	case *site != "":
		of, _, err := c.placeNamed(*site)
		if err != nil {
			return err
		}
		if of.SiteID == nil {
			return fmt.Errorf("no site is named %q", *site)
		}
		q.Set("site", strconv.FormatInt(*of.SiteID, 10))
	case *roomName != "":
		r, err := findRoom(c, *roomName)
		if err != nil {
			return err
		}
		q.Set("room", strconv.FormatInt(r.ID, 10))
	case *team != "":
		t, err := c.teamNamed(*team)
		if err != nil {
			return err
		}
		q.Set("team", strconv.FormatInt(t.ID, 10))
	}
	if *asCSV || *out != "" {
		if *sheet != "" {
			q.Set("sheet", *sheet)
		}
		q.Set("format", "csv")
		if strings.HasSuffix(strings.ToLower(*out), ".xlsx") {
			q.Set("format", "xlsx")
		}
		return download(c, "/reliability/export?"+q.Encode(), *out, stdout, stderr, func(b []byte) []byte { return []byte(visibleText(string(b))) })
	}
	var r model.Reliability
	if _, err := c.do(http.MethodGet, "/reliability?"+q.Encode(), nil, &r); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, &r)
	}
	return printReliability(&r, stdout, stderr)
}

// shareText is a share of the time with as many digits as tell it from all of it.
func shareText(v *float64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatFloat(*v, 'f', -1, 64) + "%"
}

// lastedText is a length of time in its two largest units.
func lastedText(seconds float64) string {
	d := time.Duration(seconds * float64(time.Second)).Round(time.Second)
	day := 24 * time.Hour
	switch {
	case d >= 100*day:
		return fmt.Sprintf("%dd", d/day)
	case d >= day:
		return fmt.Sprintf("%dd %dh", d/day, d%day/time.Hour)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %dm", d/time.Hour, d%time.Hour/time.Minute)
	case d >= time.Minute:
		return fmt.Sprintf("%dm %ds", d/time.Minute, d%time.Minute/time.Second)
	}
	return fmt.Sprintf("%ds", d/time.Second)
}

func printReliability(r *model.Reliability, stdout, stderr io.Writer) error {
	zone, err := time.LoadLocation(r.Zone)
	if err != nil {
		zone = time.UTC
	}
	at := func(m model.Millis) string { return m.Time().In(zone).Format("2006-01-02 15:04") }
	if r.Since == nil {
		fmt.Fprintln(stdout, "No device has been read yet.")
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PLACE\tDEVICES\tAVAILABILITY\tTARGET\tDOWN EACH\tLET BE\tISSUES\tMTTR\tMTTA\tMTBF")
	line := func(name string, n *model.ReliabilityNumbers) {
		of := func(l *model.Lasted) string {
			if l == nil {
				return "-"
			}
			return lastedText(float64(l.MeanS))
		}
		between := "-"
		if n.BetweenS != nil {
			between = lastedText(float64(*n.BetweenS))
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\n", visible(name), n.Devices, shareText(n.Availability), shareText(&n.Target), lastedText(n.DownEachS), lastedText(n.AllowedEachS), n.Issues, of(n.Repair), of(n.Ack), between)
	}
	line("everything", &r.All)
	for i := range r.Places {
		p := &r.Places[i]
		name := p.Name
		if p.SiteName != "" {
			name = p.SiteName + "/" + p.Name
		}
		if p.Kind == "team" {
			name = "team " + p.Name
		}
		line(name, &p.ReliabilityNumbers)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if len(r.Outages) > 0 {
		fmt.Fprintln(stdout, "\nThe longest outages:")
		w = tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "DEVICE\tPLACE\tFROM\tTO\tCOUNTED\tISSUE")
		for i := range r.Outages[:min(len(r.Outages), 10)] {
			o := &r.Outages[i]
			to := "not over"
			if o.To != nil {
				to = at(*o.To)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", visible(o.Device), visible(strings.Trim(o.Room+"/"+o.Rack, "/")), at(o.From), to, lastedText(float64(o.Seconds)), o.Code)
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	a := &r.All
	fmt.Fprintf(stderr, "From %s to %s (%s). Left out: %s planned, %s turned off, %s not watched.\n", at(r.From), at(r.Until), r.Zone, lastedText(float64(a.PlannedS)), lastedText(float64(a.OffS)), lastedText(float64(a.UnwatchedS)))
	if a.Brief+a.InPlanned+a.Open > 0 {
		fmt.Fprintf(stderr, "Beside the issues: %d that went away by themselves, %d in quiet times. %d are not over.\n", a.Brief, a.InPlanned, a.Open)
	}
	if r.Unread > 0 {
		fmt.Fprintf(stderr, "%d devices in use were never read and are in none of this.\n", r.Unread)
	}
	if r.Filling {
		fmt.Fprintln(stderr, "What was collected before is still being worked through: the numbers will change.")
	}
	return nil
}

func listTargets(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, _, err := listOf[model.ReliabilityTarget](c, "/reliability/targets")
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, list)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "KIND\tPLACE\tTARGET")
	for i := range list {
		t := &list[i]
		kind := "site"
		if t.RoomID != nil {
			kind = "room"
		} else if t.TeamID != nil {
			kind = "team"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", kind, visible(t.Name), shareText(&t.Target))
	}
	return w.Flush()
}

func setTarget(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 2 {
		return errors.New(`name a place and its target, as in: dcimsum reliability target "Hall A" 99.95`)
	}
	target := 0.0
	if rest[1] != "none" {
		target, err = strconv.ParseFloat(strings.TrimSuffix(rest[1], "%"), 64)
		if err != nil || !(target > 0 && target < 100) {
			return fmt.Errorf("%q is not a share under 100 like 99.95, or none", rest[1])
		}
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	in, name, err := c.targetPlace(rest[0])
	if err != nil {
		return err
	}
	in.Target = target
	if _, err := c.do(http.MethodPut, "/reliability/targets", in, nil); err != nil {
		return err
	}
	if target == 0 {
		fmt.Fprintf(stdout, "%s has no target of its own now.\n", visible(name))
		return nil
	}
	fmt.Fprintf(stdout, "The target of %s is %s now.\n", visible(name), shareText(&target))
	return nil
}
