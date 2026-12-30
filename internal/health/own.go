package health

import (
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The issues that are not found from what was read of one device: of a rack, of a room, and of the
// installation as a whole, which has dcimsum's own among them. The store finds them (store/watch.go).
const (
	// PowerOver: a PDU, a UPS, a circuit, a panel or a source carries more than its rating now. It is of the PDU or
	// UPS, of the room of the panel, or of the installation for a source that is no device. Subject is the
	// part's name, Value what it carries and Limit its rating, in watts, and Detail its level.
	PowerOver = "power.over"
	// UPSLoad: a UPS says that it is loaded past a limit of the settings.
	UPSLoad = "power.ups_load"
	// RackPowerOver: the devices of a rack draw more than it is allowed. RackWeightOver: they weigh more than it
	// may hold.
	RackPowerOver  = "rack.power_over"
	RackWeightOver = "rack.weight_over"
	// SpareLow: a room has fewer of a spare part than the fewest to keep.
	SpareLow = "spare.low"
	// ClusterUnreachable, NetBoxFailed and SecretStoreError: another system that dcimsum works with did not answer,
	// or refused. Subject is its name here and Detail the class of the failure.
	ClusterUnreachable = "cluster.unreachable"
	NetBoxFailed       = "netbox.failed"
	SecretStoreError   = "secret_store.error"
	// GatewayOffline: a gateway that devices are reached through is not connected. Subject is its name and Detail how its
	// last connection ended (model.Gateway). It stands for the devices behind it, which are not read meanwhile and have
	// no issue for that.
	GatewayOffline = "gateway.offline"
	// GatewayElsewhere: a gateway connected from an address that it never had before, within the last day. Subject is its
	// name. Its token may be in other hands.
	GatewayElsewhere = "gateway.elsewhere"
	// BackupFailed: the daily backup was not made. Detail is why.
	BackupFailed = "backup.failed"
	// SecretOld: the secret of a credential was not changed for longer than the setting has it. Value is the days
	// since and Limit the setting.
	SecretOld = "secret.old"
	// ServerLost: one of several servers of dcimsum is gone without a word. Limit is how many there were.
	ServerLost = "server.lost"
	// DataDisk: the disk with the data folder is filling. Subject is the server, and Detail backup when it has room
	// for no other backup.
	DataDisk = "server.disk"
	// AlertFailed: the messages of an alert channel do not arrive. Subject is its name.
	AlertFailed = "alert.failed"
)

// RackCodes are the kinds of issue of a rack itself, and SiteCodes those of a room or of the installation.
// PowerOver is among the devices' (Codes), and may be of a room and of the installation too.
var (
	RackCodes = []string{RackPowerOver, RackWeightOver, model.CheckOverdue, model.ReservationOver}
	SiteCodes = []string{GatewayOffline, GatewayElsewhere, ClusterUnreachable, NetBoxFailed, SecretStoreError, BackupFailed, DataDisk, ServerLost, AlertFailed, SpareLow, SecretOld}
)

// Kinds are all of them, in the order a list shows issues of the same level.
func Kinds() []string { return slices.Concat(Codes, RackCodes, SiteCodes) }

// Known is whether there is a kind of issue of this code.
func Known(code string) bool {
	return slices.Contains(Codes, code) || slices.Contains(RackCodes, code) || slices.Contains(SiteCodes, code)
}

// Group is kinds of issue that belong together: to who looks after them, in most places.
type Group struct {
	Name  string
	Codes []string
}

// Groups has every kind in one group. A channel that is told of a group is told of what joins it later.
var Groups = []Group{
	{"access", []string{NoSSH, NoBMC, NoSNMP, GatewayOffline, GatewayElsewhere, OtherMachine, PoweredOff, Link, IBPort}},
	{"hardware", []string{Drive, Array, RAIDController, PSU, GPULost, GPUFault, GPUECC, GPULink, PCILink, Module, BMCLog, KernelLog, Sensor, BMCHealth}},
	{"power", []string{PowerOver, PowerFailoverOver, PowerSingleSource, PowerOnBattery, PowerBatteryLow, UPSLoad, BankOver, BatteryReplace, SelfTest, RackPowerOver, CoolingAlarm, LeakDetected, Smoke, Inlet, GPUTemp}},
	{"capacity", []string{MountHung, Filesystem, FilesystemFilling, Memory, RackWeightOver, SpareLow, model.ReservationOver}},
	{"software", []string{ClusterNode, ClusterAlert, ToolStuck, Service, Certificate, Clock}},
	{"warranty", []string{WarrantyEnding, EndOfSupport, ReturnDue, Firmware, model.CheckOverdue}},
	{"dcimsum", []string{BackupFailed, DataDisk, ServerLost, AlertFailed, ClusterUnreachable, NetBoxFailed, SecretStoreError, SecretOld}},
}

// InGroup are the kinds of a group, none for one that there is not.
func InGroup(name string) []string {
	for _, g := range Groups {
		if g.Name == name {
			return g.Codes
		}
	}
	return nil
}

// Slow are the kinds that stay for weeks and are told once: said again every few hours, they would hide
// what cannot wait.
var Slow = append(slices.Clone(InGroup("warranty")), SecretOld, model.ReservationOver)
