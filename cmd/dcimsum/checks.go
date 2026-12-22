package main

// Checks of racks done at the racks: each device of a rack marked as there as recorded, missing
// or different, and what is there and not on record added; what was found is settled afterwards.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const checksUsage = `Usage:
  dcimsum checks list [--rack NAME] [--device NAME] [--open] [--found] [--unsettled] [--json]
                                        checks of racks: those being done first, then the last
                                        ended first, with what each found; --device only those
                                        that found something of it not as recorded
  dcimsum checks racks [--overdue] [--json]
                                        when each rack was last checked, and by whom; --overdue
                                        only those past health.rack_check_days
  dcimsum checks show ID [--json]       one check: every mark, and the devices not marked
  dcimsum checks start RACK [--room ROOM]
                                        begin a check of a rack, or join the one being done
  dcimsum checks mark ID DEVICE as_recorded|missing|different [--serial TEXT] [--note TEXT]
              [--photo ID]              mark a device of the rack; different takes the serial on
                                        its label, a note or a photo of the device (dcimsum photos)
  dcimsum checks found ID [--u N] [--height N] [--model TEXT] [--serial TEXT] [--note TEXT]
                                        add a device that is there and not on record
  dcimsum checks unmark ID N            take mark N back (the numbers of dcimsum checks show)
  dcimsum checks end ID [--rest as_recorded|leave]
                                        end it; with devices not marked yet, --rest as_recorded
                                        marks them as there as recorded, and --rest leave leaves
                                        them not marked: the check is partial, and does not count
                                        as the rack checked
  dcimsum checks delete ID              delete a check that is being done
  dcimsum checks settle ID N serial|added|left [--device NAME]
                                        settle finding N of an ended check: serial puts the serial
                                        read into the device's record, added names the device
                                        added to the records for it, left changes nothing
`

// rackCheck is a check as the command line uses it.
type rackCheck struct {
	ID         int64       `json:"id"`
	Version    int64       `json:"version"`
	RackID     int64       `json:"rack_id"`
	RackName   string      `json:"rack_name"`
	StartedBy  string      `json:"started_by"`
	CreatedAt  string      `json:"created_at"`
	EndedAt    *string     `json:"ended_at"`
	EndedBy    string      `json:"ended_by"`
	Unmarked   int64       `json:"unmarked"`
	AsRecorded int64       `json:"as_recorded"`
	Missing    int64       `json:"missing"`
	Different  int64       `json:"different"`
	Added      int64       `json:"added"`
	Open       int64       `json:"open"`
	Findings   []checkItem `json:"findings"`
	Items      []checkItem `json:"items"`
	ToCheck    []struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		PositionU *int64 `json:"position_u"`
		Serial    string `json:"serial"`
	} `json:"to_check"`
}

// checkItem is a mark of a check.
type checkItem struct {
	ID             int64   `json:"id"`
	Version        int64   `json:"version"`
	DeviceID       *int64  `json:"device_id"`
	Verdict        string  `json:"verdict"`
	Name           string  `json:"name"`
	PositionU      *int64  `json:"position_u"`
	HeightU        int64   `json:"height_u"`
	Model          string  `json:"model"`
	Serial         string  `json:"serial"`
	Note           string  `json:"note"`
	MarkedBy       string  `json:"marked_by"`
	SettledAt      *string `json:"settled_at"`
	SettledBy      string  `json:"settled_by"`
	SettledHow     string  `json:"settled_how"`
	RecordedSerial string  `json:"recorded_serial"`
	StillRecorded  bool    `json:"still_recorded"`
}

// setRight is whether a device missing was set right in the records since, moved or deleted: as
// the web page says, it is then only to be marked as settled.
func (i checkItem) setRight() bool {
	return i.Verdict == "missing" && (i.DeviceID == nil || !i.StillRecorded)
}

// unit is a unit in words, or "-" for none.
func unit(u *int64) string {
	if u == nil {
		return "-"
	}
	return "U" + strconv.FormatInt(*u, 10)
}

// found is what a check found, in a few words, and how many devices a partial one did not check.
func (c rackCheck) found() string {
	var out []string
	for _, n := range []struct {
		n    int64
		what string
	}{{c.Missing, "missing"}, {c.Different, "different"}, {c.Added, "not on record"}} {
		if n.n > 0 {
			out = append(out, fmt.Sprintf("%d %s", n.n, n.what))
		}
	}
	switch {
	case len(out) > 0:
	case c.Unmarked > 0:
		// What it did not look at is not said to be as recorded.
		out = append(out, "nothing found")
	default:
		out = append(out, "all as recorded")
	}
	if c.Unmarked > 0 {
		out = append(out, fmt.Sprintf("partial: %d not checked", c.Unmarked))
	}
	return strings.Join(out, ", ")
}

// said is what a mark says, with the serial read beside the one on record.
func (i checkItem) said() string {
	parts := []string{strings.ReplaceAll(i.Verdict, "_", " ")}
	if i.Verdict == "added" && i.Model != "" {
		parts = append(parts, i.Model)
	}
	if i.Serial != "" {
		if i.RecordedSerial != "" && i.RecordedSerial != i.Serial {
			parts = append(parts, "serial "+i.Serial+" (recorded "+i.RecordedSerial+")")
		} else {
			parts = append(parts, "serial "+i.Serial)
		}
	}
	if i.Note != "" {
		parts = append(parts, i.Note)
	}
	return strings.Join(parts, ", ")
}

// settled is how a finding was settled, in words.
func (i checkItem) settled() string {
	if i.SettledAt == nil {
		if i.Verdict == "as_recorded" {
			return ""
		}
		if i.setRight() {
			return "to settle, set right in the records (left)"
		}
		return "to settle"
	}
	how := map[string]string{"serial": "serial taken", "added": "added to the records", "left": "left as it is"}[i.SettledHow]
	if i.SettledHow == "left" && i.setRight() {
		how = "settled"
	}
	return how + " by " + i.SettledBy
}

// checksCmd lists, begins, marks, ends and settles checks of racks.
func checksCmd(args []string, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("checks", checksUsage, args, stdout)
	if err != nil {
		return err
	}
	l := newLook("checks "+what, stdout, stderr)
	switch what {
	case "list":
		rack := l.String("rack", "", "only the checks of this rack")
		room := l.String("room", "", "the room of --rack, when two rooms have a rack of that name")
		device := l.String("device", "", "only those that found something of this device not as recorded")
		open := l.Bool("open", false, "only those being done")
		found := l.Bool("found", false, "only those that found something not as recorded")
		unsettled := l.Bool("unsettled", false, "only those with a finding not settled yet")
		if err := parseOnlyFlags(l.FlagSet, rest); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		q := url.Values{"limit": {"500"}}
		if *rack != "" {
			r, err := c.rackNamed(*rack, *room)
			if err != nil {
				return err
			}
			q.Set("rack", strconv.FormatInt(r.ID, 10))
		}
		if *device != "" {
			d, err := findDevice(c, *device)
			if err != nil {
				return err
			}
			q.Set("device", strconv.FormatInt(d, 10))
		}
		if *open {
			q.Set("state", "open")
		}
		if *found {
			q.Set("found", "true")
		}
		if *unsettled {
			q.Set("unsettled", "true")
		}
		list, raw, err := listOf[rackCheck](c, "/rack-checks?"+q.Encode())
		if err != nil {
			return err
		}
		if *l.asJSON {
			return l.json(raw)
		}
		var rows [][]string
		for _, k := range list {
			ended, found := "being done", k.found()
			if k.EndedAt != nil {
				ended = when(*k.EndedAt) + " by " + k.EndedBy
			} else {
				found = ""
			}
			settle := ""
			if k.Open > 0 {
				settle = strconv.FormatInt(k.Open, 10)
			}
			rows = append(rows, []string{strconv.FormatInt(k.ID, 10), k.RackName, ended, found, settle})
		}
		if err := l.table([]string{"ID", "RACK", "ENDED", "FOUND", "TO SETTLE"}, rows); err != nil {
			return err
		}
		l.counted(len(list), "check", "checks")
		return nil
	case "racks":
		overdue := l.Bool("overdue", false, "only the racks past health.rack_check_days")
		if err := parseOnlyFlags(l.FlagSet, rest); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		type checked struct {
			RackName string  `json:"rack_name"`
			EndedAt  *string `json:"ended_at"`
			EndedBy  string  `json:"ended_by"`
			Found    int64   `json:"found"`
			Open     int64   `json:"open"`
			Checking *int64  `json:"checking"`
			Overdue  bool    `json:"overdue"`
			Partial  *struct {
				EndedAt  string `json:"ended_at"`
				Unmarked int64  `json:"unmarked"`
			} `json:"partial"`
		}
		list, raw, err := listOf[checked](c, "/rack-checks/racks")
		if err != nil {
			return err
		}
		var rows [][]string
		var kept []json.RawMessage
		for i, r := range list {
			if *overdue && !r.Overdue {
				continue
			}
			kept = append(kept, raw[i])
			last, state := "never", ""
			if r.EndedAt != nil {
				last = when(*r.EndedAt) + " by " + r.EndedBy
			}
			switch {
			case r.Checking != nil:
				state = "being checked"
			case r.Overdue:
				state = "overdue"
			}
			// A partial check since the last whole one is said, and is not the last check.
			if r.Partial != nil && r.Checking == nil {
				part := fmt.Sprintf("partly checked %s, %d not checked", when(r.Partial.EndedAt), r.Partial.Unmarked)
				if state != "" {
					part = state + "; " + part
				}
				state = part
			}
			found := ""
			if r.EndedAt != nil {
				found = strconv.FormatInt(r.Found, 10)
			}
			rows = append(rows, []string{visible(r.RackName), last, found, state})
		}
		if *l.asJSON {
			return l.json(kept)
		}
		if err := l.table([]string{"RACK", "LAST CHECKED", "FOUND", "STATE"}, rows); err != nil {
			return err
		}
		l.counted(len(rows), "rack", "racks")
		return nil
	case "show":
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		id, err := oneID(words, "checks show", "dcimsum checks list")
		if err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var raw json.RawMessage
		if _, err := c.do(http.MethodGet, "/rack-checks/"+id, nil, &raw); err != nil {
			return err
		}
		if *l.asJSON {
			return l.json(raw)
		}
		var k rackCheck
		if err := json.Unmarshal(raw, &k); err != nil {
			return err
		}
		state := "being done, begun by " + k.StartedBy
		if k.EndedAt != nil {
			state = "ended " + when(*k.EndedAt) + " by " + k.EndedBy + ": " + k.found()
		}
		fmt.Fprintf(stdout, "Check %d of %s (%s)\n\n", k.ID, visible(k.RackName), state)
		var rows [][]string
		for _, i := range k.Items {
			rows = append(rows, []string{strconv.FormatInt(i.ID, 10), unit(i.PositionU), visible(i.Name), visible(i.said()), i.MarkedBy, i.settled()})
		}
		for _, d := range k.ToCheck {
			rows = append(rows, []string{"", unit(d.PositionU), visible(d.Name), "not marked", "", ""})
		}
		return l.table([]string{"N", "UNIT", "DEVICE", "FOUND", "BY", "SETTLED"}, rows)
	case "start":
		room := l.String("room", "", "the room of the rack, when two rooms have a rack of that name")
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		if len(words) != 1 {
			return errors.New("checks start takes the name of a rack")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		r, err := c.rackNamed(words[0], *room)
		if err != nil {
			return err
		}
		var k rackCheck
		if _, err := c.do(http.MethodPost, "/rack-checks", map[string]any{"rack_id": r.ID}, &k); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Check %d of %s: %d devices to mark, %d marked.\n", k.ID, visible(k.RackName), len(k.ToCheck), len(k.Items))
		return nil
	case "mark":
		serial := l.String("serial", "", "different: the serial on its label")
		note := l.String("note", "", "what is not as recorded")
		photo := l.Int64("photo", 0, "different: the id of a photo of the device")
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		if len(words) != 3 {
			return errors.New("checks mark takes a check's id, a device and as_recorded, missing or different")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		devs, err := c.devicesNamed(words[1:2])
		if err != nil {
			return err
		}
		body := map[string]any{"verdict": words[2], "serial": *serial, "note": *note}
		if *photo != 0 {
			body["photo_id"] = *photo
		}
		// A device marked already is marked again from the mark that is there now.
		var k rackCheck
		if _, err := c.do(http.MethodGet, "/rack-checks/"+url.PathEscape(words[0]), nil, &k); err != nil {
			return err
		}
		var version int64
		for _, i := range k.Items {
			if i.DeviceID != nil && *i.DeviceID == devs[0].ID {
				version = i.Version
			}
		}
		var out checkItem
		if _, err := c.ask(http.MethodPut, fmt.Sprintf("/rack-checks/%s/marks/%d", url.PathEscape(words[0]), devs[0].ID), version, body, &out); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Marked %s: %s.\n", visible(out.Name), visible(out.said()))
		return nil
	case "found":
		u := l.Int64("u", 0, "the lowest unit it takes; left out for one in no unit")
		height := l.Int64("height", 1, "the units it takes")
		model := l.String("model", "", "the model as read on it")
		serial := l.String("serial", "", "the serial on its label")
		note := l.String("note", "", "anything else about it")
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		id, err := oneID(words, "checks found", "dcimsum checks list")
		if err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		body := map[string]any{"height_u": *height, "model": *model, "serial": *serial, "note": *note}
		if *u != 0 {
			body["position_u"] = *u
		}
		var out checkItem
		if _, err := c.do(http.MethodPost, "/rack-checks/"+id+"/found", body, &out); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Added %d: %s, not on record.\n", out.ID, unit(out.PositionU))
		return nil
	case "unmark", "settle":
		device := l.String("device", "", "added: the device added to the records for it")
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		if what == "unmark" && len(words) != 2 || what == "settle" && len(words) != 3 {
			return fmt.Errorf("checks %s takes a check's id and the number of a mark%s", what, map[bool]string{true: ", and serial, added or left"}[what == "settle"])
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var k rackCheck
		if _, err := c.do(http.MethodGet, "/rack-checks/"+url.PathEscape(words[0]), nil, &k); err != nil {
			return err
		}
		n, _ := strconv.ParseInt(words[1], 10, 64)
		var item *checkItem
		for i := range k.Items {
			if k.Items[i].ID == n {
				item = &k.Items[i]
			}
		}
		if item == nil {
			return fmt.Errorf("check %d has no mark %s (dcimsum checks show %d)", k.ID, words[1], k.ID)
		}
		path := fmt.Sprintf("/rack-checks/%d/items/%d", k.ID, item.ID)
		if what == "unmark" {
			if _, err := c.ask(http.MethodDelete, path, item.Version, nil, nil); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Took back mark %d: %s.\n", item.ID, visible(cmpName(item)))
			return nil
		}
		body := map[string]any{"how": words[2]}
		if *device != "" {
			devs, err := c.devicesNamed([]string{*device})
			if err != nil {
				return err
			}
			body["device_id"] = devs[0].ID
		}
		var out checkItem
		if _, err := c.ask(http.MethodPost, path+"/settle", item.Version, body, &out); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Settled %d (%s): %s.\n", out.ID, visible(cmpName(&out)), out.settled())
		return nil
	case "end":
		restAs := l.String("rest", "", "as_recorded marks the devices not marked yet as there as recorded; leave leaves them not marked")
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		id, err := oneID(words, "checks end", "dcimsum checks list")
		if err != nil {
			return err
		}
		// Told here, before anything is asked of the server.
		if *restAs != "" && *restAs != "as_recorded" && *restAs != "leave" {
			return fmt.Errorf("--rest is as_recorded or leave, not %q", *restAs)
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		body := map[string]any{}
		if *restAs != "" {
			body["rest"] = *restAs
		}
		var k rackCheck
		if _, err := c.do(http.MethodPost, "/rack-checks/"+id+"/end", body, &k); err != nil {
			var p *apiError
			if errors.As(err, &p) && p.Code == "unmarked" {
				return errors.New(visible(p.Detail) + " (--rest as_recorded marks them as there as recorded, --rest leave leaves them not marked)")
			}
			return err
		}
		fmt.Fprintf(stdout, "Ended check %d of %s: %s.\n", k.ID, visible(k.RackName), k.found())
		return nil
	case "delete":
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		id, err := oneID(words, "checks delete", "dcimsum checks list")
		if err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var k rackCheck
		if _, err := c.do(http.MethodGet, "/rack-checks/"+id, nil, &k); err != nil {
			return err
		}
		if _, err := c.ask(http.MethodDelete, "/rack-checks/"+id, k.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted check %d of %s.\n", k.ID, visible(k.RackName))
		return nil
	}
	return fmt.Errorf("unknown checks command %q\n\n%s", what, checksUsage)
}

// cmpName names a mark: its device, or the unit of one not on record.
func cmpName(i *checkItem) string {
	if i.Name != "" {
		return i.Name
	}
	return unit(i.PositionU) + " not on record"
}
