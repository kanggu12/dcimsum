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
	"time"

	"github.com/kanggu12/dcimsum/internal/shell"
)

// alertsUsage and quietUsage are the usage of commands that have commands of their own.
const alertsUsage = `Usage:
  dcimsum alerts list [--json]          the channels, and how their last message went
  dcimsum alerts test CHANNEL           send a test message now and say how it went
  dcimsum alerts show CHANNEL           all that is set of one, as JSON for alerts save; never its
                                        address or secret
  dcimsum alerts save FILE [--address-file FILE] [--secret-file FILE] [--existing]
                                        add the channel in FILE, or change the one of its name; -
                                        is standard input. One that opens tickets or alerts of its
                                        own for each issue begins with what comes after; --existing
                                        takes in those that there are
  dcimsum alerts try FILE [--address-file FILE] [--secret-file FILE]
                                        send a test message by it, or open a test ticket, and store
                                        nothing
  dcimsum alerts choices FILE [--secret-file FILE] [--find TEXT] [--json]
                                        what its fields can be, as its service says: the projects of
                                        a Jira, the groups of a ServiceNow, the chats of a bot
  dcimsum alerts preview (CHANNEL | --file FILE) [--days N] [--json]
                                        what it would have told in the last days, and how a message
                                        of it reads
  dcimsum alerts log [CHANNEL] [--state sent|waiting|failed] [--limit N] [--json]
                                        the messages that were sent and that are to be
  dcimsum alerts resend ID              send a message of the log once more
  dcimsum alerts ack LINK [--note TEXT]
                                        say that all that an alert told of is known, by the link in it
`

const quietUsage = `Usage:
  dcimsum quiet list [--past] [--json]  the times in which nothing is told of a device, a rack, a
                                        room or anything
  dcimsum quiet add (--device NAME | --rack NAME | --room NAME | --all) (--for 2h | --until TIME)
              [--from TIME] [--weekly DAYS] [--reason TEXT]
                                        add one; it starts now without --from. TIME is 18:00 or
                                        "2026-12-24 18:00", in this machine's time zone. --device
                                        and --rack can be given more than once, and together.
                                        --weekly mon,thu (or daily, weekdays) has it come again
                                        every week at that time
  dcimsum quiet end ID                  end one now, or drop one that has not started
  dcimsum quiet calendar [--new | --off] [--json]
                                        your address at which a calendar program reads these times
                                        and the work orders that have a time: whether you have one,
                                        --new to make one in place of the one before, --off to end it
`

// subcommand takes the word after a command that has commands of its own. With help asked for,
// or no word, the usage is the answer.
func subcommand(name, usage string, args []string, stdout io.Writer) (string, []string, error) {
	if len(args) == 0 {
		return "", nil, fmt.Errorf("%s needs to know what to do\n\n%s", name, strings.TrimRight(usage, "\n"))
	}
	switch args[0] {
	case "-h", "-help", "--help", "help":
		fmt.Fprint(stdout, shell.Help(stdout, usage))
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
	Server      string   `json:"server"`
	Target      string   `json:"target"`
	TargetName  string   `json:"target_name"`
	MailTo      []string `json:"mail_to"`
	LastSentAt  string   `json:"last_sent_at"`
	LastError   string   `json:"last_error"`
	LastDetail  string   `json:"last_detail"`
	Waiting     int64    `json:"waiting"`
	ReadError   string   `json:"read_error"`
	ReadDetail  string   `json:"read_detail"`
	// Refused are single tickets that take nothing more.
	Refused []struct {
		Key    string `json:"key"`
		Error  string `json:"error"`
		Status int64  `json:"status"`
		Detail string `json:"detail"`
	} `json:"refused"`
	// Ticket is what the tickets it opens are like.
	Ticket struct {
		Project string `json:"project"`
	} `json:"ticket"`
}

// to is where a channel goes, as far as that may be shown.
func (a alertChannel) to() string {
	switch {
	case a.Kind == "email":
		return strings.Join(a.MailTo, ", ")
	case a.AddressHint != "":
		return a.AddressHint
	}
	return strings.TrimSpace(a.Server + " " + or(a.TargetName, a.Target) + a.Ticket.Project)
}

// wrong is what does not work with it: its last message, or else the reading of its tickets, or single ones of them.
func (a alertChannel) wrong() string {
	if s := why(nil, a.LastError, a.LastDetail); s != "" {
		return s
	}
	if a.ReadError != "" {
		return "states of tickets: " + why(nil, a.ReadError, a.ReadDetail)
	}
	var tickets []string
	for i := range a.Refused {
		r := &a.Refused[i]
		tickets = append(tickets, r.Key+" takes nothing: "+why(&r.Status, r.Error, r.Detail))
	}
	return strings.Join(tickets, "; ")
}

// alertSend is the part of a message of the log the command line shows.
type alertSend struct {
	ID        int64  `json:"id"`
	Channel   string `json:"channel_name"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	State     string `json:"state"`
	Attempts  int64  `json:"attempts"`
	NextAt    string `json:"next_at"`
	Status    *int64 `json:"status"`
	Error     string `json:"error"`
	Detail    string `json:"detail"`
	CreatedAt string `json:"created_at"`
	// Ticket is the one it opened or added to.
	Ticket *ticket `json:"ticket"`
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

// alertsCmd lists the alert channels and their log, and sends tests.
func alertsCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("alerts", alertsUsage, args, stdout)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("dcimsum alerts "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list":
		l := newLook("alerts list", stdout, stderr)
		if err := parseOnlyFlags(l.FlagSet, rest); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		list, raw, err := listOf[alertChannel](c, "/alert-channels")
		if err != nil {
			return err
		}
		if *l.asJSON {
			return l.json(raw)
		}
		var rows [][]string
		for _, a := range list {
			on := "yes"
			if !a.Enabled {
				on = "no"
			}
			rows = append(rows, []string{a.Name, a.Kind, on, a.Level, a.to(), when(a.LastSentAt), strconv.FormatInt(a.Waiting, 10), a.wrong()})
		}
		if err := l.table([]string{"CHANNEL", "KIND", "ON", "FROM", "TO", "LAST SENT", "WAITING", "WRONG"}, rows); err != nil {
			return err
		}
		l.counted(len(list), "channel", "channels")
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
	case "show":
		names, err := parseFlags(fs, rest)
		if err != nil {
			return err
		}
		return alertsShow(names, stdout)
	case "save", "try":
		return alertsPut(fs, what == "try", rest, stdin, stdout)
	case "choices":
		return alertsChoices(newLook("alerts choices", stdout, stderr), rest, stdin)
	case "preview":
		return alertsPreview(fs, rest, stdin, stdout, stderr)
	case "ack":
		return alertsAck(fs, rest, stdout)
	case "log":
		return alertsLog(newLook("alerts log", stdout, stderr), rest)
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
func alertsLog(l *look, args []string) error {
	state := l.String("state", "", "only messages in this state: sent, waiting or failed")
	limit := l.Int("limit", 50, "how many, from 1 to 1000")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) > 1 {
		return errors.New("alerts log takes the name of one channel, or none for all")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"limit": {strconv.Itoa(*limit)}}
	if *state != "" {
		q.Set("state", *state)
	}
	if len(names) == 1 {
		id, err := c.alertChannelNamed(names[0])
		if err != nil {
			return err
		}
		q.Set("channel", strconv.FormatInt(id, 10))
	}
	list, raw, err := listOf[alertSend](c, "/alert-sends?"+q.Encode())
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, m := range list {
		reason := ""
		if m.Error != "" || m.Detail != "" {
			reason = why(m.Status, m.Error, m.Detail)
		}
		key := ""
		if m.Ticket != nil {
			key = m.Ticket.Key
		}
		rows = append(rows, []string{strconv.FormatInt(m.ID, 10), when(m.CreatedAt), m.Channel, m.Title, key, m.State, strconv.FormatInt(m.Attempts, 10), when(m.NextAt), reason})
	}
	if err := l.table([]string{"ID", "MADE", "CHANNEL", "MESSAGE", "TICKET", "STATE", "TRIES", "NEXT TRY", "WHY"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "message", "messages")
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

// alertChannelNamed is the id of the channel with a name, told apart as the server does: in any
// case.
func (c *apiClient) alertChannelNamed(name string) (int64, error) {
	list, _, err := listOf[alertChannel](c, "/alert-channels")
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
	// WorkOrders are those still to be done in it.
	WorkOrders []struct {
		Title string `json:"title"`
	} `json:"work_orders"`
	// Weekdays are the days it comes again on every week.
	Weekdays []int64 `json:"weekdays"`
}

// weekly says on what days it comes again, as "mon thu".
func (q quietTime) weekly() string {
	var out []string
	for _, d := range q.Weekdays {
		out = append(out, []string{"", "mon", "tue", "wed", "thu", "fri", "sat", "sun"}[min(max(d, 0), 7)])
	}
	return strings.Join(out, " ")
}

// covers names what a quiet time is for.
func (q quietTime) covers() string {
	switch q.Scope {
	case "all":
		return "everything"
	case "many":
		return q.Name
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
		l := newLook("quiet list", stdout, stderr)
		past := l.Bool("past", false, "also those that are over")
		if err := parseOnlyFlags(l.FlagSet, rest); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		list, raw, err := listOf[quietTime](c, "/quiet-times?limit=1000&past="+strconv.FormatBool(*past))
		if err != nil {
			return err
		}
		if *l.asJSON {
			return l.json(raw)
		}
		var rows [][]string
		for _, q := range list {
			rows = append(rows, []string{strconv.FormatInt(q.ID, 10), q.State, q.covers(), when(q.StartsAt), when(q.EndsAt), q.weekly(), q.Reason, q.By})
		}
		if err := l.table([]string{"ID", "STATE", "FOR", "FROM", "UNTIL", "EVERY", "REASON", "BY"}, rows); err != nil {
			return err
		}
		l.counted(len(list), "quiet time", "quiet times")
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
	case "calendar":
		return quietCalendar(rest, stdout, stderr)
	}
	return fmt.Errorf("quiet has no %q\n\n%s", what, strings.TrimRight(quietUsage, "\n"))
}

// quietCalendar tells of the user's calendar address, makes one or ends it.
func quietCalendar(args []string, stdout, stderr io.Writer) error {
	l := newLook("quiet calendar", stdout, stderr)
	fresh := l.Bool("new", false, "make an address, in place of the one before")
	off := l.Bool("off", false, "end the address")
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	if *fresh && *off {
		return errors.New("--new and --off are one or the other")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var v struct {
		CreatedAt *string `json:"created_at"`
		UsedAt    *string `json:"used_at"`
		URL       string  `json:"url,omitempty"`
	}
	// What there was before says whether an address stops working with this.
	if _, err := c.do(http.MethodGet, "/calendar", nil, &v); err != nil {
		return err
	}
	had := v.CreatedAt != nil
	switch {
	case *fresh:
		if _, err := c.do(http.MethodPost, "/calendar", map[string]any{}, &v); err != nil {
			return err
		}
	case *off:
		if !had {
			return errors.New("you have no calendar address")
		}
		if _, err := c.do(http.MethodDelete, "/calendar", nil, nil); err != nil {
			return err
		}
		v.CreatedAt, v.UsedAt = nil, nil
	}
	if *l.asJSON {
		return l.json(v)
	}
	switch {
	case *fresh:
		// The address alone goes to standard output, so that a script can take it.
		fmt.Fprintln(stdout, visible(v.URL))
		fmt.Fprintln(stderr, "This is the address for your calendar program to subscribe to. It is not shown again.")
		if had {
			fmt.Fprintln(stderr, "The address before it has stopped working.")
		}
	case *off:
		fmt.Fprintln(stdout, "Your calendar address has stopped working.")
	case !had:
		fmt.Fprintln(stdout, "You have no calendar address. This makes one: "+shell.Tint(stdout, "dcimsum quiet calendar --new"))
	case v.UsedAt == nil:
		fmt.Fprintf(stdout, "You have a calendar address since %s; no program has read it yet.\n", when(*v.CreatedAt))
	default:
		fmt.Fprintf(stdout, "You have a calendar address since %s; a program last read it at %s.\n", when(*v.CreatedAt), when(*v.UsedAt))
	}
	return nil
}

// quietAdd adds a quiet time.
func quietAdd(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	var devices, racks mapFlags
	fs.Var(&devices, "device", "a device it is for; more than once for several")
	fs.Var(&racks, "rack", "a rack it is for; more than once for several, and with --room when two rooms have a rack of this name")
	room := fs.String("room", "", "the room it is for, as ROOM or SITE/ROOM")
	all := fs.Bool("all", false, "for everything")
	span := fs.String("for", "", "how long, like 30m, 2h or 1d")
	until := fs.String("until", "", "when it ends, like 18:00 or \"2026-12-24 18:00\"")
	from := fs.String("from", "", "when it starts; now when left out")
	weekly := fs.String("weekly", "", "the days it comes again on every week, as mon,thu, or daily or weekdays")
	reason := fs.String("reason", "", "what is being done, for the others")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	// --room beside --rack says which rack.
	scopes := 0
	for _, on := range []bool{len(devices)+len(racks) > 0, *room != "" && len(racks) == 0, *all} {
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
	if *weekly != "" {
		days, err := weekdays(*weekly)
		if err != nil {
			return fmt.Errorf("--weekly: %w", err)
		}
		body["weekdays"] = days
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var deviceIDs, rackIDs []int64
	for _, n := range devices {
		id, err := findDevice(c, n)
		if err != nil {
			return err
		}
		deviceIDs = append(deviceIDs, id)
	}
	for _, n := range racks {
		r, err := c.rackNamed(n, *room)
		if err != nil {
			return err
		}
		rackIDs = append(rackIDs, r.ID)
	}
	switch {
	case len(deviceIDs)+len(rackIDs) > 0:
		// One in a list is that one, as the server has it.
		body["device_ids"], body["rack_ids"] = append([]int64{}, deviceIDs...), append([]int64{}, rackIDs...)
	case *room != "":
		r, err := findRoom(c, *room)
		if err != nil {
			return err
		}
		body["room_id"] = r.ID
	}
	var got quietTime
	if _, err := c.do(http.MethodPost, "/quiet-times", body, &got); err != nil {
		return err
	}
	again := ""
	if w := got.weekly(); w != "" {
		again = ", and every week on " + w
	}
	fmt.Fprintf(stdout, "No alerts for %s from %s to %s%s (%d).\n", visible(got.covers()), when(got.StartsAt), when(got.EndsAt), again, got.ID)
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
		// Those planned in it stay planned, at the time it was to be.
		for _, w := range q.WorkOrders {
			fmt.Fprintf(stdout, "The work order %q keeps its time, %s - %s.\n", visible(w.Title), when(q.StartsAt), when(q.EndsAt))
		}
		return nil
	}
	fmt.Fprintf(stdout, "The quiet time for %s has ended; what is still wrong is told now.\n", visible(q.covers()))
	return nil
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
