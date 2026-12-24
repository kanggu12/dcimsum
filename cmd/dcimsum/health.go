package main

import (
	"cmp"
	"encoding/csv"
	"encoding/json"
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
)

// issue is the part of a fault the command line shows.
type issue struct {
	ID       int64    `json:"id"`
	Device   string   `json:"device_name"`
	Rack     string   `json:"rack_name"`
	Room     string   `json:"room_name"`
	Position *int64   `json:"position_u"`
	Level    string   `json:"level"`
	Code     string   `json:"code"`
	Subject  string   `json:"subject"`
	Value    *float64 `json:"value"`
	Limit    *float64 `json:"limit"`
	Unit     string   `json:"unit"`
	Detail   string   `json:"detail"`
	OpenedAt string   `json:"opened_at"`
	ClosedAt *string  `json:"closed_at"`
	AckedBy  string   `json:"acked_by"`
	AckNote  string   `json:"ack_note"`
	Tickets  []ticket `json:"tickets"`
}

// ticket is a ticket in a Jira or a ServiceNow.
type ticket struct {
	Key   string `json:"key"`
	URL   string `json:"url"`
	State string `json:"state"`
	Gone  bool   `json:"gone"`
}

// says is a ticket in one cell: its key and its state.
func (t ticket) says() string {
	switch {
	case t.Key == "":
		return "not opened yet"
	case t.Gone:
		return t.Key + " (gone)"
	case t.State == "":
		return t.Key
	}
	return t.Key + " (" + t.State + ")"
}

func ticketsText(list []ticket) string {
	out := make([]string, len(list))
	for i, t := range list {
		out[i] = t.says()
	}
	return strings.Join(out, ", ")
}

// of is what the fault is of: a device, a rack, a room, or dcimsum itself.
func (i issue) of() string { return cmp.Or(i.Device, i.Rack, i.Room, "dcimsum") }

// what says in one cell what is wrong: the part, the reading, and what else there is to say.
func (i issue) what() string {
	var out []string
	value := reading(i.Value, i.Unit)
	if value != "" && i.Limit != nil {
		value += " of " + reading(i.Limit, i.Unit)
	}
	for _, s := range []string{i.Subject, value, i.Detail} {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}

// reading is a value with its unit, as short as the unit allows.
func reading(v *float64, unit string) string {
	if v == nil {
		return ""
	}
	n := strconv.FormatFloat(*v, 'f', -1, 64)
	if i := strings.IndexByte(n, '.'); i >= 0 && len(n) > i+2 {
		n = strconv.FormatFloat(*v, 'f', 1, 64)
	}
	switch unit {
	case "percent":
		return n + "%"
	case "celsius":
		return n + " C"
	case "":
		return n
	}
	return n + " " + unit
}

// printJSON writes v for a script to read.
func printJSON(w io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(visibleJSON(b), '\n'))
	return err
}

// issuesCmd lists what is wrong with devices, or says that one fault is known.
func issuesCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum issues", flag.ContinueOnError)
	fs.SetOutput(stderr)
	level := fs.String("level", "", "only faults of this level: critical or warning")
	code := fs.String("code", "", "only faults of this kind, such as psu, drive or filesystem")
	group := fs.String("group", "", "only faults of this group: access, hardware, power, capacity, software, warranty or dcimsum")
	team := teamFlag(fs, "faults")
	closed := fs.Bool("closed", false, "faults that are over, instead of the open ones")
	since := fs.String("since", "", "only those that began or ended since then: 7d, 12h or 2026-12-01")
	byTime := fs.Bool("by-time", false, "how many began and ended over time, of the last day or since --since, instead of a list")
	unknown := fs.Bool("unacknowledged", false, "only those nobody has said they know of")
	ack := fs.Int64("ack", 0, "say that the fault with this id is known")
	unack := fs.Int64("unack", 0, "take that back for the fault with this id")
	note := fs.String("note", "", "with --ack: what is being done about it")
	ofView := viewFlag(fs, "issues")
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	text, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	if *ack != 0 || *unack != 0 {
		id, on := *ack, true
		if id == 0 {
			id, on = *unack, false
		}
		var got issue
		if _, err := c.do(http.MethodPost, "/issues/"+strconv.FormatInt(id, 10)+"/ack", map[string]any{"acked": on, "note": *note}, &got); err != nil {
			return err
		}
		word := "Acknowledged"
		if !on {
			word = "No longer acknowledged"
		}
		fmt.Fprintf(stdout, "%s: %s, %s %s\n", word, visible(got.of()), visible(got.Code), visible(got.what()))
		return nil
	}
	q := url.Values{}
	for k, v := range map[string]string{"q": strings.Join(text, " "), "level": *level, "code": *code, "group": *group} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if *closed {
		q.Set("state", "closed")
	}
	if *unknown {
		q.Set("acked", "no")
	}
	if *since != "" {
		t, err := sinceTime(*since, time.Now())
		if err != nil {
			return err
		}
		q.Set("from", strconv.FormatInt(t.UnixMilli(), 10))
	}
	if err := team(c, q); err != nil {
		return err
	}
	if q, _, err = ofView(c, q); err != nil {
		return err
	}
	if *byTime {
		if *asJSON {
			return printAnswer(c, "/issues/graph?"+q.Encode(), stdout)
		}
		return issuesOverTime(c, q, stdout)
	}
	q.Set("limit", "1000")
	list := []issue{}
	for {
		var page struct {
			Items []issue `json:"items"`
			Total int     `json:"total"`
		}
		q.Set("offset", strconv.Itoa(len(list)))
		if _, err := c.do(http.MethodGet, "/issues?"+q.Encode(), nil, &page); err != nil {
			return err
		}
		list = append(list, page.Items...)
		if len(page.Items) == 0 || len(list) >= page.Total {
			break
		}
	}
	if *asJSON {
		return printJSON(stdout, list)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tLEVEL\tOF\tRACK\tKIND\tWHAT\tSINCE\tACKNOWLEDGED\tTICKET")
	for _, i := range list {
		since := i.OpenedAt
		if at, err := time.Parse(time.RFC3339, since); err == nil {
			since = at.Local().Format("2006-01-02 15:04")
		}
		known := i.AckedBy
		if i.AckNote != "" {
			known += ": " + i.AckNote
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", i.ID, visible(i.Level), visible(i.of()), visible(place("", i.Rack, i.Position)), visible(i.Code), visible(i.what()), visible(since), visible(known), visible(ticketsText(i.Tickets)))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d issues\n", len(list))
	return nil
}

// checkCmd tries the connections to devices without signing in to them. It ends with a failure
// when one of them does not open, so that a script can wait for a machine to come up.
func checkCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("name the devices to check")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	type check struct {
		Device  string   `json:"device"`
		Source  string   `json:"source"`
		Address string   `json:"address"`
		Via     []string `json:"via"`
		State   string   `json:"state"`
		TookMS  int64    `json:"took_ms"`
		Says    string   `json:"says,omitempty"`
		Detail  string   `json:"detail,omitempty"`
	}
	all, shut := []check{}, 0
	for _, name := range names {
		id, err := findDevice(c, name)
		if err != nil {
			return err
		}
		var got struct {
			Items []check `json:"items"`
		}
		if _, err := c.do(http.MethodPost, "/devices/"+strconv.FormatInt(id, 10)+"/check", nil, &got); err != nil {
			return fmt.Errorf("%s: %w", visible(name), err)
		}
		for _, k := range got.Items {
			k.Device = name
			if k.State != "open" {
				shut++
			}
			all = append(all, k)
		}
	}
	if *asJSON {
		err = printJSON(stdout, all)
	} else {
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "DEVICE\tWAY\tADDRESS\tTHROUGH\tRESULT\tTOOK\tSAYS")
		for _, k := range all {
			says := k.Says
			if says == "" {
				says = k.Detail
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d ms\t%s\n", visible(k.Device), k.Source, visible(k.Address), visible(strings.Join(k.Via, ", ")), strings.ReplaceAll(k.State, "_", " "), k.TookMS, visible(says))
		}
		err = w.Flush()
	}
	if err != nil {
		return err
	}
	if shut > 0 {
		return fmt.Errorf("%d of %d connections did not open", shut, len(all))
	}
	return nil
}

// graph is a device's readings as the API gives them.
type graph struct {
	From  time.Time `json:"from"`
	Step  int64     `json:"step"`
	Count int       `json:"count"`
	Lines []struct {
		Metric string     `json:"metric"`
		Label  string     `json:"label"`
		Avg    []*float64 `json:"avg"`
		Min    []*float64 `json:"min"`
		Max    []*float64 `json:"max"`
		Sum    []*float64 `json:"sum"`
		Last   *float64   `json:"last"`
	} `json:"lines"`
}

// metricsCmd prints a device's readings over a time: a summary of each, or with --csv every
// point, for a spreadsheet or a plot.
func metricsCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum metrics", flag.ContinueOnError)
	fs.SetOutput(stderr)
	at := spanFlags(fs)
	only := fs.String("metric", "", "only these metrics, with commas between, such as cpu.busy,gpu.temp")
	asCSV := fs.Bool("csv", false, "print every point as CSV: time, metric, part, lowest, average, highest")
	asJSON := fs.Bool("json", false, "print the server's answer as JSON")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fmt.Errorf("name one device: dcimsum metrics NAME")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	id, err := findDevice(c, names[0])
	if err != nil {
		return err
	}
	q := url.Values{}
	if err := at.into(q); err != nil {
		return err
	}
	if *only != "" {
		q.Set("metric", *only)
	}
	path := "/devices/" + strconv.FormatInt(id, 10) + "/graph?" + q.Encode()
	if *asJSON {
		var raw json.RawMessage
		if _, err := c.do(http.MethodGet, path, nil, &raw); err != nil {
			return err
		}
		return printJSON(stdout, raw)
	}
	var g graph
	if _, err := c.do(http.MethodGet, path, nil, &g); err != nil {
		return err
	}
	var list struct {
		Items []struct {
			Key    string   `json:"key"`
			Unit   string   `json:"unit"`
			States []string `json:"states"`
		} `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/metrics", nil, &list); err != nil {
		return err
	}
	unit, states := map[string]string{}, map[string][]string{}
	for _, m := range list.Items {
		unit[m.Key], states[m.Key] = m.Unit, m.States
	}
	if *asCSV {
		w := csv.NewWriter(stdout)
		_ = w.Write([]string{"time", "metric", "part", "unit", "min", "avg", "max"})
		num := func(v *float64) string { return strconv.FormatFloat(*v, 'f', -1, 64) }
		for _, l := range g.Lines {
			for i, v := range l.Avg {
				if v == nil {
					continue
				}
				at := g.From.Add(time.Duration(int64(i)*g.Step) * time.Millisecond).UTC().Format(time.RFC3339)
				_ = w.Write([]string{at, visible(l.Metric), cell(l.Label), unit[l.Metric], num(l.Min[i]), num(v), num(l.Max[i])})
			}
		}
		w.Flush()
		return w.Error()
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "METRIC\tPART\tNOW\tLOWEST\tAVERAGE\tHIGHEST")
	for _, l := range g.Lines {
		var lo, hi *float64
		sum, n := 0.0, 0
		for i, v := range l.Avg {
			if v == nil {
				continue
			}
			sum, n = sum+*v, n+1
			if lo == nil || *l.Min[i] < *lo {
				lo = l.Min[i]
			}
			if hi == nil || *l.Max[i] > *hi {
				hi = l.Max[i]
			}
		}
		if n == 0 {
			continue
		}
		avg, u := sum/float64(n), unit[l.Metric]
		if l.Sum != nil {
			// What is counted has no lowest and no average that says anything: how many there were does.
			all := 0.0
			for _, v := range l.Sum {
				if v != nil {
					all += *v
				}
			}
			fmt.Fprintf(w, "%s\t%s\t%s in all\t\t\t\n", visible(l.Metric), visible(l.Label), reading(&all, ""))
			continue
		}
		if names := states[l.Metric]; names != nil {
			// A state is a word, and the worst it was says more than the lowest.
			word := func(v *float64) string {
				if v == nil || int(*v) < 0 || int(*v) >= len(names) {
					return ""
				}
				return visible(names[int(*v)])
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t\t\t%s\n", visible(l.Metric), visible(l.Label), word(l.Last), word(hi))
			continue
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", visible(l.Metric), visible(l.Label), short(l.Last, l.Metric, u), short(lo, l.Metric, u), short(&avg, l.Metric, u), short(hi, l.Metric, u))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if len(g.Lines) == 0 {
		fmt.Fprintln(stderr, "Nothing was read in that time.")
	}
	return nil
}

// short is a reading for the table. Bytes a second are told in the size a person reads, and as the
// pages tell them: what a port carries in bits, as its speed is, and what a disk does in bytes by
// 1024s. The same line read 1.2 GB/s here and 9.6 Gb/s there.
func short(v *float64, metric, unit string) string {
	if v == nil || unit != "bytes_per_sec" {
		return reading(v, unit)
	}
	n, by, units := *v, 1024.0, []string{"B/s", "KiB/s", "MiB/s", "GiB/s"}
	if strings.HasPrefix(metric, "net.") {
		n, by, units = *v*8, 1000, []string{"b/s", "kb/s", "Mb/s", "Gb/s", "Tb/s"}
	}
	i := 0
	for ; n >= by && i < len(units)-1; i++ {
		n /= by
	}
	if n >= 100 || i == 0 {
		return strconv.FormatFloat(n, 'f', 0, 64) + " " + units[i]
	}
	return strings.TrimSuffix(strconv.FormatFloat(n, 'f', 1, 64), ".0") + " " + units[i]
}
