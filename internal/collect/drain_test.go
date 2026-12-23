package collect

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// cluster is a Workload of nodes that empty as the test says. The real ones are tried against a
// Slurm and a Kubernetes in internal/clusters.
type cluster struct {
	mu sync.Mutex
	// nodes are each device's.
	nodes map[int64][]ClusterNode
	// drainErr is what a drain answers; out are the nodes taken out of work, by name, and
	// before those that were so already.
	drainErr error
	out      map[string]bool
	before   map[string]bool
	// left is what each look at a node finds, one after the other; the last stays. leftErr is
	// what every look answers instead.
	left    map[string][]int64
	leftErr error
	looks   int
	// silent nodes do not answer their cluster after a start.
	silent bool
	// seen is how the n-th look at a node reads, counted from 1 in answers, which a test sets
	// back to 0; nil answers at every look and tells no boot. A test that starts machines gives
	// one whose boot changes with them, as Slurm's BootTime does.
	seen    func(n int) NodeSeen
	answers int
	backErr error
	back    []string
	// calls are what was asked, in order.
	calls []string
	// onLook is done once, at the next look at a node, as something that happens during the wait.
	onLook func()
}

func (c *cluster) Nodes(_ context.Context, device int64, drain bool) ([]ClusterNode, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []ClusterNode
	for _, n := range c.nodes[device] {
		n.Ours = c.out[n.Name] && !c.before[n.Name]
		out = append(out, n)
	}
	return out, nil
}

func (c *cluster) Drain(_ context.Context, n ClusterNode, why string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "drain "+n.Name+" "+why)
	if c.drainErr != nil {
		return false, c.drainErr
	}
	if c.before[n.Name] {
		return true, nil
	}
	c.out[n.Name] = true
	return false, nil
}

func (c *cluster) Left(_ context.Context, n ClusterNode) (int64, string, error) {
	c.mu.Lock()
	hook := c.onLook
	c.onLook = nil
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.looks++
	if c.leftErr != nil {
		return 0, "", c.leftErr
	}
	l := c.left[n.Name]
	if len(l) == 0 {
		return 0, "", nil
	}
	v := l[0]
	if len(l) > 1 {
		c.left[n.Name] = l[1:]
	}
	return v, strings.Repeat("job ", int(v)), nil
}

func (c *cluster) Answers(context.Context, ClusterNode) (NodeSeen, error) {
	c.mu.Lock()
	c.answers++
	seen, n, silent := c.seen, c.answers, c.silent
	c.mu.Unlock()
	if silent {
		return NodeSeen{}, Errorf(Timeout, "the node does not answer")
	}
	if seen == nil {
		return NodeSeen{Answers: true}, nil
	}
	// Outside the lock: it may read the machine.
	return seen(n), nil
}

// startsWith has the boot of a node change each time the BMC of a box is sent an order, as a
// machine that is turned on or restarted starts again.
func (c *cluster) startsWith(e *powerEnv, b *box) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen = func(int) NodeSeen {
		e.p.mu.Lock()
		defer e.p.mu.Unlock()
		return NodeSeen{Answers: true, Boot: strconv.Itoa(len(b.sent))}
	}
}

func (c *cluster) PutBack(_ context.Context, n ClusterNode) (bool, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "put back "+n.Name)
	if c.backErr != nil {
		return false, "", c.backErr
	}
	if !c.out[n.Name] || c.before[n.Name] {
		return false, "someone else drained it", nil
	}
	delete(c.out, n.Name)
	c.back = append(c.back, n.Name)
	return true, "resumed", nil
}

// drainEnv is a power environment with a cluster, at the speed of a test.
func drainEnv(t *testing.T) (*powerEnv, *cluster) {
	e := newPowerEnv(t)
	c := newCluster()
	e.m.SetWorkload(c)
	e.m.powerTimes.drainPoll, e.m.powerTimes.answerWait, e.m.powerTimes.answerPoll = 5*time.Millisecond, 100*time.Millisecond, 5*time.Millisecond
	e.m.powerTimes.drainUnit = time.Millisecond
	return e, c
}

func newCluster() *cluster {
	return &cluster{nodes: map[int64][]ClusterNode{}, out: map[string]bool{}, before: map[string]bool{}, left: map[string][]int64{}}
}

// node makes a device a node of the cluster.
func (c *cluster) node(device int64, name string) {
	c.nodes[device] = append(c.nodes[device], ClusterNode{ClusterID: 1, Cluster: "hpc", Kind: "slurm", Name: name})
}

// steps are a job's steps, as "step target state".
func (e *powerEnv) steps(job int64) []string {
	e.t.Helper()
	list, err := e.s.ListPowerSteps(e.ctx, e.s.Read(), store.PowerStepFilter{JobID: job})
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, s := range list {
		out = append(out, s.Step+" "+s.Target+" "+s.State)
	}
	return out
}

// drained is an order that takes the nodes out of work and waits a while for them.
func drained(action string) Order {
	return Order{Action: action, Options: model.PowerOptions{Drain: true, DrainWait: 200}}
}

// A node is taken out of work, emptied, and only then is the machine switched off; every step is in
// the record of the order and in the audit log.
func TestDrainBeforeSwitchingOff(t *testing.T) {
	e, c := drainEnv(t)
	dev, b := e.box("cn1", PowerOn)
	c.node(dev, "cn1")
	c.left["cn1"] = []int64{2, 1, 0}
	a := e.order(drained(OrderShutdown), dev)["cn1"]
	if a.State != PowerConfirmed || !slices.Equal(b.sent, []string{OrderShutdown}) || !a.Drain || a.DrainWait != 200 {
		t.Fatalf("%+v, sent %v", a, b.sent)
	}
	if got := e.steps(*a.JobID); !slices.Equal(got, []string{"drain hpc/cn1 done", "wait hpc/cn1 done"}) {
		t.Errorf("steps %v", got)
	}
	if c.calls[0] != "drain cn1 dcimsum: shutdown by kim" || c.looks < 3 {
		t.Errorf("asked %v, looked %d times", c.calls, c.looks)
	}
	if n := e.count("SELECT count(*) FROM audit WHERE action IN ('device.power_drain', 'device.power_wait') AND actor = 'kim' AND entity_id = ?", dev); n != 2 {
		t.Errorf("%d entries in the audit log", n)
	}
	// One that was drained before is waited for, and is not ours to put back.
	c.before["cn1"], c.left["cn1"] = true, []int64{0}
	b.power = PowerOn
	a = e.order(drained(OrderForceOff), dev)["cn1"]
	if a.State != PowerConfirmed || !slices.Contains(e.steps(*a.JobID), "drain hpc/cn1 already") {
		t.Errorf("%+v %v", a, e.steps(*a.JobID))
	}
}

// Each way that taking out of work fails leaves the machine as it was: nothing is sent to its BMC,
// and a node the order took out goes back into work, as it was taken out for nothing.
func TestDrainFailuresSwitchNothing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		set   func(c *cluster)
		class string
		step  string
		// took is that the order took the node out before it failed.
		took bool
	}{
		{"the cluster refuses", func(c *cluster) {
			c.drainErr = Errorf(Permission, "scontrol: slurm_update error: Invalid user id")
		}, NotDrained, "drain hpc/cn1 refused", false},
		{"the cluster does not answer", func(c *cluster) { c.drainErr = Errorf(Unreachable, "no route") }, NotDrained, "drain hpc/cn1 failed", false},
		{"work goes on", func(c *cluster) { c.left["cn1"] = []int64{3} }, NotEmpty, "wait hpc/cn1 timeout", true},
		{"the cluster stops answering half way", func(c *cluster) { c.leftErr = Errorf(Timeout, "no answer") }, NotEmpty, "wait hpc/cn1 timeout", true},
		{"someone puts it back meanwhile", func(c *cluster) {
			c.leftErr = Errorf(Refused, "it takes work again (IDLE): someone resumed it")
		}, NotDrained, "wait hpc/cn1 refused", true},
		// Asked again, these say the same until the time is up: the order fails at the first.
		{"the token may not evict", func(c *cluster) {
			c.leftErr = Errorf(Permission, "evicting a pod was answered with 403")
		}, NotDrained, "wait hpc/cn1 refused", true},
		{"the cluster refuses the credential", func(c *cluster) {
			c.leftErr = Errorf(AuthFailed, "the token was refused (401)")
		}, NotDrained, "wait hpc/cn1 refused", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, c := drainEnv(t)
			dev, b := e.box("cn1", PowerOn)
			c.node(dev, "cn1")
			tc.set(c)
			a := e.order(drained(OrderShutdown), dev)["cn1"]
			if a.State != PowerFailed || a.ErrorClass != tc.class || len(b.sent) != 0 || a.SentAt != nil {
				t.Errorf("%+v, sent %v", a, b.sent)
			}
			if !strings.Contains(a.ErrorDetail, "nothing was switched") {
				t.Errorf("says %q", a.ErrorDetail)
			}
			// The cluster's reason is in it, once: the page shows it beside words that lay nothing on the BMC.
			if c.drainErr != nil && strings.Count(a.ErrorDetail, c.drainErr.Error()) != 1 {
				t.Errorf("says %q", a.ErrorDetail)
			}
			got := e.steps(*a.JobID)
			if !slices.Contains(got, tc.step) {
				t.Errorf("steps %v", got)
			}
			// What asking again cannot change ends the wait at the first look.
			if tc.class == NotDrained && tc.took && c.looks != 1 {
				t.Errorf("looked %d times", c.looks)
			}
			// Taken out by this order, it goes back; one it never took is not touched.
			if back := slices.Contains(got, "put_back hpc/cn1 done"); back != tc.took || c.out["cn1"] || tc.took != strings.Contains(a.ErrorDetail, "put back into work: hpc/cn1") {
				t.Errorf("put back %v, out of work %v, says %q", back, c.out["cn1"], a.ErrorDetail)
			}
		})
	}
	// One that took no new work before the order stays as it was, for whoever drained it.
	e, c := drainEnv(t)
	dev, _ := e.box("cn1", PowerOn)
	c.node(dev, "cn1")
	c.before["cn1"], c.out["cn1"], c.left["cn1"] = true, true, []int64{3}
	if a := e.order(drained(OrderShutdown), dev)["cn1"]; a.State != PowerFailed || slices.Contains(c.calls, "put back cn1") || !c.out["cn1"] {
		t.Errorf("drained before: %+v, asked %v", a, c.calls)
	}
	// A server that cannot take nodes out of work refuses the order before anything is sent.
	e = newPowerEnv(t)
	dev, b := e.box("cn1", PowerOn)
	a := e.order(drained(OrderShutdown), dev)["cn1"]
	if a.State != PowerFailed || a.ErrorClass != Unsupported || len(b.sent) != 0 {
		t.Errorf("without a cluster: %+v", a)
	}
}

// A device that is a node of no cluster that lets dcimsum drain it is switched as asked, and the
// order says why nothing was taken out of work.
func TestDrainWithoutNodes(t *testing.T) {
	e, _ := drainEnv(t)
	dev, b := e.box("cn1", PowerOn)
	a := e.order(drained(OrderForceRestart), dev)["cn1"]
	if a.State != PowerConfirmed || !slices.Equal(b.sent, []string{OrderForceRestart}) || !slices.Equal(e.steps(*a.JobID), []string{"drain  skipped"}) {
		t.Errorf("%+v, sent %v, steps %v", a, b.sent, e.steps(*a.JobID))
	}
	// Nor is a BMC that cannot do the order a reason to take the node out of work first.
	c := newCluster()
	e.m.SetWorkload(c)
	dev2, b2 := e.box("cn2", PowerOn)
	c.node(dev2, "cn2")
	b2.actions = []string{OrderOn}
	a = e.order(drained(OrderRestart), dev2)["cn2"]
	if a.State != PowerFailed || a.ErrorClass != Unsupported || len(c.calls) != 0 {
		t.Errorf("%+v, asked %v", a, c.calls)
	}
}

// After a restart the node that the order took out of work is put back once it answers its cluster;
// one that does not answer stays out of work, and the restart is still done.
func TestPutBackAfterRestart(t *testing.T) {
	e, c := drainEnv(t)
	dev, b := e.box("cn1", PowerOn)
	c.node(dev, "cn1")
	c.startsWith(e, b)
	o := drained(OrderForceRestart)
	o.Options.PutBack = true
	a := e.order(o, dev)["cn1"]
	if a.State != PowerConfirmed || !slices.Equal(c.back, []string{"cn1"}) || !a.PutBack {
		t.Fatalf("%+v, put back %v", a, c.back)
	}
	if got := e.steps(*a.JobID); !slices.Equal(got, []string{"drain hpc/cn1 done", "wait hpc/cn1 done", "put_back hpc/cn1 done"}) {
		t.Errorf("steps %v", got)
	}
	c.silent = true
	b.lastReset = "t1"
	a = e.order(o, dev)["cn1"]
	if a.State != PowerConfirmed || len(c.back) != 1 || !c.out["cn1"] {
		t.Errorf("%+v, put back %v", a, c.back)
	}
	if got := e.steps(*a.JobID); !slices.Contains(got, "put_back hpc/cn1 timeout") {
		t.Errorf("steps %v", got)
	}
	// Turned on later, it is put back: the cluster said that dcimsum took it out.
	c.silent = false
	b.power = PowerOff
	a = e.order(Order{Action: OrderOn, Options: model.PowerOptions{PutBack: true}}, dev)["cn1"]
	if a.State != PowerConfirmed || len(c.back) != 2 {
		t.Errorf("%+v, put back %v", a, c.back)
	}
}

// After a start only an answer of the machine that started counts: a cluster that still shows the
// node as before it went, which Slurm does until its SlurmdTimeout, does not have it put back while
// it boots.
func TestPutBackWaitsForTheStart(t *testing.T) {
	e, c := drainEnv(t)
	dev, _ := e.box("cn1", PowerOn)
	c.node(dev, "cn1")
	o := drained(OrderForceRestart)
	o.Options.PutBack = true
	// detail is the put back step's.
	detail := func(job int64) string {
		list, err := e.s.ListPowerSteps(e.ctx, e.s.Read(), store.PowerStepFilter{JobID: job})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range list {
			if s.Step == model.StepPutBack {
				return s.State + ": " + s.Detail
			}
		}
		return ""
	}
	// The cluster goes on answering with the boot of before: the node stays out of work, and the
	// step says why.
	before := NodeSeen{Answers: true, Boot: "2026-12-01T08:00:00"}
	c.seen = func(int) NodeSeen { return before }
	a := e.order(o, dev)["cn1"]
	if got := detail(*a.JobID); a.State != PowerConfirmed || len(c.back) != 0 || !c.out["cn1"] || !strings.Contains(got, "timeout: it answered its cluster all along, and was not seen to start again") {
		t.Errorf("%+v, put back %v, step %q", a, c.back, got)
	}
	// The boot changes some looks after the order: put back then, and not at the first look. The
	// first look is the one before the order.
	c.seen = func(n int) NodeSeen {
		if n < 4 {
			return before
		}
		return NodeSeen{Answers: true, Boot: "2026-12-22T09:30:00"}
	}
	c.answers = 0
	a = e.order(o, dev)["cn1"]
	if got := detail(*a.JobID); len(c.back) != 1 || c.answers != 4 || got != "done: it started again and answers its cluster; resumed" {
		t.Errorf("put back %v after %d looks, step %q", c.back, c.answers, got)
	}
	// A cluster that tells no boot: put back once the node was seen not answering and answers
	// again. Before the order and at the first look after it answers still, at the next two not.
	c.seen = func(n int) NodeSeen { return NodeSeen{Answers: n != 3 && n != 4} }
	c.answers = 0
	a = e.order(o, dev)["cn1"]
	if got := detail(*a.JobID); len(c.back) != 2 || c.answers != 5 || got != "done: it answers its cluster again, after it was seen not answering; resumed" {
		t.Errorf("put back %v after %d looks, step %q", c.back, c.answers, got)
	}
	// Found on already, nothing starts: the node goes back as soon as it answers.
	c.out["cn1"], c.seen = true, func(int) NodeSeen { return before }
	a = e.order(Order{Action: OrderOn, Options: model.PowerOptions{PutBack: true}}, dev)["cn1"]
	if got := detail(*a.JobID); a.State != PowerAlready || len(c.back) != 3 || got != "done: resumed" {
		t.Errorf("%+v, put back %v, step %q", a, c.back, got)
	}
}

// Putting back on its own, as a job: what dcimsum took out goes back, what someone else took out stays.
func TestPutBackJob(t *testing.T) {
	e, c := drainEnv(t)
	one, _ := e.box("cn1", PowerOn)
	two, _ := e.box("cn2", PowerOn)
	c.node(one, "cn1")
	c.node(two, "cn2")
	c.out["cn1"], c.out["cn2"], c.before["cn2"] = true, true, true
	job, err := e.m.PutBack(e.ctx, []int64{one, two}, nil, "kim", nil)
	if err != nil {
		t.Fatal(err)
	}
	if j := e.wait(job); j.State != "done" || j.Failed != 0 {
		t.Errorf("job %+v", j)
	}
	if got := e.steps(job); !slices.Equal(got, []string{"put_back hpc/cn1 done", "put_back  skipped"}) {
		t.Errorf("steps %v", got)
	}
	// The cluster refuses: the job says so.
	c.out["cn1"], c.backErr = true, Errorf(Permission, "uncordoning the node was answered with 403")
	job, _ = e.m.PutBack(e.ctx, []int64{one}, nil, "kim", nil)
	if j := e.wait(job); j.Failed != 1 || !slices.Equal(e.steps(job), []string{"put_back hpc/cn1 refused"}) {
		t.Errorf("job %+v, steps %v", j, e.steps(job))
	}
}

// A job stopped while it waits for the nodes to empty sends nothing, and puts the node back; one
// cut off by the end of the server is interrupted, and the node stays out of work for someone to
// put back.
func TestDrainStopped(t *testing.T) {
	e, c := drainEnv(t)
	dev, b := e.box("cn1", PowerOn)
	c.node(dev, "cn1")
	c.left["cn1"] = []int64{5}
	o := Order{Action: OrderShutdown, Options: model.PowerOptions{Drain: true, DrainWait: 60_000}}
	job := e.start(o, dev)
	eventually(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.looks > 1 })
	if err := e.m.jobs.Cancel(job); err != nil {
		t.Fatal(err)
	}
	if j := e.wait(job); j.State != "canceled" {
		t.Errorf("job %+v", j)
	}
	if a := e.actions(job)["cn1"]; a.State != PowerCanceled || len(b.sent) != 0 {
		t.Errorf("%+v, sent %v", a, b.sent)
	}
	if steps := e.steps(job); c.out["cn1"] || !slices.Contains(steps, "put_back hpc/cn1 done") {
		t.Errorf("stopped by hand: out of work %v, steps %v", c.out["cn1"], steps)
	}
	c.mu.Lock()
	c.looks = 0
	c.mu.Unlock()
	job = e.start(o, dev)
	eventually(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.looks > 1 })
	e.m.jobs.Shutdown(e.ctx)
	if a := e.actions(job)["cn1"]; a.State != PowerInterrupted || a.SentAt != nil || len(b.sent) != 0 || !c.out["cn1"] {
		t.Errorf("%+v, sent %v", a, b.sent)
	}
}

// The options go only with orders they mean something for.
func TestDrainOptionsKept(t *testing.T) {
	e, _ := drainEnv(t)
	dev, _ := e.box("cn1", PowerOn)
	a := e.order(Order{Action: OrderIdentifyOn, Options: model.PowerOptions{Drain: true, DrainWait: 5, PutBack: true}}, dev)["cn1"]
	if a.Drain || a.PutBack || a.DrainWait != 0 || a.Via != "bmc" {
		t.Errorf("%+v", a.PowerOptions)
	}
	if got := e.steps(*a.JobID); len(got) != 0 {
		t.Errorf("steps %v", got)
	}
}
