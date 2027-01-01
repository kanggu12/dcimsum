package api

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// FileOutput is a file, saved by a browser under its name.
type FileOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

// fileOp is an operation that answers with a file of one of these types instead of JSON.
func fileOp(o huma.Operation, types ...string) huma.Operation {
	content := map[string]*huma.MediaType{}
	for _, t := range types {
		content[t] = &huma.MediaType{Schema: &huma.Schema{Type: "string", Format: "binary"}}
	}
	o.Responses = map[string]*huma.Response{"200": {Description: "The file", Content: content}}
	return o
}

const (
	typeCSV  = "text/csv; charset=utf-8"
	typeXLSX = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	typeText = "text/plain; charset=utf-8"
	typeYAML = "application/yaml"
	typeHTML = "text/html; charset=utf-8"
	typeZPL  = "application/zpl"
)

// registerDeviceFiles declares the files made of a list of devices: the list itself as a
// spreadsheet, and as ssh and Ansible read hosts. Each takes the filters of the list.
func (s *Server) registerDeviceFiles(api huma.API) {
	// devices reads the filtered devices at one moment, with f reading what else the file needs.
	devices := func(ctx context.Context, in *DeviceFilters, f func(tx *sql.Tx, devs []model.Device) error) error {
		tx, err := s.store.Read().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return s.fail(ctx, err)
		}
		defer tx.Rollback()
		filter, err := in.filter()
		var devs []model.Device
		if err == nil {
			devs, _, err = s.store.ListDevices(ctx, store.Seen(tx), filter)
		}
		if err == nil {
			err = f(tx, devs)
		}
		if err != nil {
			return s.fail(ctx, err)
		}
		return nil
	}
	file := func(contentType, name string, b []byte) *FileOutput {
		return &FileOutput{ContentType: contentType, ContentDisposition: `attachment; filename="` + name + `"`, Body: b}
	}

	type SheetInput struct {
		DeviceFilters
		Format string `query:"format" enum:"csv,xlsx" default:"csv"`
	}
	sheet := fileOp(op("exportDevices", http.MethodGet, "/devices/export", viewer, "Write the devices a filter finds as a spreadsheet", "Devices", "Transfer"), typeCSV, typeXLSX)
	sheet.Description += " One row for each device: the record, under names the import of a spreadsheet takes back, then what collection saw. In CSV, text that a spreadsheet would run as a formula has an apostrophe in front."
	huma.Register(api, sheet, func(ctx context.Context, in *SheetInput) (*FileOutput, error) {
		var b bytes.Buffer
		err := devices(ctx, &in.DeviceFilters, func(tx *sql.Tx, devs []model.Device) error {
			sites, err := s.store.ListSites(ctx, store.Seen(tx))
			if err != nil {
				return err
			}
			rooms, err := s.store.ListRooms(ctx, store.Seen(tx), 0)
			if err != nil {
				return err
			}
			siteName, siteOf := map[int64]string{}, map[int64]string{}
			for _, x := range sites {
				siteName[x.ID] = x.Name
			}
			for _, x := range rooms {
				siteOf[x.ID] = siteName[x.SiteID]
			}
			custom, err := s.store.ListCustomFields(ctx, tx, false)
			if err != nil {
				return err
			}
			return importer.WriteDevices(&b, in.Format, devs, siteOf, custom...)
		})
		if err != nil {
			return nil, err
		}
		kind := typeCSV
		if in.Format == "xlsx" {
			kind = typeXLSX
		}
		return file(kind, "devices-"+time.Now().UTC().Format("2006-01-02")+"."+in.Format, b.Bytes()), nil
	})

	// The two host files name the hosts of the access paths, which an operator sees and a viewer
	// does not.
	type write func(b *bytes.Buffer, devs []model.Device, paths map[int64]*model.AccessPath, now time.Time) error
	hosts := func(o huma.Operation, kind, name string, w write) {
		o.Description += " Devices without a host address are left out. It holds no user, key or password."
		huma.Register(api, fileOp(o, kind), func(ctx context.Context, in *struct{ DeviceFilters }) (*FileOutput, error) {
			var b bytes.Buffer
			err := devices(ctx, &in.DeviceFilters, func(tx *sql.Tx, devs []model.Device) error {
				list, err := s.store.ListAccessPaths(ctx, store.Seen(tx))
				if err != nil {
					return err
				}
				paths := map[int64]*model.AccessPath{}
				for i := range list {
					paths[list[i].ID] = &list[i]
				}
				return w(&b, devs, paths, time.Now())
			})
			if err != nil {
				return nil, err
			}
			return file(kind, name, b.Bytes()), nil
		})
	}
	hosts(op("exportSSHConfig", http.MethodGet, "/export/ssh-config", operator, "Write the devices as an ssh_config file", "Transfer"), typeText, "dcimsum-ssh.conf",
		func(b *bytes.Buffer, devs []model.Device, paths map[int64]*model.AccessPath, now time.Time) error {
			return importer.WriteSSHConfig(b, devs, paths, now)
		})
	hosts(op("exportAnsible", http.MethodGet, "/export/ansible", operator, "Write the devices as an Ansible inventory, grouped by kind, role, status, room, rack and tag", "Transfer"), typeYAML, "dcimsum-inventory.yml",
		func(b *bytes.Buffer, devs []model.Device, paths map[int64]*model.AccessPath, now time.Time) error {
			return importer.WriteAnsible(b, devs, paths, now)
		})
}
