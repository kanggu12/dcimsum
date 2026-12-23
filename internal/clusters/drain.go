package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Taking a node out of work before its device is switched off, and putting it back after: in Slurm
// a drain with a reason and a resume, run with scontrol on the machine the cluster is read on; in
// Kubernetes a cordon and the eviction of the node's pods as kubectl drain does it, and an uncordon.
// Only a cluster whose drain setting is on is asked, and only what dcimsum took out is put back.

const (
	// drainMark begins the reason of every drain dcimsum gives in Slurm.
	drainMark = "dcimsum:"
	// cordonMark is the annotation dcimsum puts on a node it cordons, with the reason in it. Without
	// it a cordoned node is somebody else's, and stays cordoned.
	cordonMark = "dcimsum/cordoned-by"
	// cordonTime is the annotation with the time of the cordon by the API server's clock, which
	// ties the mark to the one cordon it was made with (ourCordon).
	cordonTime = "dcimsum/cordoned-at"
	// cordonSlack is how far the time of the cordon's taint may be from the time in the mark: the
	// node lifecycle controller adds it within moments, and the clocks of a control plane differ
	// a little. A cordon of someone else's within that time of dcimsum's is the one it cannot tell.
	cordonSlack = 2 * time.Minute
	// mirrorMark is on the pods that stand for a node's static pods, which the kubelet runs from its
	// own files and no eviction ends.
	mirrorMark = "kubernetes.io/config.mirror"
	// maxNodePods is the most pods of one node that are looked at; a kubelet runs 110 by default.
	maxNodePods = 5000
	// named is how many pods or jobs a detail names; the rest are counted.
	named = 5
)

// --- Slurm ---

// shellQuote is a word for sh that stays one word, whatever it holds.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// slurmNodeScript prints one node as the reading prints them all, and the jobs on it.
func slurmNodeScript(node string) string {
	q := shellQuote(node)
	return slurmEnv + `echo "$mark nodes"
scontrol --oneliner show node ` + q + ` 2>&1
echo "$mark end $?"
echo "$mark jobs"
squeue --noheader --all --nodelist=` + q + ` --states=RUNNING,SUSPENDED,COMPLETING --format=%N 2>/dev/null
echo "$mark jobs end $?"
`
}

// slurmOne reads one node of a Slurm.
func slurmOne(ctx context.Context, src *Source, node string) (*model.NodeFields, error) {
	if src.Run == nil || src.Fields.DeviceID == nil {
		return nil, collect.Errorf(collect.NotConfigured, "the cluster has no device to ask it on")
	}
	raw, err := src.Run(ctx, slurmNodeScript(node))
	if err != nil {
		return nil, err
	}
	return slurmOneOf(raw, node)
}

// slurmOneOf is the node in what slurmNodeScript printed.
func slurmOneOf(raw []byte, node string) (*model.NodeFields, error) {
	r, err := parseSlurm(raw, time.Now())
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			return nil, collect.Errorf(collect.NotConfigured, "the cluster has no node %s", node)
		}
		return nil, err
	}
	for i := range r.Nodes {
		if r.Nodes[i].Name == node {
			return &r.Nodes[i], nil
		}
	}
	return nil, collect.Errorf(collect.NotConfigured, "the cluster has no node %s", node)
}

// slurmUpdate runs scontrol update with arguments, each of which is quoted already.
func slurmUpdate(ctx context.Context, src *Source, args ...string) error {
	raw, err := src.Run(ctx, slurmEnv+"scontrol update "+strings.Join(args, " ")+" 2>&1\necho \"$mark end $?\"\n")
	if err != nil {
		return err
	}
	_, raw, ok := bytes.Cut(raw, []byte("dcimsum-slurm begin\n"))
	if !ok {
		return collect.Errorf(collect.Protocol, "the machine did not run the command: %s", short(string(raw), maxText))
	}
	if bytes.HasPrefix(raw, []byte("dcimsum-slurm none")) {
		return collect.Errorf(collect.NotConfigured, "the machine has no scontrol: choose one that Slurm's commands are installed on")
	}
	says, tail, ok := bytes.Cut(raw, []byte("dcimsum-slurm end "))
	if !ok {
		return collect.Errorf(collect.Protocol, "the answer ended before its end")
	}
	if strings.TrimSpace(string(tail)) == "0" {
		return nil
	}
	said := short(string(says), maxText)
	switch {
	// Slurm 24 says the first to an account that is neither root, SlurmUser nor an administrator: an operator
	// may change jobs and reservations, and no node.
	case strings.Contains(said, "Invalid user id"), strings.Contains(said, "denied"):
		return collect.Errorf(collect.Permission, "scontrol: %s; the account needs to be root, the SlurmUser or a user with the admin level Administrator", said)
	case strings.Contains(said, "Invalid node name"):
		return collect.Errorf(collect.NotConfigured, "scontrol: %s", said)
	case strings.Contains(said, "Unable to contact slurm controller"):
		return collect.Errorf(collect.Unreachable, "scontrol: %s", said)
	}
	return collect.Errorf(collect.Refused, "scontrol: %s", said)
}

// slurmDrain drains a node that takes work, with the reason why.
func slurmDrain(ctx context.Context, src *Source, node, why string) (bool, error) {
	n, err := slurmOne(ctx, src, node)
	if err != nil {
		return false, err
	}
	if n.About.Drained {
		return true, nil
	}
	return false, slurmUpdate(ctx, src, "NodeName="+shellQuote(node), "State=DRAIN", "Reason="+shellQuote(why))
}

// slurmLeft is how many jobs a drained node still has.
func slurmLeft(ctx context.Context, src *Source, node string) (int64, string, error) {
	n, err := slurmOne(ctx, src, node)
	if err != nil {
		return 0, "", err
	}
	if !n.About.Drained {
		return 0, "", collect.Errorf(collect.Refused, "it takes work again (%s): someone resumed it", n.Says)
	}
	if n.About.Jobs == nil {
		return 0, "", collect.Errorf(collect.Permission, "the account may not list the jobs on it")
	}
	return *n.About.Jobs, plural(*n.About.Jobs, "job"), nil
}

// slurmPutBack resumes a node that dcimsum drained.
func slurmPutBack(ctx context.Context, src *Source, node string) (bool, string, error) {
	n, err := slurmOne(ctx, src, node)
	if err != nil {
		return false, "", err
	}
	switch {
	case !n.About.Drained:
		return false, "it takes work already", nil
	case !strings.HasPrefix(n.Reason, drainMark):
		return false, "someone else drained it, for: " + n.Reason, nil
	}
	if err := slurmUpdate(ctx, src, "NodeName="+shellQuote(node), "State=RESUME"); err != nil {
		return false, "", err
	}
	return true, "resumed", nil
}

// slurmAnswers tells whether a node's slurmd answers the controller, and when its machine started
// as the node last told the controller.
func slurmAnswers(ctx context.Context, src *Source, node string) (collect.NodeSeen, error) {
	if src.Run == nil || src.Fields.DeviceID == nil {
		return collect.NodeSeen{}, collect.Errorf(collect.NotConfigured, "the cluster has no device to ask it on")
	}
	raw, err := src.Run(ctx, slurmNodeScript(node))
	if err != nil {
		return collect.NodeSeen{}, err
	}
	n, err := slurmOneOf(raw, node)
	if err != nil {
		return collect.NodeSeen{}, err
	}
	return collect.NodeSeen{Answers: n.State != model.NodeDown && n.State != model.NodeUnknown, Boot: slurmBoot(raw, node)}, nil
}

// slurmBoot is the BootTime of a node in what slurmNodeScript printed: slurmd tells it each time it
// starts, so it changes with every start of the machine. Empty for none, as Slurm says None for a
// node that never told it.
func slurmBoot(raw []byte, node string) string {
	for line := range bytes.Lines(raw) {
		if v := slurmValues(string(bytes.TrimSpace(line))); v["NodeName"] == node && v["BootTime"] != "None" {
			return v["BootTime"]
		}
	}
	return ""
}

// plural is a count of things in words.
func plural(n int64, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.FormatInt(n, 10) + " " + what + "s"
}

// --- Kubernetes ---

// k8sPod is the part of a pod that eviction looks at.
type k8sPod struct {
	Metadata struct {
		Name              string            `json:"name"`
		Namespace         string            `json:"namespace"`
		Annotations       map[string]string `json:"annotations"`
		DeletionTimestamp *time.Time        `json:"deletionTimestamp"`
		OwnerReferences   []struct {
			Kind       string `json:"kind"`
			Controller *bool  `json:"controller"`
		} `json:"ownerReferences"`
	} `json:"metadata"`
	Status struct {
		Phase string `json:"phase"`
	} `json:"status"`
}

// controller is the kind of what made the pod and keeps it, empty for none.
func (p *k8sPod) controller() string {
	for _, o := range p.Metadata.OwnerReferences {
		if o.Controller != nil && *o.Controller {
			return o.Kind
		}
	}
	return ""
}

// name is the pod as kubectl names it.
func (p *k8sPod) name() string { return p.Metadata.Namespace + "/" + p.Metadata.Name }

// said is the error of an answer to a change, nil for one that took it.
func (c *client) said(a *answer, doing string) error {
	if a.status >= 200 && a.status < 300 {
		return nil
	}
	says := c.told(a.says())
	if says != "" {
		says = ": " + says
	}
	switch a.status {
	case http.StatusUnauthorized:
		return collect.Errorf(collect.AuthFailed, "%s was answered with %d%s", doing, a.status, says)
	case http.StatusForbidden:
		return collect.Errorf(collect.Permission, "%s was answered with %d%s; the token needs the rights that the installation guide gives it for taking nodes out of work", doing, a.status, says)
	case http.StatusNotFound:
		return collect.Errorf(collect.NotConfigured, "%s was answered with 404%s", doing, says)
	}
	return collect.Errorf(collect.Refused, "%s was answered with %d%s", doing, a.status, says)
}

// k8sPath is a path with names in it, which are refused when they would lead elsewhere.
func k8sPath(parts ...string) (string, error) {
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, "/?#%") {
			return "", collect.Errorf(collect.Protocol, "%q is no name of the cluster's", p)
		}
	}
	return strings.Join(parts, "/"), nil
}

// k8sNodeNow reads one node.
func (c *client) k8sNodeNow(ctx context.Context, name string) (*k8sNode, error) {
	p, err := k8sPath("api", "v1", "nodes", name)
	if err != nil {
		return nil, err
	}
	a, err := c.get(ctx, p, nil, "application/json")
	if err != nil {
		return nil, err
	}
	if a.status == http.StatusNotFound {
		return nil, collect.Errorf(collect.NotConfigured, "the cluster has no node %s", name)
	}
	if err := c.refusal(a, "the node"); err != nil {
		return nil, err
	}
	var n k8sNode
	if err := c.decode(a, "the node", &n); err != nil {
		return nil, err
	}
	n.at = a.at
	return &n, nil
}

// k8sUnmark takes dcimsum's mark off a node that takes pods again, as kubectl uncordon leaves it.
// The node's resource version goes with it, so that a node cordoned again meanwhile, by dcimsum or
// anyone, is not changed.
func (c *client) k8sUnmark(ctx context.Context, n *k8sNode) error {
	return c.k8sPatchNode(ctx, n.Metadata.Name, map[string]any{"metadata": unmarked(n)}, "taking dcimsum's mark off the node")
}

// unmarked is the metadata of a patch that takes dcimsum's mark off a node as it was read: with its
// resource version, which makes the API server refuse the patch with 409 once the node changed.
func unmarked(n *k8sNode) map[string]any {
	meta := map[string]any{"annotations": map[string]any{cordonMark: nil, cordonTime: nil}}
	if v := n.Metadata.ResourceVersion; v != "" {
		// An empty one would ask for nothing, and is left out.
		meta["resourceVersion"] = v
	}
	return meta
}

// k8sPatchNode changes a node with a merge patch.
func (c *client) k8sPatchNode(ctx context.Context, name string, patch any, doing string) error {
	p, err := k8sPath("api", "v1", "nodes", name)
	if err != nil {
		return err
	}
	body, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	a, err := c.do(ctx, http.MethodPatch, p, nil, "application/json", "application/merge-patch+json", body)
	if err != nil {
		return err
	}
	return c.said(a, doing)
}

// k8sDrain cordons a node with dcimsum's mark on it. One that is cordoned already is left as it is,
// and stays whoever's it was.
func (c *client) k8sDrain(ctx context.Context, name, why string) (bool, error) {
	n, err := c.k8sNodeNow(ctx, name)
	if err != nil {
		return false, err
	}
	if n.Spec.Unschedulable {
		return true, nil
	}
	// The time of the cordon by the API server's clock, which also gives the time of its taint;
	// this host's when it did not say.
	at := n.at
	if at.IsZero() {
		at = time.Now()
	}
	return false, c.k8sPatchNode(ctx, name, map[string]any{
		"metadata": map[string]any{"annotations": map[string]any{cordonMark: why, cordonTime: at.UTC().Format(time.RFC3339)}},
		"spec":     map[string]any{"unschedulable": true},
	}, "cordoning the node")
}

// k8sPods are the pods of a node, page by page.
func (c *client) k8sNodePods(ctx context.Context, node string) ([]k8sPod, error) {
	var out []k8sPod
	next := ""
	for {
		q := url.Values{"limit": {"500"}, "fieldSelector": {"spec.nodeName=" + node}}
		if next != "" {
			q.Set("continue", next)
		}
		a, err := c.get(ctx, "/api/v1/pods", q, "application/json")
		if err != nil {
			return nil, err
		}
		if err := c.refusal(a, "the pods of the node"); err != nil {
			return nil, err
		}
		var page struct {
			Metadata struct {
				Continue string `json:"continue"`
			} `json:"metadata"`
			Items []k8sPod `json:"items"`
		}
		if err := c.decode(a, "the pods of the node", &page); err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if len(out) > maxNodePods {
			return nil, tooLarge("more than " + strconv.Itoa(maxNodePods) + " pods on one node")
		}
		if page.Metadata.Continue == "" || page.Metadata.Continue == next {
			return out, nil
		}
		next = page.Metadata.Continue
	}
}

// k8sLeft is how many pods a cordoned node still has that a drain ends, and evicts those that are
// not ending yet, as kubectl drain does: the pods of DaemonSets and the mirrors of static pods stay,
// and so does a pod that its disruption budget does not let go now, which is asked again next time.
// A pod that no controller made would not come back anywhere, so none is evicted while there is one.
func (c *client) k8sLeft(ctx context.Context, name string) (int64, string, error) {
	n, err := c.k8sNodeNow(ctx, name)
	if err != nil {
		return 0, "", err
	}
	if !n.Spec.Unschedulable {
		// The mark that kubectl uncordon left goes, or a later cordon by anyone would look like
		// dcimsum's; the order fails in any case.
		_ = c.k8sUnmark(ctx, n)
		return 0, "", collect.Errorf(collect.Refused, "it takes pods again: someone uncordoned it")
	}
	pods, err := c.k8sNodePods(ctx, name)
	if err != nil {
		return 0, "", err
	}
	var left, alone []k8sPod
	for i := range pods {
		p := &pods[i]
		if p.Status.Phase == "Succeeded" || p.Status.Phase == "Failed" {
			continue
		}
		if _, mirror := p.Metadata.Annotations[mirrorMark]; mirror || p.controller() == "DaemonSet" {
			continue
		}
		left = append(left, *p)
		if p.controller() == "" && p.Metadata.DeletionTimestamp == nil {
			alone = append(alone, *p)
		}
	}
	if len(alone) > 0 {
		return 0, "", collect.Errorf(collect.Refused, "%s that no controller manages would be gone for good: %s; move them, or switch the device off without taking it out of work",
			plural(int64(len(alone)), "pod"), names(alone))
	}
	held := 0
	for i := range left {
		p := &left[i]
		if p.Metadata.DeletionTimestamp != nil {
			// Ending already, within its grace period.
			continue
		}
		ok, err := c.k8sEvict(ctx, p)
		if err != nil {
			return 0, "", err
		}
		if !ok {
			held++
		}
	}
	what := plural(int64(len(left)), "pod") + ": " + names(left)
	if held > 0 {
		what += fmt.Sprintf(" (a disruption budget lets %s not go yet)", plural(int64(held), "pod"))
	}
	return int64(len(left)), what, nil
}

// names are the first pods' names, and how many more there are.
func names(pods []k8sPod) string {
	var list []string
	for i := range pods[:min(len(pods), named)] {
		list = append(list, pods[i].name())
	}
	if more := len(pods) - named; more > 0 {
		list = append(list, fmt.Sprintf("and %d more", more))
	}
	return strings.Join(list, ", ")
}

// k8sEvict asks to evict a pod through the Eviction API, which keeps to its disruption budget. ok
// is false for one that the budget holds for now.
func (c *client) k8sEvict(ctx context.Context, p *k8sPod) (bool, error) {
	path, err := k8sPath("api", "v1", "namespaces", p.Metadata.Namespace, "pods", p.Metadata.Name, "eviction")
	if err != nil {
		return false, err
	}
	body, err := json.Marshal(map[string]any{
		"apiVersion": "policy/v1", "kind": "Eviction",
		"metadata": map[string]string{"name": p.Metadata.Name, "namespace": p.Metadata.Namespace},
	})
	if err != nil {
		return false, err
	}
	a, err := c.do(ctx, http.MethodPost, path, nil, "application/json", "application/json", body)
	if err != nil {
		return false, err
	}
	switch a.status {
	case http.StatusTooManyRequests:
		return false, nil
	case http.StatusNotFound:
		// Gone meanwhile.
		return true, nil
	}
	return true, c.said(a, "evicting "+p.name())
}

// k8sAnswers tells whether a node's kubelet says it is ready, and the boot id it gives, which the
// kubelet reads from the system and which is new with every start of the machine.
func (c *client) k8sAnswers(ctx context.Context, name string) (collect.NodeSeen, error) {
	n, err := c.k8sNodeNow(ctx, name)
	if err != nil {
		return collect.NodeSeen{}, err
	}
	seen := collect.NodeSeen{Boot: n.Status.NodeInfo.BootID}
	for _, v := range n.Status.Conditions {
		if v.Type == "Ready" {
			seen.Answers = v.Status == "True"
		}
	}
	return seen, nil
}

// k8sPutBack uncordons a node that dcimsum cordoned, and takes its mark away.
func (c *client) k8sPutBack(ctx context.Context, name string) (bool, string, error) {
	n, err := c.k8sNodeNow(ctx, name)
	if err != nil {
		return false, "", err
	}
	if !n.Spec.Unschedulable {
		if n.staleMark() {
			// Someone uncordoned it before: the mark goes with nothing else.
			_ = c.k8sUnmark(ctx, n)
		}
		return false, "it takes pods already", nil
	}
	if _, ours := n.ourCordon(); !ours {
		return false, "someone else cordoned it", nil
	}
	// With the version that was read: a node uncordoned and cordoned again meanwhile is not
	// uncordoned.
	err = c.k8sPatchNode(ctx, name, map[string]any{
		"metadata": unmarked(n),
		"spec":     map[string]any{"unschedulable": false},
	}, "uncordoning the node")
	if err != nil {
		return false, "", err
	}
	return true, "uncordoned", nil
}

// --- Both ---

// Drain takes a node out of work: a drain in Slurm, a cordon in Kubernetes.
func Drain(ctx context.Context, src *Source, node, why string) (already bool, err error) {
	err = withCluster(ctx, src, func(ctx context.Context, c *client) (err error) {
		if c == nil {
			already, err = slurmDrain(ctx, src, node, why)
		} else {
			already, err = c.k8sDrain(ctx, node, why)
		}
		return err
	})
	return already, err
}

// Left is how much work still runs on a node that was taken out of work; in Kubernetes it evicts
// what may go.
func Left(ctx context.Context, src *Source, node string) (left int64, what string, err error) {
	err = withCluster(ctx, src, func(ctx context.Context, c *client) (err error) {
		if c == nil {
			left, what, err = slurmLeft(ctx, src, node)
		} else {
			left, what, err = c.k8sLeft(ctx, node)
		}
		return err
	})
	return left, what, err
}

// Answers is whether a node answers its cluster, and since which start of its machine.
func Answers(ctx context.Context, src *Source, node string) (seen collect.NodeSeen, err error) {
	err = withCluster(ctx, src, func(ctx context.Context, c *client) (err error) {
		if c == nil {
			seen, err = slurmAnswers(ctx, src, node)
		} else {
			seen, err = c.k8sAnswers(ctx, node)
		}
		return err
	})
	return seen, err
}

// PutBack puts a node back into work if dcimsum took it out.
func PutBack(ctx context.Context, src *Source, node string) (done bool, why string, err error) {
	err = withCluster(ctx, src, func(ctx context.Context, c *client) (err error) {
		if c == nil {
			done, why, err = slurmPutBack(ctx, src, node)
		} else {
			done, why, err = c.k8sPutBack(ctx, node)
		}
		return err
	})
	return done, why, err
}

// withCluster runs one change within the time of a request, with a client for a Kubernetes and nil
// for a Slurm.
func withCluster(ctx context.Context, src *Source, do func(ctx context.Context, c *client) error) (err error) {
	// What came from outside must not end the server, whatever it is.
	defer func() {
		if p := recover(); p != nil {
			err = collect.Errorf(collect.Internal, "the request stopped on an internal fault: %v", p)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, readTime)
	defer cancel()
	switch src.Fields.Kind {
	case "slurm":
		return do(ctx, nil)
	case "kubernetes":
		if src.Secret == "" {
			return collect.Errorf(collect.NotConfigured, "the cluster has no token")
		}
		c, err := newClient(src)
		if err != nil {
			return err
		}
		defer c.close()
		return do(ctx, c)
	}
	return collect.Errorf(collect.Unsupported, "a cluster of the kind %s has no nodes to take out of work", src.Fields.Kind)
}

// --- The engine's side ---

// StandinWorkload is a Standin that takes the nodes of the example's clusters out of work.
type StandinWorkload interface {
	Drain(c *model.Cluster, node, why string) (already bool, err error)
	Left(c *model.Cluster, node string) (int64, string, error)
	PutBack(c *model.Cluster, node string) (bool, string, error)
}

// StandinAnswers is a StandinWorkload that tells how a node of the example looks to its cluster, as
// its machine goes off and starts again.
type StandinAnswers interface {
	Answers(ctx context.Context, c *model.Cluster, node string) (collect.NodeSeen, error)
}

// Nodes are the nodes a device is in the Kubernetes and Slurm clusters that are read; with drain,
// only in those whose drain setting is on.
func (e *Engine) Nodes(ctx context.Context, device int64, drain bool) ([]collect.ClusterNode, error) {
	list, err := e.o.Store.DeviceNodesOf(ctx, e.o.Store.Read(), device, drain)
	if err != nil {
		return nil, &collect.Error{Class: collect.Internal, Detail: "reading the nodes of the device", Err: err}
	}
	out := make([]collect.ClusterNode, len(list))
	for i, n := range list {
		out[i] = collect.ClusterNode{ClusterID: n.ClusterID, Cluster: n.Cluster, Kind: n.Kind, Name: n.Node, Ours: n.Ours}
	}
	return out, nil
}

// orderSource is a cluster with what reaches it, for a change; standin is set for one of the example.
func (e *Engine) orderSource(ctx context.Context, id int64) (src *Source, c *model.Cluster, standin StandinWorkload, err error) {
	c, err = e.o.Store.GetCluster(ctx, e.o.Store.Read(), id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, nil, collect.Errorf(collect.NotConfigured, "the cluster is not there any more")
	}
	if err != nil {
		return nil, nil, nil, &collect.Error{Class: collect.Internal, Detail: "reading the cluster", Err: err}
	}
	if e.o.Standin != nil {
		if _, ok := e.o.Standin.Cluster(ctx, c, e.now()); ok {
			if w, ok := e.o.Standin.(StandinWorkload); ok {
				return nil, c, w, nil
			}
			return nil, nil, nil, collect.Errorf(collect.Unsupported, "%s is a cluster of the example, which takes no orders", c.Name)
		}
	}
	sealed, err := e.o.Store.ClusterSecret(ctx, e.o.Store.Read(), c.ID)
	if err != nil {
		return nil, nil, nil, &collect.Error{Class: collect.Internal, Detail: "reading the cluster's secret", Err: err}
	}
	secret, err := e.o.Vault.OpenCluster(c.ID, sealed)
	if err != nil {
		return nil, nil, nil, collect.Errorf(collect.NotConfigured, "the stored secret cannot be opened: %v; it has to be given again", err)
	}
	if secret, err = e.real(ctx, secret); err != nil {
		return nil, nil, nil, err
	}
	src = &Source{Fields: &c.ClusterFields, Secret: secret, ThisHost: e.o.ThisHost, Now: e.now()}
	if c.DeviceID != nil && e.o.Ask != nil {
		device := *c.DeviceID
		src.Run = func(ctx context.Context, script string) ([]byte, error) { return e.o.Ask(ctx, device, script) }
	}
	return src, c, nil, nil
}

// Drain takes a node out of work, with the reason why.
func (e *Engine) Drain(ctx context.Context, n collect.ClusterNode, why string) (bool, error) {
	src, c, standin, err := e.orderSource(ctx, n.ClusterID)
	switch {
	case err != nil:
		return false, err
	case !c.Drain:
		// The setting was turned off since the order was given.
		return false, collect.Errorf(collect.Refused, "the cluster %s does not let dcimsum take its nodes out of work any more", c.Name)
	}
	var already bool
	if standin != nil {
		already, err = standin.Drain(c, n.Name, why)
	} else {
		already, err = Drain(ctx, src, n.Name, why)
	}
	if err == nil && !already {
		// The lists say so at once, and not after the next reading.
		e.readSoon(n.ClusterID)
	}
	return already, err
}

// Left is how much work a node still runs.
func (e *Engine) Left(ctx context.Context, n collect.ClusterNode) (int64, string, error) {
	src, c, standin, err := e.orderSource(ctx, n.ClusterID)
	switch {
	case err != nil:
		return 0, "", err
	case standin != nil:
		return standin.Left(c, n.Name)
	}
	return Left(ctx, src, n.Name)
}

// Answers is whether a node answers its cluster, and since which start of its machine.
func (e *Engine) Answers(ctx context.Context, n collect.ClusterNode) (collect.NodeSeen, error) {
	src, c, standin, err := e.orderSource(ctx, n.ClusterID)
	switch {
	case err != nil:
		return collect.NodeSeen{}, err
	case standin != nil:
		if a, ok := standin.(StandinAnswers); ok {
			return a.Answers(ctx, c, n.Name)
		}
		// One that cannot tell answers, and its machine never starts again.
		return collect.NodeSeen{Answers: true}, nil
	}
	return Answers(ctx, src, n.Name)
}

// PutBack puts a node back into work, when dcimsum took it out.
func (e *Engine) PutBack(ctx context.Context, n collect.ClusterNode) (bool, string, error) {
	src, c, standin, err := e.orderSource(ctx, n.ClusterID)
	switch {
	case err != nil:
		return false, "", err
	}
	var done bool
	var why string
	if standin != nil {
		done, why, err = standin.PutBack(c, n.Name)
	} else {
		done, why, err = PutBack(ctx, src, n.Name)
	}
	if err == nil && done {
		// The lists say so at once, and not after the next reading.
		e.readSoon(n.ClusterID)
	}
	return done, why, err
}

// readSoon has a cluster read at the next look, whatever it waited for.
func (e *Engine) readSoon(id int64) {
	s := e.of(id)
	select {
	case s.busy <- struct{}{}:
		s.next = time.Time{}
		<-s.busy
	default:
		// Being read now.
	}
}
