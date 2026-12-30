package firmware

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// as makes facts of values: each key as "way key", told at a time.
func as(t *testing.T, values map[string]any, seen map[string]int64) map[string]Fact {
	t.Helper()
	out := map[string]Fact{}
	for k, v := range values {
		way, key, _ := strings.Cut(k, " ")
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		at := int64(1000)
		if n, ok := seen[way]; ok {
			at = n
		}
		out[key] = Fact{Value: b, Source: way, Seen: at}
	}
	return out
}

type rows []map[string]any

func words(parts []Part) string {
	var b strings.Builder
	for _, p := range parts {
		fmt.Fprintf(&b, "%s %s[%s] %s/%s %s\n", p.Source, p.Kind, p.Slot, p.Manufacturer, p.Model, p.Version)
	}
	return b.String()
}

// The rows are as the collectors store them (lsblk, nvidia-smi, ibstat, storcli and SNMP).
func TestOf(t *testing.T) {
	for _, c := range []struct {
		name string
		in   map[string]any
		seen map[string]int64
		want string
	}{
		{"nothing read", nil, nil, ""},
		{"a server told by its system and its BMC", map[string]any{
			"ssh bios.version": "2.21.2", "bmc bmc.bios.version": "2.21.2", "ssh system.bmc_firmware": "7.0", "bmc bmc.firmware": "7.00.00.171",
		}, nil, "ssh bios[] / 2.21.2\nbmc bmc[] / 7.00.00.171\n"},
		{"by its system alone", map[string]any{"ssh bios.version": "3.8a", "ssh system.bmc_firmware": "1.73"}, nil, "ssh bios[] / 3.8a\nssh bmc[] / 1.73\n"},
		{"by its BMC alone", map[string]any{"bmc bmc.bios.version": "-[IVE178D-3.10]-", "bmc bmc.firmware": "CDI3A4G 9.10"}, nil, "bmc bios[] / IVE178D-3.10\nbmc bmc[] / CDI3A4G 9.10\n"},
		// Of an HPE server the system says the family alone.
		{"HPE with its BMC", map[string]any{"ssh bios.vendor": "HPE", "ssh bios.version": "U46", "ssh bios.date": "07/14/2024", "bmc bmc.bios.version": "U46 v2.10 (07/14/2024)"}, nil,
			"bmc bios[] / U46 v2.10 (07/14/2024)\n"},
		{"HPE without", map[string]any{"ssh bios.vendor": "HPE", "ssh bios.version": "U46", "ssh bios.date": "07/14/2024"}, nil, "ssh bios[] / U46 (07/14/2024)\n"},
		{"HPE whose BMC was read before the update", map[string]any{"ssh bios.vendor": "HPE", "ssh bios.version": "U46", "ssh bios.date": "07/14/2024", "bmc bmc.bios.version": "U46 v1.62 (12/19/2023)"}, nil,
			"ssh bios[] / U46 (07/14/2024)\n"},
		{"HPE with no day", map[string]any{"ssh bios.vendor": "HP", "ssh bios.version": "P89", "bmc bmc.bios.version": "P89 v2.76 (10/21/2019)"}, nil, "bmc bios[] / P89 v2.76 (10/21/2019)\n"},
		// The system was not read for long and the BMC was.
		{"a way that went quiet", map[string]any{"ssh bios.version": "2.9.4", "bmc bmc.bios.version": "2.14.1"}, map[string]int64{"ssh": 10, "bmc": 1000}, "bmc bios[] / 2.14.1\n"},
		{"both quiet", map[string]any{"ssh bios.version": "2.9.4", "bmc bmc.bios.version": "2.8.0"}, map[string]int64{"ssh": 20, "bmc": 10}, "ssh bios[] / 2.9.4\n"},
		{"no version", map[string]any{"ssh bios.version": "To Be Filled By O.E.M.", "bmc bmc.firmware": ""}, nil, ""},
		{"a switch", map[string]any{"snmp snmp.firmware": "9.3(8)", "snmp snmp.parts": rows{{"name": "Chassis", "class": "chassis", "firmware": "9.3(8)"}, {"name": "PSU 1", "class": "power_supply", "firmware": "1.0"}}}, nil,
			"snmp system[] / 9.3(8)\n"},
		{"a stack", map[string]any{"snmp snmp.firmware": "17.09.04a", "snmp snmp.parts": rows{{"name": "Switch 1", "class": "chassis", "firmware": "17.09.04a"}, {"name": "Switch 2", "class": "chassis", "firmware": "17.06.05"}}}, nil,
			"snmp system[Switch 1] / 17.09.04a\nsnmp system[Switch 2] / 17.06.05\n"},
		{"adapters", map[string]any{"ssh ib.ports": rows{
			{"port": "mlx5_0/1", "ca": "mlx5_0", "ca_type": "MT4129", "firmware": "28.39.2048", "node_guid": "0xa088c20300a1b200"},
			{"port": "mlx5_1/1", "ca": "mlx5_1", "ca_type": "MT4129", "firmware": "28.39.2048", "node_guid": "0xa088c20300a1b340"},
			// One card with two ports, and a share of it.
			{"port": "mlx5_2/1", "ca": "mlx5_2", "ca_type": "MT4125", "firmware": "22.39.2048", "node_guid": "0xa088c20300c0d0e0"},
			{"port": "mlx5_3/1", "ca": "mlx5_3", "ca_type": "MT4125", "firmware": "22.39.2048", "node_guid": "0xa088c20300c0d0e1"},
			{"port": "mlx5_4/1", "ca": "mlx5_4", "ca_type": "MT4126", "firmware": "22.39.2048", "node_guid": "0x0"},
			// One adapter with two ports.
			{"port": "mlx4_0/1", "ca": "mlx4_0", "ca_type": "MT4099", "firmware": "2.42.5000", "node_guid": "0xf452140300112230"},
			{"port": "mlx4_0/2", "ca": "mlx4_0", "ca_type": "MT4099", "firmware": "2.42.5000", "node_guid": "0xf452140300112230"},
			{"port": "bnxt_re0/1", "ca": "bnxt_re0", "ca_type": "BCM57508", "firmware": "229.0.142.0", "node_guid": ""},
			{"port": "irdma0/1", "ca": "irdma0", "ca_type": "", "firmware": "1.71"},
		}}, nil, "ssh nic[mlx5_0] NVIDIA/ConnectX-7 28.39.2048\nssh nic[mlx5_1] NVIDIA/ConnectX-7 28.39.2048\nssh nic[mlx5_2] NVIDIA/ConnectX-6 Dx 22.39.2048\nssh nic[mlx4_0] NVIDIA/ConnectX-3 2.42.5000\nssh nic[bnxt_re0] /BCM57508 229.0.142.0\n"},
		{"GPUs", map[string]any{"ssh gpu.devices": rows{
			{"index": 0, "name": "NVIDIA H100 80GB HBM3", "vbios_version": "96.00.89.00.01"},
			{"index": 1, "name": "A100-SXM4-40GB", "vbios_version": "92.00.45.00.03"},
			{"index": 2, "name": "GRID A100X-8C", "vbios_version": "00.00.00.00"},
		}}, nil, "ssh gpu[0] NVIDIA/H100 80GB HBM3 96.00.89.00.01\nssh gpu[1] NVIDIA/A100-SXM4-40GB 92.00.45.00.03\n"},
		{"RAID and disks", map[string]any{
			"ssh storage.raid_controllers": rows{{"name": "c0", "model": "PERC H740P Mini", "firmware": "51.16.0-4076"}},
			"ssh storage.raid_arrays":      rows{{"name": "c0/v0", "device": "sdb"}},
			"ssh storage.disks": rows{
				{"name": "sda", "vendor": "ATA", "model": "SAMSUNG MZ7LH960HAJR-00005", "revision": "HXT7904Q", "serial": "S1", "transport": "sata"},
				// An array under the name that somebody gave it, and one by the controller's.
				{"name": "sdb", "vendor": "AVAGO", "model": "data", "revision": "4.68", "serial": "00a1", "transport": ""},
				{"name": "sdc", "vendor": "DELL", "model": "PERC H740P Mini", "revision": "5.16", "serial": "00a2"},
				{"name": "sdd", "vendor": "HPE", "model": "LOGICAL VOLUME", "revision": "3.00", "serial": "00a3"},
				// One disk by two paths.
				{"name": "sde", "vendor": "SEAGATE", "model": "ST1200MM0009", "revision": "CN04", "serial": "W1", "transport": "sas"},
				{"name": "sdf", "vendor": "SEAGATE", "model": "ST1200MM0009", "revision": "CN04", "serial": "W1", "transport": "sas"},
				{"name": "sdg", "vendor": "Generic", "model": "Flash Disk", "revision": "8.07", "transport": "usb"},
				{"name": "sdh", "vendor": "NETAPP", "model": "LUN C-Mode", "revision": "9141", "transport": "iscsi"},
				{"name": "sdi", "vendor": "QEMU", "model": "QEMU HARDDISK", "revision": "2.5+"},
				{"name": "sdj", "vendor": "Msft", "model": "Virtual Disk", "revision": "1.0"},
				{"name": "nvme0n1", "vendor": "", "model": "Micron_7450_MTFDKCC3T8TFR", "revision": "E2MU200", "serial": "N1", "transport": "nvme"},
				{"name": "nvme1n1", "vendor": "", "model": "Micron_7450_MTFDKCC3T8TFR", "revision": "", "serial": "N2", "transport": "nvme"},
			}}, nil, "ssh raid[c0] /PERC H740P Mini 51.16.0-4076\nssh disk[sda] /SAMSUNG MZ7LH960HAJR-00005 HXT7904Q\nssh disk[sde] SEAGATE/ST1200MM0009 CN04\nssh disk[nvme0n1] /Micron_7450_MTFDKCC3T8TFR E2MU200\n"},
		{"facts of another shape", map[string]any{"ssh storage.disks": "none", "ssh bios.version": 7, "ssh gpu.devices": rows{{"index": nil, "name": 4}}}, nil, ""},
	} {
		if got := words(Of(as(t, c.in, c.seen), 500)); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}
