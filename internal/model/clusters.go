package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// The states of a node. A cluster has many words for how a node is; these are what they come to.
const (
	// NodeReady takes work.
	NodeReady = "ready"
	// NodeDrained takes no new work because someone said so: cordoned, drained or set aside.
	NodeDrained = "drained"
	// NodeDown does not work, or does not answer the cluster.
	NodeDown = "down"
	// NodeUnknown is one the cluster says nothing of, such as one it waits for.
	NodeUnknown = "unknown"
	// NodeFiring is a machine that alerts of a Prometheus are firing for.
	NodeFiring = "firing"
)

// NodeStates are the states, the worst first.
var NodeStates = []string{NodeDown, NodeFiring, NodeDrained, NodeUnknown, NodeReady}

// ClusterFields is what a cluster is besides its token or password.
type ClusterFields struct {
	Name    string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	Kind    string `db:"kind" json:"kind" enum:"kubernetes,slurm,prometheus" doc:"What is asked: a Kubernetes API, a Slurm through one of its machines, or a Prometheus or Alertmanager. It cannot be changed later."`
	Enabled bool   `db:"enabled" json:"enabled" doc:"Read every minute."`
	Issues  bool   `db:"issues" json:"issues" doc:"A node that is down, or an alert that fires, is an issue of its device."`
	URL     string `db:"url" json:"url,omitempty" maxLength:"2000" doc:"The address of the API, for kubernetes and prometheus, such as https://203.0.113.10:6443."`
	CA      string `db:"ca" json:"ca,omitempty" maxLength:"200000" doc:"The certificate of the authority that signed the address's certificate, in PEM or as base64 of it as a kubeconfig has it. Empty trusts the authorities this server's system trusts."`
	// Username with a password signs in the simple way; a password without one is a bearer token.
	Username string `db:"username" json:"username,omitempty" maxLength:"255" doc:"For prometheus: the user of basic auth. Empty sends the secret as a bearer token."`
	Labels   Tags   `db:"labels" json:"labels,omitempty" maxItems:"5" nullable:"false" doc:"For prometheus: the labels of an alert that name the machine; the first one an alert has is taken. Empty is instance."`
	DeviceID *int64 `db:"device_id" json:"device_id,omitempty" minimum:"1" doc:"For slurm: the device whose commands are used, reached over SSH as collection reaches it."`
	Drain    bool   `db:"drain" json:"drain,omitempty" doc:"For kubernetes and slurm: before a device is switched off, dcimsum may take its node out of work, to drain it in Slurm or to cordon it and evict its pods in Kubernetes, and put it back after. Off unless it is turned on."`

	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// ClusterInput is a cluster as it is sent in. The secret goes in and never comes back out.
type ClusterInput struct {
	ClusterFields
	Secret *string `db:"-" json:"secret,omitempty" maxLength:"20000" writeOnly:"true" doc:"The bearer token, or the password of the user. Left out of a change, the stored one stays; empty takes it away."`
}

// ClusterCounts are how many nodes a cluster has, by state.
type ClusterCounts struct {
	Total   int64 `json:"total"`
	Ready   int64 `json:"ready"`
	Drained int64 `json:"drained"`
	Down    int64 `json:"down"`
	Unknown int64 `json:"unknown"`
	Firing  int64 `json:"firing"`
	// Unmatched are those that are no device yet, without the ones a person said are none.
	Unmatched int64 `json:"unmatched" doc:"Nodes that no device was found for and that nobody said are none."`
}

// Cluster is a stored cluster with how its last reading went.
type Cluster struct {
	Meta
	ClusterFields
	HasSecret  bool    `db:"has_secret" json:"has_secret"`
	DeviceName string  `db:"-" json:"device_name"`
	Software   string  `db:"software" json:"software" doc:"What the cluster says it runs, as Kubernetes v1.35.0."`
	AskedAt    *Millis `db:"asked_at" json:"asked_at" doc:"When it was last asked."`
	AnsweredAt *Millis `db:"answered_at" json:"answered_at" doc:"When it last answered: the states of its nodes are of then."`
	Error      string  `db:"error" json:"error" doc:"Why the last reading failed, as collection names it: unreachable, timeout, auth, permission, certificate, protocol, not_configured and so on. Empty when it did not."`
	Detail     string  `db:"detail" json:"detail"`
	LeftOut    int64   `db:"left_out" json:"left_out" doc:"Alerts that fire and name no machine."`

	Nodes ClusterCounts `db:"-" json:"nodes"`
}

// ClusterAlert is one alert that fires for a machine.
type ClusterAlert struct {
	Name     string `json:"name"`
	Severity string `json:"severity,omitempty" doc:"The alert's own word."`
	Level    string `json:"level,omitempty" enum:",warning,critical" doc:"The level of the issue it is; empty for one that is none, such as an info."`
	Summary  string `json:"summary,omitempty"`
	Since    Millis `json:"since"`
}

// NodeAbout is what else a cluster says of a node. What its kind does not have is left out.
type NodeAbout struct {
	Roles      []string       `json:"roles,omitempty"`
	Partitions []string       `json:"partitions,omitempty"`
	Version    string         `json:"version,omitempty" doc:"The version of the kubelet or of slurmd."`
	Taints     []string       `json:"taints,omitempty"`
	Pressure   []string       `json:"pressure,omitempty" doc:"What the node is short of: MemoryPressure, DiskPressure, PIDPressure or NetworkUnavailable."`
	Pods       *int64         `json:"pods,omitempty"`
	Jobs       *int64         `json:"jobs,omitempty" doc:"For slurm: the jobs that run on it, are suspended on it or are completing."`
	Ours       bool           `json:"ours,omitempty" doc:"dcimsum took it out of work before its device was switched off: the reason of its drain, or a mark on the node, says so."`
	CPUs       int64          `json:"cpus,omitempty"`
	CPUsUsed   int64          `json:"cpus_used,omitempty"`
	GRES       string         `json:"gres,omitempty" doc:"What Slurm calls generic resources, as gpu:8."`
	Drained    bool           `json:"drained,omitempty" doc:"Set aside by someone, also when it is down besides."`
	Alerts     []ClusterAlert `json:"alerts,omitempty"`
}

// Value stores it as a JSON object.
func (a NodeAbout) Value() (driver.Value, error) {
	b, err := json.Marshal(a)
	// PostgreSQL reads no JSON with a zero byte in it.
	return strings.ReplaceAll(string(b), `\u0000`, ""), err
}

// Scan reads what Value stored.
func (a *NodeAbout) Scan(src any) error {
	*a = NodeAbout{}
	switch v := src.(type) {
	case string:
		return json.Unmarshal([]byte(v), a)
	case []byte:
		return json.Unmarshal(v, a)
	}
	return errors.New("about a node: not text")
}

// NodeFields is a node as its cluster says it is.
type NodeFields struct {
	Name string `db:"name" json:"name"`
	// Hostname is what the cluster calls the machine where that is not the node's name.
	Hostname  string    `db:"hostname" json:"hostname,omitempty"`
	Addresses Tags      `db:"addresses" json:"addresses" nullable:"false"`
	State     string    `db:"state" json:"state" enum:"ready,drained,down,unknown,firing"`
	Says      string    `db:"says" json:"says" doc:"The state in the cluster's own words, as Ready,SchedulingDisabled or IDLE+DRAIN."`
	Since     Millis    `db:"since" json:"since" doc:"Since when it is in this state: what the cluster says, or when it was first seen so."`
	Reason    string    `db:"reason" json:"reason"`
	SetBy     string    `db:"set_by" json:"set_by" doc:"Who gave the reason, where the cluster says."`
	About     NodeAbout `db:"about" json:"about"`
}

// ClusterNode is a node with the device it was found to be.
type ClusterNode struct {
	ID        int64 `db:"id" json:"id"`
	ClusterID int64 `db:"cluster_id" json:"cluster_id"`
	NodeFields
	DeviceID *int64 `db:"device_id" json:"device_id"`
	Matched  string `db:"matched" json:"matched" enum:",picked,name,hostname,address,many,none" doc:"How the device was found: picked by a person, or by name, hostname or address. many is one that several devices could be, none one a person said is no device here; empty is one that none was found for."`

	ClusterName string `db:"-" json:"cluster_name"`
	ClusterKind string `db:"-" json:"cluster_kind"`
	DeviceName  string `db:"-" json:"device_name"`
	RackName    string `db:"-" json:"rack_name"`
	// AnsweredAt is the cluster's, for how old this is; Stale that the cluster has not answered
	// since or is not read any more.
	AnsweredAt *Millis `db:"-" json:"answered_at"`
	Stale      bool    `db:"-" json:"stale" doc:"The cluster did not answer the last time, so this is how the node was at answered_at."`
}

// DeviceNode is what a cluster says of a device, in the device itself.
type DeviceNode struct {
	ClusterID  int64     `json:"cluster_id"`
	Cluster    string    `json:"cluster"`
	Kind       string    `json:"kind" enum:"kubernetes,slurm,prometheus"`
	Node       string    `json:"node"`
	State      string    `json:"state" enum:"ready,drained,down,unknown,firing"`
	Says       string    `json:"says"`
	Since      Millis    `json:"since"`
	Reason     string    `json:"reason"`
	SetBy      string    `json:"set_by"`
	About      NodeAbout `json:"about"`
	AnsweredAt *Millis   `json:"answered_at"`
	Stale      bool      `json:"stale"`
}

// NodeStateOf is what the clusters say of a device together: the worst of it, as an overview of many
// devices has room for one state each. What a cluster said before it stopped answering is not known
// to be so now. Empty is a device that is a node of none.
func NodeStateOf(nodes []DeviceNode) string {
	worst := len(NodeStates)
	for i := range nodes {
		state := nodes[i].State
		if nodes[i].Stale {
			state = NodeUnknown
		}
		if at := slices.Index(NodeStates, state); at >= 0 {
			worst = min(worst, at)
		}
	}
	if worst == len(NodeStates) {
		return ""
	}
	return NodeStates[worst]
}

// ClusterReading is what one reading of a cluster found.
type ClusterReading struct {
	Software string
	Nodes    []NodeFields
	LeftOut  int64
}
