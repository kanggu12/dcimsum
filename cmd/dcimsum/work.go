package main

// Work orders: work to be done at the racks, in steps. A step that changes the records makes its
// change when it is marked done, as on the page.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/prose"
)

const workUsage = `Usage:
  dcimsum work list [--open] [--mine] [--state STATE] [--rack NAME] [--json]
                                        work orders: those to be done first, the soonest first
  dcimsum work show ID [--json]         one with its steps, and what changed in the records since
                                        each was planned
  dcimsum work add TITLE [--kind move|install|remove|other] [--state STATE] [--assignee USER]
              [--at TIME [--until TIME] | --window ID] [--ticket KEY|ADDRESS] [--notes TEXT]
                                        add one; TIME is 18:00 or "2026-12-24 18:00", in this
                                        machine's time zone, and --window a maintenance window's id
                                        (dcimsum quiet list). A ticket in the Jira or the ServiceNow
                                        of an alert channel shows its state
  dcimsum work set ID [the flags of add, and --title TEXT]
                                        change one; --state done or called_off ends it
  dcimsum work ticket ID [CHANNEL]      open a ticket for one, in the Jira or the ServiceNow of an
                                        alert channel; without CHANNEL of the only one there is
  dcimsum work delete ID                delete one with its steps; what its steps did stays done
  dcimsum work step ID move DEVICE RACK UNIT [--cables] [--rear] [--text TEXT]
  dcimsum work step ID install NAME RACK UNIT [--count N] [--height N] [--kind KIND]
              [--model TEXT] [--serial TEXT] [--status STATUS] [--rear] [--text TEXT]
  dcimsum work step ID remove DEVICE [--delete] [--text TEXT]
  dcimsum work step ID connect DEVICE PORT [DEVICE PORT] [--cable-kind KIND] [--label TEXT]
              [--length METERS] [--text TEXT]
  dcimsum work step ID disconnect DEVICE PORT [--text TEXT]
  dcimsum work step ID note TEXT
                                        plan a step at the end; RACK takes --room when two rooms
                                        have a rack of that name. A device taken out stays on
                                        record, offline and in no rack, without its cables;
                                        --delete deletes its record too. --count plans that many
                                        install steps: the names count on from the first, each over
                                        the one before it. A cable may go to a device that an
                                        install step of the same work order puts in, by its name.
                                        --cables also plans what the cables of a device that moves
                                        to another rack need (dcimsum work cables)
  dcimsum work cables ID N              plan the steps around step N, a move to another rack: each
                                        cable of its device is disconnected before it and connected
                                        again after it, a power cable to a free outlet of a PDU of
                                        the new rack, or with its far end open where there is none
  dcimsum work done ID N [--anyway]     mark step N done, which makes its change in the records;
                                        --anyway when they changed since it was planned
  dcimsum work undo ID N                take back step N, which is done: a note is marked not done,
                                        a move puts its device back where it stood and a connect
                                        deletes the cable it made, while the records are as the
                                        step left them; other steps are changed back by hand
  dcimsum work text ID N TEXT           change the words of step N, which is not done, and nothing else
                                        of it: a box of a checklist is ticked with "- [x]"
  dcimsum work drop ID N                delete step N, which is not done

STATE is draft, planned, under_way, done or called_off.
`

// workOrder is a work order as the command line uses it.
type workOrder struct {
	ID          int64      `json:"id"`
	Version     int64      `json:"version"`
	Title       string     `json:"title"`
	Kind        string     `json:"kind"`
	State       string     `json:"state"`
	AssigneeID  *int64     `json:"assignee_id"`
	QuietTimeID *int64     `json:"quiet_time_id"`
	StartsAt    *string    `json:"starts_at"`
	EndsAt      *string    `json:"ends_at"`
	TicketURL   string     `json:"ticket_url"`
	Ticket      *ticket    `json:"ticket"`
	Notes       string     `json:"notes"`
	Assignee    string     `json:"assignee"`
	From        *string    `json:"from"`
	To          *string    `json:"to"`
	StepCount   int64      `json:"step_count"`
	StepsDone   int64      `json:"steps_done"`
	Racks       []rackRef  `json:"racks"`
	Steps       []workStep `json:"steps"`
}

// ticket is the ticket of a work order: its key and its state before its address, when they are known.
func (w workOrder) ticket() string {
	if w.Ticket == nil {
		return w.TicketURL
	}
	return w.Ticket.says() + " " + w.TicketURL
}

// workTicket opens a ticket for a work order.
func workTicket(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum work ticket", flag.ContinueOnError)
	fs.SetOutput(stderr)
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) == 0 || len(names) > 2 {
		return errors.New("work ticket takes the id of a work order and the name of an alert channel")
	}
	id, err := oneID(names[:1], "work ticket", "dcimsum work list")
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, _, err := listOf[alertChannel](c, "/alert-channels")
	if err != nil {
		return err
	}
	var in []alertChannel
	for _, a := range list {
		if (a.Kind == "jira" || a.Kind == "servicenow") && a.Enabled && (len(names) == 1 || strings.EqualFold(a.Name, strings.TrimSpace(names[1]))) {
			in = append(in, a)
		}
	}
	switch {
	case len(in) == 0 && len(names) == 2:
		return fmt.Errorf("there is no alert channel %q that opens tickets", names[1])
	case len(in) == 0:
		return errors.New("no alert channel opens tickets")
	case len(in) > 1:
		var all []string
		for _, a := range in {
			all = append(all, a.Name)
		}
		return fmt.Errorf("say in which: %s", strings.Join(all, ", "))
	}
	var w workOrder
	if _, err := c.do(http.MethodPost, "/work-orders/"+id+"/ticket", map[string]any{"channel_id": in[0].ID}, &w); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Opened %s for work order %d: %s\n", visible(w.Ticket.Key), w.ID, visible(w.TicketURL))
	return nil
}

// rackRef is a rack by its id and name.
type rackRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// workStep is a step of a work order.
type workStep struct {
	ID      int64   `json:"id"`
	Version int64   `json:"version"`
	Seq     int64   `json:"seq"`
	Kind    string  `json:"kind"`
	Text    string  `json:"text"`
	Subject string  `json:"subject"`
	DoneAt  *string `json:"done_at"`
	DoneBy  string  `json:"done_by"`
	From    *struct {
		RackName  string `json:"rack_name"`
		PositionU *int64 `json:"position_u"`
	} `json:"from"`
	To *struct {
		RackName  string `json:"rack_name"`
		PositionU *int64 `json:"position_u"`
	} `json:"to"`
	DeleteRecord bool `json:"delete_record"`
	Cables       int  `json:"cables"`
	// Plugged are the cables of a device that a move takes to another rack, and WaitsFor the steps
	// that put in what a connect goes to.
	Plugged []struct {
		Port string `json:"port"`
		To   string `json:"to"`
	} `json:"plugged"`
	WaitsFor []struct {
		Seq  int64  `json:"seq"`
		Name string `json:"name"`
	} `json:"waits_for"`
	Changes []struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	} `json:"changes"`
}

// at is a place in words: R03 U12, or the rack alone.
func at(rack string, unit *int64) string {
	if unit == nil {
		return rack
	}
	return fmt.Sprintf("%s U%d", rack, *unit)
}

// what is a step in a few words.
func (s workStep) what() string {
	switch s.Kind {
	case "move":
		if s.To != nil {
			return "move " + s.Subject + " to " + at(s.To.RackName, s.To.PositionU)
		}
	case "install":
		if s.To != nil {
			return "put in " + s.Subject + " at " + at(s.To.RackName, s.To.PositionU)
		}
	case "remove":
		if s.DeleteRecord {
			return "take out " + s.Subject + " and delete its record"
		}
		if s.Cables > 0 {
			return fmt.Sprintf("take out %s with its %d cables", s.Subject, s.Cables)
		}
		return "take out " + s.Subject
	case "connect", "disconnect":
		return s.Kind + " " + s.Subject
	case "note":
		return inWords(s.Text)
	}
	return s.Kind + " " + s.Subject
}

// workTime is when a work order is done, in words.
func workTime(w workOrder) string {
	if w.From == nil {
		return ""
	}
	if w.To == nil {
		return when(*w.From)
	}
	return when(*w.From) + " - " + when(*w.To)
}

// workCmd lists, adds, changes and works through work orders.
func workCmd(args []string, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("work", workUsage, args, stdout)
	if err != nil {
		return err
	}
	l := newLook("work "+what, stdout, stderr)
	switch what {
	case "list":
		open := l.Bool("open", false, "only those still to be done")
		mine := l.Bool("mine", false, "only those you do")
		state := l.String("state", "", "only those in this state")
		rack := l.String("rack", "", "only those with a step at this rack")
		room := l.String("room", "", "the room of --rack, when two rooms have a rack of that name")
		if err := parseOnlyFlags(l.FlagSet, rest); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		q := url.Values{}
		if *open {
			q.Set("open", "true")
		}
		if *mine {
			q.Set("mine", "true")
		}
		if *state != "" {
			q.Set("state", *state)
		}
		if *rack != "" {
			r, err := c.rackNamed(*rack, *room)
			if err != nil {
				return err
			}
			q.Set("rack", strconv.FormatInt(r.ID, 10))
		}
		list, raw, err := everyOf[workOrder](c, "/work-orders", q, 1000)
		if err != nil {
			return err
		}
		if *l.asJSON {
			return l.json(raw)
		}
		var rows [][]string
		for _, w := range list {
			var racks []string
			for _, r := range w.Racks {
				racks = append(racks, r.Name)
			}
			key := ""
			if w.Ticket != nil {
				key = w.Ticket.says()
			}
			rows = append(rows, []string{strconv.FormatInt(w.ID, 10), w.State, w.Title, workTime(w), w.Assignee,
				fmt.Sprintf("%d/%d", w.StepsDone, w.StepCount), strings.Join(racks, ", "), key})
		}
		if err := l.table([]string{"ID", "STATE", "TITLE", "WHEN", "ASSIGNEE", "DONE", "RACKS", "TICKET"}, rows); err != nil {
			return err
		}
		l.counted(len(list), "work order", "work orders")
		return nil
	case "ticket":
		return workTicket(rest, stdout, stderr)
	case "show":
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		id, err := oneID(words, "work show", "dcimsum work list")
		if err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var raw json.RawMessage
		if _, err := c.do(http.MethodGet, "/work-orders/"+id, nil, &raw); err != nil {
			return err
		}
		if *l.asJSON {
			return l.json(raw)
		}
		var w workOrder
		if err := json.Unmarshal(raw, &w); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s (%s, %s)\n", visible(w.Title), strings.ReplaceAll(w.State, "_", " "), w.Kind)
		for _, line := range [][2]string{{"When", workTime(w)}, {"Assignee", w.Assignee}, {"Ticket", w.ticket()}, {"Notes", prose.Text(w.Notes)}} {
			if line[1] != "" {
				// Notes have lines of their own, each set under the first.
				fmt.Fprintf(stdout, "%-9s %s\n", line[0]+":", strings.ReplaceAll(visibleLines(line[1]), "\n", "\n"+strings.Repeat(" ", 10)))
			}
		}
		var rows [][]string
		for _, s := range w.Steps {
			state := ""
			if s.DoneAt != nil {
				state = "done " + when(*s.DoneAt) + " by " + s.DoneBy
			}
			var changed []string
			for _, ch := range s.Changes {
				changed = append(changed, ch.Detail)
			}
			for _, w := range s.WaitsFor {
				state = fmt.Sprintf("after step %d", w.Seq)
			}
			rows = append(rows, []string{strconv.FormatInt(s.Seq, 10), s.what(), state, strings.Join(changed, " ")})
		}
		fmt.Fprintln(stdout)
		if err := l.table([]string{"N", "STEP", "DONE", "CHANGED SINCE PLANNED"}, rows); err != nil {
			return err
		}
		// What a move leaves plugged in where the device was.
		for _, s := range w.Steps {
			for _, p := range s.Plugged {
				to := p.To
				if to == "" {
					to = "a device not on record"
				}
				fmt.Fprintf(stdout, "Step %d: %s %s goes to %s\n", s.Seq, visible(s.Subject), visible(p.Port), visible(to))
			}
		}
		return nil
	case "add", "set":
		return workWrite(l, what, rest)
	case "delete":
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		id, err := oneID(words, "work delete", "dcimsum work list")
		if err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var w workOrder
		if _, err := c.do(http.MethodGet, "/work-orders/"+id, nil, &w); err != nil {
			return err
		}
		if _, err := c.ask(http.MethodDelete, "/work-orders/"+id, w.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted %s\n", visible(w.Title))
		return nil
	case "step":
		return workStepAdd(l, rest)
	case "done", "undo", "drop", "cables", "text":
		anyway := l.Bool("anyway", false, "do it although the records changed since it was planned")
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		if what == "text" && len(words) != 3 {
			return errors.New(`work text takes a work order's id, the number of its step and the words, as in: dcimsum work text 12 3 "- [x] Label both ends"`)
		}
		if what != "text" && len(words) != 2 {
			return fmt.Errorf("work %s takes a work order's id and the number of its step, as in: dcimsum work %s 12 3", what, what)
		}
		n, err := strconv.Atoi(words[1])
		if err != nil || n < 1 {
			return fmt.Errorf("%q is not the number of a step", words[1])
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var w workOrder
		if _, err := c.do(http.MethodGet, "/work-orders/"+url.PathEscape(words[0]), nil, &w); err != nil {
			return err
		}
		if n > len(w.Steps) {
			return fmt.Errorf("%s has %d steps", visible(w.Title), len(w.Steps))
		}
		s := w.Steps[n-1]
		path := fmt.Sprintf("/work-orders/%d/steps/%d", w.ID, s.ID)
		switch what {
		case "drop":
			if _, err := c.ask(http.MethodDelete, path, s.Version, nil, nil); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Deleted step %d: %s\n", n, visible(s.what()))
			return nil
		case "text":
			if _, err := c.ask(http.MethodPut, path+"/text", s.Version, map[string]any{"text": words[2]}, nil); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Changed step %d\n", n)
			return nil
		case "cables":
			var got workOrder
			if _, err := c.do(http.MethodPost, path+"/cables", nil, &got); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Planned %d steps for the cables of %s\n", len(got.Steps)-len(w.Steps), visible(s.Subject))
			return nil
		case "undo":
			// Told plainly, where the server would only say the step is not done.
			if s.DoneAt == nil {
				return fmt.Errorf("step %d is not done", n)
			}
			if _, err := c.ask(http.MethodPost, path+"/undo", s.Version, nil, nil); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Took back step %d: %s\n", n, visible(s.what()))
			return nil
		}
		// Told plainly, where the server would only say the step changed since it was read.
		if s.DoneAt != nil {
			return fmt.Errorf("step %d was done %s by %s", n, when(*s.DoneAt), s.DoneBy)
		}
		var body any
		if *anyway {
			body = map[string]any{"anyway": true}
		}
		if _, err := c.ask(http.MethodPost, path+"/done", s.Version, body, nil); err != nil {
			var p *apiError
			if errors.As(err, &p) && p.Code == "records_changed" {
				return fmt.Errorf("%w\nLook at the records, then mark it done with --anyway", err)
			}
			return err
		}
		fmt.Fprintf(stdout, "Done, step %d: %s\n", n, visible(s.what()))
		return nil
	}
	return fmt.Errorf("work has no %q\n\n%s", what, strings.TrimRight(workUsage, "\n"))
}

// workWrite adds a work order, or changes one with what the flags say.
func workWrite(l *look, what string, args []string) error {
	title := l.String("title", "", "its title")
	kind := l.String("kind", "", "move, install, remove or other")
	state := l.String("state", "", "draft, planned, under_way, done or called_off")
	assignee := l.String("assignee", "", "the user who does it; \"\" for nobody")
	from := l.String("at", "", "when it is done, like 18:00 or \"2026-12-24 18:00\"; \"\" for no time")
	until := l.String("until", "", "until when")
	window := l.String("window", "", "the id of the maintenance window it is done in; \"\" for none")
	ticket := l.String("ticket", "", "the address of its ticket, or the key of one in the Jira or the ServiceNow of an alert channel")
	notes := l.String("notes", "", "notes")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	given := map[string]bool{}
	l.Visit(func(f *flag.Flag) { given[f.Name] = true })
	c, err := loadClient()
	if err != nil {
		return err
	}
	var w workOrder
	path := "/work-orders"
	switch what {
	case "add":
		if len(words) != 1 {
			return errors.New(`work add takes a title, as in: dcimsum work add "Move cn01 to A07"`)
		}
		w = workOrder{Title: words[0], Kind: "other", State: "draft"}
	default:
		id, err := oneID(words, "work set", "dcimsum work list")
		if err != nil {
			return err
		}
		path += "/" + id
		if _, err := c.do(http.MethodGet, path, nil, &w); err != nil {
			return err
		}
		if len(given) == 0 {
			return errors.New("work set takes what to change, such as --state planned")
		}
	}
	if given["title"] {
		w.Title = *title
	}
	if given["kind"] {
		w.Kind = *kind
	}
	if given["state"] {
		w.State = *state
	}
	if given["ticket"] {
		w.TicketURL = *ticket
	}
	if given["notes"] {
		w.Notes = *notes
	}
	if given["assignee"] {
		w.AssigneeID = nil
		if *assignee != "" {
			id, err := c.workPerson(*assignee)
			if err != nil {
				return err
			}
			w.AssigneeID = &id
		}
	}
	if given["window"] {
		w.QuietTimeID, w.StartsAt, w.EndsAt = nil, nil, nil
		if *window != "" {
			n, err := strconv.ParseInt(*window, 10, 64)
			if err != nil {
				return fmt.Errorf("--window takes the id of a maintenance window (dcimsum quiet list), not %q", *window)
			}
			w.QuietTimeID = &n
		}
	}
	if given["at"] || given["until"] {
		w.QuietTimeID = nil
		if given["at"] {
			w.StartsAt, w.EndsAt = nil, nil
			if *from != "" {
				t, err := moment(*from, time.Now())
				if err != nil {
					return fmt.Errorf("--at: %w", err)
				}
				s := t.UTC().Format(time.RFC3339)
				w.StartsAt = &s
			}
		}
		if given["until"] {
			w.EndsAt = nil
			if *until != "" {
				start := time.Now()
				if w.StartsAt != nil {
					start, _ = time.Parse(time.RFC3339, *w.StartsAt)
				}
				t, err := moment(*until, start)
				if err != nil {
					return fmt.Errorf("--until: %w", err)
				}
				s := t.UTC().Format(time.RFC3339)
				w.EndsAt = &s
			}
		}
	}
	body := map[string]any{"title": w.Title, "kind": w.Kind, "state": w.State, "assignee_id": w.AssigneeID, "quiet_time_id": w.QuietTimeID,
		"starts_at": w.StartsAt, "ends_at": w.EndsAt, "ticket_url": w.TicketURL, "notes": w.Notes}
	var got json.RawMessage
	method := http.MethodPost
	if what == "set" {
		method = http.MethodPut
	}
	if _, err := c.ask(method, path, w.Version, body, &got); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(got)
	}
	if err := json.Unmarshal(got, &w); err != nil {
		return err
	}
	word := "Added"
	if what == "set" {
		word = "Changed"
	}
	fmt.Fprintf(l.stdout, "%s work order %d: %s (%s)\n", word, w.ID, visible(w.Title), strings.ReplaceAll(w.State, "_", " "))
	return nil
}

// workPerson is the id of a user a work order can be given to, by username or display name.
func (c *apiClient) workPerson(name string) (int64, error) {
	var page struct {
		Items []struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
			Name     string `json:"name"`
		} `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/work-orders/people", nil, &page); err != nil {
		return 0, err
	}
	name = strings.TrimSpace(name)
	for _, p := range page.Items {
		if strings.EqualFold(p.Username, name) || strings.EqualFold(p.Name, name) {
			return p.ID, nil
		}
	}
	return 0, fmt.Errorf("there is no operator or admin %q to give it to", name)
}

// workStepAdd plans a step at the end of a work order.
func workStepAdd(l *look, args []string) error {
	text := l.String("text", "", "what goes with the step, in words")
	room := l.String("room", "", "the room of RACK, when two rooms have a rack of that name")
	rear := l.Bool("rear", false, "mounted from the rear")
	height := l.Int("height", 1, "install: how many units the new device takes")
	kind := l.String("kind", "server", "install: the new device's kind")
	model := l.String("model", "", "install: the new device's model")
	serial := l.String("serial", "", "install: the new device's serial number")
	status := l.String("status", "active", "install: the new device's status")
	del := l.Bool("delete", false, "remove: delete the device's record too")
	count := l.Int("count", 1, "install: how many devices, their names counting on from the first")
	cables := l.Bool("cables", false, "move: plan the steps for the cables of the device too")
	cableKind := l.String("cable-kind", "", "connect: the kind of cable; left out, power when an end is in an outlet of a PDU or a UPS, and copper for others")
	label := l.String("label", "", "connect: the label of the cable")
	length := l.Float64("length", 0, "connect: how long the cable is, in meters")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(words) < 2 {
		return fmt.Errorf("work step takes a work order's id and what the step is\n\n%s", strings.TrimRight(workUsage, "\n"))
	}
	id, step, words := words[0], words[1], words[2:]
	need := map[string][]int{"move": {3}, "install": {3}, "remove": {1}, "connect": {2, 4}, "disconnect": {2}, "note": {1}}
	counts, ok := need[step]
	if !ok {
		return fmt.Errorf("a step is move, install, remove, connect, disconnect or note, not %q", step)
	}
	if !intIn(len(words), counts) {
		return fmt.Errorf("work step %s takes %s", step, map[string]string{
			"move": "DEVICE RACK UNIT", "install": "NAME RACK UNIT", "remove": "DEVICE", "connect": "DEVICE PORT [DEVICE PORT]", "disconnect": "DEVICE PORT", "note": "TEXT"}[step])
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	face := "front"
	if *rear {
		face = "rear"
	}
	body := map[string]any{"kind": step, "text": *text}
	place := func(rack, unit string) (int64, int64, error) {
		r, err := c.rackNamed(rack, *room)
		if err != nil {
			return 0, 0, err
		}
		u, err := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(unit), "U"), 10, 64)
		if err != nil || u < 1 {
			return 0, 0, fmt.Errorf("%q is not a unit", unit)
		}
		return r.ID, u, nil
	}
	switch step {
	case "note":
		body["text"] = words[0]
	case "move", "remove":
		d, err := findDevice(c, words[0])
		if err != nil {
			return err
		}
		body["device_id"] = d
		if step == "remove" {
			body["delete_record"] = *del
			break
		}
		r, u, err := place(words[1], words[2])
		if err != nil {
			return err
		}
		body["rack_id"], body["position_u"], body["face"] = r, u, face
	case "install":
		if *count < 1 || *count > 500 {
			return errors.New("--count is from 1 to 500")
		}
		if *count > 1 && *serial != "" {
			return errors.New("--serial is of one device: leave it out with --count")
		}
		r, u, err := place(words[1], words[2])
		if err != nil {
			return err
		}
		device := func(name string, unit int64) map[string]any {
			return map[string]any{"name": name, "kind": *kind, "status": *status, "rack_id": r, "position_u": unit, "height_u": *height,
				"face": face, "recorded_model": *model, "recorded_serial": *serial}
		}
		if *count > 1 {
			steps := make([]map[string]any, *count)
			for i, name := range namesFrom(strings.TrimSpace(words[0]), *count) {
				steps[i] = map[string]any{"kind": step, "text": *text, "device": device(name, u+int64(i*max(1, *height)))}
			}
			var got struct {
				Items []workStep `json:"items"`
			}
			if _, err := c.do(http.MethodPost, "/work-orders/"+url.PathEscape(id)+"/steps/batch", map[string]any{"steps": steps}, &got); err != nil {
				return err
			}
			first, last := got.Items[0], got.Items[len(got.Items)-1]
			fmt.Fprintf(l.stdout, "Planned steps %d to %d: %s; ...; %s\n", first.Seq, last.Seq, visible(first.what()), visible(last.what()))
			return nil
		}
		body["device"] = device(words[0], u)
	case "connect":
		cable := map[string]any{"label": *label}
		if *cableKind != "" {
			cable["kind"] = *cableKind
		}
		if *length > 0 {
			cable["length_m"] = *length
		}
		for i, side := range []string{"a", "b"}[:len(words)/2] {
			end, err := c.endOf(id, words[2*i], words[2*i+1])
			if err != nil {
				return err
			}
			cable[side] = end
		}
		body["cable"] = cable
	case "disconnect":
		d, err := findDevice(c, words[0])
		if err != nil {
			return err
		}
		cable, err := c.cableAt(d, words[1])
		if err != nil {
			return err
		}
		body["cable_id"] = cable
	}
	var got workStep
	path := "/work-orders/" + url.PathEscape(id) + "/steps"
	if step == "move" && *cables {
		path += "?cables=true"
	}
	if _, err := c.do(http.MethodPost, path, body, &got); err != nil {
		return err
	}
	fmt.Fprintf(l.stdout, "Planned step %d: %s\n", got.Seq, visible(got.what()))
	return nil
}

// endOf is an end of a new cable in a work order: a port of a device on record, or of the one of
// that name that an install step of the work order puts in.
func (c *apiClient) endOf(order, name, port string) (map[string]any, error) {
	d, missing := findDevice(c, name)
	if missing == nil {
		return map[string]any{"device_id": d, "port": port}, nil
	}
	var w workOrder
	if _, err := c.do(http.MethodGet, "/work-orders/"+url.PathEscape(order), nil, &w); err != nil {
		return nil, err
	}
	for _, s := range w.Steps {
		if s.Kind == "install" && s.DoneAt == nil && strings.EqualFold(s.Subject, strings.TrimSpace(name)) {
			return map[string]any{"step_id": s.ID, "port": port}, nil
		}
	}
	return nil, fmt.Errorf("%w, and no step of this work order puts one in", missing)
}

// cableAt is the id of the cable in a port of a device.
func (c *apiClient) cableAt(device int64, port string) (int64, error) {
	list, _, err := listOf[struct {
		ID int64    `json:"id"`
		A  cableEnd `json:"a"`
		B  cableEnd `json:"b"`
	}](c, "/cables?limit=10000&device_id="+strconv.FormatInt(device, 10))
	if err != nil {
		return 0, err
	}
	port = strings.TrimSpace(port)
	for _, x := range list {
		for _, e := range []cableEnd{x.A, x.B} {
			if e.DeviceID == device && strings.EqualFold(e.Port, port) {
				return x.ID, nil
			}
		}
	}
	return 0, fmt.Errorf("there is no cable on record in port %q", port)
}

// intIn is whether n is one of list.
func intIn(n int, list []int) bool {
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}
