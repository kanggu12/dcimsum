package example

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The clusters that the machines of the example are nodes of: the GPU servers are of a Kubernetes,
// and the compute nodes of a Slurm. Like the machines they do not exist, and this package says what
// they would.

// controlPlane is the node of the Kubernetes that is no device on record, as the control plane of
// many a cluster is a virtual machine: it is there to show what such a node looks like.
const controlPlane = "k8s-cp01"

// Clusters are the clusters as they are added with the example. login is the machine that has
// Slurm's commands.
func Clusters(login int64) []model.ClusterFields {
	out := []model.ClusterFields{{
		Name: "k8s-gpu", Kind: "kubernetes", Enabled: true, Issues: true, URL: "https://198.51.100.90:6443", Labels: model.Tags{},
		Description: "The GPU servers",
	}}
	if login != 0 {
		// Slurm lets dcimsum drain its nodes before they are turned off, to show how it goes; the
		// Kubernetes does not until someone turns it on.
		out = append(out, model.ClusterFields{Name: "slurm-cn", Kind: "slurm", Enabled: true, Issues: true, Drain: true, DeviceID: &login, Labels: model.Tags{}, Description: "The compute nodes"})
	}
	return out
}

// Know gives the world the installation it is in, which tells the clusters the example made from the
// person's own, and which machine was told something.
func (w *World) Know(st *store.Store) { w.st = st }

// Cluster is what a cluster of the example says of its nodes at a time. ok is false for a cluster that
// is not the example's or that was given an address that leads somewhere.
func (w *World) Cluster(ctx context.Context, c *model.Cluster, at time.Time) (r *model.ClusterReading, ok bool) {
	if w.st == nil || !w.st.MadeClusterByExample(ctx, c.ID) {
		return nil, false
	}
	// Those that were turned off, on or restarted since the server started, by name.
	w.orders.mu.Lock()
	var told []int64
	for id := range w.orders.told {
		told = append(told, id)
	}
	w.orders.mu.Unlock()
	now := map[string]machine{}
	for _, id := range told {
		if d, err := w.st.GetStoredDevice(ctx, w.st.Read(), id); err == nil {
			now[d.Name] = w.machineAt(d, at)
		}
	}
	nodes := nodes{at: at, made: c.CreatedAt.Time(), told: now, w: w}
	switch c.Kind {
	case "kubernetes":
		u, err := url.Parse(c.URL)
		if err != nil {
			return nil, false
		}
		if ip, err := netip.ParseAddr(u.Hostname()); err != nil || !forExamples(ip) {
			return nil, false
		}
		return nodes.kubernetes(), true
	case "slurm":
		if c.DeviceID == nil {
			return nil, false
		}
		login, err := w.st.GetDevice(ctx, w.st.Read(), *c.DeviceID)
		if err != nil || !w.Covers(ctx, login) {
			return nil, false
		}
		return nodes.slurm(), true
	}
	return nil, false
}

// nodes are the machines of a cluster at a time.
type nodes struct {
	at time.Time
	// made is when the example was loaded: what was so then began some time before it.
	made time.Time
	// told are the machines that were told something since the server started, by name.
	told map[string]machine
	// w has the nodes dcimsum took out of work.
	w *World
}

// takenOut marks a node that dcimsum took out of work as its cluster would show it: drained, with
// dcimsum's reason, and what still runs on it.
func (c *nodes) takenOut(kind string, n *model.NodeFields) {
	d, left := c.w.outNow(kind, n.Name, c.at)
	if d == nil {
		return
	}
	n.About.Drained, n.About.Ours, n.Reason, n.Since = true, true, d.why, model.Millis(d.at.UnixMilli())
	if kind == "kubernetes" {
		n.SetBy, n.About.Taints = d.why, []string{"node.kubernetes.io/unschedulable:NoSchedule"}
		pods := daemonPods + left
		n.About.Pods = &pods
		if n.State != model.NodeDown {
			n.State, n.Says = model.NodeDrained, "Ready,SchedulingDisabled"
		}
		return
	}
	n.SetBy, n.About.Jobs = "slurm", &left
	if n.State != model.NodeDown {
		n.State, n.Says = model.NodeDrained, "IDLE+DRAIN"
		if left > 0 {
			n.Says = "MIXED+DRAIN"
		} else {
			n.About.CPUsUsed = 0
		}
	}
}

func (c *nodes) machine(name, modelName string) machine {
	if m, ok := c.told[name]; ok {
		return m
	}
	return machineOf(name, "server", modelName)
}

// before is a time before the example was loaded.
func (c *nodes) before(d time.Duration) model.Millis {
	return model.Millis(c.made.Add(-d).UnixMilli())
}

// silentSince is since when a machine does not answer: 0 for one that was turned off from here, which
// is since it was first seen so.
func (c *nodes) silentSince(name string) model.Millis {
	if _, ok := c.told[name]; ok {
		return 0
	}
	return since(name, health.ClusterNode, c.made)
}

// kubernetes is the GPU servers that are in use, one of which is cordoned for the GPU it lost.
func (c *nodes) kubernetes() *model.ClusterReading {
	out := &model.ClusterReading{Software: "Kubernetes v1.35.0"}
	pods := func(n int64) *int64 { return &n }
	out.Nodes = append(out.Nodes, model.NodeFields{Name: controlPlane, Addresses: model.Tags{"198.51.100.90"}, State: model.NodeReady, Says: "Ready",
		Since: c.before(71 * 24 * time.Hour),
		About: model.NodeAbout{Roles: []string{"control-plane"}, Version: "v1.35.0", Taints: []string{"node-role.kubernetes.io/control-plane:NoSchedule"}, Pods: pods(9)}})
	for i := 1; i <= 7; i++ {
		name := fmt.Sprintf("gpu%02d", i)
		m := c.machine(name, "EX-4400G")
		n := model.NodeFields{Name: name, Addresses: model.Tags{"198.51.100." + strconv.Itoa(70+i)}, State: model.NodeReady, Says: "Ready",
			Since: model.Millis(m.booted(c.at).Add(2 * time.Minute).UnixMilli()),
			About: model.NodeAbout{Roles: []string{"gpu"}, Version: "v1.35.0", Pods: pods(6 + int64(11*m.work(c.at)))}}
		if m.silent() {
			n.State, n.Says, n.Since, n.Reason = model.NodeDown, "NotReady", c.silentSince(name), "NodeStatusUnknown: Kubelet stopped posting node status"
		}
		if name == lostGPU {
			n.Says += ",SchedulingDisabled"
			n.About.Drained, n.About.Taints, n.About.Pods = true, []string{"node.kubernetes.io/unschedulable:NoSchedule"}, pods(6)
			if n.State != model.NodeDown {
				n.State, n.Since = model.NodeDrained, c.before(8*time.Hour)
			}
		}
		c.takenOut("kubernetes", &n)
		out.Nodes = append(out.Nodes, n)
	}
	return out
}

// aside are the compute nodes that someone set aside in Slurm, and why.
var aside = map[string]struct {
	reason string
	since  time.Duration
}{
	recordedBad: {"no power, waiting for a board", 19 * time.Hour},
	dyingDisk:   {"disk 2 to be replaced", 3 * 24 * time.Hour},
	offline:     {"memory upgrade", 6 * 24 * time.Hour},
	retiring:    {"to be taken out", 9 * 24 * time.Hour},
}

// retiring is the compute node that is being taken out.
const retiring = "cn031"

// slurm is the compute nodes: at work, waiting for some, set aside, and one that does not answer.
func (c *nodes) slurm() *model.ClusterReading {
	out := &model.ClusterReading{Software: "Slurm 24.11.5"}
	for i := 1; i <= 60; i++ {
		name := fmt.Sprintf("cn%03d", i)
		m := c.machine(name, "")
		n := model.NodeFields{Name: name, Addresses: model.Tags{}, State: model.NodeReady, Says: "IDLE", Since: model.Millis(m.booted(c.at).UnixMilli()),
			About: model.NodeAbout{Version: "24.11.5", Partitions: []string{"batch"}, CPUs: 2 * int64(m.cores)}}
		if i > 50 {
			n.About.Partitions = []string{"batch", "debug"}
		}
		busy := m.work(c.at)
		// Its jobs, as squeue counts them: some small ones on a node that is half busy.
		jobs := workOf(&model.Cluster{ClusterFields: model.ClusterFields{Kind: "slurm"}}, m, c.at)
		n.About.Jobs = &jobs
		if busy > 0.1 {
			n.Says, n.About.CPUsUsed = "MIXED", int64(float64(n.About.CPUs)*busy)
			if busy > 0.9 {
				n.Says, n.About.CPUsUsed = "ALLOCATED", n.About.CPUs
			}
		}
		if a, ok := aside[name]; ok {
			// It takes no new job, and the last one ended long ago.
			n.State, n.Says, n.About.Drained, n.About.CPUsUsed = model.NodeDrained, "IDLE+DRAIN", true, 0
			n.Reason, n.SetBy, n.Since = a.reason, "ops", c.before(a.since)
			if m.silent() {
				n.State, n.Says = model.NodeDown, "DOWN+DRAIN+NOT_RESPONDING"
			}
		} else if m.silent() {
			n.State, n.Says, n.Since, n.About.CPUsUsed = model.NodeDown, "DOWN+NOT_RESPONDING", c.silentSince(name), 0
			n.Reason, n.SetBy = "Not responding", "slurm"
		}
		if n.State != model.NodeReady {
			jobs = 0
		}
		c.takenOut("slurm", &n)
		out.Nodes = append(out.Nodes, n)
	}
	return out
}
