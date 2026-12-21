package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// What runs on devices that "dcimsum power" switches off: their nodes in the clusters, taking them
// out of work first, and putting them back.

// nodeFlags are the flags of "dcimsum power" for the nodes of the devices.
type nodeFlags struct {
	drain     *bool
	drainWait *int
	putBack   *bool
}

// addNodeFlags declares them.
func addNodeFlags(fs *flag.FlagSet) nodeFlags {
	return nodeFlags{
		drain:     fs.Bool("drain", false, "off, restart and their forced kinds: first take the devices' nodes out of work in the clusters that let dcimsum, and switch each once its nodes run nothing more"),
		drainWait: fs.Int("drain-wait", 0, "with --drain: the minutes to wait for the nodes to empty (60)"),
		putBack:   fs.Bool("put-back", false, "on and restart: put the nodes that dcimsum took out of work back once the device is on again"),
	}
}

// body is the request of an order with them.
func (f nodeFlags) body(action string) map[string]any {
	b := map[string]any{"action": action}
	if *f.drain {
		b["drain"] = true
	}
	if *f.drainWait != 0 {
		b["drain_wait_min"] = *f.drainWait
	}
	if *f.putBack {
		b["put_back"] = true
	}
	return b
}

// powerNode is a node of a device, as the clusters said last.
type powerNode struct {
	DeviceID   int64      `json:"device_id"`
	Cluster    string     `json:"cluster"`
	Kind       string     `json:"kind"`
	Node       string     `json:"node"`
	Says       string     `json:"says"`
	Jobs       *int64     `json:"jobs"`
	Pods       *int64     `json:"pods"`
	OutOfWork  bool       `json:"out_of_work"`
	Ours       bool       `json:"ours"`
	CanDrain   bool       `json:"can_drain"`
	AnsweredAt *time.Time `json:"answered_at"`
	Stale      bool       `json:"stale"`
}

// nodes says what the clusters said last of the devices' nodes, before an order that ends what runs.
func (c *apiClient) nodes(devs []mounted, stderr io.Writer) {
	ids := make([]int64, len(devs))
	names := map[int64]string{}
	for i, d := range devs {
		ids[i], names[d.ID] = d.ID, visible(d.Name)
	}
	var page struct {
		Items []powerNode `json:"items"`
	}
	if _, err := c.do(http.MethodPost, "/power/nodes", map[string]any{"device_ids": ids}, &page); err != nil {
		// A server of an earlier version does not know the question.
		fmt.Fprintf(stderr, "What runs on them in the clusters is not known: %v\n", err)
		return
	}
	for _, n := range page.Items {
		fmt.Fprintf(stderr, "%s is %s in %s: %s\n", names[n.DeviceID], visible(n.Node), visible(n.Cluster), nodeWords(n))
	}
}

// nodeWords is how a node is, in a few words.
func nodeWords(n powerNode) string {
	var says []string
	switch {
	case n.Jobs != nil:
		says = append(says, fmt.Sprintf("%d %s", *n.Jobs, plural(int(*n.Jobs), "job")))
	case n.Pods != nil:
		says = append(says, fmt.Sprintf("%d %s", *n.Pods, plural(int(*n.Pods), "pod")))
	}
	switch {
	case n.Ours:
		says = append(says, "taken out of work by dcimsum")
	case n.OutOfWork && n.Kind == "kubernetes":
		says = append(says, "cordoned")
	case n.OutOfWork:
		says = append(says, "drained")
	}
	if n.Says != "" {
		says = append(says, visible(n.Says))
	}
	if n.AnsweredAt != nil {
		at := "as of " + n.AnsweredAt.Local().Format("2006-01-02 15:04")
		if n.Stale {
			at += ", the cluster did not answer since"
		}
		says = append(says, at)
	}
	return strings.Join(says, ", ")
}

// powerStep is a step of an order besides the switch itself.
type powerStep struct {
	DeviceID int64     `json:"device_id"`
	At       time.Time `json:"at"`
	Step     string    `json:"step"`
	Target   string    `json:"target"`
	State    string    `json:"state"`
	Detail   string    `json:"detail"`
}

// stepWords are the steps in words.
var stepWords = map[string]string{
	"drain": "out of work", "wait": "emptied", "put_back": "back into work",
	"outlet_on": "outlet on", "outlet_off": "outlet off", "outlet_cycle": "outlet off and on", "read_back": "outlets read back",
}

// steps writes what a job did besides switching, under the device each step was for.
func (c *apiClient) steps(job int64, devs []mounted, stdout io.Writer) error {
	var page struct {
		Items []powerStep `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/power/steps?job_id="+strconv.FormatInt(job, 10), nil, &page); err != nil {
		return err
	}
	if len(page.Items) == 0 {
		return nil
	}
	names := map[int64]string{}
	for _, d := range devs {
		names[d.ID] = visible(d.Name)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	for _, s := range page.Items {
		text := strings.ReplaceAll(s.State, "_", " ")
		if s.Detail != "" {
			text += ": " + visible(s.Detail)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", names[s.DeviceID], or(stepWords[s.Step], visible(s.Step)), visible(s.Target), text)
	}
	return w.Flush()
}

// putBack puts the devices' nodes back into work, waits for the end and says how it went.
func (c *apiClient) putBack(devs []mounted, stdout, stderr io.Writer) error {
	ids := make([]int64, len(devs))
	for i, d := range devs {
		ids[i] = d.ID
	}
	var job struct {
		JobID int64 `json:"job_id"`
	}
	if _, err := c.do(http.MethodPost, "/power/put-back", map[string]any{"device_ids": ids}, &job); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "Job %d is at work; it goes on when this command is stopped.\n", job.JobID)
	var j struct {
		State  string `json:"state"`
		Failed int64  `json:"failed"`
	}
	for {
		if _, err := c.do(http.MethodGet, "/jobs/"+strconv.FormatInt(job.JobID, 10), nil, &j); err != nil {
			return err
		}
		if j.State != "queued" && j.State != "running" {
			break
		}
		time.Sleep(waitPause)
	}
	if err := c.steps(job.JobID, devs, stdout); err != nil {
		return err
	}
	if j.Failed > 0 {
		return fmt.Errorf("%d of %d failed", j.Failed, len(devs))
	}
	return nil
}
