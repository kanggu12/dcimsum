package model

// Orders to devices beside the switch itself: the nodes of a device taken out of work in their
// clusters before it goes off and put back after it is on, and the outlets of PDUs that switch a
// device without a BMC.

// PowerOptions is how an order reaches a device and what it does around the switch itself.
type PowerOptions struct {
	Via    string `db:"via" json:"via" enum:"bmc,outlets,outlet" doc:"bmc: through the device's BMC. outlets: through every PDU outlet that a power cable of the device goes to. outlet: one outlet of a PDU, named in outlet; the device is then the PDU."`
	Outlet string `db:"outlet" json:"outlet,omitempty" doc:"For via outlet: the outlet, as the PDU numbers it."`
	// Drain and DrainWait are seconds in the database and in the API alike.
	Drain     bool  `db:"drain" json:"drain" doc:"The device's nodes were taken out of work in their clusters first, and the device was switched off once they were empty."`
	DrainWait int64 `db:"drain_wait" json:"drain_wait" doc:"With drain: how many seconds it waited at most for the nodes to be empty."`
	PutBack   bool  `db:"put_back" json:"put_back" doc:"Once the device was on and its nodes answered their clusters again, the nodes that dcimsum had taken out of work were put back."`
}

// The ways an order reaches a device.
const (
	ViaBMC     = "bmc"
	ViaOutlets = "outlets"
	ViaOutlet  = "outlet"
)

// The steps of orders, besides the switch itself.
const (
	// StepDrain takes a node out of work: drain in Slurm, cordon and eviction in Kubernetes.
	StepDrain = "drain"
	// StepWait waits until a node runs nothing more.
	StepWait = "wait"
	// StepPutBack puts a node back into work: resume in Slurm, uncordon in Kubernetes.
	StepPutBack = "put_back"
	// StepOutletOn, StepOutletOff and StepOutletCycle switch an outlet of a PDU; StepReadBack reads
	// the outlets back after it.
	StepOutletOn    = "outlet_on"
	StepOutletOff   = "outlet_off"
	StepOutletCycle = "outlet_cycle"
	StepReadBack    = "read_back"
)

// How a step ended.
const (
	StepDone    = "done"
	StepAlready = "already"
	StepSkipped = "skipped"
	StepRefused = "refused"
	StepTimeout = "timeout"
	StepFailed  = "failed"
)

// PowerStep is one step of an order to a device besides the switch itself, or of putting its nodes
// back into work.
type PowerStep struct {
	ID            int64  `db:"id" json:"id"`
	JobID         *int64 `db:"job_id" json:"job_id"`
	DeviceID      int64  `db:"device_id" json:"device_id"`
	DeviceName    string `db:"-" json:"device_name"`
	PowerActionID *int64 `db:"power_action_id" json:"power_action_id" doc:"The order it is a step of; none for putting nodes back on its own."`
	At            Millis `db:"at" json:"at"`
	Step          string `db:"step" json:"step" enum:"drain,wait,put_back,outlet_on,outlet_off,outlet_cycle,read_back"`
	Target        string `db:"target" json:"target" doc:"What it was done to: a node as cluster/node, or an outlet as PDU/outlet."`
	State         string `db:"state" json:"state" enum:"done,already,skipped,refused,timeout,failed" doc:"refused: the cluster or the PDU said no. timeout: it did not come to pass in its time. skipped: there was nothing to do, or it was not dcimsum's to undo."`
	Detail        string `db:"detail" json:"detail"`
}

// PowerClusterNode is what a cluster says of a device that an order would switch off, for the one who gives
// it.
type PowerClusterNode struct {
	DeviceID  int64  `json:"device_id"`
	ClusterID int64  `json:"cluster_id"`
	Cluster   string `json:"cluster"`
	Kind      string `json:"kind" enum:"kubernetes,slurm"`
	Node      string `json:"node"`
	State     string `json:"state" enum:"ready,drained,down,unknown,firing"`
	Says      string `json:"says" doc:"The state in the cluster's own words."`
	Jobs      *int64 `json:"jobs" required:"false" doc:"For slurm: the jobs that run on it; null when the account may not see them."`
	Pods      *int64 `json:"pods" required:"false" doc:"For kubernetes: the pods on it that have not ended; null when the token may not list them."`
	OutOfWork bool   `json:"out_of_work" doc:"It takes no new work: drained, or cordoned."`
	Ours      bool   `json:"ours" doc:"dcimsum took it out of work, and may put it back."`
	CanDrain  bool   `json:"can_drain" doc:"The cluster lets dcimsum take its nodes out of work before their devices are switched off."`
	// AnsweredAt and Stale say how old this is, as of the cluster.
	AnsweredAt *Millis `json:"answered_at"`
	Stale      bool    `json:"stale" doc:"The cluster did not answer the last time, so this is how the node was at answered_at."`
}

// PowerOutlet is an outlet of a PDU that a power cable of a device goes to: what an order through
// outlets switches.
type PowerOutlet struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	DevicePort string `json:"device_port" doc:"The device's power inlet that the cable goes to."`
	PDUID      int64  `json:"pdu_id"`
	PDUName    string `json:"pdu_name"`
	Outlet     string `json:"outlet" doc:"The outlet, as the PDU's port is named."`
	State      string `json:"state,omitempty" enum:"on,off" doc:"Whether the PDU had the outlet on when it was last read; left out when it does not say, or no longer answers."`
	Switchable bool   `json:"switchable" doc:"dcimsum can switch it: the PDU has SNMP turned on and a credential for switching outlets (snmp_write)."`
	WhyCode    string `json:"why_code,omitempty" enum:"no_snmp,no_udp,no_credential,no_write_credential,unconfirmed,shared,unsupported,not_collecting,other" doc:"Why it cannot be switched: no_snmp, the PDU has SNMP turned off or no address for it; no_udp, it is reached through jump hosts, which pass on no SNMP; no_credential and no_write_credential, it has no credential to read or to switch with; unconfirmed, an admin has yet to confirm its connection; shared, another device's cable is on record in the outlet too; unsupported, it switches no outlets; not_collecting, this server does not collect."`
	Why        string `json:"why,omitempty" doc:"The same in an English sentence, with the names in it."`
	SharedWith string `json:"shared_with,omitempty" doc:"For shared: the other device and its port."`
}

// Why an order cannot switch an outlet.
const (
	SwitchNoSNMP            = "no_snmp"
	SwitchNoUDP             = "no_udp"
	SwitchNoCredential      = "no_credential"
	SwitchNoWriteCredential = "no_write_credential"
	SwitchUnconfirmed       = "unconfirmed"
	SwitchShared            = "shared"
	SwitchUnsupported       = "unsupported"
	SwitchNotCollecting     = "not_collecting"
	SwitchOther             = "other"
)
