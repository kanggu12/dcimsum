package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Alert channels as files: a channel has more to set than a line of flags can hold, so "alerts show" writes all of it
// as JSON and "alerts save" takes it back. The address and the secret are never written, and a file without them
// leaves the stored ones as they are.

// channelStatus are the fields of a channel that say how it is doing, which nobody sets.
var channelStatus = []string{"id", "version", "created_at", "updated_at", "address_hint", "has_secret", "last_sent_at", "last_error", "last_detail", "failing_since", "waiting", "read_at", "read_error", "read_detail", "refused"}

// channelFile is what a file says a channel is.
func channelFile(name string, stdin io.Reader) (map[string]any, error) {
	text, err := fileText(name, stdin)
	if err != nil {
		return nil, err
	}
	var in map[string]any
	if err := json.Unmarshal([]byte(text), &in); err != nil {
		return nil, fmt.Errorf("%s: %w (dcimsum alerts show CHANNEL writes one)", name, err)
	}
	for _, k := range channelStatus {
		delete(in, k)
	}
	if s, _ := in["name"].(string); strings.TrimSpace(s) == "" {
		return nil, fmt.Errorf("%s: the channel has no name", name)
	}
	return in, nil
}

// alertsShow writes a channel as JSON, without how it is doing.
func alertsShow(names []string, stdout io.Writer) error {
	if len(names) != 1 {
		return errors.New("alerts show takes the name of one channel (dcimsum alerts list shows them)")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	id, err := c.alertChannelNamed(names[0])
	if err != nil {
		return err
	}
	var got map[string]any
	if _, err := c.do(http.MethodGet, "/alert-channels/"+strconv.FormatInt(id, 10), nil, &got); err != nil {
		return err
	}
	for _, k := range channelStatus {
		delete(got, k)
	}
	return printJSON(stdout, got)
}

// alertsPut adds the channel of a file, or changes the one that has its name; with try it sends a test message by it
// and stores nothing.
func alertsPut(fs *flag.FlagSet, try bool, args []string, stdin io.Reader, stdout io.Writer) error {
	address := fs.String("address-file", "", "a file with the webhook's address, in place of address in FILE")
	secret := fs.String("secret-file", "", "a file with the signing secret, the token, or the password for the mail server, in place of secret in FILE")
	var existing *bool
	if !try {
		existing = fs.Bool("existing", false, "with pagerduty, jira and servicenow: also for the issues that there are now")
	}
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one file with the channel, or - for standard input")
	}
	in, err := channelFile(names[0], stdin)
	if err != nil {
		return err
	}
	for field, file := range map[string]string{"address": *address, "secret": *secret} {
		if file == "" {
			continue
		}
		if in[field], err = fileText(file, stdin); err != nil {
			return err
		}
	}
	if existing != nil && *existing {
		in["existing"] = true
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	name, _ := in["name"].(string)
	list, _, err := listOf[alertChannel](c, "/alert-channels")
	if err != nil {
		return err
	}
	at := slices.IndexFunc(list, func(a alertChannel) bool { return strings.EqualFold(a.Name, strings.TrimSpace(name)) })
	if try {
		if at >= 0 {
			in["id"] = list[at].ID
		}
		var got struct {
			State, Error, Detail string
			Status               int64
			Key                  string `json:"ticket_key"`
			URL                  string `json:"ticket_url"`
		}
		if _, err := c.do(http.MethodPost, "/alert-channels/test", in, &got); err != nil {
			return err
		}
		if got.State != "sent" {
			status := &got.Status
			if got.Status == 0 {
				status = nil
			}
			return fmt.Errorf("the test did not arrive: %s", visible(why(status, got.Error, got.Detail)))
		}
		if got.Key != "" {
			fmt.Fprintf(stdout, "Opened the test ticket %s: %s\n", visible(got.Key), visible(got.URL))
			return nil
		}
		fmt.Fprintln(stdout, "The test arrived. Nothing is stored.")
		return nil
	}
	if at < 0 {
		if _, err := c.do(http.MethodPost, "/alert-channels", in, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Added %s.\n", visible(name))
		return nil
	}
	path := "/alert-channels/" + strconv.FormatInt(list[at].ID, 10)
	var cur struct {
		Version int64 `json:"version"`
	}
	if _, err := c.do(http.MethodGet, path, nil, &cur); err != nil {
		return err
	}
	if _, err := c.ask(http.MethodPut, path, cur.Version, in, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Changed %s.\n", visible(name))
	return nil
}

// alertsChoices says what the fields of a channel can be, as its service has them.
func alertsChoices(l *look, args []string, stdin io.Reader) error {
	secret := l.String("secret-file", "", "a file with the token or the password, in place of secret in FILE")
	find := l.String("find", "", "only the people and groups with this in their name")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one file with the channel as far as it is set, or - for standard input")
	}
	in, err := channelFile(names[0], stdin)
	if err != nil {
		return err
	}
	if *secret != "" {
		if in["secret"], err = fileText(*secret, stdin); err != nil {
			return err
		}
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	// One that is stored is asked with the secret that it has.
	list, _, err := listOf[alertChannel](c, "/alert-channels")
	if err != nil {
		return err
	}
	for _, a := range list {
		if name, _ := in["name"].(string); strings.EqualFold(a.Name, strings.TrimSpace(name)) {
			in["id"] = a.ID
		}
	}
	var raw json.RawMessage
	if _, err := c.do(http.MethodPost, "/alert-channels/choices?"+url.Values{"find": {*find}}.Encode(), in, &raw); err != nil {
		return err
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		return err
	}
	var wrong, detail string
	_, _ = json.Unmarshal(got["error"], &wrong), json.Unmarshal(got["detail"], &detail)
	if wrong != "" {
		return fmt.Errorf("the service did not say: %s", visible(why(nil, wrong, detail)))
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, f := range [][2]string{{"targets", "target"}, {"projects", "ticket.project"}, {"types", "ticket.type"}, {"priorities", "ticket.priority_critical"}, {"states", "ticket.over_state"},
		{"resolutions", "ticket.resolution"}, {"assignees", "ticket.assignee"}, {"groups", "ticket.group"}} {
		var list []struct{ Value, Label string }
		_ = json.Unmarshal(got[f[0]], &list)
		for _, v := range list {
			rows = append(rows, []string{f[1], v.Value, v.Label})
		}
	}
	return l.table([]string{"FIELD", "VALUE", "NAME"}, rows)
}

// alertsPreview says what a channel would have told of late, and how a message of it reads.
func alertsPreview(fs *flag.FlagSet, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	file := fs.String("file", "", "a channel that is not stored, as alerts save takes it, in place of CHANNEL")
	days := fs.Int("days", 7, "how many days back to look, from 1 to 90")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if (len(names) == 1) == (*file != "") || len(names) > 1 {
		return errors.New("alerts preview takes the name of one channel, or --file")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var in map[string]any
	if *file != "" {
		if in, err = channelFile(*file, stdin); err != nil {
			return err
		}
	} else {
		id, err := c.alertChannelNamed(names[0])
		if err != nil {
			return err
		}
		if _, err := c.do(http.MethodGet, "/alert-channels/"+strconv.FormatInt(id, 10), nil, &in); err != nil {
			return err
		}
		for _, k := range channelStatus {
			delete(in, k)
		}
		in["id"] = id
	}
	var raw json.RawMessage
	if _, err := c.do(http.MethodPost, "/alert-channels/preview?"+url.Values{"days": {strconv.Itoa(*days)}}.Encode(), in, &raw); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, raw)
	}
	var got struct {
		Total    int64 `json:"total"`
		Messages int64 `json:"messages"`
		Issues   []struct {
			issue
			ToldAt string `json:"told_at"`
		} `json:"issues"`
		Preview struct {
			Title string `json:"title"`
			Plain string `json:"plain"`
		} `json:"preview"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s\n\n%s\n", visible(got.Preview.Title), visibleLines(got.Preview.Plain))
	how := "it would have told of %d issues, by %d messages"
	switch kind, _ := in["kind"].(string); kind {
	case "jira", "servicenow":
		how = "it would have opened tickets for %d issues, %d in all"
	case "pagerduty":
		how = "it would have told of %d issues, by %d alerts"
	}
	fmt.Fprintf(stdout, "In the last %d days "+how+".\n", *days, got.Total, got.Messages)
	l := newLook("alerts preview", stdout, stderr)
	var rows [][]string
	for _, i := range got.Issues {
		rows = append(rows, []string{when(i.ToldAt), i.Level, i.of(), i.Code, i.what()})
	}
	if len(rows) == 0 {
		return nil
	}
	return l.table([]string{"TOLD", "LEVEL", "OF", "KIND", "WHAT"}, rows)
}

// visibleLines is visible for a text of several lines.
func visibleLines(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := range lines {
		lines[i] = visible(lines[i])
	}
	return strings.Join(lines, "\n")
}

// alertsAck says that all that an alert told of is known.
func alertsAck(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	note := fs.String("note", "", "what is being done about it")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("alerts ack takes the link of an alert, or the key in it")
	}
	key := names[0]
	if u, err := url.Parse(key); err == nil && u.Query().Get("told") != "" {
		key = u.Query().Get("told")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var got struct {
		Changed int64 `json:"changed"`
	}
	if _, err := c.do(http.MethodPost, "/issues/ack", map[string]any{"told": key, "acked": true, "note": *note}, &got); err != nil {
		return err
	}
	if got.Changed == 0 {
		fmt.Fprintln(stdout, "Nothing to acknowledge: what it told of is over, or known already.")
		return nil
	}
	fmt.Fprintf(stdout, "Acknowledged %d.\n", got.Changed)
	return nil
}

const limitsUsage = `Usage:
  dcimsum limits list [--device NAME] [--json]
                                        the limits past which a reading is an issue: those of all,
                                        which are the settings health.*, and those that rooms and
                                        devices have of their own
  dcimsum limits set (--device NAME | --room NAME) NAME=VALUE...
                                        give one a limit of its own, as memory_warning_percent=99;
                                        0 is no limit, and an empty value the usual one again
  dcimsum limits clear (--device NAME | --room NAME)
                                        take all of its limits away
`

// limitsCmd lists and changes the limits of rooms and devices.
func limitsCmd(args []string, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("limits", limitsUsage, args, stdout)
	if err != nil {
		return err
	}
	type limits struct {
		Scope  string             `json:"scope"`
		ID     int64              `json:"id"`
		Name   string             `json:"name"`
		Place  string             `json:"place"`
		Limits map[string]float64 `json:"limits"`
		By     string             `json:"updated_by"`
	}
	said := func(l map[string]float64) string {
		var out []string
		for _, k := range slices.Sorted(maps.Keys(l)) {
			out = append(out, k+"="+strconv.FormatFloat(l[k], 'f', -1, 64))
		}
		return strings.Join(out, " ")
	}
	switch what {
	case "list":
		l := newLook("limits list", stdout, stderr)
		device := l.String("device", "", "only those that hold for this device: its room's and its own")
		if err := parseOnlyFlags(l.FlagSet, rest); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		q := url.Values{}
		if *device != "" {
			id, err := findDevice(c, *device)
			if err != nil {
				return err
			}
			q.Set("device", strconv.FormatInt(id, 10))
		}
		list, raw, err := listOf[limits](c, "/limits?"+q.Encode())
		if err != nil {
			return err
		}
		if *l.asJSON {
			return l.json(raw)
		}
		var rows [][]string
		for _, v := range list {
			rows = append(rows, []string{v.Scope, v.Name, v.Place, said(v.Limits), v.By})
		}
		if err := l.table([]string{"FOR", "NAME", "PLACE", "LIMITS", "BY"}, rows); err != nil {
			return err
		}
		l.counted(len(list), "place", "places")
		return nil
	case "set", "clear":
		fs := flag.NewFlagSet("dcimsum limits "+what, flag.ContinueOnError)
		fs.SetOutput(stderr)
		device, room := fs.String("device", "", "the device"), fs.String("room", "", "the room, as ROOM or SITE/ROOM")
		pairs, err := parseFlags(fs, rest)
		if err != nil {
			return err
		}
		if (*device == "") == (*room == "") {
			return errors.New("say whose limits with one of --device and --room")
		}
		if (what == "set") != (len(pairs) > 0) {
			return errors.New("limits set takes limits as memory_warning_percent=99, and limits clear takes none")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		path, scope, name, id := "/limits/devices/", "device", *device, int64(0)
		if *room != "" {
			r, err := findRoom(c, *room)
			if err != nil {
				return err
			}
			path, scope, name, id = "/limits/rooms/", "room", *room, r.ID
		} else if id, err = findDevice(c, *device); err != nil {
			return err
		}
		next := map[string]float64{}
		if what == "set" {
			// Over what it has, which the server takes as a whole.
			list, _, err := listOf[limits](c, "/limits")
			if err != nil {
				return err
			}
			for _, v := range list {
				if v.Scope == scope && v.ID == id {
					next = v.Limits
				}
			}
			for _, p := range pairs {
				k, v, ok := strings.Cut(p, "=")
				if !ok {
					return fmt.Errorf("%q is not a limit as memory_warning_percent=99", p)
				}
				if v == "" {
					delete(next, k)
					continue
				}
				if next[k], err = strconv.ParseFloat(v, 64); err != nil {
					return fmt.Errorf("%q is not a number", v)
				}
			}
		}
		if _, err := c.do(http.MethodPut, path+strconv.FormatInt(id, 10), map[string]any{"limits": next}, nil); err != nil {
			return err
		}
		if len(next) == 0 {
			fmt.Fprintf(stdout, "%s has the usual limits.\n", visible(name))
			return nil
		}
		fmt.Fprintf(stdout, "%s: %s\n", visible(name), said(next))
		return nil
	}
	return fmt.Errorf("limits has no %q\n\n%s", what, strings.TrimRight(limitsUsage, "\n"))
}

// weekdays reads days of the week, as mon,thu, daily or weekdays.
func weekdays(s string) ([]int64, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "daily":
		return []int64{1, 2, 3, 4, 5, 6, 7}, nil
	case "weekdays":
		return []int64{1, 2, 3, 4, 5}, nil
	}
	names := []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}
	var out []int64
	for _, d := range strings.Split(s, ",") {
		at := slices.Index(names, strings.ToLower(strings.TrimSpace(d)))
		if at < 0 {
			return nil, fmt.Errorf("%q is not a day of the week: %s, or daily or weekdays", d, strings.Join(names, ", "))
		}
		out = append(out, int64(at+1))
	}
	return out, nil
}
