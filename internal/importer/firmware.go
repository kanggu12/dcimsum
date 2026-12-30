package importer

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/catalog"
	"github.com/kanggu12/dcimsum/internal/firmware"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The baselines of firmware into a file and back. The versions that the devices have are not in it: collection reads them.

// Firmware is the version that is wanted on all parts of one model.
type Firmware struct {
	Part         string `json:"part" doc:"What has the firmware: bios, bmc, system, nic, gpu, raid or disk."`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model"`
	Version      string `json:"version"`
	Rule         string `json:"rule,omitempty" doc:"least: this version or a newer one, which is also what none says. exact: this version alone."`
	Note         string `json:"note,omitempty"`
	URL          string `json:"url,omitempty"`
	Tell         bool   `json:"tell,omitempty" doc:"Every device with another version has an issue."`
}

// key names one in problems and in the audit log.
func (f *Firmware) key() string {
	return strings.Join(strings.Fields(f.Part+" "+f.Manufacturer+" "+f.Model), " ")
}

// firmware keeps the baselines of the file. No source that is followed has them.
func (a *applier) firmware(d *Document) error {
	if a.f != nil {
		return nil
	}
	for _, f := range d.Firmware {
		in := model.FirmwareWantInput{Part: f.Part, Manufacturer: f.Manufacturer, Model: f.Model, Firmware: f.Version, Rule: cmp.Or(f.Rule, firmware.Least), Note: f.Note, URL: f.URL, Tell: f.Tell}
		_, _, err := a.put("firmware_want", f.key(), source{},
			func() (int64, error) { return a.st.FirmwareWantID(a.ctx, a.tx, f.Part, f.Manufacturer, f.Model) },
			func() (int64, error) { return a.st.CreateFirmwareWant(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetFirmwareWant(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.FirmwareWantInput, nil
			},
			func(id, version int64) error { return a.st.UpdateFirmwareWant(a.ctx, a.tx, id, version, &in) }, &in)
		if err != nil {
			return err
		}
	}
	return nil
}

// exportFirmware writes the baselines into the file: of one room, those of the models that its devices have.
func exportFirmware(ctx context.Context, st *store.Store, q store.Querier, d *Document, roomID int64) error {
	wants, err := st.ListFirmwareWants(ctx, q)
	if err != nil || len(wants) == 0 {
		return err
	}
	inRoom := map[string]bool{}
	key := func(part, maker, name string) string { return part + "\x00" + catalog.Key(maker, name) }
	if roomID != 0 {
		there, err := st.FirmwareDevices(ctx, q, store.FirmwareFilter{RoomID: roomID})
		if err != nil {
			return err
		}
		for _, v := range there {
			inRoom[key(v.Part, v.Manufacturer, v.Model)] = true
		}
	}
	for _, w := range wants {
		if roomID == 0 || inRoom[key(w.Part, w.Manufacturer, w.Model)] {
			d.Firmware = append(d.Firmware, Firmware{Part: w.Part, Manufacturer: w.Manufacturer, Model: w.Model, Version: w.Firmware, Rule: w.Rule, Note: w.Note, URL: w.URL, Tell: w.Tell})
		}
	}
	// Two exports of the same are the same file.
	slices.SortStableFunc(d.Firmware, func(x, y Firmware) int {
		return cmp.Or(cmp.Compare(slices.Index(firmware.Kinds, x.Part), slices.Index(firmware.Kinds, y.Part)), cmpText(x.Model+"\x00"+x.Manufacturer, y.Model+"\x00"+y.Manufacturer))
	})
	return nil
}
