package signs

import "testing"

// TestRead: the words are those of Dell's Event and Error Messages guide, HPE's IML messages, Lenovo's XCC events,
// Supermicro's and IPMI's own names for them, and of the Linux kernel's sources.
func TestRead(t *testing.T) {
	for _, c := range []struct {
		sensor, message, severity string
		want                      Sign
	}{
		{"", "Multi-bit memory errors detected on a memory device at location(s) DIMM_A3.", "Critical", Sign{Memory, "DIMM A3", Critical, true}},
		{"", "Correctable memory error rate exceeded for DIMM_A3.", "Critical", Sign{Memory, "DIMM A3", Critical, true}},
		{"", "Persistent correctable memory errors detected on a memory device at location(s) DIMM_B1.", "Warning", Sign{Memory, "DIMM B1", Warning, true}},
		{"", "Correctable memory error logging disabled for a memory device at location DIMM_A3.", "Critical", Sign{Memory, "DIMM A3", Critical, true}},
		{"", "The memory health monitor feature has detected a degradation in the DIMM installed in DIMM_A3.", "Warning", Sign{Memory, "DIMM A3", Warning, true}},
		{"Memory #0x0a", "Correctable ECC", "critical", Sign{Memory, "", Info, false}},
		{"Memory #0x0a", "Uncorrectable ECC", "", Sign{Memory, "", Critical, true}},
		{"", "Uncorrectable ECC @ DIMMA1 - Asserted", "", Sign{Memory, "DIMM A1", Critical, true}},
		{"", "Memory Uncorrectable ECC @ P2-DIMMB1", "", Sign{Memory, "P2 DIMM B1", Critical, true}},
		{"", "Uncorrectable Memory Error Detected (Processor 1, Memory Module 3)", "Critical", Sign{Memory, "CPU 1 DIMM 3", Critical, true}},
		{"", "Corrected Memory Error threshold exceeded (Processor 2, Memory Module 5)", "Caution", Sign{Memory, "CPU 2 DIMM 5", Warning, true}},
		{"", "EDAC MC0: 1 CE memory read error on CPU_SrcID#0_MC#0_Chan#1_DIMM#0 (channel:1 slot:0 page:0x12 offset:0x0)", "", Sign{Memory, "CPU_SrcID#0_MC#0_Chan#1_DIMM#0", Info, false}},
		{"", "EDAC MC1: 1 UE memory read error on CPU_SrcID#1_MC#0_Chan#0_DIMM#1", "", Sign{Memory, "CPU_SrcID#1_MC#0_Chan#0_DIMM#1", Critical, true}},

		{"", "CPU 1 has an internal error (IERR).", "Critical", Sign{Processor, "CPU 1", Critical, true}},
		{"", "The Processor CPU 2 has Failed with IERR.", "", Sign{Processor, "CPU 2", Critical, true}},
		{"", "Uncorrectable Machine Check Exception (Processor 1, APIC ID 0x00000000, Bank 0x00000004, Status 0xB2000000'00070005)", "Critical", Sign{Processor, "CPU 1", Critical, true}},
		{"", "mce: [Hardware Error]: CPU 12: Machine Check: 0 Bank 5: be00000000800400", "", Sign{Processor, "CPU 12", Critical, true}},
		{"", "CPU3: Core temperature above threshold, cpu clock throttled (total events = 1)", "", Sign{Temperature, "CPU 3", Warning, false}},
		{"", "mce: CPU3: Core temperature above threshold, cpu clock throttled (total events = 130)", "", Sign{Temperature, "CPU 3", Warning, false}},
		{"", "mce: CPU3: Package temperature is above threshold, cpu clock is throttled", "", Sign{Temperature, "CPU 3", Warning, false}},
		// One that was corrected, as an AMD writes it at the highest level of the kernel, and one that was not.
		{"", "[Hardware Error]: Corrected error, no action required.", "", Sign{Processor, "", Info, false}},
		{"", "[Hardware Error]: CPU:0 (17:31:0) MC17_STATUS[Over|CE|MiscV|AddrV|-|-|SyndV|CECC|-|-|-]: 0xdc2040000000011b", "", Sign{Processor, "CPU 0", Info, false}},
		{"", "[Hardware Error]: Unified Memory Controller Ext. Error Code: 0, DRAM ECC error.", "", Sign{Memory, "", Info, false}},
		{"", "[Hardware Error]: cache level: L3/GEN, tx: GEN, mem-tx: RD", "", Sign{Processor, "", Info, false}},
		{"", "[Hardware Error]: CPU:2 (17:31:0) MC1_STATUS[-|UE|MiscV|AddrV|PCC|TCC|SyndV|-|-|-|-]: 0xbe00000000010151", "", Sign{Processor, "CPU 2", Critical, true}},
		{"", "[Hardware Error]: Uncorrected, software containable error.", "", Sign{Processor, "", Critical, true}},
		{"", "[Hardware Error]: System Fatal error.", "", Sign{Processor, "", Critical, true}},
		{"", "mce: [Hardware Error]: Machine check events logged", "", Sign{Processor, "", Info, false}},
		{"", "mce: [Hardware Error]: CPU 12: Machine Check: 0 Bank 8: 8c00004000010090", "", Sign{Processor, "CPU 12", Info, false}},
		{"", "mce: [Hardware Error]: CPU 4: Machine Check Exception: 5 Bank 3: be00000000800400", "", Sign{Processor, "CPU 4", Critical, true}},
		{"", "mce: [Hardware Error]: Machine check: Processor context corrupt", "", Sign{Processor, "", Critical, true}},
		{"", "{1}[Hardware Error]: event severity: corrected", "", Sign{Processor, "", Info, false}},
		{"", "{1}[Hardware Error]: event severity: fatal", "", Sign{Processor, "", Critical, true}},
		{"Processor #0x46", "Correctable Machine Check Error", "", Sign{Processor, "", Info, false}},

		{"", "A bus fatal error was detected on a component at bus 59 device 0 function 0.", "Critical", Sign{PCI, "0000:3b:00.0", Critical, true}},
		{"", "A fatal error was detected on a component at slot 3.", "Critical", Sign{PCI, "slot 3", Critical, true}},
		{"", "pcieport 0000:3a:00.0: AER: Uncorrected (Fatal) error received: 0000:3b:00.0", "", Sign{PCI, "0000:3a:00.0", Critical, true}},
		{"", "pcieport 0000:3a:00.0: AER: Corrected error received: 0000:3b:00.0", "", Sign{PCI, "0000:3a:00.0", Info, false}},

		{"", "NVRM: Xid (PCI:0000:3b:00): 79, pid='<unknown>', name=<unknown>, GPU has fallen off the bus.", "", Sign{GPU, "0000:3b:00.0", Critical, true}},
		{"", "NVRM: Xid (PCI:0000:86:00): 13, pid=4120, Graphics SM Warp Exception", "", Sign{GPU, "0000:86:00.0", Warning, false}},

		{"Power Supply #0x0b", "Failure detected", "", Sign{Power, "", Critical, true}},
		{"", "Power supply 2 failed.", "Critical", Sign{Power, "PSU 2", Critical, true}},
		{"", "The power input for power supply 1 is lost.", "Critical", Sign{Power, "PSU 1", Critical, false}},
		{"PS2 Status", "Power Supply AC lost", "", Sign{Power, "PSU 2", Warning, false}},
		{"", "The power input for power supply 1 has been restored.", "OK", Sign{Power, "PSU 1", Info, false}},
		{"", "Power supply redundancy is lost.", "Critical", Sign{Power, "", Critical, false}},

		{"", "OS Critical Stop: Run-time Critical Stop", "", Sign{System, "", Critical, false}},
		{"", "The watchdog timer reset the system.", "Critical", Sign{System, "", Critical, false}},
		// The names of IPMI's sensors say the worst that each can tell.
		{"OS Critical Stop #0x46", "OS Graceful Shutdown", "", Sign{Off, "", Info, false}},
		{"OS Critical Stop #0x46", "OS graceful stop", "", Sign{Off, "", Info, false}},
		{"OS Critical Stop #0x46", "Run-time Critical Stop", "", Sign{System, "", Critical, false}},
		{"Watchdog2 #0x46", "Timer expired, status only (no action, no interrupt)", "", Sign{System, "", Info, false}},
		{"Watchdog2 #0x46", "Hard Reset", "", Sign{System, "", Critical, false}},
		{"", "NETDEV WATCHDOG: eth0 (ixgbe): transmit queue 3 timed out", "", Sign{Network, "eth0", Warning, false}},
		{"Slot / Connector #0x46", "Slot / Connector Device installed/attached", "", Sign{Other, "", Info, false}},
		{"", "Fan redundancy is lost.", "Critical", Sign{Fan, "", Critical, false}},
		{"", "The fans are redundant.", "OK", Sign{Fan, "", Info, false}},
		{"Fan Redundancy #0x75", "Fully Redundant", "", Sign{Fan, "", Info, false}},
		{"CPU1 Status", "MCE", "Critical", Sign{Processor, "CPU 1", Critical, true}},
		{"", "The storage controller reports an error, no action was taken on drive 3 failed.", "Critical", Sign{Storage, "disk 3", Critical, false}},
		{"", "watchdog: BUG: soft lockup - CPU#7 stuck for 22s! [python3:4211]", "", Sign{System, "", Critical, false}},
		{"", "Out of memory: Killed process 4211 (python3) total-vm:81788928kB", "", Sign{System, "", Warning, false}},

		{"", "blk_update_request: I/O error, dev sdb, sector 1953525160 op 0x0:(READ)", "", Sign{Storage, "sdb", Warning, true}},
		{"", "nvme nvme2: controller is down; will reset: CSTS=0xffffffff", "", Sign{Storage, "nvme2", Warning, true}},
		{"", "Fault detected on drive 3 in disk drive bay 1.", "Critical", Sign{Storage, "disk 3", Critical, false}},

		{"Inlet Temp", "Upper Non-critical going high", "warning", Sign{Temperature, "", Warning, false}},
		{"Inlet Temp", "Upper Non-critical going high (deasserted)", "warning", Sign{Temperature, "", Info, false}},
		{"FAN2", "Lower Non-critical going low", "warning", Sign{Fan, "Fan 2", Warning, false}},
		{"12V", "Lower Critical going low", "critical", Sign{Voltage, "", Critical, false}},

		{"System Boot Initiated #0x09", "Initiated by power up", "", Sign{On, "", Info, false}},
		{"", "The system started.", "OK", Sign{Boot, "", Info, false}},
		{"Power Unit #0x01", "Power off/down", "", Sign{Off, "", Info, false}},
		{"", "Log cleared.", "OK", Sign{Access, "", Info, false}},
		{"", "An OEM diagnostic event occurred.", "OK", Sign{Other, "", Info, false}},
	} {
		if got := Read(c.sensor, c.message, c.severity); got != c.want {
			t.Errorf("%q %q (%s)\n got %+v\nwant %+v", c.sensor, c.message, c.severity, got, c.want)
		}
	}
}

func TestSameModule(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"DIMM A3", "DIMM_A3", true}, {"A3", "DIMM.Socket.A3", true}, {"P1 DIMM A1", "P1-DIMMA1", true}, {"PROC 1 DIMM 3", "CPU 1 DIMM 3", true}, {"A3", "A13", false}, {"DIMM", "", false}} {
		if got := SameModule(c.a, c.b); got != c.want {
			t.Errorf("%q and %q: %v", c.a, c.b, got)
		}
	}
}
