package main

// What happened when: how a device answered over time, how many issues began in each hour, and when a
// disk that fills up is full.

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// span are the flags that say of which time something is asked: the last so many hours, or from one
// time to another.
type span struct {
	hours        *float64
	since, until *string
}

func spanFlags(fs *flag.FlagSet) span {
	return span{
		hours: fs.Float64("hours", 24, "how far back to look"),
		since: fs.String("since", "", "from then on, instead of --hours: 7d, 12h, 2026-12-01 or 2026-12-01T18:00:00Z"),
		until: fs.String("until", "", "up to then, written the same way; now when left out"),
	}
}

// into puts the time into a query.
func (s span) into(q url.Values) error {
	if *s.since == "" {
		q.Set("hours", strconv.FormatFloat(*s.hours, 'f', -1, 64))
	}
	for name, v := range map[string]string{"from": *s.since, "to": *s.until} {
		if v == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			if t, err = sinceTime(v, time.Now()); err != nil {
				return err
			}
		}
		q.Set(name, strconv.FormatInt(t.UnixMilli(), 10))
	}
	return nil
}

// printAnswer prints what the server answers, as it is.
func printAnswer(c *apiClient, path string, stdout io.Writer) error {
	var raw json.RawMessage
	if _, err := c.do(http.MethodGet, path, nil, &raw); err != nil {
		return err
	}
	return printJSON(stdout, raw)
}

// timelineCmd prints how a device answered over a time, a letter for each step, and what was wrong
// with it.
func timelineCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("timeline", stdout, stderr)
	at := spanFlags(l.FlagSet)
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fmt.Errorf("name one device: dcimsum timeline NAME")
	}
	q := url.Values{}
	if err := at.into(q); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	id, err := findDevice(c, names[0])
	if err != nil {
		return err
	}
	path := "/devices/" + strconv.FormatInt(id, 10) + "/timeline?" + q.Encode()
	if *l.asJSON {
		return printAnswer(c, path, stdout)
	}
	var g struct {
		From time.Time `json:"from"`
		Step int64     `json:"step"`
		Ways []struct {
			Source string    `json:"source"`
			States []*string `json:"states"`
		} `json:"ways"`
		Issues []issue `json:"issues"`
	}
	if _, err := c.do(http.MethodGet, path, nil, &g); err != nil {
		return err
	}
	if len(g.Ways) == 0 {
		fmt.Fprintln(stderr, "It was not read in that time.")
	} else {
		fmt.Fprintf(stdout, "From %s, a letter for each %s: + answered, / now and then, - failed, o off, . not read\n",
			g.From.Local().Format("2006-01-02 15:04"), time.Duration(g.Step)*time.Millisecond)
	}
	letters := map[string]byte{"ok": '+', "part": '/', "failed": '-', "off": 'o'}
	for _, w := range g.Ways {
		var b strings.Builder
		for _, s := range w.States {
			letter := byte('.')
			if s != nil {
				letter = letters[*s]
			}
			b.WriteByte(letter)
		}
		fmt.Fprintf(stdout, "%-5s %s\n", w.Source, b.String())
	}
	if len(g.Issues) == 0 {
		return nil
	}
	fmt.Fprintln(stdout)
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "BEGAN\tENDED\tLEVEL\tKIND\tWHAT\tTICKET")
	for _, i := range g.Issues {
		ended := ""
		if i.ClosedAt != nil {
			ended = minute(*i.ClosedAt)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", minute(i.OpenedAt), ended, visible(i.Level), visible(i.Code), visible(i.what()), visible(ticketsText(i.Tickets)))
	}
	return w.Flush()
}

// minute is a time of the API as this machine's clock had it.
func minute(s string) string {
	if at, err := time.Parse(time.RFC3339, s); err == nil {
		return at.Local().Format("2006-01-02 15:04")
	}
	return visible(s)
}

// forecastCmd prints when the file systems of devices are full, filling up as they did over the last
// week.
func forecastCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("forecast", stdout, stderr)
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fmt.Errorf("name one device: dcimsum forecast NAME")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	id, err := findDevice(c, names[0])
	if err != nil {
		return err
	}
	path := "/devices/" + strconv.FormatInt(id, 10) + "/forecast"
	if *l.asJSON {
		return printAnswer(c, path, stdout)
	}
	var page struct {
		Items []struct {
			Mount  string     `json:"mount"`
			Used   float64    `json:"used_percent"`
			PerDay *float64   `json:"percent_per_day"`
			FullAt *time.Time `json:"full_at"`
		} `json:"items"`
	}
	if _, err := c.do(http.MethodGet, path, nil, &page); err != nil {
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "FILE SYSTEM\tUSED\tEACH DAY\tFULL")
	for _, f := range page.Items {
		day, full := "", ""
		if f.PerDay != nil {
			day = strconv.FormatFloat(*f.PerDay, 'f', 2, 64) + "%"
		}
		if f.FullAt != nil {
			full = fmt.Sprintf("%s, in %d days", f.FullAt.Local().Format("2006-01-02"), max(0, int(time.Until(*f.FullAt).Hours()/24)))
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", visible(f.Mount), reading(&f.Used, "percent"), day, full)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if len(page.Items) == 0 {
		fmt.Fprintln(stderr, "No file system was read in the last day.")
	}
	return nil
}

// issuesOverTime prints how many issues began and ended in each step of a time.
func issuesOverTime(c *apiClient, q url.Values, stdout io.Writer) error {
	var g struct {
		From     time.Time `json:"from"`
		Step     int64     `json:"step"`
		Critical []int     `json:"critical"`
		Warning  []int     `json:"warning"`
		Closed   []int     `json:"closed"`
	}
	if _, err := c.do(http.MethodGet, "/issues/graph?"+q.Encode(), nil, &g); err != nil {
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "FROM\tCRITICAL\tWARNING\tENDED")
	for i := range g.Critical {
		at := g.From.Add(time.Duration(int64(i)*g.Step) * time.Millisecond)
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\n", at.Local().Format("2006-01-02 15:04"), g.Critical[i], g.Warning[i], g.Closed[i])
	}
	return w.Flush()
}
