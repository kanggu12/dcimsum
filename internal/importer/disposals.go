package importer

import (
	"io"

	"github.com/kanggu12/dcimsum/internal/model"
)

// column is one column of a sheet that has a row for each of some things.
type column[T any] struct {
	name  string
	width int
	get   func(v *T) any
}

// writeColumns writes things as a sheet, "csv" or "xlsx".
func writeColumns[T any](w io.Writer, format, sheet string, cols []column[T], list []T) error {
	names, widths := make([]string, len(cols)), make([]int, len(cols))
	for i, c := range cols {
		names[i], widths[i] = c.name, c.width
	}
	row := func(i int) []any {
		out := make([]any, len(cols))
		for j, c := range cols {
			out[j] = c.get(&list[i])
		}
		return out
	}
	if format == "xlsx" {
		return writeXLSX(w, sheet, names, widths, len(list), row)
	}
	return writeCSV(w, names, len(list), row)
}

// disposalColumns are what a disposal says of the device.
var disposalColumns = []column[model.Disposal]{
	{"name", 18, func(d *model.Disposal) any { return d.Name }},
	{"kind", 11, func(d *model.Disposal) any { return d.Kind }},
	{"manufacturer", 16, func(d *model.Disposal) any { return d.Manufacturer }},
	{"model", 22, func(d *model.Disposal) any { return d.Model }},
	{"serial", 18, func(d *model.Disposal) any { return d.Serial }},
	{"asset_tag", 14, func(d *model.Disposal) any { return d.AssetTag }},
	{"bought_on", 12, func(d *model.Disposal) any { return deref(d.BoughtOn) }},
	{"place", 22, func(d *model.Disposal) any { return d.Place }},
	{"way", 11, func(d *model.Disposal) any { return d.Way }},
	{"planned_on", 12, func(d *model.Disposal) any { return deref(d.PlannedOn) }},
	{"done_on", 12, func(d *model.Disposal) any { return deref(d.DoneOn) }},
	{"done_by", 16, func(d *model.Disposal) any { return d.DoneBy }},
	{"receiver", 20, func(d *model.Disposal) any { return d.Receiver }},
	{"document", 18, func(d *model.Disposal) any { return d.Document }},
}

// disposedDisk is a disk with the device that it was in.
type disposedDisk struct {
	of   *model.Disposal
	disk *model.DisposalDisk
}

var disposedDiskColumns = []column[disposedDisk]{
	{"device", 18, func(k *disposedDisk) any { return k.of.Name }},
	{"device_serial", 18, func(k *disposedDisk) any { return k.of.Serial }},
	{"disk", 16, func(k *disposedDisk) any { return k.disk.Name }},
	{"model", 24, func(k *disposedDisk) any { return k.disk.Model }},
	{"serial", 20, func(k *disposedDisk) any { return k.disk.Serial }},
	{"size_bytes", 16, func(k *disposedDisk) any { return k.disk.SizeBytes }},
	{"media", 8, func(k *disposedDisk) any { return k.disk.Media }},
	{"erased", 11, func(k *disposedDisk) any { return k.disk.Erased }},
	{"erased_on", 12, func(k *disposedDisk) any { return deref(k.disk.ErasedOn) }},
	{"erased_by", 16, func(k *disposedDisk) any { return k.disk.ErasedBy }},
	{"certificate", 18, func(k *disposedDisk) any { return k.disk.Certificate }},
	{"done_on", 12, func(k *disposedDisk) any { return deref(k.of.DoneOn) }},
}

// WriteDisposals writes disposals as a sheet, "csv" or "xlsx": a row for each device, or for each of their disks.
func WriteDisposals(w io.Writer, format string, disks bool, list []model.Disposal) error {
	if !disks {
		cols := append(disposalColumns[:len(disposalColumns):len(disposalColumns)],
			column[model.Disposal]{"disks", 8, func(d *model.Disposal) any { return d.DiskCount }},
			column[model.Disposal]{"disks_not_erased", 16, func(d *model.Disposal) any { return d.Unerased }},
			column[model.Disposal]{"note", 32, func(d *model.Disposal) any { return d.Note }})
		return writeColumns(w, format, "Disposals", cols, list)
	}
	var all []disposedDisk
	for i := range list {
		if list[i].Disks == nil {
			continue
		}
		for j := range *list[i].Disks {
			all = append(all, disposedDisk{&list[i], &(*list[i].Disks)[j]})
		}
	}
	return writeColumns(w, format, "Disks", disposedDiskColumns, all)
}
