package mcp

import (
	"context"
	"net/http"
	"strings"
)

// clusterTools look at what the clusters say of their nodes.
func clusterTools() []*tool {
	return []*tool{
		define("list_clusters", "List clusters",
			"Lists the Kubernetes, Slurm and Prometheus that dcimsum reads, with how their last reading went and how many nodes are in which state.",
			reads, viewer, listClusters),
		define("list_cluster_nodes", "List cluster nodes",
			"Lists the nodes of the clusters with the device each is, its state, since when and why, the worst first.",
			reads, viewer, listClusterNodes),
		define("match_cluster_node", "Match a node to a device",
			"Says which device a node of a cluster is, or that it is none, such as a virtual machine; with neither, it is found by its name and address again.",
			repeats, operator, matchClusterNode),
	}
}

// clusterRow is a cluster in an answer.
type clusterRow struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Enabled    bool   `json:"enabled"`
	Issues     bool   `json:"issues"`
	URL        string `json:"url"`
	DeviceName string `json:"device_name"`
	Software   string `json:"software"`
	AnsweredAt string `json:"answered_at"`
	Error      string `json:"error"`
	Detail     string `json:"detail"`
	LeftOut    int64  `json:"left_out,omitempty"`
	Nodes      struct {
		Total     int64 `json:"total"`
		Ready     int64 `json:"ready,omitempty"`
		Drained   int64 `json:"drained,omitempty"`
		Down      int64 `json:"down,omitempty"`
		Unknown   int64 `json:"unknown,omitempty"`
		Firing    int64 `json:"firing,omitempty"`
		Unmatched int64 `json:"unmatched,omitempty"`
	} `json:"nodes"`
}

func listClusters(ctx context.Context, c *call, _ *struct{}) (any, error) {
	var page paged[clusterRow]
	if err := c.get(ctx, "/clusters", nil, &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items)}, nil
}

// cluster finds a cluster by its name or id; none is 0.
func (c *call) cluster(ctx context.Context, name string) (int64, error) {
	if name == "" {
		return 0, nil
	}
	var page paged[clusterRow]
	if err := c.get(ctx, "/clusters", nil, &page); err != nil {
		return 0, err
	}
	v, err := pick("cluster", "cluster", name, page.Items, func(r *clusterRow) int64 { return r.ID },
		func(r *clusterRow) bool { return same(r.Name, strings.TrimSpace(name)) }, func(r *clusterRow) string { return r.Name })
	if err != nil {
		return 0, err
	}
	return v.ID, nil
}

type listClusterNodesInput struct {
	Query     string `json:"query,omitempty" maxLength:"200" doc:"Text in the node's name, hostname, addresses, state or reason, or in its device's name."`
	Cluster   string `json:"cluster,omitempty" doc:"Cluster, by name or id."`
	Device    string `json:"device,omitempty" doc:"Only the nodes that are this device, by name or id."`
	State     string `json:"state,omitempty" enum:"down,firing,drained,unknown,ready" doc:"drained is cordoned or set aside by someone; firing is a machine that alerts of a Prometheus fire for."`
	Unmatched bool   `json:"unmatched,omitempty" doc:"Only nodes that no device was found for."`
	Pages
}

// nodeRow is a node in an answer.
type nodeRow struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	ClusterID   int64          `json:"cluster_id"`
	ClusterName string         `json:"cluster_name"`
	State       string         `json:"state"`
	Says        string         `json:"says"`
	Since       string         `json:"since"`
	Reason      string         `json:"reason"`
	SetBy       string         `json:"set_by"`
	About       map[string]any `json:"about"`
	DeviceName  string         `json:"device_name"`
	RackName    string         `json:"rack_name"`
	Matched     string         `json:"matched"`
	Stale       bool           `json:"stale,omitempty"`
	AnsweredAt  string         `json:"answered_at"`
}

func listClusterNodes(ctx context.Context, c *call, in *listClusterNodesInput) (any, error) {
	cluster, err := c.cluster(ctx, in.Cluster)
	if err != nil {
		return nil, err
	}
	at := Scope{Device: in.Device}
	device, _, _, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	var page paged[nodeRow]
	err = c.get(ctx, "/cluster-nodes", query("q", in.Query, "cluster", num(cluster), "device", num(device), "state", in.State, "unmatched", yes(in.Unmatched),
		"limit", num(in.size()), "offset", num(in.Offset)), &page)
	if err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items), offset: in.Offset, narrow: "limit, cluster, state and query"}, nil
}

type matchNodeInput struct {
	Cluster string `json:"cluster" doc:"Cluster, by name or id."`
	Node    string `json:"node" doc:"The node's name in the cluster, or its id from list_cluster_nodes."`
	Device  string `json:"device,omitempty" doc:"The device it is, by name or id."`
	None    bool   `json:"none,omitempty" doc:"It is no device here."`
}

func matchClusterNode(ctx context.Context, c *call, in *matchNodeInput) (any, error) {
	if in.Device != "" && in.None {
		return nil, wrong("none", "Give a device or none, not both.")
	}
	cluster, err := c.cluster(ctx, in.Cluster)
	if err != nil {
		return nil, err
	}
	// By name the list is narrowed to it first, as a cluster may have thousands.
	q := query("cluster", num(cluster), "limit", "1000")
	if idOf(in.Node) == 0 {
		q.Set("q", in.Node)
	}
	var page paged[nodeRow]
	if err := c.get(ctx, "/cluster-nodes", q, &page); err != nil {
		return nil, err
	}
	node, err := pick("node", "node", in.Node, page.Items, func(r *nodeRow) int64 { return r.ID },
		func(r *nodeRow) bool { return same(r.Name, strings.TrimSpace(in.Node)) }, func(r *nodeRow) string { return r.Name })
	if err != nil {
		return nil, err
	}
	body := map[string]any{"none": in.None}
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		body["device_id"] = d.ID
	}
	var out nodeRow
	if err := c.send(ctx, http.MethodPut, byID("/cluster-nodes", node.ID, "/device"), nil, 0, body, &out); err != nil {
		return nil, err
	}
	return map[string]any{"node": out}, nil
}
