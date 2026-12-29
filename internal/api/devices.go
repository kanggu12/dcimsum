package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/drift"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// DeviceFilters are what a list of devices is narrowed by, the same for the list and for the files
// made of it.
type DeviceFilters struct {
	Q       string   `query:"q" maxLength:"200" doc:"Text found in the name, addresses, serials, tags, description, or what collection saw (hostname, MAC, any interface address)."`
	Status  []string `query:"status" maxItems:"6" uniqueItems:"true" enum:"active,planned,staged,offline,decommissioning,failed"`
	Kind    []string `query:"kind" maxItems:"9" uniqueItems:"true" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other"`
	Role    int64    `query:"role" minimum:"0"`
	Team    int64    `query:"team" minimum:"0" doc:"Only devices of this team: its own, and those in its racks that are of no other."`
	NoTeam  bool     `query:"no_team" doc:"Only devices of no team."`
	Room    int64    `query:"room" minimum:"0"`
	Rack    int64    `query:"rack" minimum:"0"`
	Tag     string   `query:"tag" maxLength:"100"`
	Drift   bool     `query:"drift" doc:"Only devices whose record disagrees with what collection saw."`
	Failing bool     `query:"failing" doc:"Only devices whose last collection failed."`
	Health  string   `query:"health" enum:",ok,warning,critical,unknown" doc:"Only devices in one state of health; unknown is those nothing was read of in the last day."`
	Issue   string   `query:"issue" maxLength:"40" doc:"Only devices with an open fault of this kind, by its code in /issues."`
	Never   bool     `query:"never" doc:"Only devices set to be collected that never were, of those that have a way to be read."`
	Cluster int64    `query:"cluster" minimum:"0" doc:"Only devices that are nodes of this cluster."`
	Node    string   `query:"node" enum:",down,firing,drained,unknown,ready,none" doc:"Only devices that a cluster says are in this state; none is those that are no node of any."`
	// Unconfirmed is the list an admin works through: the devices collection sends nothing to.
	Unconfirmed bool    `query:"unconfirmed" doc:"Only devices that wait for an admin to confirm how they are reached."`
	CollectOff  bool    `query:"collect_off" doc:"Only devices that are not collected on the schedule."`
	AccessPath  int64   `query:"access_path" minimum:"0" doc:"Only devices that are reached on this access path, they or their BMCs."`
	Gateway     int64   `query:"gateway" minimum:"0" doc:"Only devices that are reached through this gateway, they or their BMCs."`
	Power       string  `query:"power" enum:",on,off,unknown"`
	Unplaced    bool    `query:"unplaced" doc:"Only devices in no rack."`
	Mounted     bool    `query:"mounted" doc:"Only devices in units of a rack: not those outside any, nor those beside the units, as an upright PDU."`
	IDs         []int64 `query:"id" maxItems:"5000" doc:"Only these devices, at most 5000."`
	Sort        string  `query:"sort" doc:"A field to sort by, with - in front for the other way: name, -updated_at, rack, team, status, kind, host_ip, warranty, support; or how the device is doing: -cpu, -memory, -disk, -gpu, -power, -inlet, -health, -cluster, seen; or a custom field by its key, as field.cost_center."`
	// By the days of their lives (life.go).
	LifeFilters
	// By their custom fields (fields.go).
	FieldFilters
}

func (in *DeviceFilters) filter() (store.DeviceFilter, error) {
	fields, err := store.ParseFieldFilters(in.Field)
	return store.DeviceFilter{Fields: fields, Q: in.Q, Status: in.Status, Kind: in.Kind, RoleID: in.Role, TeamID: in.Team, NoTeam: in.NoTeam, RoomID: in.Room, RackID: in.Rack,
		Tag: in.Tag, Drift: in.Drift, Failing: in.Failing, Health: in.Health, Issue: in.Issue, Cluster: in.Cluster, Node: in.Node, Never: in.Never, Unconfirmed: in.Unconfirmed, CollectOff: in.CollectOff, AccessPathID: in.AccessPath, GatewayID: in.Gateway, Power: in.Power, Unplaced: in.Unplaced, Mounted: in.Mounted, IDs: in.IDs,
		WarrantyWithin: in.WarrantyWithin, WarrantyMonth: in.WarrantyMonth, WarrantyEnded: in.WarrantyEnded, SupportEnded: in.SupportEnded, Sort: in.Sort}, err
}

// DevicesInput filters and sorts the device list.
type DevicesInput struct {
	DeviceFilters
	Limit  int `query:"limit" minimum:"1" maximum:"5000" default:"500"`
	Offset int `query:"offset" minimum:"0"`
}

// DeviceWriteInput is a new or replaced device.
type DeviceWriteInput struct {
	ID      int64  `path:"id" minimum:"1"`
	IfMatch string `header:"If-Match" doc:"The version the change is made from. Required."`
	Force   bool   `query:"force" doc:"Place the device even where it overlaps another; both are kept and shown overlapping."`
	Body    model.DeviceInput
	RawBody []byte
}

// DeviceCreateInput is a new device.
type DeviceCreateInput struct {
	Force bool `query:"force" doc:"Place the device even where it overlaps another, or where units are reserved for something else."`
	// Reservation is what the device comes for.
	Reservation int64 `query:"reservation" minimum:"0" doc:"The reservation of units that the device comes for: it takes its units out of it, and the last device ends it."`
	Body        model.DeviceInput
	RawBody     []byte
}

// switchesOn turns on the device's switches that are on unless said otherwise, when the request
// left them out. (A default in the schema would not do: the API's decoder fills a default in
// over a false that was sent, and false is the point of these.) For the same reason it puts back
// a height of 0 that was sent, which the decoder took for one left out and made 1.
func switchesOn(raw []byte, in *model.DeviceInput) {
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return
	}
	if _, ok := keys["full_depth"]; !ok {
		in.FullDepth = true
	}
	if _, ok := keys["collect_enabled"]; !ok {
		in.CollectEnabled = true
	}
	var height *int64
	if json.Unmarshal(keys["height_u"], &height) == nil && height != nil && *height == 0 {
		in.HeightU = 0
	}
}

// DeviceDeleteInput deletes a device.
type DeviceDeleteInput struct {
	ID         int64  `path:"id" minimum:"1"`
	IfMatch    string `header:"If-Match" doc:"The version being deleted. Required."`
	WithCables bool   `query:"with_cables" doc:"Delete its cables too; without this a device with cables is not deleted."`
}

// DeviceFacts is what collection saw on a device.
type DeviceFacts struct {
	Facts   []model.Fact        `json:"facts" nullable:"false"`
	Missing []model.FactMissing `json:"missing" nullable:"false"`
	// Addresses and Neighbors are the interfaces' addresses and the LLDP neighbors.
	Neighbors []model.ObservedNeighbor `json:"neighbors" nullable:"false"`
	Drift     []model.DriftItem        `json:"drift" nullable:"false"`
}

func (s *Server) registerDevices(api huma.API) {
	huma.Register(api, op("listDevices", http.MethodGet, "/devices", viewer, "List devices", "Devices"),
		func(ctx context.Context, in *DevicesInput) (*List[model.Device], error) {
			f, err := in.filter()
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			f.Limit, f.Offset = in.Limit, in.Offset
			items, total, err := s.store.ListDevices(ctx, s.store.Read(), f)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			if items == nil {
				items = []model.Device{}
			}
			return &List[model.Device]{Body: Page[model.Device]{Items: items, Total: total}}, nil
		})

	(&resource[model.DeviceInput, model.Device]{
		entity: "device", noun: "Device", path: "/devices", tag: "Devices",
		get: s.store.GetDevice, version: func(v *model.Device) int64 { return v.Version }, read: viewer,
	}).register(s, api)

	cd := op("createDevice", http.MethodPost, "/devices", operator, "Create a device", "Devices")
	cd.DefaultStatus = http.StatusCreated
	huma.Register(api, cd, func(ctx context.Context, in *DeviceCreateInput) (*One[model.Device], error) {
		switchesOn(in.RawBody, &in.Body)
		var out *model.Device
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			var id int64
			create := func(ctx context.Context) (err error) {
				id, err = s.store.CreateDevice(ctx, tx, &in.Body, in.Force)
				return err
			}
			var ended []int64
			if in.Reservation != 0 {
				ended = []int64{in.Reservation}
			}
			if err := s.comeFor(ctx, tx, ended, []*int64{in.Body.RackID}, create); err != nil {
				return nil, err
			}
			var err error
			if out, err = s.store.GetDevice(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "device", ID: id, Summary: out.Name, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.Device]{ETag: etag(out.Version), Body: out}, nil
	})

	huma.Register(api, op("updateDevice", http.MethodPut, "/devices/{id}", operator, "Replace a device", "Devices"),
		func(ctx context.Context, in *DeviceWriteInput) (*One[model.Device], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			switchesOn(in.RawBody, &in.Body)
			var out *model.Device
			lost := &store.KindTies{}
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.store.GetDevice(ctx, store.Seen(tx), in.ID)
				if err != nil {
					return nil, err
				}
				if before.Kind != in.Body.Kind {
					if lost, err = s.store.TiesLost(ctx, tx, in.ID, in.Body.Kind); err != nil {
						return nil, err
					}
				}
				if err := s.store.UpdateDevice(ctx, tx, in.ID, version, &in.Body, in.Force); err != nil {
					return nil, err
				}
				if out, err = s.store.GetDevice(ctx, store.Seen(tx), in.ID); err != nil {
					return nil, err
				}
				// What its kind held it to is let go of in the same write, each with its own entry.
				if lost.Circuit != nil {
					if err := s.audit(ctx, tx, &edit{Action: "circuit", Entity: "device", ID: in.ID, Summary: out.Name,
						Before: map[string]*int64{"circuit_id": lost.Circuit}, After: map[string]*int64{"circuit_id": nil}}); err != nil {
						return nil, err
					}
				}
				for _, o := range lost.Objects {
					if err := s.audit(ctx, tx, &edit{Action: "update", Entity: "room_object", ID: o.ID, Summary: o.Name,
						Before: map[string]*int64{"device_id": &in.ID}, After: map[string]*int64{"device_id": nil}}); err != nil {
						return nil, err
					}
				}
				return &edit{Action: "update", Entity: "device", ID: in.ID, Summary: out.Name, Before: before, After: out}, nil
			})
			if err != nil {
				return nil, err
			}
			if lost.Circuit != nil {
				s.events.Changed("power_circuit", *lost.Circuit)
			}
			for _, o := range lost.Objects {
				s.events.Changed("room_object", o.ID)
			}
			return &One[model.Device]{ETag: etag(out.Version), Body: out}, nil
		})

	dd := op("deleteDevice", http.MethodDelete, "/devices/{id}", operator, "Delete a device", "Devices")
	dd.DefaultStatus = http.StatusNoContent
	huma.Register(api, dd, func(ctx context.Context, in *DeviceDeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetDevice(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.DeleteDevice(ctx, tx, in.ID, version, in.WithCables); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "device", ID: in.ID, Summary: before.Name, Before: before}, nil
		})
		return nil, err
	})

	type DeleteManyInput struct {
		Body struct {
			Items      []BulkItem `json:"items" minItems:"1" maxItems:"5000" nullable:"false"`
			WithCables bool       `json:"with_cables,omitempty" doc:"Delete their cables too; without this nothing is deleted when one of them has cables."`
		}
	}
	many := op("deleteDevices", http.MethodPost, "/devices/delete", operator, "Delete many devices at once, all of them or none", "Devices")
	many.DefaultStatus = http.StatusNoContent
	huma.Register(api, many, func(ctx context.Context, in *DeleteManyInput) (*Empty, error) {
		items, err := oneEach(in.Body.Items)
		if err != nil {
			return nil, err
		}
		ids := make([]int64, len(items))
		err = s.store.Write(ctx, func(tx *sql.Tx) error {
			var conflicts []LayoutConflict
			var cables []store.Ref
			var gone []model.Device
			for i, it := range items {
				ids[i] = it.ID
				d, err := s.store.GetDevice(ctx, store.Seen(tx), it.ID)
				if err != nil {
					return err
				}
				if d.Version != it.Version {
					conflicts = append(conflicts, LayoutConflict{Entity: "device", ID: it.ID, Current: d})
					continue
				}
				gone = append(gone, *d)
				if !in.Body.WithCables {
					c, err := s.store.DeviceCables(ctx, tx, it.ID)
					if err != nil {
						return err
					}
					cables = append(cables, c...)
				}
			}
			if len(conflicts) > 0 {
				p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these devices in the meantime. Nothing was deleted.")
				p.Current = conflicts
				return p
			}
			// One cable between two of them is one thing in the way.
			if cables = uniq(cables); len(cables) > 0 {
				return &store.InUseError{Detail: "the devices have cables; delete them with them, or first", Blockers: cables}
			}
			before := make([]any, len(gone))
			for i, d := range gone {
				if err := s.store.DeleteDevice(ctx, tx, d.ID, d.Version, true); err != nil {
					return err
				}
				before[i] = d
			}
			return s.audit(ctx, tx, &edit{Action: "delete", Entity: "device", ID: soleDevice(gone), Summary: deviceNames(gone), Before: before})
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.events.ChangedAll("device", ids)
		s.audited()
		return nil, nil
	})

	huma.Register(api, op("getDeviceFacts", http.MethodGet, "/devices/{id}/facts", viewer, "What collection saw on a device", "Devices"),
		func(ctx context.Context, in *IDInput) (*struct{ Body DeviceFacts }, error) {
			q := s.store.Read()
			if _, err := s.store.GetDevice(ctx, q, in.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
			var out DeviceFacts
			var err error
			if out.Facts, err = s.store.ListFacts(ctx, q, in.ID); err == nil {
				if out.Missing, err = s.store.ListMissing(ctx, q, in.ID); err == nil {
					if out.Neighbors, err = s.store.ListNeighbors(ctx, q, in.ID); err == nil {
						out.Drift, err = s.store.ListDrift(ctx, q, in.ID)
					}
				}
			}
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out.Facts, out.Missing = nonNil(out.Facts), nonNil(out.Missing)
			out.Neighbors, out.Drift = nonNil(out.Neighbors), nonNil(out.Drift)
			if !s.seesPrivate(ctx, in.ID) {
				for i := range out.Facts {
					out.Facts[i].Value = model.RawJSON(facts.WithoutPrivate(out.Facts[i].Key, out.Facts[i].Value))
				}
			}
			return &struct{ Body DeviceFacts }{Body: out}, nil
		})

	type ChangesInput struct {
		ID     int64  `path:"id" minimum:"1"`
		Key    string `query:"key" maxLength:"60" doc:"Only the changes of one fact."`
		Before int64  `query:"before" minimum:"0" doc:"Only changes with an id below this, for the next page."`
		Limit  int    `query:"limit" minimum:"1" maximum:"1000" default:"200"`
	}
	huma.Register(api, op("listDeviceChanges", http.MethodGet, "/devices/{id}/changes", viewer, "History of what collection saw change on a device", "Devices"),
		func(ctx context.Context, in *ChangesInput) (*List[model.FactChange], error) {
			v, err := s.store.ListFactChanges(ctx, s.store.Read(), in.ID, in.Key, in.Before, in.Limit)
			if err == nil && !s.seesPrivate(ctx, in.ID) {
				// The history holds the same rows as the facts, so it leaves out the same.
				for i := range v {
					v[i].OldValue = model.RawJSON(facts.WithoutPrivate(v[i].Key, v[i].OldValue))
					v[i].NewValue = model.RawJSON(facts.WithoutPrivate(v[i].Key, v[i].NewValue))
				}
			}
			return listOf(s, ctx, v, err)
		})

	type RunsInput struct {
		ID      int64  `path:"id" minimum:"1"`
		Limit   int    `query:"limit" minimum:"1" maximum:"1000" default:"100"`
		Source  string `query:"source" enum:",ssh,bmc,snmp" doc:"Only the runs of one way."`
		Scope   string `query:"scope" enum:",full,status" doc:"Only the runs that read everything, or only the short ones."`
		Outcome string `query:"outcome" enum:",ok,partial,failed"`
		Before  int64  `query:"before" minimum:"0" doc:"Only runs older than this id, for the next page."`
		Last    bool   `query:"last" doc:"Only the last finished run of each way, whatever else there is."`
	}
	huma.Register(api, op("listDeviceRuns", http.MethodGet, "/devices/{id}/runs", viewer, "Collection runs of a device", "Devices"),
		func(ctx context.Context, in *RunsInput) (*List[model.Run], error) {
			v, err := s.store.ListRuns(ctx, s.store.Read(), store.RunFilter{DeviceID: in.ID, Source: in.Source, Scope: in.Scope, Outcome: in.Outcome, Before: in.Before, Last: in.Last, Limit: in.Limit})
			return listOf(s, ctx, v, err)
		})

	type MACsInput struct {
		ID     int64  `path:"id" minimum:"1"`
		Q      string `query:"q" maxLength:"100" doc:"Only those with this in the address or the port."`
		Limit  int    `query:"limit" minimum:"1" maximum:"10000" default:"1000"`
		Offset int    `query:"offset" minimum:"0"`
	}
	mo := op("listDeviceMACs", http.MethodGet, "/devices/{id}/macs", viewer, "The MAC addresses a switch has learned at its ports", "Network")
	mo.Description += " As the last full read over SNMP had them. A port with more than 64 is the way to other switches: its addresses are not listed here, and the fact switch.macs says how many there are."
	huma.Register(api, mo, func(ctx context.Context, in *MACsInput) (*List[model.LearnedMAC], error) {
		if _, err := s.store.GetDevice(ctx, s.store.Read(), in.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		v, err := s.store.ListMACs(ctx, s.store.Read(), in.ID, in.Q)
		return pageOf(s, ctx, v, err, in.Limit, in.Offset)
	})

	type RawInput struct {
		ID     int64  `path:"id" minimum:"1"`
		Source string `path:"source" enum:"ssh,redfish,ipmi,snmp"`
		Scope  string `query:"scope" enum:",full,status" doc:"The full read's output or the short read's. Without it, the full read's when there is one."`
	}
	type RawOutput struct {
		ContentType  string `header:"Content-Type"`
		LastModified string `header:"Last-Modified"`
		Body         []byte
	}
	raw := op("getDeviceRaw", http.MethodGet, "/devices/{id}/raw/{source}", operator, "The raw output of a device's last collection", "Devices")
	// Raw output can hold anything a command printed on the device, so it is not for viewers.
	huma.Register(api, raw, func(ctx context.Context, in *RawInput) (*RawOutput, error) {
		b, at, err := s.store.RawOutput(ctx, s.store.Read(), in.ID, in.Source, in.Scope)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &RawOutput{ContentType: "text/plain; charset=utf-8", LastModified: at.Time().Format(http.TimeFormat), Body: b}, nil
	})

	// The page of disagreements filters and pages here: it read every disagreement and a list of
	// devices cut at 5000 and filtered those, which showed a room with 1600 devices that disagree
	// as having none, and fetched 10 MB again on every change.
	type DriftInput struct {
		Kind   string `query:"kind" enum:",identity,hostname,address,cable,neighbor"`
		Room   int64  `query:"room" minimum:"0"`
		Limit  int    `query:"limit" minimum:"0" maximum:"1000" doc:"Devices on a page, with all their disagreements that match. 0 is every device."`
		Offset int    `query:"offset" minimum:"0" doc:"Devices to skip."`
	}
	type DriftPage struct {
		Items []model.DriftItem `json:"items" nullable:"false"`
		// Total counts the devices that match, as a page holds whole devices.
		Total int64 `json:"total" doc:"How many devices have a disagreement that matches."`
		// All is for the page's title and its filter of kinds.
		All store.DriftCounts `json:"all" doc:"Every disagreement, whatever the filters: how many, on how many devices, and by kind."`
	}
	huma.Register(api, op("listDrift", http.MethodGet, "/drift", viewer, "Every place where a record disagrees with what collection saw, device by device", "Devices"),
		func(ctx context.Context, in *DriftInput) (*struct{ Body DriftPage }, error) {
			q := s.store.Read()
			items, total, err := s.store.ListDriftPage(ctx, q, store.DriftFilter{Kind: in.Kind, RoomID: in.Room, Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			all, err := s.store.CountDrift(ctx, q)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body DriftPage }{Body: DriftPage{Items: items, Total: total, All: *all}}, nil
		})

	// The two comparisons of devices with each other are worked out from all of them each time, and
	// paged after.
	type FleetInput struct {
		Limit  int `query:"limit" minimum:"1" maximum:"1000" default:"100"`
		Offset int `query:"offset" minimum:"0"`
	}
	dp := op("listDuplicates", http.MethodGet, "/drift/duplicates", viewer, "Serials and hostnames that more than one device has", "Devices")
	dp.Description += " From the records and from what collection saw. A serial that the firmware came with and the name localhost are left out."
	huma.Register(api, dp, func(ctx context.Context, in *FleetInput) (*List[store.Duplicate], error) {
		v, err := s.store.Duplicates(ctx, s.store.Read())
		return pageOf(s, ctx, v, err, in.Limit, in.Offset)
	})
	ol := op("listOutliers", http.MethodGet, "/drift/outliers", viewer, "Devices that are not like the others of their role and model", "Devices")
	ol.Description += " Compared are the operating system, the kernel, the BIOS, the GPU driver and the memory. A group has a usual value when at least two thirds of three devices or more share it; sizes of memory within 2% are the same."
	huma.Register(api, ol, func(ctx context.Context, in *FleetInput) (*List[store.Outlier], error) {
		v, err := s.store.Outliers(ctx, s.store.Read())
		return pageOf(s, ctx, v, err, in.Limit, in.Offset)
	})

	type CompareInput struct {
		IDs       []int64 `query:"ids" required:"true" minItems:"2" maxItems:"8" uniqueItems:"true" doc:"The devices, by their ids with commas between, in the order to show them."`
		Differing bool    `query:"differing" doc:"Only the lines in which they are not alike."`
	}
	sd := op("compareDevices", http.MethodGet, "/devices/compare", viewer, "Two to eight devices beside each other", "Devices")
	sd.Description += " Line by line what is recorded of them and what was collected, with what is not like the others marked. Parts are beside each other by their place, such as the slot of a memory module. What every machine has of its own, such as a serial, is never said to differ, sizes within 2% are the same, and readings that move all the time are left out. Columns that can hold a secret are compared for operators and admins only."
	huma.Register(api, sd, func(ctx context.Context, in *CompareInput) (*struct{ Body *store.Comparison }, error) {
		v, err := s.store.Compare(ctx, s.store.Read(), in.IDs, s.seesPrivate(ctx, in.IDs...))
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if in.Differing {
			v.Rows = slices.DeleteFunc(v.Rows, func(r drift.CompareRow) bool { return !r.Differs })
		}
		return &struct{ Body *store.Comparison }{Body: v}, nil
	})

	type CollectInput struct {
		Body struct {
			DeviceIDs []int64  `json:"device_ids" minItems:"1" maxItems:"10000" nullable:"false"`
			Sources   []string `json:"sources,omitempty" enum:"ssh,bmc,snmp" doc:"The ways to collect, tried on every device named. Left out, each device is read the ways it has: over SSH when it has a host address, from its BMC when it has a BMC address, over SNMP when it is turned on for it."`
		}
	}
	type JobStarted struct {
		Body struct {
			JobID int64 `json:"job_id"`
		}
	}
	co := op("collect", http.MethodPost, "/collect", operator, "Collect from devices now", "Devices")
	co.DefaultStatus = http.StatusAccepted
	co.Description += " When one of the devices does not exist, the answer is 404 and none is collected from."
	huma.Register(api, co, func(ctx context.Context, in *CollectInput) (*JobStarted, error) {
		if s.collect == nil {
			return nil, problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server.")
		}
		// No sources is passed on as none: the manager then reads each device only the ways it
		// has, where naming both would fail a run for every way a device does not have.
		p := principal(ctx)
		if err := s.mayUse(ctx, in.Body.DeviceIDs...); err != nil {
			return nil, err
		}
		id, err := s.collect.CollectNow(store.Program(ctx), uniq(in.Body.DeviceIDs), uniq(in.Body.Sources), &p.UserID, p.Actor())
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := &JobStarted{}
		out.Body.JobID = id
		return out, nil
	})

	type CheckOutput struct {
		Body struct {
			Items []collect.ConnCheck `json:"items" nullable:"false"`
		}
	}
	ck := op("checkDeviceConnection", http.MethodPost, "/devices/{id}/check", operator, "Try the connections to a device without signing in to it", "Devices")
	ck.Description += " Opens the SSH port and the BMC's ports, through the jump hosts that collection uses, and says which answered."
	huma.Register(api, ck, func(ctx context.Context, in *IDInput) (*CheckOutput, error) {
		if s.collect == nil {
			return nil, problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server.")
		}
		items, err := s.collect.Knock(store.Program(ctx), in.ID)
		// Nothing was tried: the record lacks an address, or an admin has yet to confirm it.
		var why *collect.Error
		if errors.As(err, &why) && why.Class == collect.NotConfigured {
			return nil, problem(http.StatusConflict, "no_address", "The connection was not tried: "+why.Detail+".")
		}
		if errors.As(err, &why) && why.Class == collect.ReachUnconfirmed {
			return nil, problem(http.StatusConflict, "reach_unconfirmed", "The connection was not tried: "+why.Detail+".")
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := &CheckOutput{}
		out.Body.Items = items
		return out, nil
	})

	s.registerBulk(api)
	s.registerReach(api)
}

// registerReach declares the confirmation of how devices are reached. Collection sends the
// secrets of the credentials to a device's addresses, so a device whose addresses, ports, jump
// hosts or BMC way someone who is not an admin changed gets nothing until an admin confirms
// the change here (or makes one of their own). The same holds for a change of what the
// credential rules pick by (tags, role, room, name) that gives a device another credential.
func (s *Server) registerReach(api huma.API) {
	type ConfirmInput struct {
		Body struct {
			Items []BulkItem `json:"items" minItems:"1" maxItems:"5000" nullable:"false" doc:"The devices and the versions the admin looked at: a device changed since is not confirmed."`
		}
	}
	type ConfirmOutput struct {
		Body struct {
			Items []model.Device `json:"items" nullable:"false"`
		}
	}
	co := op("confirmDeviceReach", http.MethodPost, "/devices/reach/confirm", admin, "Confirm how devices are reached, so that collection sends them credentials again", "Devices")
	co.Description += " A device waits for this when someone who is not an admin changed its addresses, or changed its tags, role, room or name so that it gets another credential."
	co.Description += " All the devices are confirmed or none; a device at another version than the one named is a version_conflict with it as it is now."
	huma.Register(api, co, func(ctx context.Context, in *ConfirmInput) (*ConfirmOutput, error) {
		var out ConfirmOutput
		out.Body.Items = []model.Device{}
		items, err := oneEach(in.Body.Items)
		if err != nil {
			return nil, err
		}
		var conflicts []LayoutConflict
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			ids := make([]int64, len(items))
			for i, it := range items {
				ids[i] = it.ID
			}
			was, err := s.store.GetDevices(ctx, store.Seen(tx), ids)
			if err != nil {
				return nil, err
			}
			for _, it := range items {
				err = s.store.ConfirmReach(ctx, tx, it.ID, it.Version)
				var ve *store.VersionError
				if errors.As(err, &ve) {
					// Every conflict is gathered, so that the page can show them all at once.
					conflicts = append(conflicts, LayoutConflict{Entity: "device", ID: it.ID, Current: ve.Current})
					continue
				}
				if err != nil {
					return nil, err
				}
			}
			if len(conflicts) > 0 {
				p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these devices in the meantime. Nothing was confirmed.")
				p.Current = conflicts
				return nil, p
			}
			if out.Body.Items, err = s.store.GetDevices(ctx, store.Seen(tx), ids); err != nil {
				return nil, err
			}
			var before, after []any
			for i := range was {
				b, a := changedFields(&was[i], &out.Body.Items[i])
				before, after = append(before, b), append(after, a)
			}
			return &edit{Action: "reach_confirm", Entity: "device", ID: soleDevice(out.Body.Items), Summary: deviceNames(out.Body.Items), Before: before, After: after}, nil
		})
		if err != nil {
			return nil, err
		}
		s.events.ChangedAll("device", idsOf(out.Body.Items))
		return &out, nil
	})
}

// deviceNames names devices in an audit summary: how many, and the first few by name.
func deviceNames(devs []model.Device) string {
	names := make([]string, len(devs))
	for i, d := range devs {
		names[i] = d.Name
	}
	return fewNames(names, "devices")
}

// nonNil makes a nil list an empty one, so that the API sends [] and never null.
func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// uniq drops repeats, keeping the order. A collection asked for 10,000 devices looked through
// the list kept so far for each: 50 million comparisons.
func uniq[T comparable](v []T) []T {
	seen := make(map[T]bool, len(v))
	out := make([]T, 0, len(v))
	for _, x := range v {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// BulkSet is what a bulk edit changes; a field left out is not changed.
type BulkSet struct {
	Status          *string  `json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed"`
	RoleID          *int64   `json:"role_id,omitempty" minimum:"0" doc:"0 takes the role away."`
	TeamID          *int64   `json:"team_id,omitempty" minimum:"0" doc:"0 leaves them to the team of their rack."`
	AccessPathID    *int64   `json:"access_path_id,omitempty" minimum:"0" doc:"0 reaches the devices straight."`
	BMCAccessPathID *int64   `json:"bmc_access_path_id,omitempty" minimum:"0" doc:"0 reaches their BMCs straight."`
	CollectEnabled  *bool    `json:"collect_enabled,omitempty"`
	SerialLog       *bool    `json:"serial_log,omitempty" doc:"Whether what their serial ports print is kept."`
	SNMPEnabled     *bool    `json:"snmp_enabled,omitempty" doc:"Whether they are read over SNMP too, with the credential the rules give them."`
	WeightKG        *float64 `json:"weight_kg,omitempty" minimum:"0" maximum:"10000" doc:"What each weighs, in kilograms; 0 takes the weight away."`
	TagsAdd         []string `json:"tags_add,omitempty" maxItems:"50"`
	TagsRemove      []string `json:"tags_remove,omitempty" maxItems:"50"`
	// The days of their lives (life.go).
	BulkLife
	Fields model.FieldValues `json:"fields,omitempty" doc:"The custom fields to change, by their keys; null takes a value away, and those left out stay."`
}

// BulkItem is a device to change and the version the change is made from.
type BulkItem struct {
	ID      int64 `json:"id" minimum:"1"`
	Version int64 `json:"version" minimum:"1"`
}

// oneEach is the devices of a list once each. A device named twice at the same version is one
// device: it was confirmed or changed once, and then conflicted with itself. Named at two
// versions it is a mistake of the caller, said as such rather than as a conflict.
func oneEach(items []BulkItem) ([]BulkItem, error) {
	at := make(map[int64]int64, len(items))
	out := make([]BulkItem, 0, len(items))
	for i, it := range items {
		v, seen := at[it.ID]
		switch {
		case !seen:
			at[it.ID] = it.Version
			out = append(out, it)
		case v != it.Version:
			return nil, fieldProblem("items["+itoa(i)+"].version", "invalid", "Device "+itoa(int(it.ID))+" is in the list twice, at versions "+itoa(int(v))+" and "+itoa(int(it.Version))+".")
		}
	}
	return out, nil
}

// BulkResult is one device before and after.
type BulkResult struct {
	ID     int64        `json:"id"`
	Name   string       `json:"name"`
	Before model.Device `json:"before"`
	After  model.Device `json:"after"`
}

// registerBulk declares the bulk edit. With dry_run the page shows what would change before
// anything does; the real run then names the same versions, so that a device someone changed
// in between is not changed blindly. All devices change or none.
func (s *Server) registerBulk(api huma.API) {
	type BulkInput struct {
		Body struct {
			Items  []BulkItem `json:"items" minItems:"1" maxItems:"5000" nullable:"false"`
			Set    BulkSet    `json:"set"`
			DryRun bool       `json:"dry_run,omitempty"`
		}
	}
	type BulkOutput struct {
		Body struct {
			Items []BulkResult `json:"items" nullable:"false"`
		}
	}
	errDry := errors.New("dry run")
	huma.Register(api, op("bulkUpdateDevices", http.MethodPost, "/devices/bulk", operator, "Change many devices at once", "Devices"),
		func(ctx context.Context, in *BulkInput) (*BulkOutput, error) {
			var out BulkOutput
			out.Body.Items = []BulkResult{}
			items, err := oneEach(in.Body.Items)
			if err != nil {
				return nil, err
			}
			var conflicts []LayoutConflict
			ids := make([]int64, len(items))
			for i, it := range items {
				ids[i] = it.ID
			}
			err = s.store.Write(ctx, func(tx *sql.Tx) error {
				was, err := s.store.GetDevices(ctx, store.Seen(tx), ids)
				if err != nil {
					return err
				}
				// Looked at again together, once all of them are changed.
				ctx, recheck := s.store.GatherRechecks(ctx)
				for i, it := range items {
					if was[i].Version != it.Version {
						conflicts = append(conflicts, LayoutConflict{Entity: "device", ID: it.ID, Current: &was[i]})
						continue
					}
					d := applyBulk(was[i].DeviceInput, in.Body.Set)
					// Moving many devices is not a bulk edit, so placement does not change and
					// cannot newly overlap; force keeps an existing overlap from blocking the
					// rest of the change.
					if err := s.store.UpdateDevice(ctx, tx, it.ID, it.Version, &d, true); err != nil {
						return err
					}
				}
				if len(conflicts) > 0 {
					p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these devices in the meantime. Nothing was saved.")
					p.Current = conflicts
					return p
				}
				if err := recheck(tx); err != nil {
					return err
				}
				is, err := s.store.GetDevices(ctx, store.Seen(tx), ids)
				if err != nil {
					return err
				}
				for i := range is {
					out.Body.Items = append(out.Body.Items, BulkResult{ID: is[i].ID, Name: is[i].Name, Before: was[i], After: is[i]})
				}
				if in.Body.DryRun {
					// Rolling back is how a dry run leaves nothing behind, while running every
					// check the real run would.
					return errDry
				}
				// What changed on each device, from what to what, as the save of a plan records its
				// moves: which devices changed, and how, is told by the entry alone.
				var before, after []any
				var changed []model.Device
				for _, r := range out.Body.Items {
					b, a := changedFields(r.Before, r.After)
					before, after, changed = append(before, b), append(after, a), append(changed, r.After)
				}
				return s.audit(ctx, tx, &edit{Action: "bulk", Entity: "device", ID: soleDevice(changed), Summary: deviceNames(changed), Before: before, After: after})
			})
			if err != nil && !errors.Is(err, errDry) {
				return nil, s.fail(ctx, err)
			}
			if !in.Body.DryRun {
				s.events.ChangedAll("device", ids)
				s.audited()
			}
			return &out, nil
		})
}

// applyBulk changes a device's fields as a bulk edit says.
func applyBulk(d model.DeviceInput, set BulkSet) model.DeviceInput {
	if set.Status != nil {
		d.Status = *set.Status
	}
	if set.RoleID != nil {
		d.RoleID = zeroNil(*set.RoleID)
	}
	if set.TeamID != nil {
		d.TeamID = zeroNil(*set.TeamID)
	}
	if set.AccessPathID != nil {
		d.AccessPathID = zeroNil(*set.AccessPathID)
	}
	if set.BMCAccessPathID != nil {
		d.BMCAccessPathID = zeroNil(*set.BMCAccessPathID)
	}
	if set.CollectEnabled != nil {
		d.CollectEnabled = *set.CollectEnabled
	}
	if set.SerialLog != nil {
		d.SerialLog = *set.SerialLog
	}
	if set.SNMPEnabled != nil {
		d.SNMPEnabled = *set.SNMPEnabled
	}
	if set.WeightKG != nil {
		d.WeightKG = zeroNil(*set.WeightKG)
	}
	applyLife(&d.DeviceLife, set.BulkLife)
	tags := slices.Clone([]string(d.Tags))
	for _, t := range set.TagsAdd {
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	tags = slices.DeleteFunc(tags, func(t string) bool { return slices.Contains(set.TagsRemove, t) })
	d.Tags = model.Tags(nonNil(tags))
	if set.Fields != nil {
		d.Fields = d.Fields.With(set.Fields)
	}
	return d
}

// zeroNil is nil for 0, which the bulk edit uses for "none".
func zeroNil[T int64 | float64](v T) *T {
	if v == 0 {
		return nil
	}
	return &v
}

// seesPrivate tells whether the caller gets the private columns of the facts of some devices: operators and admins, where
// each of them is.
func (s *Server) seesPrivate(ctx context.Context, devices ...int64) bool {
	p := principal(ctx)
	if p == nil || !p.Can(operator) {
		return false
	}
	return p.Access.OperatesAll() || len(devices) > 0 && s.store.MayChange(ctx, s.store.Read(), "devices", devices...) == nil
}
