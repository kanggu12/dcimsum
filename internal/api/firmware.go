package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/firmware"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The versions of the firmware there are of each model, the version that is wanted, and the devices with another one.

// FirmwareFilters narrow the list of versions.
type FirmwareFilters struct {
	Part   string `query:"part" enum:"bios,bmc,system,nic,gpu,raid,disk" doc:"Only the firmware of this kind of part."`
	Q      string `query:"q" maxLength:"200" doc:"Words in the maker and the model; for devices in their names, racks and versions as well."`
	Differ bool   `query:"differ" doc:"Only what has another version than the baseline."`
}

// FirmwareDeviceFilters narrow the list of the devices.
type FirmwareDeviceFilters struct {
	FirmwareFilters
	Model          string `query:"model" maxLength:"255" doc:"Only the parts of this model, of any maker when none is given."`
	Manufacturer   string `query:"manufacturer" maxLength:"255" doc:"The maker of the model, in any of its spellings."`
	NoManufacturer bool   `query:"no_manufacturer" doc:"Only the parts of the model that say no maker."`
	NoModel        bool   `query:"no_model" doc:"Only the parts that say no model."`
	Version        string `query:"version" maxLength:"255" doc:"Only the parts with this version."`
	Room           int64  `query:"room" minimum:"0" doc:"Only the devices in this room."`
	Device         int64  `query:"device" minimum:"0" doc:"Only this device."`
}

func (in *FirmwareDeviceFilters) filter() store.FirmwareFilter {
	return store.FirmwareFilter{Part: in.Part, Q: in.Q, Differ: in.Differ, Manufacturer: in.Manufacturer, NoMaker: in.NoManufacturer, Model: in.Model, NoModel: in.NoModel, Version: in.Version, RoomID: in.Room, DeviceID: in.Device}
}

func (s *Server) registerFirmware(api huma.API) {
	type ListInput struct {
		FirmwareFilters
		Limit  int `query:"limit" minimum:"1" maximum:"5000" default:"1000"`
		Offset int `query:"offset" minimum:"0"`
	}
	list := op("listFirmware", http.MethodGet, "/firmware", viewer, "List the firmware versions there are of each model, how many devices have each, and the baseline", "Firmware")
	list.Description += " It is of what was read of the devices last: the BIOS and the BMC of servers, the firmware of switches, PDUs and UPSes, and that of network cards, GPUs, RAID controllers and disks. A model with a baseline is there too when nothing is of it, for whoever sees everything."
	huma.Register(api, list, func(ctx context.Context, in *ListInput) (*List[model.FirmwareModel], error) {
		// Everybody who has the page open asks again with each change of a device.
		v, err := s.firmwares.same(ctx, s.store, fmt.Sprintf("%#v", in.FirmwareFilters), 2*time.Second, func(ctx context.Context) ([]model.FirmwareModel, error) {
			return s.store.FirmwareModels(ctx, s.store.Read(), store.FirmwareFilter{Part: in.Part, Q: in.Q, Differ: in.Differ})
		})
		return pageOf(s, ctx, v, err, in.Limit, in.Offset)
	})

	type DevicesInput struct {
		FirmwareDeviceFilters
		Limit  int `query:"limit" minimum:"1" maximum:"5000" default:"500"`
		Offset int `query:"offset" minimum:"0"`
	}
	devices := op("listFirmwareDevices", http.MethodGet, "/firmware/devices", viewer, "List the devices with their firmware versions, by the name of the device", "Firmware")
	devices.Description += " The parts of one device that are of one model and have one version are one entry. With differ it is the list of what has to be updated."
	huma.Register(api, devices, func(ctx context.Context, in *DevicesInput) (*List[model.FirmwareDevice], error) {
		v, err := s.store.FirmwareDevices(ctx, s.store.Read(), in.filter())
		return pageOf(s, ctx, v, err, in.Limit, in.Offset)
	})

	type SheetInput struct {
		FirmwareDeviceFilters
		Of     string `query:"of" enum:"models,devices" default:"models" doc:"models: a row for each version of a model. devices: a row for each device and version, which the filters of the devices are for."`
		Format string `query:"format" enum:"csv,xlsx" default:"csv"`
	}
	huma.Register(api, fileOp(op("exportFirmware", http.MethodGet, "/firmware/export", viewer, "Write the firmware versions, or the devices that have them, as a spreadsheet", "Firmware", "Transfer"), typeCSV, typeXLSX),
		func(ctx context.Context, in *SheetInput) (*FileOutput, error) {
			var b bytes.Buffer
			name := "firmware-"
			if in.Of == "devices" {
				name = "firmware-devices-"
				v, err := s.store.FirmwareDevices(ctx, s.store.Read(), in.filter())
				if err != nil {
					return nil, s.fail(ctx, err)
				}
				if err := importer.WriteFirmwareDevices(&b, in.Format, v); err != nil {
					return nil, s.fail(ctx, err)
				}
			} else {
				v, err := s.store.FirmwareModels(ctx, s.store.Read(), store.FirmwareFilter{Part: in.Part, Q: in.Q, Differ: in.Differ})
				if err != nil {
					return nil, s.fail(ctx, err)
				}
				if err := importer.WriteFirmware(&b, in.Format, v); err != nil {
					return nil, s.fail(ctx, err)
				}
			}
			kind := typeCSV
			if in.Format == "xlsx" {
				kind = typeXLSX
			}
			return &FileOutput{ContentType: kind, ContentDisposition: `attachment; filename="` + name + time.Now().UTC().Format("2006-01-02") + "." + in.Format + `"`, Body: b.Bytes()}, nil
		})

	(&resource[model.FirmwareWantInput, model.FirmwareWant]{
		entity: "firmware_want", noun: "FirmwareWant", path: "/firmware/wants", tag: "Firmware",
		get: s.store.GetFirmwareWant, create: s.store.CreateFirmwareWant, update: s.store.UpdateFirmwareWant, remove: s.store.DeleteFirmwareWant,
		name: func(w *model.FirmwareWant) string {
			// As the log shows it: what it is of, and the version.
			of := strings.TrimSpace(w.Manufacturer + " " + w.Model)
			switch w.Part {
			case firmware.BIOS, firmware.BMC:
				of += " " + strings.ToUpper(w.Part)
			}
			return of + " " + w.Firmware
		},
		version: func(w *model.FirmwareWant) int64 { return w.Version },
		after:   s.recheckFirmware,
		read:    viewer, write: operator, del: operator,
	}).register(s, api)
}

// recheckFirmware looks at the devices of a model after another version is wanted for it, so that their issues are those of
// now. What is wanted is stored already, and is no less so when this does not end: each device is looked at again with its
// next collection.
func (s *Server) recheckFirmware(ctx context.Context, before, after *model.FirmwareWant) {
	// It ends also when whoever asked is gone: half of the devices told is worse than none.
	ctx = context.WithoutCancel(ctx)
	var changed []int64
	var done [3]string
	for _, w := range []*model.FirmwareWant{before, after} {
		if w == nil || done == [3]string{w.Part, w.Manufacturer, w.Model} {
			continue
		}
		done = [3]string{w.Part, w.Manufacturer, w.Model}
		ids, err := s.store.RecheckFirmware(ctx, w.Part, w.Manufacturer, w.Model)
		if err != nil {
			s.log.Warn("looking for devices with other firmware than the baseline", "model", w.Model, "error", err)
		}
		changed = append(changed, ids...)
	}
	if len(changed) > 0 {
		s.events.ChangedAll("device", changed)
		s.events.Changed("issue", 0)
	}
}
