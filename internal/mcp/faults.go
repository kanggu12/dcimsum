package mcp

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"
)

// faultTools look at what is wrong and where the record and the machines disagree, and say what is
// told of it.
func faultTools() []*tool {
	return []*tool{
		define("list_issues", "List issues",
			"Lists what is wrong with devices, worst first: open issues, or those that are over, the last to end first; of any time, as last night.",
			reads, viewer, listIssues),
		define("count_issues", "Issues over time",
			"How many issues began and ended over time, step by step, to see when things went wrong.",
			reads, viewer, countIssues),
		define("acknowledge_issues", "Acknowledge issues",
			"Says that issues are known, with a note for whoever looks next, so that the devices no longer count as unwell for them; or takes that back.",
			repeats, operator, acknowledgeIssues),
		define("list_drift", "List drift",
			"Lists where the record and what collection saw disagree, device by device: serial, maker, model, hostname, address, cables and neighbors.",
			reads, viewer, listDrift),
		define("accept_drift", "Accept what was seen",
			"Takes what collection saw into the record of devices, for the fields where the two disagree, all of them or none.",
			repeats, operator, acceptDrift),
		define("list_maintenance", "List maintenance windows",
			"Lists the quiet times, in which nothing is told of the faults of what they cover.",
			reads, viewer, listMaintenance),
		define("add_maintenance", "Add a maintenance window",
			"Adds a quiet time for a device, a rack, a room or everything: nothing is told of their faults until it ends.",
			0, operator, addMaintenance),
		define("end_maintenance", "End a maintenance window",
			"Ends a quiet time now. One that has not begun does not begin.",
			repeats, operator, endMaintenance),
		define("list_alerts", "List alerts",
			"Lists the alert channels with how their last message went, and the messages sent and waiting, newest first.",
			reads, admin, listAlerts),
		define("test_alert_channel", "Test an alert channel",
			"Sends a test message over an alert channel now and says how it went.",
			outside, admin, testAlertChannel),
	}
}

type listIssuesInput struct {
	Query string `json:"query,omitempty" maxLength:"200" doc:"Text in the device's name or in what has the fault."`
	Scope
	State string `json:"state,omitempty" enum:"open,closed,all" default:"open"`
	Level string `json:"level,omitempty" enum:"warning,critical"`
	Code  string `json:"code,omitempty" doc:"ssh, bmc, power_off, snmp, bmc_health, sensor, psu, drive, array, raid_controller, filesystem, memory, inlet, gpu_temp, gpu_lost, gpu_ecc, gpu_link, service, link, ib_port, certificate, clock, cluster_node (a cluster says the node is down) or cluster_alert (an alert of a Prometheus fires for it)."`
	Known string `json:"acknowledged,omitempty" enum:"yes,no" doc:"Only issues that someone said they know of, or only the others."`
	Since string `json:"since,omitempty" doc:"Only issues that began or ended since then, as 2026-12-01T18:00:00Z, 2026-12-01, 12h or 7d."`
	Until string `json:"until,omitempty" doc:"Only issues that began or ended up to then."`
	Pages
}

// issueRow is an issue in an answer.
type issueRow struct {
	ID         int64    `json:"id"`
	Level      string   `json:"level"`
	Code       string   `json:"code"`
	Subject    string   `json:"subject"`
	Detail     string   `json:"detail"`
	Value      *float64 `json:"value"`
	Unit       string   `json:"unit"`
	DeviceName string   `json:"device_name"`
	RackName   string   `json:"rack_name"`
	RoomName   string   `json:"room_name"`
	OpenedAt   string   `json:"opened_at"`
	ClosedAt   string   `json:"closed_at"`
	AckedBy    string   `json:"acked_by"`
	AckNote    string   `json:"ack_note"`
	QuietUntil string   `json:"quiet_until"`
}

func listIssues(ctx context.Context, c *call, in *listIssuesInput) (any, error) {
	device, rack, room, err := in.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	q := query("q", in.Query, "state", in.State, "level", in.Level, "code", in.Code, "acked", in.Known,
		"device", num(device), "rack", num(rack), "room", num(room), "limit", num(in.size()), "offset", num(in.Offset))
	for field, name := range map[string]string{"since": "from", "until": "to"} {
		text := in.Since
		if field == "until" {
			text = in.Until
		}
		if text == "" {
			continue
		}
		t, err := moment(field, text, time.Now(), false)
		if err != nil {
			return nil, err
		}
		q.Set(name, num(t.UnixMilli()))
	}
	var page paged[issueRow]
	if err := c.get(ctx, "/issues", q, &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items), offset: in.Offset, narrow: "limit, level, code, device, rack, room, since and until"}, nil
}

type acknowledgeInput struct {
	Issues []int64 `json:"issues" minItems:"1" maxItems:"200" doc:"The issues' ids, from list_issues."`
	Note   string  `json:"note,omitempty" maxLength:"500" doc:"What is being done about it."`
	Undo   bool    `json:"undo,omitempty" doc:"Take it back: the issues count again."`
}

func acknowledgeIssues(ctx context.Context, c *call, in *acknowledgeInput) (any, error) {
	var done []issueRow
	for _, id := range in.Issues {
		var is issueRow
		if err := c.post(ctx, byID("/issues", id, "/ack"), map[string]any{"acked": !in.Undo, "note": in.Note}, &is); err != nil {
			return nil, partly(err, "issue "+num(id), "done", names(done, func(i issueRow) string { return num(i.ID) }))
		}
		done = append(done, is)
	}
	return &list{total: -1, rows: rows(done)}, nil
}

// drift is one field where the record and what was seen disagree.
type drift struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	Kind       string `json:"kind"`
	Field      string `json:"field"`
	Recorded   string `json:"recorded"`
	Observed   string `json:"observed"`
	Since      string `json:"since"`
}

// driftRow is the same in an answer, under its device.
type driftRow struct {
	Kind     string `json:"kind"`
	Field    string `json:"field"`
	Recorded string `json:"recorded"`
	Observed string `json:"observed"`
	Since    string `json:"since"`
}

func driftRows(items []drift) []driftRow {
	out := make([]driftRow, len(items))
	for i, d := range items {
		out[i] = driftRow{d.Kind, d.Field, d.Recorded, d.Observed, d.Since}
	}
	return out
}

type listDriftInput struct {
	Kind string `json:"kind,omitempty" enum:"identity,hostname,address,cable,neighbor" doc:"identity is the serial, the maker and the model."`
	Room string `json:"room,omitempty" doc:"Room, by name, SITE/ROOM or id."`
	Pages
}

func listDrift(ctx context.Context, c *call, in *listDriftInput) (any, error) {
	at := Scope{Room: in.Room}
	_, _, room, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	var page struct {
		paged[drift]
		All struct {
			Items   int64            `json:"items"`
			Devices int64            `json:"devices"`
			Kinds   map[string]int64 `json:"kinds"`
		} `json:"all"`
	}
	if err := c.get(ctx, "/drift", query("kind", in.Kind, "room", num(room), "limit", num(in.size()), "offset", num(in.Offset)), &page); err != nil {
		return nil, err
	}
	type row struct {
		DeviceID int64      `json:"device_id"`
		Device   string     `json:"device"`
		Drift    []driftRow `json:"drift"`
	}
	// The API gives the rows of a page of devices; here each device is one row with its own.
	var out []row
	for _, d := range page.Items {
		if n := len(out); n == 0 || out[n-1].DeviceID != d.DeviceID {
			out = append(out, row{DeviceID: d.DeviceID, Device: d.DeviceName})
		}
		at := &out[len(out)-1]
		at.Drift = append(at.Drift, driftRows([]drift{d})...)
	}
	return &list{head: []any{"everywhere", page.All}, total: page.Total, rows: rows(out), offset: in.Offset, narrow: "limit, kind and room"}, nil
}

type acceptDriftInput struct {
	Devices []string `json:"devices" minItems:"1" maxItems:"5000" doc:"The devices, by name or id."`
	Fields  []string `json:"fields,omitempty" enum:"serial,manufacturer,model,hostname,host_ip" doc:"Only these fields; all that disagree when left out. For host_ip, what was seen has to be one address."`
}

// acceptable are the fields whose value can be taken from what was seen.
var acceptable = []string{"serial", "manufacturer", "model", "hostname", "host_ip"}

func acceptDrift(ctx context.Context, c *call, in *acceptDriftInput) (any, error) {
	devs, err := c.devices(ctx, "devices", in.Devices)
	if err != nil {
		return nil, err
	}
	// All of the drift in one request, which is how the API gives it: limit 0 is every device.
	var page paged[drift]
	if err := c.get(ctx, "/drift", url.Values{"limit": {"0"}}, &page); err != nil {
		return nil, err
	}
	type took struct {
		Device string            `json:"device"`
		Fields map[string]string `json:"fields"`
	}
	var items []map[string]any
	var taken []took
	var without []string
	for _, d := range devs {
		seen := map[string]string{}
		for _, it := range page.Items {
			if it.DeviceID != d.ID || !slices.Contains(acceptable, it.Field) || len(in.Fields) > 0 && !slices.Contains(in.Fields, it.Field) {
				continue
			}
			// Several addresses were seen: which one is the host's is not said, so it is left
			// unless it was asked for by name, where the API says so.
			if it.Field == "host_ip" && strings.Contains(it.Observed, ",") && len(in.Fields) == 0 {
				continue
			}
			seen[it.Field] = it.Observed
		}
		if len(seen) == 0 {
			without = append(without, d.Name)
			continue
		}
		items = append(items, map[string]any{"device_id": d.ID, "version": d.Version, "seen": seen})
		taken = append(taken, took{d.Name, seen})
	}
	if len(items) == 0 {
		return nil, wrong("devices", "None of these devices has drift that can be accepted: "+few(without, func(s string) string { return s })+".")
	}
	if err := c.post(ctx, "/drift/accept", map[string]any{"items": items}, nil); err != nil {
		return nil, err
	}
	head := []any{"accepted_on", len(taken)}
	if len(without) > 0 {
		head = append(head, "without_drift", without)
	}
	return &list{head: head, total: -1, rows: rows(taken)}, nil
}

type listMaintenanceInput struct {
	Device string `json:"device,omitempty" doc:"Only those that cover this device, by name or id."`
	Past   bool   `json:"past,omitempty" doc:"Also those that are over."`
	Limit  int    `json:"limit,omitempty" minimum:"1" maximum:"500" default:"100"`
}

// quietRow is a quiet time in an answer.
type quietRow struct {
	ID        int64  `json:"id"`
	State     string `json:"state"`
	Scope     string `json:"scope"`
	Name      string `json:"name"`
	Place     string `json:"place"`
	StartsAt  string `json:"starts_at"`
	EndsAt    string `json:"ends_at"`
	Reason    string `json:"reason"`
	CreatedBy string `json:"created_by"`
	// WorkOrders are those still to be done in it.
	WorkOrders []workRef `json:"work_orders,omitempty"`
}

// workRef is a work order by its id and title.
type workRef struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

func listMaintenance(ctx context.Context, c *call, in *listMaintenanceInput) (any, error) {
	at := Scope{Device: in.Device}
	device, _, _, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	if in.Limit == 0 {
		in.Limit = 100
	}
	var page paged[quietRow]
	if err := c.get(ctx, "/quiet-times", query("device", num(device), "past", yes(in.Past), "limit", num(in.Limit)), &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items), narrow: "limit and device"}, nil
}

type addMaintenanceInput struct {
	Scope
	Everything bool   `json:"everything,omitempty" doc:"Cover the whole installation, instead of a device, a rack or a room."`
	Until      string `json:"until" doc:"When it ends: how long, as 2h or 3d, or a time, as 2026-12-01T18:00:00Z."`
	From       string `json:"from,omitempty" doc:"When it starts, written the same way, counted from now; now when left out."`
	Reason     string `json:"reason,omitempty" maxLength:"500"`
}

func addMaintenance(ctx context.Context, c *call, in *addMaintenanceInput) (any, error) {
	device, rack, room, err := in.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for name, id := range map[string]int64{"device_id": device, "rack_id": rack, "room_id": room} {
		if id > 0 {
			body[name] = id
		}
	}
	if in.Everything && len(body) > 0 || !in.Everything && len(body) != 1 {
		return nil, wrong("", "Give one of device, rack, room and everything.")
	}
	start := time.Now()
	if in.From != "" {
		if start, err = moment("from", in.From, start, true); err != nil {
			return nil, err
		}
		body["starts_at"] = start.UTC().Format(time.RFC3339)
	}
	// How long it lasts counts from its start.
	end, err := moment("until", in.Until, start, true)
	if err != nil {
		return nil, err
	}
	body["ends_at"] = end.UTC().Format(time.RFC3339)
	if in.Reason != "" {
		body["reason"] = in.Reason
	}
	var out quietRow
	if err := c.post(ctx, "/quiet-times", body, &out); err != nil {
		return nil, err
	}
	return map[string]any{"added": out}, nil
}

type endMaintenanceInput struct {
	ID int64 `json:"id" minimum:"1" doc:"The quiet time's id, from list_maintenance."`
}

func endMaintenance(ctx context.Context, c *call, in *endMaintenanceInput) (any, error) {
	// Read first: one that has not started is gone once it is ended.
	var was quietRow
	if err := c.get(ctx, byID("/quiet-times", in.ID), nil, &was); err != nil {
		return nil, err
	}
	if err := c.post(ctx, byID("/quiet-times", in.ID, "/end"), nil, nil); err != nil {
		return nil, err
	}
	out := map[string]any{"ended": in.ID}
	if was.State == "coming" && len(was.WorkOrders) > 0 {
		out["work_orders_keep_its_time"] = was.WorkOrders
	}
	return out, nil
}

type listAlertsInput struct {
	Channel string `json:"channel,omitempty" doc:"Only the messages of this channel, by name or id."`
	State   string `json:"state,omitempty" enum:"waiting,sent,failed"`
	Before  int64  `json:"before,omitempty" minimum:"1" doc:"Only messages older than this id: next in the last answer says which."`
	Limit   int    `json:"limit,omitempty" minimum:"1" maximum:"500" default:"30"`
}

// channelRow is an alert channel in an answer.
type channelRow struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Enabled    bool     `json:"enabled"`
	Level      string   `json:"level"`
	After      int64    `json:"after_minutes"`
	Codes      []string `json:"codes"`
	Waiting    int64    `json:"waiting"`
	LastSentAt string   `json:"last_sent_at"`
	LastError  string   `json:"last_error"`
	LastDetail string   `json:"last_detail"`
}

// sendRow is a message in an answer.
type sendRow struct {
	ID          int64  `json:"id"`
	ChannelName string `json:"channel_name"`
	State       string `json:"state"`
	Title       string `json:"title"`
	CreatedAt   string `json:"created_at"`
	DoneAt      string `json:"done_at"`
	Attempts    int64  `json:"attempts"`
	Status      *int64 `json:"status"`
	Error       string `json:"error"`
	Detail      string `json:"detail"`
}

func listAlerts(ctx context.Context, c *call, in *listAlertsInput) (any, error) {
	var channels paged[channelRow]
	if err := c.get(ctx, "/alert-channels", nil, &channels); err != nil {
		return nil, err
	}
	if in.Limit == 0 {
		in.Limit = 30
	}
	q := query("state", in.State, "before", num(in.Before), "limit", num(in.Limit))
	if in.Channel != "" {
		ch, err := channelOf(in.Channel, channels.Items)
		if err != nil {
			return nil, err
		}
		q.Set("channel", num(ch.ID))
	}
	var sends paged[sendRow]
	if err := c.get(ctx, "/alert-sends", q, &sends); err != nil {
		return nil, err
	}
	return &list{head: []any{"channels", channels.Items}, total: -1, rows: rows(sends.Items), narrow: "limit, channel and state",
		before: func(i int) int64 { return sends.Items[i].ID }, more: len(sends.Items) == in.Limit}, nil
}

// channelOf finds an alert channel by its name or id.
func channelOf(name string, all []channelRow) (*channelRow, error) {
	return pick("channel", "alert channel", name, all, func(r *channelRow) int64 { return r.ID },
		func(r *channelRow) bool { return same(r.Name, strings.TrimSpace(name)) }, func(r *channelRow) string { return r.Name })
}

type testAlertInput struct {
	Channel string `json:"channel" doc:"The channel, by name or id, from list_alerts."`
}

func testAlertChannel(ctx context.Context, c *call, in *testAlertInput) (any, error) {
	var channels paged[channelRow]
	if err := c.get(ctx, "/alert-channels", nil, &channels); err != nil {
		return nil, err
	}
	ch, err := channelOf(in.Channel, channels.Items)
	if err != nil {
		return nil, err
	}
	var out sendRow
	if err := c.post(ctx, byID("/alert-channels", ch.ID, "/test"), nil, &out); err != nil {
		return nil, err
	}
	return map[string]any{"message": out}, nil
}
