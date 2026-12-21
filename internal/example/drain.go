package example

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The nodes of the example's clusters are taken out of work and put back as a real Slurm and
// Kubernetes would do it, in memory: what runs on a node ends some seconds after it was drained or
// cordoned, and a node that someone else set aside is left to them.

// emptyIn is how long the work of a node takes to end once it takes no new work, in the machines'
// seconds.
const emptyIn = 20

// daemonPods are the pods of a GPU server that stay on it, from DaemonSets: the network, the proxy and
// the GPU's own.
const daemonPods = 3

// outOfWork are the nodes dcimsum took out of work since the server started.
type outOfWork struct {
	mu sync.Mutex
	// nodes are by cluster kind and node name.
	nodes map[string]*drained
}

// drained is a node dcimsum took out of work: why, since when, and how much ran on it then.
type drained struct {
	why  string
	at   time.Time
	work int64
}

func nodeKey(c *model.Cluster, node string) string { return c.Kind + "/" + node }

// isNode is whether a cluster of the example has a node of the name, and the machine it is.
func isNode(c *model.Cluster, node string) bool {
	switch c.Kind {
	case "kubernetes":
		return node == controlPlane || (len(node) == 5 && strings.HasPrefix(node, "gpu") && node >= "gpu01" && node <= "gpu07")
	case "slurm":
		return len(node) == 5 && strings.HasPrefix(node, "cn") && node >= "cn001" && node <= "cn060"
	}
	return false
}

// setAside is why someone else set a node aside, or "".
func setAside(c *model.Cluster, node string) string {
	if c.Kind == "kubernetes" && node == lostGPU {
		return "cordoned for the GPU it lost"
	}
	if a, ok := aside[node]; ok && c.Kind == "slurm" {
		return a.reason
	}
	return ""
}

// nodeMachine is the machine of a node as the clusters' reading has it before any order.
func nodeMachine(c *model.Cluster, node string) machine {
	if c.Kind == "kubernetes" {
		return machineOf(node, "server", "EX-4400G")
	}
	return machineOf(node, "server", "")
}

// workOf is what a node of a cluster runs at a time: the jobs of a compute node, or the pods of a GPU
// server that are not of a DaemonSet.
func workOf(c *model.Cluster, m machine, at time.Time) int64 {
	if m.silent() {
		return 0
	}
	busy := m.work(at)
	if c.Kind == "kubernetes" {
		return 3 + int64(11*busy)
	}
	if busy <= 0.1 {
		return 0
	}
	return 1 + int64(3*busy)
}

// left is how much of what ran on a node when it was drained still runs at a time.
func (w *World) left(d *drained, at time.Time) int64 {
	gone := at.Sub(d.at).Seconds() / (emptyIn * w.orders.pace.Seconds())
	return int64(math.Ceil(float64(d.work) * math.Max(0, 1-gone)))
}

// Drain takes a node of a cluster of the example out of work.
func (w *World) Drain(c *model.Cluster, node, why string) (bool, error) {
	if !isNode(c, node) {
		return false, collect.Errorf(collect.NotConfigured, "%s has no node %s", c.Name, node)
	}
	if setAside(c, node) != "" {
		return true, nil
	}
	w.out.mu.Lock()
	defer w.out.mu.Unlock()
	if w.out.nodes == nil {
		w.out.nodes = map[string]*drained{}
	}
	if _, ok := w.out.nodes[nodeKey(c, node)]; ok {
		return true, nil
	}
	now := time.Now()
	w.out.nodes[nodeKey(c, node)] = &drained{why: why, at: now, work: workOf(c, nodeMachine(c, node), now)}
	return false, nil
}

// Left is how much a node still runs, and what.
func (w *World) Left(c *model.Cluster, node string) (int64, string, error) {
	w.out.mu.Lock()
	d, ok := w.out.nodes[nodeKey(c, node)]
	w.out.mu.Unlock()
	if !ok {
		if setAside(c, node) != "" {
			return 0, "", nil
		}
		return 0, "", collect.Errorf(collect.Refused, "%s takes work again: someone put it back", node)
	}
	n := w.left(d, time.Now())
	switch {
	case n == 0:
		return 0, "", nil
	case c.Kind == "kubernetes":
		return n, plural(n, "pod"), nil
	}
	return n, plural(n, "job"), nil
}

// PutBack puts a node that dcimsum took out of work back.
func (w *World) PutBack(c *model.Cluster, node string) (bool, string, error) {
	if why := setAside(c, node); why != "" {
		return false, "someone else set it aside: " + why, nil
	}
	w.out.mu.Lock()
	defer w.out.mu.Unlock()
	if _, ok := w.out.nodes[nodeKey(c, node)]; !ok {
		return false, "it takes work already", nil
	}
	delete(w.out.nodes, nodeKey(c, node))
	return true, "", nil
}

// Answers is how a node of the example looks to its cluster now: it answers unless its machine is
// off, hangs or still starts, and its boot is when its machine last started.
func (w *World) Answers(ctx context.Context, c *model.Cluster, node string) (collect.NodeSeen, error) {
	if !isNode(c, node) {
		return collect.NodeSeen{}, collect.Errorf(collect.NotConfigured, "%s has no node %s", c.Name, node)
	}
	now := time.Now()
	m := w.nodeNow(ctx, c, node, now)
	return collect.NodeSeen{Answers: !m.silent(), Boot: m.booted(now).UTC().Format(time.RFC3339Nano)}, nil
}

// nodeNow is the machine of a node at a time, after what it was told: the clusters' reading finds
// the device of a node by its name the same way.
func (w *World) nodeNow(ctx context.Context, c *model.Cluster, node string, at time.Time) machine {
	if w.st != nil {
		w.orders.mu.Lock()
		var told []int64
		for id := range w.orders.told {
			told = append(told, id)
		}
		w.orders.mu.Unlock()
		for _, id := range told {
			if d, err := w.st.GetStoredDevice(ctx, w.st.Read(), id); err == nil && d.Name == node {
				return w.machineAt(d, at)
			}
		}
	}
	// Told nothing since the server started: as the reading has it.
	return nodeMachine(c, node)
}

// outNow is how a node dcimsum took out of work reads at a time, or nil.
func (w *World) outNow(kind, node string, at time.Time) (d *drained, left int64) {
	w.out.mu.Lock()
	defer w.out.mu.Unlock()
	d = w.out.nodes[kind+"/"+node]
	if d == nil {
		return nil, 0
	}
	return d, w.left(d, at)
}

// plural is a count with its word.
func plural(n int64, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.FormatInt(n, 10) + " " + word + "s"
}
