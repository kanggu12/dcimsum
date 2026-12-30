package importer

import (
	"io"

	"github.com/kanggu12/dcimsum/internal/model"
)

// returned is one thing that goes back, with its return.
type returned struct {
	of *model.RMA
	it *model.RMAItem
}

var returnedColumns = []sheetColumn[returned]{
	{"vendor", 16, func(r *returned) any { return r.of.Vendor }},
	{"case_number", 16, func(r *returned) any { return r.of.CaseNumber }},
	{"rma_number", 16, func(r *returned) any { return r.of.RMANumber }},
	{"kind", 10, func(r *returned) any { return r.of.Kind }},
	{"stage", 10, func(r *returned) any { return r.of.Stage }},
	{"device", 16, func(r *returned) any { return r.it.DeviceName }},
	{"device_model", 24, func(r *returned) any { return r.it.DeviceModel }},
	{"device_serial", 18, func(r *returned) any { return r.it.DeviceSerial }},
	{"asset_tag", 14, func(r *returned) any { return r.it.AssetTag }},
	{"warranty_ends", 13, func(r *returned) any { return deref(r.it.WarrantyEnds) }},
	{"place", 20, func(r *returned) any { return r.it.Place }},
	{"part", 13, func(r *returned) any { return r.it.Part }},
	{"slot", 16, func(r *returned) any { return r.it.Slot }},
	{"manufacturer", 16, func(r *returned) any { return r.it.Manufacturer }},
	{"model", 22, func(r *returned) any { return r.it.Model }},
	{"part_number", 18, func(r *returned) any { return r.it.PartNumber }},
	{"serial", 20, func(r *returned) any { return r.it.Serial }},
	{"firmware", 12, func(r *returned) any { return r.it.Firmware }},
	{"fault", 32, func(r *returned) any { return r.it.Fault }},
	{"evidence", 40, func(r *returned) any { return r.it.Evidence }},
	{"new_serial", 20, func(r *returned) any { return r.it.NewSerial }},
	{"requested_on", 12, func(r *returned) any { return deref(r.of.RequestedOn) }},
	{"approved_on", 12, func(r *returned) any { return deref(r.of.ApprovedOn) }},
	{"received_on", 12, func(r *returned) any { return deref(r.of.ReceivedOn) }},
	{"return_due", 12, func(r *returned) any { return deref(r.of.ReturnDue) }},
	{"sent_on", 12, func(r *returned) any { return deref(r.of.SentOn) }},
	{"sent_carrier", 14, func(r *returned) any { return r.of.SentCarrier }},
	{"sent_tracking", 18, func(r *returned) any { return r.of.SentTracking }},
	{"received_carrier", 14, func(r *returned) any { return r.of.ReceivedCarrier }},
	{"received_tracking", 18, func(r *returned) any { return r.of.ReceivedTracking }},
	{"closed_on", 12, func(r *returned) any { return deref(r.of.ClosedOn) }},
	{"outcome", 11, func(r *returned) any { return r.of.Outcome }},
	{"contract", 20, func(r *returned) any { return r.of.Contract }},
	{"contact", 24, func(r *returned) any { return r.of.Contact }},
	{"vendor_contact", 24, func(r *returned) any { return r.of.VendorContact }},
	{"ship_to", 28, func(r *returned) any { return r.of.ShipTo }},
	{"return_to", 28, func(r *returned) any { return r.of.ReturnTo }},
	{"note", 32, func(r *returned) any { return r.of.Note }},
}

// WriteRMAs writes returns as a sheet, "csv" or "xlsx", with a row for each thing that goes back.
func WriteRMAs(w io.Writer, format string, list []model.RMA) error {
	var all []returned
	for i := range list {
		for j := range list[i].Items {
			all = append(all, returned{&list[i], &list[i].Items[j]})
		}
	}
	return writeColumns(w, format, "RMA", returnedColumns, all)
}
