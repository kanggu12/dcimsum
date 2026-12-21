package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Kubernetes: the nodes with their conditions, and how many pods each has. The token needs to get
// and list nodes, and pods for the count; without the latter there is no count and nothing else is
// missing.

const (
	// nodePage is how many nodes one request asks for: each is some 10 to 20 KB, most of it the
	// images it has.
	nodePage = 250
	// podPage and maxPods bound the count of the pods, which are asked for as a table of their names
	// and nodes. A cluster of more has no count.
	podPage = 2000
	maxPods = 60_000
	// podsEvery is how often the pods are counted: they come and go, and the nodes' states are what
	// the reading is for.
	podsEvery = 5 * time.Minute
)

// k8sNode is the part of a node that is read.
type k8sNode struct {
	Metadata struct {
		Name        string            `json:"name"`
		Labels      map[string]string `json:"labels"`
		Annotations map[string]string `json:"annotations"`
		// ResourceVersion is the node as it was read: a change that gives it is refused once the
		// node changed since.
		ResourceVersion string `json:"resourceVersion"`
	} `json:"metadata"`
	// at is when the API server answered with it, by its clock; zero when it did not say.
	at   time.Time
	Spec struct {
		Unschedulable bool       `json:"unschedulable"`
		Taints        []k8sTaint `json:"taints"`
	} `json:"spec"`
	Status struct {
		Conditions []struct {
			Type               string    `json:"type"`
			Status             string    `json:"status"`
			Reason             string    `json:"reason"`
			Message            string    `json:"message"`
			LastTransitionTime time.Time `json:"lastTransitionTime"`
		} `json:"conditions"`
		Addresses []struct {
			Type    string `json:"type"`
			Address string `json:"address"`
		} `json:"addresses"`
		NodeInfo struct {
			KubeletVersion string `json:"kubeletVersion"`
			// BootID is the system's own, new with every start of the machine.
			BootID string `json:"bootID"`
		} `json:"nodeInfo"`
	} `json:"status"`
}

type k8sTaint struct {
	Key       string     `json:"key"`
	Value     string     `json:"value"`
	Effect    string     `json:"effect"`
	TimeAdded *time.Time `json:"timeAdded"`
}

// cordoned is the taint that a cordon puts on a node.
const cordoned = "node.kubernetes.io/unschedulable"

// kubernetes reads the nodes of a Kubernetes.
func kubernetes(ctx context.Context, src *Source) (*model.ClusterReading, error) {
	if src.Secret == "" {
		return nil, collect.Errorf(collect.NotConfigured, "the cluster has no token")
	}
	c, err := newClient(src)
	if err != nil {
		return nil, err
	}
	defer c.close()
	nodes, err := c.k8sNodes(ctx)
	if err != nil {
		return nil, err
	}
	// By the time alone: one that may not be asked for its version says none.
	if src.Now.Sub(src.Kept.podsAt) >= podsEvery {
		src.Kept.podsAt = src.Now
		src.Kept.version = c.k8sVersion(ctx)
		// A token that may not list pods, or a cluster of too many, has no count.
		src.Kept.pods = c.k8sPods(ctx)
	}
	out := &model.ClusterReading{Software: strings.TrimSpace("Kubernetes " + src.Kept.version)}
	for i := range nodes {
		if src.Fields.Drain && nodes[i].staleMark() {
			// Someone uncordoned a node that dcimsum had cordoned. Only a token that may cordon is
			// asked to, and what it answers changes nothing of the reading.
			_ = c.k8sUnmark(ctx, &nodes[i])
		}
		n := nodes[i].fields(src.Now)
		if src.Kept.pods != nil {
			count := src.Kept.pods[n.Name]
			n.About.Pods = &count
		}
		out.Nodes = append(out.Nodes, n)
	}
	return out, nil
}

// k8sNodes reads the nodes page by page.
func (c *client) k8sNodes(ctx context.Context) ([]k8sNode, error) {
	var out []k8sNode
	next, again := "", false
	for {
		q := url.Values{"limit": {strconv.Itoa(nodePage)}}
		if next != "" {
			q.Set("continue", next)
		}
		a, err := c.get(ctx, "/api/v1/nodes", q, "application/json")
		if err != nil {
			return nil, err
		}
		// The list changed for longer than the server keeps its past: from the beginning, once.
		if a.status == http.StatusGone && next != "" && !again {
			out, next, again = nil, "", true
			continue
		}
		if err := c.refusal(a, "the nodes"); err != nil {
			return nil, err
		}
		var page struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Continue string `json:"continue"`
			} `json:"metadata"`
			Items []k8sNode `json:"items"`
		}
		if err := c.decode(a, "the nodes", &page); err != nil {
			return nil, err
		}
		if page.Kind != "NodeList" {
			return nil, collect.Errorf(collect.Protocol, "the address does not answer as a Kubernetes API does")
		}
		out = append(out, page.Items...)
		if len(out) > maxNodes {
			return nil, tooLarge("more than " + strconv.Itoa(maxNodes) + " nodes")
		}
		// The same word again would go round in a circle.
		if page.Metadata.Continue == "" || page.Metadata.Continue == next {
			return out, nil
		}
		next = page.Metadata.Continue
	}
}

// k8sVersion is the version of the API server, empty when it does not say.
func (c *client) k8sVersion(ctx context.Context) string {
	a, err := c.get(ctx, "/version", nil, "application/json")
	if err != nil || a.status != http.StatusOK {
		return ""
	}
	var v struct {
		GitVersion string `json:"gitVersion"`
	}
	if json.Unmarshal(a.body, &v) != nil {
		return ""
	}
	return v.GitVersion
}

// k8sPods counts the pods of each node that have not ended. They come as the table that kubectl
// shows, a line of text each and not the whole pod, which is some hundred times as long. It is nil
// when they cannot be counted.
func (c *client) k8sPods(ctx context.Context) map[string]int64 {
	out := map[string]int64{}
	next, read := "", 0
	for {
		q := url.Values{"limit": {strconv.Itoa(podPage)}, "includeObject": {"None"}, "fieldSelector": {"status.phase!=Succeeded,status.phase!=Failed"}}
		if next != "" {
			q.Set("continue", next)
		}
		a, err := c.get(ctx, "/api/v1/pods", q, "application/json;as=Table;v=v1;g=meta.k8s.io")
		if err != nil || a.status != http.StatusOK {
			return nil
		}
		var page struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Continue string `json:"continue"`
			} `json:"metadata"`
			Columns []struct {
				Name string `json:"name"`
			} `json:"columnDefinitions"`
			Rows []struct {
				Cells []any `json:"cells"`
			} `json:"rows"`
		}
		if c.decode(a, "the pods", &page) != nil || page.Kind != "Table" {
			return nil
		}
		at := slices.IndexFunc(page.Columns, func(v struct {
			Name string `json:"name"`
		}) bool {
			return v.Name == "Node"
		})
		// A page with no pods may have no columns either.
		if at < 0 && len(page.Rows) > 0 {
			return nil
		}
		for _, r := range page.Rows {
			if at >= len(r.Cells) {
				continue
			}
			// One that waits for a node has <none> there.
			if node, _ := r.Cells[at].(string); node != "" && node != "<none>" {
				out[node]++
			}
		}
		read += len(page.Rows)
		if read > maxPods {
			return nil
		}
		if page.Metadata.Continue == "" || page.Metadata.Continue == next {
			return out
		}
		next = page.Metadata.Continue
	}
}

// fields is a node as it is stored.
func (n *k8sNode) fields(now time.Time) model.NodeFields {
	out := model.NodeFields{Name: n.Metadata.Name, State: model.NodeUnknown, Says: "Unknown", Addresses: model.Tags{}}
	for _, a := range n.Status.Addresses {
		switch a.Type {
		case "InternalIP", "ExternalIP":
			out.Addresses = append(out.Addresses, a.Address)
		case "Hostname":
			if a.Address != out.Name {
				out.Hostname = a.Address
			}
		}
	}
	about := &out.About
	about.Version = n.Status.NodeInfo.KubeletVersion
	about.Roles = k8sRoles(n.Metadata.Labels)
	var pressure []string
	for _, v := range n.Status.Conditions {
		if v.Type == "Ready" {
			// Unknown is a kubelet that stopped telling: the node is down as far as anyone can tell.
			if out.State, out.Says = model.NodeReady, "Ready"; v.Status != "True" {
				out.State, out.Says = model.NodeDown, "NotReady"
				out.Reason = reason(v.Reason, v.Message)
			}
			out.Since = model.Millis(v.LastTransitionTime.UnixMilli())
			continue
		}
		// A kubelet that tells nothing has Unknown here as well, which says nothing of its own.
		switch {
		case v.Status == "True" && trouble(v.Type):
			about.Pressure = append(about.Pressure, v.Type)
			pressure = append(pressure, reason(v.Type, v.Message))
		case v.Status == "False" && strings.HasSuffix(v.Type, "Ready") && !strings.HasSuffix(v.Type, "NotReady"):
			// A part that is not ready: its reason is the word for what is wrong.
			about.Pressure = append(about.Pressure, v.Type)
			pressure = append(pressure, reason(cmp.Or(v.Reason, v.Type), v.Message))
		}
	}
	slices.Sort(about.Pressure)
	if out.State == model.NodeReady && len(pressure) > 0 {
		out.Reason = strings.Join(pressure, "; ")
	}
	var since *time.Time
	for _, t := range n.Spec.Taints {
		if t.Key == cordoned {
			since = t.TimeAdded
		}
		v := t.Key
		if t.Value != "" {
			v += "=" + t.Value
		}
		about.Taints = append(about.Taints, v+":"+t.Effect)
	}
	if n.Spec.Unschedulable {
		// In the words of kubectl get nodes.
		out.Says += ",SchedulingDisabled"
		about.Drained = true
		// dcimsum marks a node it cordons with the name of who asked; the node is then its to
		// uncordon, while the cordon is still the one the mark was made with.
		if by, ours := n.ourCordon(); ours {
			about.Ours, out.SetBy = true, by
		}
		if out.State != model.NodeDown {
			out.State, out.Since = model.NodeDrained, 0
			if since != nil {
				out.Since = model.Millis(since.UnixMilli())
			}
		}
	}
	// A time that is not there, or one of a clock that is ahead: the store has the time it was first
	// seen like this.
	if out.Since < 0 || out.Since > model.Millis(now.UnixMilli()) {
		out.Since = 0
	}
	return out
}

// ourCordon tells whether a node's cordon is the one dcimsum made, and who asked for it. The mark
// alone does not say so: kubectl uncordon leaves annotations, so a later cordon by someone else
// would find dcimsum's mark from before. The node lifecycle controller adds the taint of a cordon
// with the time it did, moments after the cordon; the cordon is dcimsum's only when that time is
// within cordonSlack of the time in dcimsum's mark. A cordon without the taint, its time or the
// time of the mark proves nothing, and is left to whoever made it.
func (n *k8sNode) ourCordon() (by string, ours bool) {
	by, marked := n.Metadata.Annotations[cordonMark]
	if !n.Spec.Unschedulable || !marked {
		return "", false
	}
	at, err := time.Parse(time.RFC3339, n.Metadata.Annotations[cordonTime])
	if err != nil {
		return "", false
	}
	for _, t := range n.Spec.Taints {
		if t.Key == cordoned && t.TimeAdded != nil {
			apart := t.TimeAdded.Sub(at)
			return by, apart > -cordonSlack && apart < cordonSlack
		}
	}
	return "", false
}

// staleMark tells whether a node has dcimsum's mark and takes pods: someone uncordoned it, and the
// mark has to go before anyone cordons it again.
func (n *k8sNode) staleMark() bool {
	_, marked := n.Metadata.Annotations[cordonMark]
	_, timed := n.Metadata.Annotations[cordonTime]
	return !n.Spec.Unschedulable && (marked || timed)
}

// trouble is whether a condition by this name is bad news when it is true. The kubelet's own all are,
// and so are those of the node problem detector; but anyone may add to them, and some add good news,
// as etcd does on each member that has a vote. So the name has to say it.
func trouble(condition string) bool {
	c := strings.ToLower(condition)
	return slices.ContainsFunc([]string{
		"pressure", "unavailable", "unhealthy", "notready", "deadlock", "readonly", "corrupt", "frequent", "shutdown",
		"error", "fail", "problem", "broken", "degraded", "hung", "down",
	}, func(w string) bool { return strings.Contains(c, w) })
}

// reason is a word and what it means as one line.
func reason(word, message string) string {
	message = strings.TrimSuffix(strings.TrimSpace(message), ".")
	if word == "" || message == "" {
		return word + message
	}
	return word + ": " + message
}

// k8sRoles are the roles of a node, which are in the names of its labels.
func k8sRoles(labels map[string]string) []string {
	var out []string
	for k, v := range labels {
		if r, ok := strings.CutPrefix(k, "node-role.kubernetes.io/"); ok && r != "" {
			out = append(out, r)
		}
		if k == "kubernetes.io/role" && v != "" {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
