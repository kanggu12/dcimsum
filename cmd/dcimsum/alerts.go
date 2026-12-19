package main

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
)

// alertsUsage and quietUsage are the usage of commands that have commands of their own.
const alertsUsage = `Usage:
  dcimsum alerts list [--json]          the channels, and how their last message went
  dcimsum alerts test CHANNEL           send a test message now and say how it went
  dcimsum alerts log [CHANNEL] [--state sent|waiting|failed] [--limit N] [--json]
                                        the messages that were sent and that are to be
  dcimsum alerts resend ID              send a message of the log once more
`

const quietUsage = `Usage:
  dcimsum quiet list [--past] [--json]  the times in which nothing is told of a device, a rack, a
                                        room or anything
  dcimsum quiet add (--device NAME | --rack NAME | --room NAME | --all) (--for 2h | --until TIME)
              [--from TIME] [--reason TEXT]
                                        add one; it starts now without --from. TIME is 18:00 or
                                        "2026-12-24 18:00", in this machine's time zone
  dcimsum quiet end ID                  end one now, or drop one that has not started
`

// subcommand takes the word after a command that has commands of its own. With help asked for,
// or no word, the usage is the answer.
func subcommand(name, usage string, args []string, stdout io.Writer) (string, []string, error) {
	if len(args) == 0 {
		return "", nil, fmt.Errorf("%s needs to know what to do\n\n%s", name, strings.TrimRight(usage, "\n"))
	}
	switch args[0] {
	case "-h", "-help", "--help", "help":
		fmt.Fprint(stdout, usage)
		return "", nil, flag.ErrHelp
	}
	return args[0], args[1:], nil
}

// alertChannel is the part of a channel the command line shows.
type alertChannel struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Enabled     bool     `json:"enabled"`
	Level       string   `json:"level"`
	AddressHint string   `json:"address_hint"`
	MailTo      []string `json:"mail_to"`
	LastSentAt  *string  `json:"last_sent_at"`
	LastError   string   `json:"last_error"`
	LastDetail  string   `json:"last_detail"`
	Waiting     int64    `json:"waiting"`
}

// alertSend is the part of a message of the log the command line shows.
type alertSend struct {
	ID        int64   `json:"id"`
	Channel   string  `json:"channel_name"`
	Kind      string  `json:"kind"`
	Title     string  `json:"title"`
	State     string  `json:"state"`
	Attempts  int64   `json:"attempts"`
	NextAt    *string `json:"next_at"`
	TriedAt   *string `json:"tried_at"`
	Status    *int64  `json:"status"`
	Error     string  `json:"error"`
	Detail    string  `json:"detail"`
	CreatedAt string  `json:"created_at"`
}

// why says in one cell why a message did not arrive.
func why(status *int64, code, detail string) string {
	var out []string
	if code != "" {
		out = append(out, code)
	}
	if status != nil {
		out = append(out, strconv.FormatInt(*status, 10))
	}
	if detail != "" {
		out = append(out, detail)
	}
	return strings.Join(out, ", ")
}

// clock is a time of the API in this machine's zone, as the lists write it.
func clock(at *string) string {
	if at == nil {
		return ""
	}
	t, err := time.Parse(time.RFC3339, *at)
	if err != nil {
		return *at
	}
	return t.Local().Format("2006-01-02 15:04")
}

// alertsCmd lists the alert channels and their log, and sends tests.
func alertsCmd(args []string, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("alerts", alertsUsage, args, stdout)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("dcimsum alerts "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list":
		asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
		if err := parseOnlyFlags(fs, rest); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		list, err := c.alertChannels()
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(stdout, list)
		}
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "CHANNEL\tKIND\tON\tFROM\tTO\tLAST SENT\tWAITING\tWRONG")
		for _, a := range list {
			on := "yes"
			if !a.Enabled {
				on = "no"
			}
			to := a.AddressHint
			if a.Kind == "email" {
				to = strings.Join(a.MailTo, ", ")
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n", visible(a.Name), visible(a.Kind), on, visible(a.Level), visible(to), clock(a.LastSentAt), a.Waiting, visible(why(nil, a.LastError, a.LastDetail)))
		}
		if err := w.Flush(); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%d channels\n", len(list))
		return nil
	case "test":
		names, err := parseFlags(fs, rest)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("alerts test takes the name of one channel (dcimsum alerts list shows them)")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		id, err := c.alertChannelNamed(names[0])
		if err != nil {
			return err
		}
		var got alertSend
		if _, err := c.do(http.MethodPost, "/alert-channels/"+strconv.FormatInt(id, 10)+"/test", nil, &got); err != nil {
			return err
		}
		if got.State != "sent" {
			// A failure is one for scripts too: the command ends with 1.
			return fmt.Errorf("the test did not arrive: %s", visible(why(got.Status, got.Error, got.Detail)))
		}
		fmt.Fprintf(stdout, "Sent to %s.\n", visible(got.Channel))
		return nil
	case "log":
		return alertsLog(fs, rest, stdout, stderr)
	case "resend":
		names, err := parseFlags(fs, rest)
		if err != nil {
			return err
		}
		id, err := oneID(names, "alerts resend", "dcimsum alerts log")
		if err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var got alertSend
		if _, err := c.do(http.MethodPost, "/alert-sends/"+id+"/resend", nil, &got); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Being sent to %s again, as %d.\n", visible(got.Channel), got.ID)
		return nil
	}
	return fmt.Errorf("alerts has no %q\n\n%s", what, strings.TrimRight(alertsUsage, "\n"))
}

// alertsLog lists the messages, the newest first.
func alertsLog(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) error {
	state := fs.String("state", "", "only messages in this state: sent, waiting or failed")
	limit := fs.Int("limit", 50, "how many, from 1 to 1000")
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"limit": {strconv.Itoa(*limit)}}
	if *state != "" {
		q.Set("state", *state)
	}
	if len(names) > 1 {
		return errors.New("alerts log takes the name of one channel, or none for all")
	}
	if len(names) == 1 {
		id, err := c.alertChannelNamed(names[0])
		if err != nil {
			return err
		}
		q.Set("channel", strconv.FormatInt(id, 10))
	}
	var page struct {
		Items []alertSend `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/alert-sends?"+q.Encode(), nil, &page); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, page.Items)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tMADE\tCHANNEL\tMESSAGE\tSTATE\tTRIES\tNEXT TRY\tWHY")
	for _, m := range page.Items {
		reason := ""
		if m.Error != "" || m.Detail != "" {
			reason = why(m.Status, m.Error, m.Detail)
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n", m.ID, clock(&m.CreatedAt), visible(m.Channel), visible(m.Title), visible(m.State), m.Attempts, clock(m.NextAt), visible(reason))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d messages\n", len(page.Items))
	return nil
}

// oneID is the one id a command takes.
func oneID(args []string, command, from string) (string, error) {
	if len(args) == 1 {
		if n, err := strconv.ParseInt(args[0], 10, 64); err == nil && n > 0 {
			return args[0], nil
		}
	}
	return "", fmt.Errorf("%s takes one id (%s shows them)", command, from)
}

// alertChannels are all the channels.
func (c *apiClient) alertChannels() ([]alertChannel, error) {
	var page struct {
		Items []alertChannel `json:"items"`
	}
	_, err := c.do(http.MethodGet, "/alert-channels", nil, &page)
	return page.Items, err
}

// alertChannelNamed is the id of the channel with a name, told apart as the server does: in any
// case.
func (c *apiClient) alertChannelNamed(name string) (int64, error) {
	list, err := c.alertChannels()
	if err != nil {
		return 0, err
	}
	for _, a := range list {
		if strings.EqualFold(a.Name, strings.TrimSpace(name)) {
			return a.ID, nil
		}
	}
	return 0, fmt.Errorf("there is no alert channel %q", name)
}

// quietTime is a quiet time as the API gives it.
type quietTime struct {
	ID       int64  `json:"id"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
	Reason   string `json:"reason"`
	By       string `json:"created_by"`
	Scope    string `json:"scope"`
	Name     string `json:"name"`
	Place    string `json:"place"`
	State    string `json:"state"`
}

// covers names what a quiet time is for.
func (q quietTime) covers() string {
	if q.Scope == "all" {
		return "everything"
	}
	if q.Place != "" {
		return q.Scope + " " + q.Name + " (" + q.Place + ")"
	}
	return q.Scope + " " + q.Name
}

// quietCmd lists, adds and ends quiet times.
func quietCmd(args []string, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("quiet", quietUsage, args, stdout)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("dcimsum quiet "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list":
		past := fs.Bool("past", false, "also those that are over")
		asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
		if err := parseOnlyFlags(fs, rest); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var page struct {
			Items []quietTime `json:"items"`
		}
		if _, err := c.do(http.MethodGet, "/quiet-times?limit=1000&past="+strconv.FormatBool(*past), nil, &page); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(stdout, page.Items)
		}
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tSTATE\tFOR\tFROM\tUNTIL\tREASON\tBY")
		for _, q := range page.Items {
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", q.ID, visible(q.State), visible(q.covers()), clock(&q.StartsAt), clock(&q.EndsAt), visible(q.Reason), visible(q.By))
		}
		if err := w.Flush(); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%d quiet times\n", len(page.Items))
		return nil
	case "add":
		return quietAdd(fs, rest, stdout)
	case "end":
		names, err := parseFlags(fs, rest)
		if err != nil {
			return err
		}
		id, err := oneID(names, "quiet end", "dcimsum quiet list")
		if err != nil {
			return err
		}
		return quietEnd(id, stdout)
	}
	return fmt.Errorf("quiet has no %q\n\n%s", what, strings.TrimRight(quietUsage, "\n"))
}

// quietAdd adds a quiet time.
func quietAdd(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	device := fs.String("device", "", "the device it is for")
	rack := fs.String("rack", "", "the rack it is for; with --room when two rooms have a rack of this name")
	room := fs.String("room", "", "the room it is for")
	all := fs.Bool("all", false, "for everything")
	span := fs.String("for", "", "how long, like 30m, 2h or 1d")
	until := fs.String("until", "", "when it ends, like 18:00 or \"2026-12-24 18:00\"")
	from := fs.String("from", "", "when it starts; now when left out")
	reason := fs.String("reason", "", "what is being done, for the others")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	// --room beside --rack says which rack.
	scopes := 0
	for _, on := range []bool{*device != "", *rack != "", *room != "" && *rack == "", *all} {
		if on {
			scopes++
		}
	}
	if scopes != 1 {
		return errors.New("say what it is for with one of --device, --rack, --room and --all")
	}
	if (*span == "") == (*until == "") {
		return errors.New("say when it ends with --for or --until")
	}
	now := time.Now()
	start, body := now, map[string]any{"reason": *reason}
	if *from != "" {
		at, err := moment(*from, now)
		if err != nil {
			return fmt.Errorf("--from: %w", err)
		}
		start = at
		body["starts_at"] = at.UTC().Format(time.RFC3339)
	}
	end := time.Time{}
	if *span != "" {
		d, err := lengthOf(*span)
		if err != nil {
			return fmt.Errorf("--for: %w", err)
		}
		end = start.Add(d)
	} else {
		at, err := moment(*until, start)
		if err != nil {
			return fmt.Errorf("--until: %w", err)
		}
		end = at
	}
	body["ends_at"] = end.UTC().Format(time.RFC3339)
	c, err := loadClient()
	if err != nil {
		return err
	}
	switch {
	case *device != "":
		if body["device_id"], err = c.deviceNamed(*device); err != nil {
			return err
		}
	case *rack != "":
		if body["rack_id"], err = c.placeNamed("rack", *rack, *room); err != nil {
			return err
		}
	case *room != "":
		if body["room_id"], err = c.placeNamed("room", *room, ""); err != nil {
			return err
		}
	}
	var got quietTime
	if _, err := c.do(http.MethodPost, "/quiet-times", body, &got); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "No alerts for %s from %s to %s (%d).\n", visible(got.covers()), clock(&got.StartsAt), clock(&got.EndsAt), got.ID)
	return nil
}

// quietEnd ends a quiet time now, or drops one that has not started.
func quietEnd(id string, stdout io.Writer) error {
	c, err := loadClient()
	if err != nil {
		return err
	}
	var q quietTime
	if _, err := c.do(http.MethodGet, "/quiet-times/"+id, nil, &q); err != nil {
		return err
	}
	if q.State == "over" {
		return fmt.Errorf("the quiet time for %s is over already", visible(q.covers()))
	}
	// The server ends it by its own clock, which the one of this machine may not agree with.
	if _, err := c.do(http.MethodPost, "/quiet-times/"+id+"/end", nil, nil); err != nil {
		return err
	}
	if q.State == "coming" {
		fmt.Fprintf(stdout, "There will be no quiet time for %s.\n", visible(q.covers()))
		return nil
	}
	fmt.Fprintf(stdout, "The quiet time for %s has ended; what is still wrong is told now.\n", visible(q.covers()))
	return nil
}

// placeNamed is the id of the rack or room with a name. Two rooms may have a rack of one name,
// and two sites a room: then the one meant has to be said.
func (c *apiClient) placeNamed(kind, name, room string) (int64, error) {
	var page struct {
		Items []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			Room string `json:"room_name"`
		} `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/"+kind+"s", nil, &page); err != nil {
		return 0, err
	}
	var found []int64
	for _, p := range page.Items {
		if strings.EqualFold(p.Name, strings.TrimSpace(name)) && (room == "" || strings.EqualFold(p.Room, strings.TrimSpace(room))) {
			found = append(found, p.ID)
		}
	}
	switch {
	case len(found) == 0:
		return 0, fmt.Errorf("there is no %s %q", kind, name)
	case len(found) > 1 && kind == "rack" && room == "":
		return 0, fmt.Errorf("%d rooms have a rack %q; say which with --room", len(found), name)
	case len(found) > 1:
		return 0, fmt.Errorf("there are %d called %s %q; the web pages can tell them apart", len(found), kind, name)
	}
	return found[0], nil
}

// lengthOf reads a length of time, with days, which Go's own reading does not have.
func lengthOf(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	d, err := time.ParseDuration(s)
	if days, ok := strings.CutSuffix(s, "d"); ok {
		var n float64
		if n, err = strconv.ParseFloat(days, 64); err == nil && n < 3650 {
			d = time.Duration(n * 24 * float64(time.Hour))
		}
	}
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%q is not a length of time like 30m, 2h or 1d", s)
	}
	return d, nil
}

// moment reads a time of this machine's zone: a time of day, which is the next one after the
// given time, or a date with one.
func moment(s string, after time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.ParseInLocation("15:04", s, time.Local); err == nil {
		a := after.Local()
		at := time.Date(a.Year(), a.Month(), a.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		if !at.After(after) {
			at = time.Date(a.Year(), a.Month(), a.Day()+1, t.Hour(), t.Minute(), 0, 0, time.Local)
		}
		return at, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("%q is not a time like 18:00 or \"2026-12-24 18:00\"", s)
}
