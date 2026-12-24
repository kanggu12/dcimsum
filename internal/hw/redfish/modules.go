package redfish

import (
	"strings"

	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/stmcginnis/gofish/schemas"
)

// The memory modules and the GPUs as the BMC sees them. The operating system lists them as well, and what one
// of the two does not see is what somebody has to look for.

// maxModules bounds the modules read: where the BMC cannot give a list in one answer it is one request each.
const maxModules = 128

// dimms reads the memory modules, the empty slots left out.
func (rd *reading) dimms() error {
	if rd.system == nil {
		return nil
	}
	list, err := safely(rd.system.Memory)
	if err := rd.soft(err, "reading the memory modules", "bmc.dimms"); err != nil {
		return err
	}
	var rows []map[string]any
	seen := map[string]bool{}
	for _, m := range list {
		if string(m.Status.State) == "Absent" || len(rows) >= maxModules || m.CapacityMiB != nil && *m.CapacityMiB == 0 {
			continue
		}
		//lint:ignore SA1019 Most BMCs name a module in the older property alone.
		name := nameOf(firstText(m.Location.PartLocation.ServiceLabel, m.DeviceLocator, m.Name), m.ID, "DIMM")
		if seen[name] {
			// Two sockets with a slot A1 each: the ids tell them apart.
			name = m.ID
		}
		seen[name] = true
		var size any
		if m.CapacityMiB != nil {
			size = int64(*m.CapacityMiB) << 20
		}
		rows = append(rows, map[string]any{"name": name, "size_bytes": size, "type": string(m.MemoryDeviceType), "manufacturer": bmc.Clean(m.Manufacturer),
			"part_number": bmc.Clean(m.PartNumber), "serial": bmc.Clean(m.SerialNumber), "health": healthWord(m.Status), "state": stateWord(string(m.Status.State))})
	}
	if len(rows) > 0 {
		rd.res.Facts["bmc.dimms"] = rows
	}
	return nil
}

// gpus reads the GPUs, which Redfish counts among the processors, of every system the BMC has: a board of
// eight of them is a system of its own beside the machine it is in.
func (rd *reading) gpus() error {
	var rows []map[string]any
	seen := map[string]bool{}
	for _, s := range rd.systems {
		list, err := safely(s.Processors)
		if err := rd.soft(err, "reading the GPUs", "bmc.gpus"); err != nil {
			return err
		}
		for _, p := range list {
			if p.ProcessorType != schemas.GPUProcessorType || string(p.Status.State) == "Absent" || len(rows) >= maxModules {
				continue
			}
			name := nameOf(p.ID, p.Name, "GPU")
			if seen[name] {
				continue
			}
			seen[name] = true
			rows = append(rows, map[string]any{"name": name, "model": bmc.Clean(p.Model), "manufacturer": bmc.Clean(p.Manufacturer),
				"serial": bmc.Clean(p.SerialNumber), "health": healthWord(p.Status), "state": stateWord(string(p.Status.State))})
		}
	}
	if len(rows) > 0 {
		rd.res.Facts["bmc.gpus"] = rows
	}
	return nil
}

// stateWord is a Redfish state as the tables write it: enabled, disabled and the like in lower case.
func stateWord(s string) string { return strings.ToLower(s) }
