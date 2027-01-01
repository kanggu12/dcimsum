package main

// RCA: what went wrong, why, and what is done so that it does not come again (root cause analysis).

import (
	"cmp"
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
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/prose"
)

const rcaUsage = `Usage:
  dcimsum rca [list] [TEXT] [--open | --late | --state STATE] [--severity S] [--cause KIND]
              [--device DEVICE] [--out FILE.csv|FILE.xlsx] [--json]
                                        the root cause analyses: what went wrong, why, and what is
                                        done about it
  dcimsum rca suggest ISSUE ... [--json]
                                        what one of these issues would begin with: its time, its
                                        devices, and the other issues that began together with them
  dcimsum rca add TITLE [--issue ID ...] [--device DEVICE ...] [the flags of set]
                                        write one down for some issues (dcimsum issues lists them),
                                        or without one for a time, with --from
  dcimsum rca show RCA [--json]         all of one, with the timeline
  dcimsum rca sheet RCA [--out FILE.csv|FILE.xlsx]
                                        the paper of one, as text for a mail or as a file
  dcimsum rca set RCA [--title TEXT] [--state STATE] [--severity S] [--from TIME] [--noticed TIME]
              [--to TIME] [--summary TEXT] [--impact TEXT] [--lessons TEXT] [--issue ID ...]
              [--device DEVICE ...]
                                        write in it; --issue and --device add to those it has, and
                                        "none" as a time takes the time away
  dcimsum rca cause RCA TEXT [--role ROLE] [--kind KIND] [--why TEXT ...]
                                        add a cause, each --why an answer to one more "why"
  dcimsum rca action RCA TEXT [--kind fix|prevent|detect] [--owner WHO] [--by DAY] [--done]
                                        add what was done, or is to be done
  dcimsum rca actions [TEXT] [--open | --late | --done] [--json]
                                        the actions of all of them, those to be done first
  dcimsum rca done RCA N [--on DAY | --undo] [--work ID | --new-work] [--rma RMA]
                                        action N is done; with --work or --rma alone it is tied to a
                                        work order or a return, and with --new-work it is made into a
                                        work order
  dcimsum rca note RCA TEXT [--at TIME] write a line into the timeline
  dcimsum rca drop RCA cause|action N   delete a cause or an action
  dcimsum rca gather RCA                fill in the timeline again from what is recorded
  dcimsum rca analysis [--months N] [--cause KIND] [--json]
                                        what the last months come to: the kinds of causes, what was
                                        there again, and what is still to be done
  dcimsum rca delete RCA

An RCA is named by its number or its title. STATE is draft, review or done, S minor, major or
critical, ROLE root, trigger or factor, and the KIND of a cause hardware, firmware, software, config,
network, power, cooling, work, capacity, design, external or unknown. TIME is 18:00 or
"2026-12-24 18:00", in this machine's time zone.
`

// rcaNamed finds a report by its number or its title, and reads all of it.
func (c *apiClient) rcaNamed(name string) (*model.RCA, error) {
	name = strings.TrimSpace(name)
	id, _ := strconv.ParseInt(strings.TrimPrefix(name, "#"), 10, 64)
	if id <= 0 {
		list, _, err := everyOf[model.RCA](c, "/rcas", url.Values{}, 5000)
		if err != nil {
			return nil, err
		}
		var ids []string
		for _, r := range list {
			if name != "" && strings.EqualFold(r.Title, name) {
				id = r.ID
				ids = append(ids, "#"+strconv.FormatInt(r.ID, 10))
			}
		}
		switch len(ids) {
		case 0:
			return nil, fmt.Errorf("no analysis has the number or the title %q (dcimsum rca lists them)", name)
		case 1:
		default:
			return nil, fmt.Errorf("%d have the title %q: say which with %s", len(ids), name, strings.Join(ids, " or "))
		}
	}
	var one model.RCA
	_, err := c.do(http.MethodGet, rcaPath(id), nil, &one)
	return &one, err
}

func rcaPath(id int64) string { return "/rcas/" + strconv.FormatInt(id, 10) }

func rcaCmd(args []string, stdout, stderr io.Writer) error {
	if asksHelp(args) {
		fmt.Fprint(stderr, rcaUsage)
		return flag.ErrHelp
	}
	what := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "list", "suggest", "add", "show", "sheet", "set", "cause", "action", "actions", "done", "note", "drop", "gather", "analysis", "delete":
			what, args = args[0], args[1:]
		}
	}
	l := newLook("rca "+what, stdout, stderr)
	switch what {
	case "list":
		return listRCAs(l, args)
	case "suggest":
		return suggestRCA(l, args)
	case "add", "set":
		return writeRCA(l, args, what == "add")
	case "actions":
		return listRCAActions(l, args)
	case "analysis":
		return analyzeRCAs(l, args)
	}
	// What is left is of one report.
	out, role, kind := new(string), new(string), new(string)
	owner, due, at, on := new(string), new(string), new(string), new(string)
	done, undo, work, newWork, rma := new(bool), new(bool), new(int64), new(bool), new(string)
	var whys mapFlags
	need, missing := 1, "name one analysis"
	switch what {
	case "sheet":
		out = l.String("out", "", "write it into this file, .csv or .xlsx")
	case "cause":
		role = l.String("role", "root", "root, trigger or factor")
		kind = l.String("kind", "unknown", "what it is of, such as hardware, config or design")
		l.Var(&whys, "why", "the answer to one more \"why\"; may be given more than once")
		need, missing = 2, "name one analysis, and say what the cause was"
	case "action":
		kind = l.String("kind", "prevent", "fix, prevent or detect")
		owner = l.String("owner", "", "who sees to it")
		due = l.String("by", "", "the day it is to be done by, as 2027-03-31")
		done = l.Bool("done", false, "it is done")
		need, missing = 2, "name one analysis, and say what is done about it"
	case "done":
		on = l.String("on", "", "the day it was done, as 2027-03-31; today when left out")
		undo = l.Bool("undo", false, "it is not done after all")
		work = l.Int64("work", 0, "the id of the work order that it was made into")
		newWork = l.Bool("new-work", false, "make it into a work order")
		rma = l.String("rma", "", "the return that it is about")
		need, missing = 2, "name one analysis and the number of one of its actions"
	case "note":
		at = l.String("at", "", "when it was; now when left out")
		need, missing = 2, "name one analysis, and say what to write down"
	case "drop":
		need, missing = 3, "name one analysis, say cause or action, and its number"
	}
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	words := what == "cause" || what == "action" || what == "note"
	if len(names) < need || len(names) > need && !words {
		return errors.New(missing)
	}
	text := ""
	if words {
		text = strings.Join(names[1:], " ")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	r, err := c.rcaNamed(names[0])
	if err != nil {
		return err
	}
	in := r.RCAInput
	switch what {
	case "show":
		if *l.asJSON {
			return printJSON(stdout, r)
		}
		return showRCA(stdout, r, true)
	case "sheet":
		if *out != "" {
			return sheetTo(c, "/rcas/export", url.Values{"id": {strconv.FormatInt(r.ID, 10)}}, *out, stdout, stderr)
		}
		return showRCA(stdout, r, false)
	case "cause":
		in.Causes = append(in.Causes, model.RCACause{Role: *role, Kind: *kind, Text: text, Whys: model.Lines(whys)})
	case "action":
		a := model.RCAAction{Kind: *kind, Text: text, Owner: *owner, DueOn: dayOrNone(*due)}
		if *done {
			today := time.Now().Format(time.DateOnly)
			a.DoneOn = &today
		}
		in.Actions = append(in.Actions, a)
	case "drop":
		n, err := strconv.Atoi(names[2])
		if err != nil || n < 1 {
			return fmt.Errorf("%q is not the number of a cause or an action", names[2])
		}
		switch {
		case names[1] == "cause" && n <= len(in.Causes):
			in.Causes = slices.Delete(in.Causes, n-1, n)
		case names[1] == "action" && n <= len(in.Actions):
			in.Actions = slices.Delete(in.Actions, n-1, n)
		case names[1] != "cause" && names[1] != "action":
			return fmt.Errorf("say cause or action, and not %q", names[1])
		default:
			return fmt.Errorf("%s has no %s %d", visible(r.Title), names[1], n)
		}
	case "done":
		n, err := strconv.Atoi(names[1])
		if err != nil || n < 1 || n > len(r.Actions) {
			return fmt.Errorf("%s has no action %q (dcimsum rca show %d lists them)", visible(r.Title), names[1], r.ID)
		}
		var step model.RCAActionStep
		given := map[string]bool{}
		l.Visit(func(f *flag.Flag) { given[f.Name] = true })
		if given["work"] {
			step.WorkOrderID = work
		}
		if *newWork {
			step.NewWork = &model.RCAWork{}
		}
		if given["rma"] {
			back, err := c.rmaNamed(*rma)
			if err != nil {
				return err
			}
			step.RMAID = &back.ID
		}
		if yes := !*undo; *undo || given["on"] || !given["work"] && !given["rma"] && !*newWork {
			if step.Done = &yes; given["on"] {
				step.DoneOn = on
			}
		}
		var now model.RCA
		if _, err := c.ask(http.MethodPost, rcaPath(r.ID)+"/actions/"+strconv.Itoa(n), r.Version, step, &now); err != nil {
			return err
		}
		a := now.Actions[n-1]
		fmt.Fprintf(stdout, "%d. %s (%s)\n", n, inWords(a.Text), visible(stateOfAction(&a)))
		return nil
	case "note":
		when := time.Now()
		if *at != "" {
			if when, err = pastMoment(*at); err != nil {
				return err
			}
		}
		_, err := c.do(http.MethodPost, rcaPath(r.ID)+"/entries", map[string]any{"at": model.Millis(when.UnixMilli()), "text": text}, nil)
		return err
	case "gather":
		var now model.RCA
		if _, err := c.do(http.MethodPost, rcaPath(r.ID)+"/gather", nil, &now); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s: %d %s\n", visible(now.Title), len(now.Entries), plural(len(now.Entries), "line"))
		return nil
	case "delete":
		if _, err := c.ask(http.MethodDelete, rcaPath(r.ID), r.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is deleted.\n", visible(r.Title))
		return nil
	}
	var now model.RCA
	if _, err := c.ask(http.MethodPut, rcaPath(r.ID), r.Version, in, &now); err != nil {
		return err
	}
	return sayRCA(stdout, &now)
}

// pastMoment is a time that was typed in, a time of day being the last one that there was.
func pastMoment(s string) (time.Time, error) {
	now := time.Now()
	t, err := moment(s, now)
	if err == nil && len(strings.TrimSpace(s)) <= len("15:04") && t.After(now) {
		t = t.AddDate(0, 0, -1)
	}
	return t, err
}

// sayRCA says in a line how far a report is, after something was written in it.
func sayRCA(stdout io.Writer, r *model.RCA) error {
	_, err := fmt.Fprintf(stdout, "#%d %s (%s, %s): %d %s, %d %s, %d %s\n", r.ID, visible(r.Title), r.State, r.Severity,
		r.Numbers.Devices, plural(int(r.Numbers.Devices), "device"), len(r.Causes), plural(len(r.Causes), "cause"), len(r.Actions), plural(len(r.Actions), "action"))
	return err
}

// oneOf is which of some flags was given, as a state to ask for; more than one is refused.
func oneOf(flags map[string]bool, names ...string) (string, error) {
	got := ""
	for _, n := range names {
		if flags[n] {
			if got != "" {
				return "", fmt.Errorf("--%s, one of them", strings.Join(names, " or --"))
			}
			got = n
		}
	}
	return got, nil
}

func listRCAs(l *look, args []string) error {
	open := l.Bool("open", false, "only those that are not done")
	late := l.Bool("late", false, "only those with an action that should have been done by now")
	state := l.String("state", "", "draft, review or done")
	severity := l.String("severity", "", "minor, major or critical")
	cause := l.String("cause", "", "only those with a cause of this kind")
	device := l.String("device", "", "only those of this device")
	out := l.String("out", "", "write them into this file, .csv or .xlsx")
	text, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	which, err := oneOf(map[string]bool{"open": *open, "late": *late, "state": *state != ""}, "open", "late", "state")
	if err != nil {
		return err
	}
	if which == "state" {
		which = *state
	}
	q := url.Values{"q": {strings.Join(text, " ")}, "state": {which}, "severity": {*severity}, "cause": {*cause}}
	c, err := loadClient()
	if err != nil {
		return err
	}
	if *device != "" {
		id, err := findDevice(c, *device)
		if err != nil {
			return err
		}
		q.Set("device", strconv.FormatInt(id, 10))
	}
	for k, v := range q {
		if v[0] == "" {
			q.Del(k)
		}
	}
	if *out != "" {
		return sheetTo(c, "/rcas/export", q, *out, l.stdout, l.stderr)
	}
	list, raw, err := everyOf[model.RCA](c, "/rcas", q, 5000)
	if err != nil {
		return err
	}
	if *l.asJSON {
		return printItems(l.stdout, raw)
	}
	rows := make([][]string, 0, len(list))
	for i := range list {
		r := &list[i]
		lasted := lastedText(float64(r.Numbers.LastedS))
		if r.EndedAt == nil {
			lasted += ", goes on"
		}
		var kinds []string
		for _, c := range r.Causes {
			if c.Role == "root" && !slices.Contains(kinds, c.Kind) {
				kinds = append(kinds, c.Kind)
			}
		}
		actions := "-"
		if n := len(r.Actions); n > 0 {
			if actions = fmt.Sprintf("%d of %d done", n-int(r.Numbers.Open), n); r.Numbers.Late > 0 {
				actions += fmt.Sprintf(", %d late", r.Numbers.Late)
			}
		}
		rows = append(rows, []string{strconv.FormatInt(r.ID, 10), localTime(r.StartedAt), lasted, r.Severity, r.State, r.Title, strings.Join(kinds, ", "), actions})
	}
	if err := l.table([]string{"#", "BEGAN", "LASTED", "SEVERITY", "STATE", "WHAT", "CAUSE", "ACTIONS"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "analysis", "analyses")
	return nil
}

// localTime is a time in this machine's zone, to the minute; nothing for none.
func localTime(m *model.Millis) string {
	if m == nil {
		return ""
	}
	return m.Time().Local().Format("2006-01-02 15:04")
}

// issueNumbers reads the ids of issues, as dcimsum issues prints them.
func issueNumbers(list []string) ([]int64, error) {
	var out []int64
	for _, s := range list {
		id, err := strconv.ParseInt(strings.TrimPrefix(s, "#"), 10, 64)
		if err != nil || id < 1 {
			return nil, fmt.Errorf("%q is not the id of an issue (dcimsum issues lists them)", s)
		}
		out = append(out, id)
	}
	return out, nil
}

func suggestRCA(l *look, args []string) error {
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	ids, err := issueNumbers(names)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return errors.New("name the issues (dcimsum issues lists them)")
	}
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = strconv.FormatInt(id, 10)
	}
	q := url.Values{"issue": {strings.Join(list, ",")}}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var v model.RCASuggestion
	if _, err := c.do(http.MethodGet, "/rcas/suggest?"+q.Encode(), nil, &v); err != nil {
		return err
	}
	if *l.asJSON {
		return printJSON(l.stdout, v)
	}
	if v.Has != nil {
		fmt.Fprintf(l.stdout, "There is one already: #%d %s (%s)\n", v.Has.ID, visible(v.Has.Name), v.Has.State)
	}
	fmt.Fprintf(l.stdout, "Began %s, noticed %s, over %s\n\n", cmp.Or(localTime(v.StartedAt), "-"), cmp.Or(localTime(v.NoticedAt), "-"), cmp.Or(localTime(v.EndedAt), "-"))
	var rows [][]string
	add := func(i *model.Issue, why []string) {
		rows = append(rows, []string{strconv.FormatInt(i.ID, 10), localTime(&i.OpenedAt), localTime(i.ClosedAt), i.Level, cmp.Or(i.DeviceName, i.RackName, i.RoomName),
			i.Code, issue{Subject: i.Subject, Value: i.Value, Limit: i.Limit, Unit: i.Unit, Detail: i.Detail}.what(), strings.Join(why, ", ")})
	}
	for i := range v.Issues {
		add(&v.Issues[i], []string{"named"})
	}
	for i := range v.Near {
		add(&v.Near[i].Issue, v.Near[i].Why)
	}
	if err := l.table([]string{"ID", "BEGAN", "ENDED", "LEVEL", "OF", "KIND", "WHAT", "IN COMMON"}, rows); err != nil {
		return err
	}
	for _, a := range v.Alike {
		fmt.Fprintf(l.stdout, "\nAlike: #%d %s, %s (%s)", a.ID, visible(a.Name), localTime(&a.StartedAt), strings.Join(a.Why, ", "))
	}
	if len(v.Alike) > 0 {
		fmt.Fprintln(l.stdout)
	}
	return nil
}

// writeRCA writes a report down, or something in one that is there.
func writeRCA(l *look, args []string, add bool) error {
	title := l.String("title", "", "what happened, in one line")
	state := l.String("state", "", "draft, review or done")
	severity := l.String("severity", "", "minor, major or critical")
	from := l.String("from", "", "when it began")
	noticed := l.String("noticed", "", "when somebody knew of it")
	to := l.String("to", "", "when it was over")
	summary := l.String("summary", "", "what happened, for whoever reads nothing else")
	impact := l.String("impact", "", "what that did, and to whom")
	lessons := l.String("lessons", "", "what is known since")
	var issues, devices mapFlags
	l.Var(&issues, "issue", "the id of an issue that belongs to it; may be given more than once")
	l.Var(&devices, "device", "a device that it was of; may be given more than once")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	given := map[string]bool{}
	l.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if add && len(names) > 0 && !given["title"] {
		*title, names, given["title"] = strings.Join(names, " "), nil, true
	}
	switch {
	case add && (len(names) > 0 || strings.TrimSpace(*title) == ""):
		return errors.New("say in one line what happened")
	case add && len(issues) == 0 && *from == "":
		return errors.New("say with --issue which issues it is of, or with --from when it began")
	case !add && len(names) != 1:
		return errors.New("name one analysis")
	case !add && len(given) == 0:
		return errors.New("say what to write in it (dcimsum rca -h)")
	}
	ids, err := issueNumbers(issues)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var in model.RCAInput
	r := &model.RCA{}
	if !add {
		if r, err = c.rcaNamed(names[0]); err != nil {
			return err
		}
		in = r.RCAInput
	}
	for name, v := range map[string]struct{ to, from *string }{"title": {&in.Title, title}, "state": {&in.State, state}, "severity": {&in.Severity, severity},
		"summary": {&in.Summary, summary}, "impact": {&in.Impact, impact}, "lessons": {&in.Lessons, lessons}} {
		if given[name] {
			*v.to = *v.from
		}
	}
	for name, v := range map[string]struct {
		to   **model.Millis
		from *string
	}{"from": {&in.StartedAt, from}, "noticed": {&in.NoticedAt, noticed}, "to": {&in.EndedAt, to}} {
		if !given[name] {
			continue
		}
		if *v.to = nil; *v.from == "none" {
			continue
		}
		at, err := pastMoment(*v.from)
		if err != nil {
			return err
		}
		ms := model.Millis(at.UnixMilli())
		*v.to = &ms
	}
	for _, id := range ids {
		if !slices.ContainsFunc(in.Issues, func(i model.RCAIssue) bool { return i.IssueID == id }) {
			in.Issues = append(in.Issues, model.RCAIssue{IssueID: id})
		}
	}
	if len(devices) > 0 {
		list, err := c.devicesNamed(devices)
		if err != nil {
			return err
		}
		for _, d := range list {
			if !slices.ContainsFunc(in.Things, func(t model.RCAThing) bool { return t.DeviceID != nil && *t.DeviceID == d.ID }) {
				in.Things = append(in.Things, model.RCAThing{DeviceID: &d.ID})
			}
		}
	}
	var now model.RCA
	if add {
		_, err = c.do(http.MethodPost, "/rcas", in, &now)
	} else {
		_, err = c.ask(http.MethodPut, rcaPath(r.ID), r.Version, in, &now)
	}
	if err != nil {
		return err
	}
	return sayRCA(l.stdout, &now)
}

// stateOfAction is how far an action is, in a few words.
func stateOfAction(a *model.RCAAction) string {
	switch {
	case a.DoneOn != nil:
		return "done " + *a.DoneOn
	case a.Late:
		return "late, due " + day(a.DueOn)
	case a.DueOn != nil:
		return "due " + *a.DueOn
	}
	return "open"
}

func listRCAActions(l *look, args []string) error {
	open := l.Bool("open", false, "only those that are not done")
	late := l.Bool("late", false, "only those that should have been done by now")
	done := l.Bool("done", false, "only those that are done")
	text, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	state, err := oneOf(map[string]bool{"open": *open, "late": *late, "done": *done}, "open", "late", "done")
	if err != nil {
		return err
	}
	q := url.Values{}
	for k, v := range map[string]string{"q": strings.Join(text, " "), "state": state} {
		if v != "" {
			q.Set(k, v)
		}
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := everyOf[model.RCATask](c, "/rcas/actions", q, 5000)
	if err != nil {
		return err
	}
	if *l.asJSON {
		return printItems(l.stdout, raw)
	}
	rows := make([][]string, 0, len(list))
	for i := range list {
		a := &list[i]
		rows = append(rows, []string{"#" + strconv.FormatInt(a.RCA.ID, 10), strconv.Itoa(a.Nr), a.Kind, prose.Line(a.Text), a.Owner, stateOfAction(&a.RCAAction), linksOf(&a.RCAAction), a.RCA.Name})
	}
	if err := l.table([]string{"RCA", "N", "KIND", "WHAT", "OWNER", "STATE", "TIED TO", "OF"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "action", "actions")
	return nil
}

// linksOf is the work order and the return that an action is tied to.
func linksOf(a *model.RCAAction) string {
	var out []string
	if a.Work != nil {
		out = append(out, a.Work.Name+" ("+a.Work.State+")")
	}
	if a.RMA != nil {
		out = append(out, a.RMA.Name+" ("+a.RMA.State+")")
	}
	return strings.Join(out, ", ")
}

func analyzeRCAs(l *look, args []string) error {
	months := l.Int("months", 12, "how many months back, this one among them")
	cause := l.String("cause", "", "only those with a cause of this kind")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return fmt.Errorf("dcimsum rca analysis takes no %q", names[0])
	}
	q := url.Values{"months": {strconv.Itoa(*months)}}
	if *cause != "" {
		q.Set("cause", *cause)
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var v model.RCAAnalysis
	if _, err := c.do(http.MethodGet, "/rcas/analysis?"+q.Encode(), nil, &v); err != nil {
		return err
	}
	if *l.asJSON {
		return printJSON(l.stdout, v)
	}
	length := func(s *int64) string {
		if s == nil {
			return "-"
		}
		return lastedText(float64(*s))
	}
	w := tabwriter.NewWriter(l.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "Analyses\t%d (%d draft, %d in review, %d done)\n", v.Reports, v.States["draft"], v.States["review"], v.States["done"])
	fmt.Fprintf(w, "Half lasted at most\t%s\n", length(v.LastedS))
	fmt.Fprintf(w, "Half were noticed within\t%s\n", length(v.NoticedS))
	fmt.Fprintf(w, "Devices were down for\t%s\n", lastedText(float64(v.DownS)))
	fmt.Fprintf(w, "Actions\t%d open (%d late), %d done, %d of %d by their day\n", v.Open, v.Late, v.Done, v.InTime, v.Due)
	if err := w.Flush(); err != nil {
		return err
	}
	var rows [][]string
	for _, k := range v.Causes {
		rows = append(rows, []string{k.Kind, strconv.FormatInt(k.Reports, 10), strconv.FormatInt(k.Root, 10), lastedText(float64(k.DownS))})
	}
	fmt.Fprintln(l.stdout)
	if err := l.table([]string{"CAUSE", "ANALYSES", "AS THE ROOT", "DOWN"}, rows); err != nil {
		return err
	}
	rows = nil
	for _, m := range v.Months {
		rows = append(rows, []string{m.Month, strconv.FormatInt(m.Critical, 10), strconv.FormatInt(m.Major, 10), strconv.FormatInt(m.Minor, 10)})
	}
	fmt.Fprintln(l.stdout)
	if err := l.table([]string{"MONTH", "CRITICAL", "MAJOR", "MINOR"}, rows); err != nil {
		return err
	}
	if len(v.Repeats) == 0 {
		return nil
	}
	rows = nil
	for _, r := range v.Repeats {
		var of []string
		for _, n := range r.Reports {
			of = append(of, "#"+strconv.FormatInt(n.ID, 10))
		}
		rows = append(rows, []string{r.What, cmp.Or(r.Name, r.Code), strings.Join(of, " ")})
	}
	fmt.Fprintln(l.stdout)
	return l.table([]string{"AGAIN", "WHICH", "IN"}, rows)
}

// showRCA prints a report: all of its timeline, or as its paper has it, what matters and what somebody wrote where anything
// is marked, and without what was hidden.
func showRCA(stdout io.Writer, r *model.RCA, all bool) error {
	line := func(label, text string) {
		if text != "" {
			fmt.Fprintf(stdout, "%-10s %s\n", label+":", visible(text))
		}
	}
	part := func(title, text string) {
		if text != "" {
			fmt.Fprintf(stdout, "\n%s\n%s\n", title, visibleLines(prose.Text(text)))
		}
	}
	fmt.Fprintf(stdout, "%s\n\n", visible(r.Title))
	line("RCA", fmt.Sprintf("#%d, %s, %s", r.ID, r.State, r.Severity))
	line("Began", localTime(r.StartedAt))
	if r.Numbers.NoticedS != nil {
		line("Noticed", localTime(r.NoticedAt)+", after "+lastedText(float64(*r.Numbers.NoticedS)))
	}
	if r.EndedAt != nil {
		line("Over", localTime(r.EndedAt)+", after "+lastedText(float64(r.Numbers.LastedS)))
	} else {
		line("Over", "not yet, since "+lastedText(float64(r.Numbers.LastedS)))
	}
	if r.Numbers.DownS > 0 {
		line("Down", lastedText(float64(r.Numbers.DownS))+" of its devices together")
	}
	line("By", r.By)
	part("What happened", r.Summary)
	part("What it did", r.Impact)
	if len(r.Things) > 0 {
		fmt.Fprintln(stdout, "\nWhat it was of")
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		for _, t := range r.Things {
			down := ""
			if t.DownS > 0 {
				down = "down " + lastedText(float64(t.DownS))
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", visible(cmp.Or(t.Name, t.Place)), visible(t.Model), visible(t.Place), down)
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	if len(r.Causes) > 0 {
		fmt.Fprintln(stdout, "\nWhy")
		for i, c := range r.Causes {
			fmt.Fprintf(stdout, "%d. %s (%s, %s)\n", i+1, inWords(c.Text), map[string]string{"root": "the root", "trigger": "what set it off", "factor": "what made it worse"}[c.Role], c.Kind)
			for _, w := range c.Whys {
				fmt.Fprintf(stdout, "   why? %s\n", visible(w))
			}
		}
	}
	if len(r.Actions) > 0 {
		fmt.Fprintln(stdout, "\nWhat is done about it")
		for i := range r.Actions {
			a := &r.Actions[i]
			says := []string{map[string]string{"fix": "ends it", "prevent": "prevents it", "detect": "notices it sooner"}[a.Kind], stateOfAction(a)}
			for _, s := range []string{a.Owner, linksOf(a)} {
				if s != "" {
					says = append(says, s)
				}
			}
			fmt.Fprintf(stdout, "%d. %s (%s)\n", i+1, inWords(a.Text), visible(strings.Join(says, ", ")))
		}
	}
	part("What is known since", r.Lessons)
	marked := !all && slices.ContainsFunc(r.Entries, func(e model.RCAEntry) bool { return e.Pinned })
	entries := slices.DeleteFunc(slices.Clone(r.Entries), func(e model.RCAEntry) bool { return !all && (e.Hidden || marked && !e.Pinned && e.Kind != "note") })
	if len(entries) == 0 {
		return nil
	}
	fmt.Fprintln(stdout, "\nTimeline")
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	for i := range entries {
		e := &entries[i]
		mark := " "
		switch {
		case all && e.Pinned:
			mark = "*"
		case e.Hidden:
			mark = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", mark, e.At.Time().Local().Format("2006-01-02 15:04:05"), visible(e.DeviceName), strings.ReplaceAll(e.Kind, "_", " "), inWords(e.Line()))
	}
	return w.Flush()
}
