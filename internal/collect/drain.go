package collect

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Nodes of clusters: what runs on a device that an order is about to switch off. Where a cluster lets
// it, an order takes the device's nodes out of work first and switches the device off once they run
// nothing more; and after a device is on again, it puts back what it took out.

// NotEmpty: a node still ran work when the time to wait for it was up, and nothing was switched.
const NotEmpty = "not_empty"

// maxDrainWait is the longest an order waits for its nodes to empty, in seconds: a day.
const maxDrainWait = 24 * 60 * 60

// ClusterNode is a node of a cluster that a device is.
type ClusterNode struct {
	ClusterID int64
	Cluster   string
	Kind      string
	Name      string
	// Ours is that dcimsum took it out of work, as the last reading of the cluster said.
	Ours bool
}

// Target is the node as the steps name it.
func (n ClusterNode) Target() string { return n.Cluster + "/" + n.Name }

// Workload takes nodes out of work in their clusters and puts them back. Its errors are *Error.
type Workload interface {
	// Nodes are the nodes a device is, in the clusters that are read; with drain, only in those
	// that let dcimsum take them out of work.
	Nodes(ctx context.Context, device int64, drain bool) ([]ClusterNode, error)
	// Drain takes a node out of work with a reason that says who asked; already is a node that
	// took no new work before, which is left as it is.
	Drain(ctx context.Context, n ClusterNode, why string) (already bool, err error)
	// Left is how much work still runs on a node, and in words which. A node that was put back
	// into work meanwhile is an error of the class Refused.
	Left(ctx context.Context, n ClusterNode) (left int64, what string, err error)
	// Answers is whether the node answers its cluster.
	Answers(ctx context.Context, n ClusterNode) (bool, error)
	// PutBack puts a node back into work if dcimsum took it out; done is false for one that was
	// not dcimsum's to put back, or was back already.
	PutBack(ctx context.Context, n ClusterNode) (done bool, why string, err error)
}

// SetWorkload gives the manager what takes nodes out of work; without one, orders that ask for it
// fail before anything is switched.
func (m *Manager) SetWorkload(w Workload) { m.workload = w }

// turnsOff tells whether an order leaves a machine off or restarts it: what runs on it ends.
func endsWork(action string) bool {
	return action == OrderShutdown || action == OrderForceOff || action == OrderRestart || action == OrderForceRestart
}

// startsAgain tells whether an order leaves a machine on.
func startsAgain(action string) bool {
	return action == OrderOn || action == OrderRestart || action == OrderForceRestart
}

// minutes is a time as the details of steps say it.
func minutes(d time.Duration) string {
	if d < 2*time.Minute {
		return seconds(d)
	}
	return fmt.Sprintf("%d minutes", int(d.Round(time.Minute)/time.Minute))
}

// stepper writes the steps of an order, each with its entry in the audit log.
type stepper struct {
	m      *Manager
	a      *model.PowerAction
	device string
}

// step writes one step. A step that cannot be written is in the log: the order goes on, as what it
// does is in its own record and the audit log of the order.
func (s *stepper) step(ctx context.Context, kind, target, state, detail string) {
	st := &model.PowerStep{JobID: s.a.JobID, DeviceID: s.a.DeviceID, Step: kind, Target: target, State: state, Detail: detail}
	if s.a.ID != 0 {
		id := s.a.ID
		st.PowerActionID = &id
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	err := s.m.store.Write(wctx, func(tx *sql.Tx) error { return s.m.store.AddPowerStep(wctx, tx, st, s.a.Actor, s.device) })
	if err != nil {
		s.m.log.Error("writing a step of an order", "device", s.device, "step", kind, "target", target, "error", err)
	}
	s.m.changed(s.a)
}

// stateOf is how a step ended, from its error.
func stateOf(err error) string {
	switch ClassOf(err) {
	case Permission, AuthFailed, Refused, Unsupported, NotConfigured:
		return model.StepRefused
	case Timeout:
		return model.StepTimeout
	}
	return model.StepFailed
}

// takeOut takes the device's nodes out of work and waits until they run nothing more, for as long
// as the order says. An error means that nothing may be switched.
func (w *work) takeOut(ctx context.Context) error {
	s := &stepper{m: w.m, a: w.a, device: w.d.Name}
	wl := w.m.workload
	if wl == nil {
		err := Errorf(Unsupported, "this server cannot take nodes out of work")
		s.step(ctx, model.StepDrain, "", model.StepRefused, err.Detail)
		return err
	}
	nodes, err := wl.Nodes(ctx, w.d.ID, true)
	if err != nil {
		s.step(ctx, model.StepDrain, "", stateOf(err), err.Error())
		return err
	}
	if len(nodes) == 0 {
		s.step(ctx, model.StepDrain, "", model.StepSkipped, w.d.Name+" is a node of no cluster that lets dcimsum take it out of work")
		return nil
	}
	// The BMC is not held while the nodes empty, which takes minutes or hours: it has few sessions.
	w.rest(ctx)
	why := "dcimsum: " + strings.ReplaceAll(w.a.Action, "_", " ") + " by " + w.a.Actor
	for _, n := range nodes {
		already, err := wl.Drain(ctx, n, why)
		if err != nil {
			s.step(ctx, model.StepDrain, n.Target(), stateOf(err), err.Error())
			return &Error{Class: ClassOf(err), Detail: "taking " + n.Target() + " out of work: " + err.Error() + "; nothing was switched", Err: err}
		}
		if already {
			s.step(ctx, model.StepDrain, n.Target(), model.StepAlready, "it took no new work already")
		} else {
			s.step(ctx, model.StepDrain, n.Target(), model.StepDone, why)
			// This order took it out, and is the one to put it back: after a start, or at once
			// when nothing is switched in the end.
			w.took = append(w.took, n)
		}
	}
	return w.emptied(ctx, s, nodes)
}

// giveBack puts back into work, when an order ends without switching anything, the nodes it took
// out itself: they were taken out for a switch that did not come, and would stay out with nobody
// told, while a job of many devices shows no button to put them back. An order that found the
// machine as it asked leaves them out, as the machine is off as wanted. A job stopped by hand
// still gives them back, in a minute of its own; the server stopping does not wait for clusters.
// The order's detail says what became of them.
func (w *work) giveBack(ctx context.Context, out outcome) outcome {
	if len(w.took) == 0 || w.a.SentAt != nil || out.state == PowerConfirmed || out.state == PowerAlready || w.m.workload == nil {
		return out
	}
	if ctx.Err() != nil {
		if !errors.Is(context.Cause(ctx), jobs.ErrCanceled) {
			return out
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
	}
	s := &stepper{m: w.m, a: w.a, device: w.d.Name}
	var back, stay []string
	for _, n := range w.took {
		ok, why, err := w.m.workload.PutBack(ctx, n)
		switch {
		case err != nil:
			s.step(ctx, model.StepPutBack, n.Target(), stateOf(err), "nothing was switched, and putting it back failed: "+err.Error())
			stay = append(stay, n.Target())
		case !ok:
			// Someone put it back, or took it over, meanwhile: it is not this order's any more.
			s.step(ctx, model.StepPutBack, n.Target(), model.StepSkipped, "nothing was switched; "+why)
		default:
			s.step(ctx, model.StepPutBack, n.Target(), model.StepDone, "nothing was switched, so it goes back into work: "+why)
			back = append(back, n.Target())
		}
	}
	if len(back) > 0 {
		out.detail += "; put back into work: " + strings.Join(back, ", ")
	}
	if len(stay) > 0 {
		out.detail += "; still out of work: " + strings.Join(stay, ", ")
	}
	return out
}

// emptied waits until the nodes run nothing more, asking again and again. A cluster that does not
// answer for a while is asked again: what counts is the last answer before the time is up.
func (w *work) emptied(ctx context.Context, s *stepper, nodes []ClusterNode) error {
	wl := w.m.workload
	limit := time.Duration(max(w.a.DrainWait, 1)) * w.m.powerTimes.drainUnit
	start := time.Now()
	target := nodes[0].Target()
	if len(nodes) > 1 {
		names := make([]string, len(nodes))
		for i, n := range nodes {
			names[i] = n.Target()
		}
		target = strings.Join(names, ", ")
	}
	for {
		var left int64
		var what []string
		var lastErr error
		for _, n := range nodes {
			l, wh, err := wl.Left(ctx, n)
			if err != nil {
				if ClassOf(err) == Refused {
					// Someone put it back into work: switching it off now would end what runs there.
					s.step(ctx, model.StepWait, n.Target(), model.StepRefused, err.Error())
					return &Error{Class: Refused, Detail: n.Target() + ": " + err.Error() + "; nothing was switched", Err: err}
				}
				if c := ClassOf(err); c == Permission || c == AuthFailed {
					// A token that may cordon and not evict, or an account that may not list
					// jobs, says the same until the time is up: an hour or a day for nothing.
					s.step(ctx, model.StepWait, n.Target(), model.StepRefused, err.Error())
					return &Error{Class: c, Detail: n.Target() + ": " + err.Error() + "; nothing was switched", Err: err}
				}
				lastErr = err
				continue
			}
			if l > 0 {
				left += l
				what = append(what, n.Target()+": "+wh)
			}
		}
		if lastErr == nil && left == 0 {
			s.step(ctx, model.StepWait, target, model.StepDone, "nothing runs on it any more, after "+minutes(time.Since(start)))
			return nil
		}
		if time.Since(start) >= limit {
			detail := strings.Join(what, "; ")
			if lastErr != nil {
				detail = strings.TrimPrefix(detail+"; ", "; ") + "the cluster did not answer: " + lastErr.Error()
			}
			s.step(ctx, model.StepWait, target, model.StepTimeout, detail)
			return Errorf(NotEmpty, "after %s, %s; nothing was switched", minutes(limit), detail)
		}
		if !wait(ctx, min(w.m.powerTimes.drainPoll, max(limit-time.Since(start), time.Millisecond))) {
			return ctx.Err()
		}
	}
}

// putBack puts the device's nodes that dcimsum took out of work back, once each answers its cluster
// again. took are those this order took out itself, which the last reading may not know of yet.
func (w *work) putBack(ctx context.Context, took []ClusterNode) {
	s := &stepper{m: w.m, a: w.a, device: w.d.Name}
	putBack(ctx, w.m, s, w.d.ID, took, true)
}

// putBack is the same for an order and for putting nodes back on its own; wait says to wait first
// until a node answers its cluster, as after a start.
func putBack(ctx context.Context, m *Manager, s *stepper, device int64, took []ClusterNode, wait bool) (done, failed int) {
	wl := m.workload
	if wl == nil {
		s.step(ctx, model.StepPutBack, "", model.StepRefused, "this server cannot put nodes back into work")
		return 0, 1
	}
	nodes, err := wl.Nodes(ctx, device, false)
	if err != nil {
		s.step(ctx, model.StepPutBack, "", stateOf(err), err.Error())
		return 0, 1
	}
	var list []ClusterNode
	for _, n := range nodes {
		if n.Ours || slices.ContainsFunc(took, func(t ClusterNode) bool { return t.ClusterID == n.ClusterID && t.Name == n.Name }) {
			list = append(list, n)
		}
	}
	if len(list) == 0 {
		s.step(ctx, model.StepPutBack, "", model.StepSkipped, "dcimsum took none of its nodes out of work")
		return 0, 0
	}
	for _, n := range list {
		if wait {
			if ok, err := answers(ctx, m, n); !ok {
				detail := "it did not answer its cluster within " + minutes(m.powerTimes.answerWait) + ", and stays out of work"
				if err != nil {
					detail += ": " + err.Error()
				}
				if ctx.Err() != nil {
					return done, failed
				}
				s.step(ctx, model.StepPutBack, n.Target(), model.StepTimeout, detail)
				failed++
				continue
			}
		}
		ok, why, err := wl.PutBack(ctx, n)
		switch {
		case err != nil:
			s.step(ctx, model.StepPutBack, n.Target(), stateOf(err), err.Error())
			failed++
		case !ok:
			s.step(ctx, model.StepPutBack, n.Target(), model.StepSkipped, why)
		default:
			s.step(ctx, model.StepPutBack, n.Target(), model.StepDone, why)
			done++
		}
	}
	return done, failed
}

// answers waits until a node answers its cluster, as a machine that starts takes minutes for it.
func answers(ctx context.Context, m *Manager, n ClusterNode) (bool, error) {
	start := time.Now()
	var last error
	for {
		ok, err := m.workload.Answers(ctx, n)
		if ok {
			return true, nil
		}
		last = err
		if time.Since(start) >= m.powerTimes.answerWait || !wait(ctx, m.powerTimes.answerPoll) {
			return false, last
		}
	}
}

// PutBackJob is the kind of the jobs that put nodes back into work on their own.
const PutBackJob = "put_back"

// PutBack puts the nodes of devices that dcimsum took out of work back into work, as a job, and
// returns its id. with is written together with the job.
func (m *Manager) PutBack(ctx context.Context, deviceIDs []int64, userID *int64, actor string, with func(tx *sql.Tx, jobID int64) error) (int64, error) {
	var ids []int64
	for _, id := range deviceIDs {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return 0, errors.New("collect: no devices")
	}
	names, err := m.store.DeviceNames(ctx, m.store.Read(), ids)
	if err != nil {
		return 0, err
	}
	spec := jobs.Spec{Kind: PutBackJob, UserID: userID, Actor: actor, Total: int64(len(ids)), Params: map[string]any{"device_ids": ids}, With: with}
	return m.jobs.Start(ctx, spec, func(ctx context.Context, j *jobs.Job) (any, error) {
		counts := map[string]int{}
		for i, id := range ids {
			if ctx.Err() != nil {
				break
			}
			jobID := j.ID
			s := &stepper{m: m, a: &model.PowerAction{DeviceID: id, JobID: &jobID, Actor: actor}, device: names[i]}
			done, failed := putBack(ctx, m, s, id, nil, false)
			counts["done"] += done
			counts["failed"] += failed
			j.Step(failed > 0)
		}
		return counts, nil
	})
}
