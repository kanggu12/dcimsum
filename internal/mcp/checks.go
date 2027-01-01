package mcp

import (
	"context"
)

// checkTools go through a rack at the rack, as a person with a phone does on the page, and settle
// what a check found.
func checkTools() []*tool {
	return []*tool{
		define("list_rack_checks", "List checks of racks",
			"Lists checks of racks done at the racks: those being done first, then the last ended first, each with what it found that is not as recorded.",
			reads, viewer, listRackChecks),
		define("racks_checked", "When racks were last checked",
			"Lists each rack with when it was last checked at the rack with every device marked, by whom, how many findings that check had, and whether it is past the days of the setting health.rack_check_days; partial is a later check that left devices not marked, which does not count.",
			reads, viewer, racksChecked),
		define("get_rack_check", "Get a check of a rack",
			"Gets a check with every mark, top to bottom, and the devices of the rack not marked.",
			reads, viewer, getRackCheck),
		define("start_rack_check", "Begin a check of a rack",
			"Begins a check of a rack, or joins the one that is being done: a rack has one check at a time.",
			repeats, operator, startRackCheck),
		define("mark_rack_device", "Mark a device in a check",
			"Says of a device of the rack whether it is there as recorded, missing, or there but different; different takes the serial on its label or a note. A device marked already is marked again.",
			repeats, operator, markRackDevice),
		define("add_rack_check_found", "Add a device not on record",
			"Adds to an open check a device that is in the rack and not on record: where it is, its model and serial as read.",
			0, operator, addRackCheckFound),
		define("unmark_rack_device", "Take a mark back",
			"Takes a mark of an open check back, by its id from get_rack_check: the device is to mark again, or one added is not there after all.",
			destroys, operator, unmarkRackDevice),
		define("end_rack_check", "End a check",
			"Ends a check, which keeps who ended it, when and what it found. rest as_recorded marks the devices not marked yet as there as recorded, and rest leave leaves them not marked, which makes the check partial; without rest a check with devices not marked is not ended.",
			0, operator, endRackCheck),
		define("delete_rack_check", "Delete a check being done",
			"Deletes a check that is being done, with its marks. One that was ended is the record of what was found, and stays.",
			destroys, operator, deleteRackCheck),
		define("settle_rack_finding", "Settle a finding of a check",
			"Settles a finding of an ended check: serial puts the serial read from the label into the device's record, added names the device added to the records for one not on record, left changes nothing.",
			0, operator, settleRackFinding),
	}
}

// checkRow is a check in an answer.
type checkRow struct {
	ID         int64     `json:"id"`
	Version    int64     `json:"version"`
	RackName   string    `json:"rack_name"`
	StartedBy  string    `json:"started_by"`
	EndedAt    *string   `json:"ended_at"`
	EndedBy    string    `json:"ended_by"`
	Unmarked   int64     `json:"unmarked"`
	AsRecorded int64     `json:"as_recorded"`
	Missing    int64     `json:"missing"`
	Different  int64     `json:"different"`
	Added      int64     `json:"added"`
	Open       int64     `json:"open"`
	Findings   []markRow `json:"findings"`
	Items      []markRow `json:"items,omitempty"`
	ToCheck    []struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		PositionU *int64 `json:"position_u"`
		HeightU   int64  `json:"height_u"`
		Model     string `json:"model"`
		Serial    string `json:"serial"`
	} `json:"to_check,omitempty"`
}

// markRow is a mark of a check in an answer.
type markRow struct {
	ID             int64  `json:"id"`
	Version        int64  `json:"version"`
	DeviceID       *int64 `json:"device_id"`
	Verdict        string `json:"verdict"`
	Name           string `json:"name"`
	PositionU      *int64 `json:"position_u"`
	HeightU        int64  `json:"height_u"`
	Model          string `json:"model,omitempty"`
	Serial         string `json:"serial,omitempty"`
	RecordedSerial string `json:"recorded_serial,omitempty"`
	// StillRecorded says of a device missing whether the records still put it where it was not found.
	StillRecorded bool    `json:"still_recorded,omitempty"`
	Note          string  `json:"note,omitempty"`
	MarkedBy      string  `json:"marked_by"`
	SettledAt     *string `json:"settled_at"`
	SettledBy     string  `json:"settled_by,omitempty"`
	SettledHow    string  `json:"settled_how,omitempty"`
}

type listRackChecksInput struct {
	Rack      string `json:"rack,omitempty" doc:"Only the checks of this rack, by name, ROOM/RACK or id."`
	Device    string `json:"device,omitempty" doc:"Only the checks that found something of this device not as recorded, by name or id."`
	State     string `json:"state,omitempty" enum:"open,done" doc:"open: being done; done: ended."`
	Found     bool   `json:"found,omitempty" doc:"Only those that found something not as recorded."`
	Unsettled bool   `json:"unsettled,omitempty" doc:"Only those with a finding not settled yet."`
	Pages
}

func listRackChecks(ctx context.Context, c *call, in *listRackChecksInput) (any, error) {
	var rack int64
	if in.Rack != "" {
		r, err := c.rack(ctx, "rack", in.Rack)
		if err != nil {
			return nil, err
		}
		rack = r.ID
	}
	var device int64
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		device = d.ID
	}
	var page paged[checkRow]
	if err := c.get(ctx, "/rack-checks", query("rack", num(rack), "device", num(device), "state", in.State, "found", yes(in.Found), "unsettled", yes(in.Unsettled),
		"limit", num(min(in.size(), 500)), "offset", num(in.Offset)), &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items), offset: in.Offset, narrow: "rack, device, state, found and unsettled"}, nil
}

type racksCheckedInput struct {
	Overdue bool `json:"overdue,omitempty" doc:"Only the racks past health.rack_check_days."`
}

func racksChecked(ctx context.Context, c *call, in *racksCheckedInput) (any, error) {
	type checked struct {
		RackName string  `json:"rack_name"`
		CheckID  *int64  `json:"check_id"`
		EndedAt  *string `json:"ended_at"`
		EndedBy  string  `json:"ended_by"`
		Found    int64   `json:"found"`
		Open     int64   `json:"open"`
		Checking *int64  `json:"checking"`
		Overdue  bool    `json:"overdue"`
		// A check ended later with devices not marked: not the rack's last check, but said.
		Partial *struct {
			CheckID  int64  `json:"check_id"`
			EndedAt  string `json:"ended_at"`
			EndedBy  string `json:"ended_by"`
			Unmarked int64  `json:"unmarked"`
		} `json:"partial,omitempty"`
	}
	var page paged[checked]
	if err := c.get(ctx, "/rack-checks/racks", nil, &page); err != nil {
		return nil, err
	}
	out := []checked{}
	for _, r := range page.Items {
		if !in.Overdue || r.Overdue {
			out = append(out, r)
		}
	}
	return &list{total: int64(len(out)), rows: rows(out), narrow: "overdue"}, nil
}

type rackCheckInput struct {
	Check int64 `json:"check" minimum:"1" doc:"The check's id, from list_rack_checks or start_rack_check."`
}

func getRackCheck(ctx context.Context, c *call, in *rackCheckInput) (any, error) {
	var out checkRow
	if err := c.get(ctx, byID("/rack-checks", in.Check), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type startRackCheckInput struct {
	Rack string `json:"rack" doc:"The rack, by name, ROOM/RACK or id."`
}

func startRackCheck(ctx context.Context, c *call, in *startRackCheckInput) (any, error) {
	r, err := c.rack(ctx, "rack", in.Rack)
	if err != nil {
		return nil, err
	}
	var out checkRow
	if err := c.post(ctx, "/rack-checks", map[string]any{"rack_id": r.ID}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type markRackDeviceInput struct {
	Check   int64  `json:"check" minimum:"1" doc:"The check's id."`
	Device  string `json:"device" doc:"The device, by name or id."`
	Verdict string `json:"verdict" enum:"as_recorded,missing,different"`
	Serial  string `json:"serial,omitempty" maxLength:"200" doc:"different: the serial on its label."`
	Note    string `json:"note,omitempty" maxLength:"10000" doc:"What is not as recorded."`
}

func markRackDevice(ctx context.Context, c *call, in *markRackDeviceInput) (any, error) {
	d, err := c.device(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	// A device marked already is marked again from its mark as it is now.
	var ch checkRow
	if err := c.get(ctx, byID("/rack-checks", in.Check), nil, &ch); err != nil {
		return nil, err
	}
	var version int64
	for _, m := range ch.Items {
		if m.DeviceID != nil && *m.DeviceID == d.ID {
			version = m.Version
		}
	}
	var out markRow
	body := map[string]any{"verdict": in.Verdict, "serial": in.Serial, "note": in.Note}
	if err := c.send(ctx, "PUT", byID("/rack-checks", in.Check, "/marks/", num(d.ID)), nil, version, body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type addRackCheckFoundInput struct {
	Check     int64  `json:"check" minimum:"1" doc:"The check's id."`
	PositionU int64  `json:"position_u,omitempty" minimum:"1" maximum:"100" doc:"The lowest unit it takes; left out for one in no unit."`
	HeightU   int64  `json:"height_u,omitempty" minimum:"1" maximum:"100" doc:"How many units it takes; 1 when left out."`
	Model     string `json:"model,omitempty" maxLength:"200"`
	Serial    string `json:"serial,omitempty" maxLength:"200"`
	Note      string `json:"note,omitempty" maxLength:"10000"`
}

func addRackCheckFound(ctx context.Context, c *call, in *addRackCheckFoundInput) (any, error) {
	body := map[string]any{"height_u": max(in.HeightU, 1), "model": in.Model, "serial": in.Serial, "note": in.Note}
	if in.PositionU != 0 {
		body["position_u"] = in.PositionU
	}
	var out markRow
	if err := c.post(ctx, byID("/rack-checks", in.Check, "/found"), body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type rackMarkInput struct {
	Check int64 `json:"check" minimum:"1" doc:"The check's id."`
	Mark  int64 `json:"mark" minimum:"1" doc:"The mark's id, from get_rack_check."`
}

// markOf is a mark of a check as it is now.
func markOf(ctx context.Context, c *call, check, id int64) (*markRow, error) {
	var ch checkRow
	if err := c.get(ctx, byID("/rack-checks", check), nil, &ch); err != nil {
		return nil, err
	}
	for i := range ch.Items {
		if ch.Items[i].ID == id {
			return &ch.Items[i], nil
		}
	}
	return nil, wrong("mark", "The check has no mark "+num(id)+".")
}

func unmarkRackDevice(ctx context.Context, c *call, in *rackMarkInput) (any, error) {
	m, err := markOf(ctx, c, in.Check, in.Mark)
	if err != nil {
		return nil, err
	}
	if err := c.send(ctx, "DELETE", byID("/rack-checks", in.Check, "/items/", num(m.ID)), nil, m.Version, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"taken_back": m}, nil
}

type endRackCheckInput struct {
	Check int64  `json:"check" minimum:"1" doc:"The check's id."`
	Rest  string `json:"rest,omitempty" enum:"as_recorded,leave" doc:"What becomes of the devices not marked yet: as_recorded marks them as there as recorded; leave leaves them not marked, and the check is partial: it does not count as the rack checked."`
}

func endRackCheck(ctx context.Context, c *call, in *endRackCheckInput) (any, error) {
	body := map[string]any{}
	if in.Rest != "" {
		body["rest"] = in.Rest
	}
	var out checkRow
	if err := c.post(ctx, byID("/rack-checks", in.Check, "/end"), body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func deleteRackCheck(ctx context.Context, c *call, in *rackCheckInput) (any, error) {
	var ch checkRow
	if err := c.get(ctx, byID("/rack-checks", in.Check), nil, &ch); err != nil {
		return nil, err
	}
	if err := c.send(ctx, "DELETE", byID("/rack-checks", in.Check), nil, ch.Version, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": map[string]any{"id": ch.ID, "rack_name": ch.RackName}}, nil
}

type settleRackFindingInput struct {
	Check  int64  `json:"check" minimum:"1" doc:"The check's id."`
	Mark   int64  `json:"mark" minimum:"1" doc:"The finding's id, from get_rack_check or list_rack_checks."`
	How    string `json:"how" enum:"serial,added,left"`
	Device string `json:"device,omitempty" doc:"added: the device added to the records for it, by name or id."`
}

func settleRackFinding(ctx context.Context, c *call, in *settleRackFindingInput) (any, error) {
	m, err := markOf(ctx, c, in.Check, in.Mark)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"how": in.How}
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		body["device_id"] = d.ID
	}
	var out markRow
	if err := c.send(ctx, "POST", byID("/rack-checks", in.Check, "/items/", num(m.ID), "/settle"), nil, m.Version, body, &out); err != nil {
		return nil, err
	}
	return out, nil
}
