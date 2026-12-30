package example

import (
	"fmt"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/hwparts"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Return is a return of the example, with the names of the devices that its items are of: one for each item, empty for a
// part of no device that is still on record.
type Return struct {
	model.RMAInput
	Devices []string
	Notes   []Note
}

// Note is something that was written down about a return, days before today.
type Note struct {
	Days, Hour, Minute int
	Text               string
}

// Leaving is a device of the example that is to leave, by its name, or that has left and is not on record any more.
type Leaving struct {
	model.DisposalInput
	Device string
}

// Returns are the parts of the example's machines that go back to their makers, one at each step: those that are broken
// now, with the serial numbers that collection sees, and some that were done with before. today is the day it is loaded.
func Returns(today time.Time) []Return {
	day := func(n int) *string {
		d := today.AddDate(0, 0, n).Format(time.DateOnly)
		return &d
	}
	const contact, dock = "Operations team\nops@example.net", "Example campus, Hall A\nReceiving dock, 09:00 to 17:00"
	of := func(name string) machine { return machineOf(name, "server", "") }
	store := machineOf(rebuilding, "storage", "")
	psu := fmt.Sprintf("EXP%07d", mix(of(deadPSU).seed, ofSerial, 501)%10_000_000)
	return []Return{
		{Devices: []string{failedRAID}, Notes: []Note{{0, 9, 20, "Opened on the support site. They ask for the controller log."}}, RMAInput: model.RMAInput{
			Vendor: "Example Systems", Kind: "advance", CaseNumber: "SR-2093348", Contact: contact, ShipTo: dock, RequestedOn: day(0),
			Items: []model.RMAItem{{Part: hwparts.Disk, Slot: "Bay 3", Manufacturer: "Example Flash", Model: "Example Flash S4", PartNumber: "EF-S4-1T9", Serial: of(failedRAID).serial("ES", 2),
				Fault: "The drive failed and its array is degraded.", Evidence: "Fault detected on drive 3 in disk drive bay 1.\nc0/252:2: failed, 41 media errors"}}}},
		{Devices: []string{deadPSU}, Notes: []Note{{2, 10, 5, "They agreed to send one ahead. The old one goes back in the same box."}}, RMAInput: model.RMAInput{
			Vendor: "Example Systems", Kind: "advance", CaseNumber: "SR-2093102", RMANumber: "R-5518203", Contact: contact, VendorContact: "Example Systems support, 24x7", ShipTo: dock,
			ReturnTo: "Example Systems returns\n1 Example Street", RequestedOn: day(-3), ApprovedOn: day(-2), ReturnDue: day(14), ReceivedCarrier: "Example Express", ReceivedTracking: "EE482913370",
			Items: []model.RMAItem{{Part: hwparts.Power, Slot: "PSU2", Manufacturer: "Example Systems", Model: "EXP-1600", PartNumber: "EX-PSU-1600", Serial: psu,
				Fault: "No output. The server runs on its other power supply.", Evidence: "Power supply 2 failed.\nPower supply redundancy is lost."}}}},
		{Devices: []string{rebuilding}, Notes: []Note{{4, 15, 40, "The new drive is in and the array rebuilds."}, {1, 11, 10, "The old one is packed, on shelf 3 of cabinet S1."}}, RMAInput: model.RMAInput{
			Vendor: "Example Storage", Kind: "advance", CaseNumber: "ES-77120", RMANumber: "ES-R-20418", Contact: contact, ShipTo: dock, ReturnTo: "Example Storage returns\n2 Example Street",
			RequestedOn: day(-8), ApprovedOn: day(-7), ReceivedOn: day(-4), ReturnDue: day(6), ReceivedCarrier: "Example Express", ReceivedTracking: "EE482655018",
			Items: []model.RMAItem{{Part: hwparts.Disk, Slot: "Bay 11", Manufacturer: "Example Drive", Model: "Example Drive D20", PartNumber: "ED-D20-20T", Serial: "ED20761145", NewSerial: store.serial("ED", 111),
				Fault: "Read errors, and dropped from its array.", Evidence: "critical medium error, dev sdj, sector 8231140224 op 0x0:(READ)"}}}},
		{Devices: []string{lostGPU}, Notes: []Note{{1, 16, 30, "An engineer comes the day after tomorrow, in the morning."}}, RMAInput: model.RMAInput{
			Vendor: "Example Systems", Kind: "onsite", CaseNumber: "SR-2092870", RMANumber: "R-5517760", Contact: contact, ShipTo: dock, RequestedOn: day(-5), ApprovedOn: day(-1),
			Items: []model.RMAItem{{Part: hwparts.GPU, Slot: "PCIe Slot 6", Manufacturer: "Example Graphics", Model: "EX-G80 80GB", PartNumber: "EX-G80", Serial: machineOf(lostGPU, "server", "G").serial("EG", 205),
				Fault: "The GPU fell off the bus. It is not back after a cold start.", Evidence: "A bus fatal error was detected on a component at bus 145 device 0 function 0."}}}},
		{Devices: []string{"cn003", "cn003"}, RMAInput: model.RMAInput{
			Vendor: "Example Systems", Kind: "advance", CaseNumber: "SR-2087719", RMANumber: "R-5511094", Contact: contact, ShipTo: dock, RequestedOn: day(-41), ApprovedOn: day(-41), ReceivedOn: day(-39), SentOn: day(-35), ClosedOn: day(-33), ReturnDue: day(-27),
			SentCarrier: "Example Express", SentTracking: "EE479904412", Outcome: "replaced",
			Items: []model.RMAItem{
				{Part: hwparts.Memory, Slot: "CPU1_DIMM_C1", Manufacturer: "Example Memory", Model: "DDR5-5600", PartNumber: "EM5-32G", Serial: "EM31180724", NewSerial: of("cn003").serial("EM", 2), Fault: "Correctable errors above the threshold."},
				{Part: hwparts.Memory, Slot: "CPU1_DIMM_D1", Manufacturer: "Example Memory", Model: "DDR5-5600", PartNumber: "EM5-32G", Serial: "EM31180731", NewSerial: of("cn003").serial("EM", 3), Fault: "Correctable errors above the threshold."}}}},
		{Devices: []string{"spine1"}, RMAInput: model.RMAInput{
			Vendor: "Example Networks", Kind: "repair", CaseNumber: "N-40177", RMANumber: "N-R-3307", Contact: contact, RequestedOn: day(-96), ApprovedOn: day(-94), SentOn: day(-93), ReceivedOn: day(-71), ClosedOn: day(-70),
			SentCarrier: "Example Express", SentTracking: "EE474410926", ReceivedTracking: "EE476031187", Outcome: "repaired",
			Items: []model.RMAItem{{Part: hwparts.Fan, Slot: "Fan 3", Manufacturer: "Example Networks", Model: "EN-FAN-6", PartNumber: "EN-FAN-6", Serial: "EF6-004417", NewSerial: "EF6-004417", Fault: "It stops now and then."}}}},
	}
}

// Disposals are the devices of the example that are to leave and those that have left.
func Disposals(today time.Time) []Leaving {
	day := func(n int) *string {
		d := today.AddDate(0, 0, n).Format(time.DateOnly)
		return &d
	}
	const recycler = "Example Recycling"
	out := []Leaving{{Device: "bastion", DisposalInput: model.DisposalInput{DisposalFate: model.DisposalFate{Way: "recycled", PlannedOn: day(24), Receiver: recycler, Note: "Its model is out of support. The new one takes over first."},
		Disks: &[]model.DisposalDisk{
			{Name: "Bay 0", Model: "Example Flash S2", Serial: "ES20017731", SizeBytes: 480_103_981_056, Media: "ssd", Erased: "none"},
			{Name: "Bay 1", Model: "Example Flash S2", Serial: "ES20017732", SizeBytes: 480_103_981_056, Media: "ssd", Erased: "none"}}}}}
	// Two servers of a rack that was cleared in spring, one that went back to its lessor the year before, and a switch.
	disks := func(seed string, n int, erased, by, certificate string, on *string) *[]model.DisposalDisk {
		var list []model.DisposalDisk
		for i := range n {
			list = append(list, model.DisposalDisk{Name: "Bay " + strconv.Itoa(i), Model: "Example Drive D4", Serial: fmt.Sprintf("ED%08d", mix(seedOf(seed), ofSerial, int64(i))%100_000_000), SizeBytes: 4_000_787_030_016, Media: "hdd",
				Erased: erased, ErasedOn: on, ErasedBy: by, Certificate: certificate})
		}
		return &list
	}
	for i, name := range []string{"old-db1", "old-db2"} {
		out = append(out, Leaving{DisposalInput: model.DisposalInput{Name: name, Kind: "server", Manufacturer: "Example Systems", Model: "EX-1100", Serial: fmt.Sprintf("EX%06d", 1204+i), AssetTag: fmt.Sprintf("A-%04d", 310+i), BoughtOn: day(-2600), Place: "Hall A A07 U" + strconv.Itoa(20+i),
			DisposalFate: model.DisposalFate{Way: "recycled", PlannedOn: day(-62), Receiver: recycler, Document: "ER-2210"}, DoneOn: day(-60), DoneBy: "Operations team", Disks: disks(name, 4, "destroyed", recycler, "ER-2210-D", day(-60))}})
	}
	return append(out,
		Leaving{DisposalInput: model.DisposalInput{Name: "lease-07", Kind: "server", Manufacturer: "Example Systems", Model: "EX-2100", Serial: "EX000877", BoughtOn: day(-1530), Place: "Hall A A05 U11",
			DisposalFate: model.DisposalFate{Way: "returned", Receiver: "Example Leasing", Document: "L-0871", Note: "The end of its lease."}, DoneOn: day(-431), DoneBy: "Operations team", Disks: disks("lease-07", 2, "crypto", "Operations team", "", day(-433))}},
		Leaving{DisposalInput: model.DisposalInput{Name: "old-core", Kind: "switch", Manufacturer: "Example Networks", Model: "EN-4800", Serial: "EN000112", AssetTag: "A-0102", Place: "Hall B N01 U40",
			DisposalFate: model.DisposalFate{Way: "sold", Receiver: "Example Resale", Document: "S-118"}, DoneOn: day(-402), DoneBy: "Operations team"}})
}
