package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// cluster adds a Kubernetes, and gives a function that stores a reading of it.
func cluster(t *testing.T, s *Store, name string) (int64, func(nodes ...model.NodeFields) []int64) {
	t.Helper()
	ctx := context.Background()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateCluster(ctx, tx, &model.ClusterFields{Name: name, Kind: "kubernetes", URL: "https://203.0.113.10:6443", Enabled: true, Issues: true})
		return err
	})
	now := model.Now()
	return id, func(nodes ...model.NodeFields) (devices []int64) {
		t.Helper()
		c, err := s.GetCluster(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		// A minute after the last one.
		now += 60_000
		write(t, s, func(tx *sql.Tx) error {
			devices, err = s.StoreClusterReading(ctx, tx, id, c.Version, &model.ClusterReading{Software: "Kubernetes v1.33.1", Nodes: nodes}, now)
			return err
		})
		return devices
	}
}

// node is a node in a state, as a cluster says it.
func node(name, state string, addresses ...string) model.NodeFields {
	return model.NodeFields{Name: name, State: state, Says: state, Addresses: append(model.Tags{}, addresses...)}
}

// nodesOf is the nodes of a cluster with the device of each, in lines.
func nodesOf(t *testing.T, s *Store, f NodeFilter) string {
	t.Helper()
	list, total, err := s.ListClusterNodes(context.Background(), s.Read(), f)
	if err != nil {
		t.Fatal(err)
	}
	if f.Limit == 0 && int(total) != len(list) {
		t.Errorf("a total of %d for %d nodes", total, len(list))
	}
	var out []string
	for _, n := range list {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s=%s %s", n.Name, n.DeviceName, n.Matched)))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// A node is found by its name before its hostname before its address, and only when one device fits.
func TestNodesFindTheirDevices(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	add := func(name string, change func(*model.DeviceInput)) int64 {
		in := device(name)
		change(&in)
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &in, false); return })
		return id
	}
	add("gpu01", func(in *model.DeviceInput) { in.HostIP = ptr("198.51.100.71") })
	add("rack 3 left", func(in *model.DeviceInput) { in.RecordedHostname = "gpu02.example.net" })
	seen := add("no name yet", func(in *model.DeviceInput) {})
	add("by address", func(in *model.DeviceInput) { in.HostIP = ptr("198.51.100.74") })
	add("by its BMC", func(in *model.DeviceInput) { in.BMCAddress = ptr("192.0.2.75") })
	add("web1.example.net", func(in *model.DeviceInput) {})
	add("web1.example.com", func(in *model.DeviceInput) {})
	add("twin", func(in *model.DeviceInput) { in.RecordedHostname = "db1" })
	add("twin2", func(in *model.DeviceInput) { in.RecordedHostname = "db1"; in.HostIP = ptr("198.51.100.80") })
	other := add("loopback", func(in *model.DeviceInput) { in.RecordedHostname = "localhost" })
	write(t, s, func(tx *sql.Tx) error {
		for _, r := range []struct {
			device    int64
			host      string
			addresses []model.ObservedAddress
		}{
			// With the length of the network, as collection writes them.
			{seen, "gpu03", []model.ObservedAddress{{Address: "10.0.0.73/24", Interface: "eth1"}, {Address: "2001:db8::7/64", Interface: "eth1"}, {Address: "172.17.0.1/16", Interface: "docker0"}}},
			{other, "localhost", []model.ObservedAddress{{Address: "172.17.0.1/16", Interface: "docker0"}, {Address: "10.0.0.7/24", Interface: "eth1"}, {Address: "2001:db8::70/64", Interface: "eth1"}}},
		} {
			run, err := s.StartRun(ctx, tx, r.device, "ssh", "full", nil)
			if err != nil {
				return err
			}
			if err := s.FinishRun(ctx, tx, run, r.device, "ssh", &Observation{Facts: map[string]any{"os.hostname": r.host}, Addresses: r.addresses}, "ok", "", "", 1); err != nil {
				return err
			}
		}
		return nil
	})
	id, read := cluster(t, s, "k8s")
	for _, c := range []struct {
		node model.NodeFields
		want string
	}{
		{node("gpu01", "ready"), "gpu01 name"},
		{node("gpu01.example.net", "ready"), "gpu01 name"},
		{node("GPU01", "ready"), "gpu01 name"},
		{node("gpu02", "ready"), "rack 3 left hostname"},
		{node("gpu02.example.net", "ready"), "rack 3 left hostname"},
		// Another domain is another machine.
		{node("gpu02.example.com", "ready"), ""},
		{node("gpu03", "ready"), "no name yet hostname"},
		{node("a", "ready", "198.51.100.74"), "by address address"},
		{node("198.51.100.74", "ready"), "by address address"},
		{node("b", "ready", "10.0.0.73"), "no name yet address"},
		{node("10.0.0.73", "ready"), "no name yet address"},
		{node("b", "ready", "2001:db8::7"), "no name yet address"},
		// One address is the beginning of the other.
		{node("b", "ready", "10.0.0.7"), "loopback address"},
		{node("b", "ready", "10.0.0.70"), ""},
		{node("c", "ready", "192.0.2.75"), "by its BMC address"},
		// Two machines have the address of Docker's bridge.
		{node("d", "ready", "172.17.0.1"), "many"},
		{node("web1", "ready"), "many"},
		{node("web1.example.com", "ready"), "web1.example.com name"},
		// Two go by the hostname, and the address tells them apart.
		{node("db1", "ready"), "many"},
		{node("db1", "ready", "198.51.100.80"), "twin2 address"},
		{node("localhost", "ready"), ""},
		{node("nowhere", "ready"), ""},
	} {
		read(c.node)
		want := strings.TrimSpace(c.node.Name + "=" + c.want)
		if strings.HasPrefix(c.want, "many") {
			want = c.node.Name + "= many"
		}
		if got := nodesOf(t, s, NodeFilter{ClusterID: id}); got != want {
			t.Errorf("%s %v: %s, want %s", c.node.Name, c.node.Addresses, got, want)
		}
	}
}

// What a person says of a node holds against what is found, also after the node was gone for a while.
func TestNodePick(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, _ := watched(t, s, "a")
	b, _ := watched(t, s, "b")
	id, read := cluster(t, s, "k8s")
	if got := read(node("a", "down"), node("vm", "down")); !slices.Equal(got, []int64{a}) {
		t.Errorf("changed %v, want %v", got, a)
	}
	list, _, _ := s.ListClusterNodes(ctx, s.Read(), NodeFilter{ClusterID: id, Q: "vm"})
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	vm := list[0].ID
	pick := func(p Pick) (devices []int64) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) (err error) { devices, err = s.PickNode(ctx, tx, vm, p); return })
		return devices
	}
	if got := pick(Pick{Device: &b}); !slices.Equal(got, []int64{b}) || nodesOf(t, s, NodeFilter{ClusterID: id}) != "a=a name, vm=b picked" {
		t.Errorf("picked: %v, %s", got, nodesOf(t, s, NodeFilter{ClusterID: id}))
	}
	if d := get(t, s, b); len(d.Nodes) != 1 || d.Nodes[0].Node != "vm" || len(d.Issues) != 1 || d.Issues[0].Code != "cluster_node" || d.Issues[0].Subject != "k8s" || d.Health != "critical" {
		t.Errorf("the device picked: %+v %+v %s", d.Nodes, d.Issues, d.Health)
	}
	read(node("a", "down"))
	if d := get(t, s, b); len(d.Nodes) != 0 || len(d.Issues) != 0 {
		t.Errorf("after the node left: %+v %+v", d.Nodes, d.Issues)
	}
	read(node("a", "down"), node("vm", "ready"))
	if got := nodesOf(t, s, NodeFilter{ClusterID: id}); got != "a=a name, vm=b picked" {
		t.Errorf("back again: %s", got)
	}
	list, _, _ = s.ListClusterNodes(ctx, s.Read(), NodeFilter{ClusterID: id, Q: "vm"})
	vm = list[0].ID
	pick(Pick{None: true})
	if c, _ := s.GetCluster(ctx, s.Read(), id); nodesOf(t, s, NodeFilter{ClusterID: id}) != "a=a name, vm= none" || c.Nodes.Unmatched != 0 || c.Nodes.Total != 2 || c.Nodes.Down != 1 {
		t.Errorf("none: %s, %+v", nodesOf(t, s, NodeFilter{ClusterID: id}), c.Nodes)
	}
	pick(Pick{})
	if got := nodesOf(t, s, NodeFilter{ClusterID: id, Unmatched: true}); got != "vm=" {
		t.Errorf("taken back: %s", got)
	}
	// A device that goes takes what was picked with it, and the node is looked for again.
	pick(Pick{Device: &b})
	write(t, s, func(tx *sql.Tx) error {
		d, err := s.GetDevice(ctx, tx, b)
		if err != nil {
			return err
		}
		return s.DeleteDevice(ctx, tx, b, d.Version, false)
	})
	read(node("a", "down"), node("vm", "ready"))
	if got := nodesOf(t, s, NodeFilter{ClusterID: id, Unmatched: true}); got != "vm=" {
		t.Errorf("its device deleted: %s", got)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.PickNode(ctx, tx, vm+1000, Pick{None: true}); return err }); !errors.Is(err, ErrNotFound) {
		t.Errorf("a node that is not there: %v", err)
	}
}

// A state's time is the cluster's, and where it has none the time it was first seen; a reading that
// changes nothing changes no device.
func TestNodeSince(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, _ := watched(t, s, "a")
	id, read := cluster(t, s, "k8s")
	since := func() model.Millis {
		t.Helper()
		n, _, err := s.ListClusterNodes(ctx, s.Read(), NodeFilter{ClusterID: id})
		if err != nil || len(n) != 1 {
			t.Fatalf("%+v, %v", n, err)
		}
		return n[0].Since
	}
	read(node("a", "ready"))
	first := since()
	if got := read(node("a", "ready")); len(got) != 0 || since() != first {
		t.Errorf("the same again changed %v, since %d and not %d", got, since(), first)
	}
	if got := read(node("a", "down")); !slices.Equal(got, []int64{a}) || since() != first+120_000 {
		t.Errorf("down: changed %v, since %d", got, since()-first)
	}
	told := node("a", "down")
	told.Since, told.Reason = 1000, "power"
	read(told)
	if since() != 1000 {
		t.Errorf("the cluster's own time is %d", since())
	}
	// How many pods it has is not a change of the device.
	told.About.Pods = ptr(int64(4))
	if got := read(told); len(got) != 0 {
		t.Errorf("the pods changed %v", got)
	}
}

// A cluster that cannot be read keeps what it said, and says why; with settings that were changed in
// the meantime, nothing of the reading is kept.
func TestClusterFailure(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, _ := watched(t, s, "a")
	id, read := cluster(t, s, "k8s")
	read(node("a", "down"))
	before, _ := s.GetCluster(ctx, s.Read(), id)
	write(t, s, func(tx *sql.Tx) error {
		return s.FailClusterReading(ctx, tx, id, before.Version, "auth", "401", *before.AnsweredAt+60_000)
	})
	c, _ := s.GetCluster(ctx, s.Read(), id)
	if c.Error != "auth" || c.Detail != "401" || *c.AnsweredAt != *before.AnsweredAt || *c.AskedAt != *before.AnsweredAt+60_000 || c.Nodes.Down != 1 || c.Version != before.Version || c.UpdatedAt != before.UpdatedAt {
		t.Errorf("after a failure: %+v", c)
	}
	if d := get(t, s, a); len(d.Nodes) != 1 || !d.Nodes[0].Stale || d.Nodes[0].State != "down" || len(d.Issues) != 1 {
		t.Errorf("the device: %+v %+v", d.Nodes, d.Issues)
	}
	if devices := read(node("a", "ready")); len(devices) != 1 {
		t.Errorf("back again: %v", devices)
	}
	if d := get(t, s, a); d.Nodes[0].Stale || len(d.Issues) != 0 {
		t.Errorf("back again: %+v %+v", d.Nodes, d.Issues)
	}
	for what, fn := range map[string]func(tx *sql.Tx) error{
		"a reading": func(tx *sql.Tx) error {
			_, err := s.StoreClusterReading(ctx, tx, id, before.Version+1, &model.ClusterReading{}, 1)
			return err
		},
		"a failure": func(tx *sql.Tx) error {
			return s.FailClusterReading(ctx, tx, id, before.Version+1, "auth", "", 1)
		},
	} {
		if err := s.Write(ctx, fn); !errors.Is(err, ErrChanged) {
			t.Errorf("%s with old settings: %v", what, err)
		}
	}
}

// The faults of a cluster can be turned off for it, and go with it when it is turned off or deleted.
func TestClusterIssues(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, _ := watched(t, s, "a")
	id, read := cluster(t, s, "k8s")
	alerts := node("a", "firing")
	alerts.About.Alerts = []model.ClusterAlert{{Name: "HostDown", Level: "critical", Summary: "x"}, {Name: "DiskFull", Level: "warning", Summary: "/var"}, {Name: "DiskFull", Level: "warning", Summary: "/home"}, {Name: "Watchdog"}}
	issues := func() string {
		t.Helper()
		var out []string
		for _, i := range get(t, s, a).Issues {
			out = append(out, strings.TrimSpace(i.Level+" "+i.Code+" "+i.Subject+" "+i.Detail))
		}
		return strings.Join(out, ", ")
	}
	down, short := node("a", "down"), node("a", "ready")
	down.Says, down.Reason = "DOWN+DRAIN", "no power"
	down.About.Drained = true
	short.Reason, short.About.Pressure = "DiskPressure", []string{"DiskPressure"}
	for _, c := range []struct {
		node model.NodeFields
		want string
	}{
		{node("a", "down"), "critical cluster_node k8s down"},
		{node("a", "drained"), ""},
		{node("a", "unknown"), ""},
		// Someone set it aside: it is worth a look and no more.
		{down, "warning cluster_node k8s DOWN+DRAIN: no power"},
		{short, "warning cluster_node k8s ready: DiskPressure"},
		{alerts, "critical cluster_alert HostDown x, warning cluster_alert DiskFull /var (+1)"},
		{node("a", "ready"), ""},
	} {
		if read(c.node); issues() != c.want {
			t.Errorf("%s %s: %s, want %s", c.node.State, c.node.Says, issues(), c.want)
		}
	}
	read(node("a", "down"))
	change := func(fn func(*model.ClusterFields)) {
		t.Helper()
		c, err := s.GetCluster(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		fn(&c.ClusterFields)
		write(t, s, func(tx *sql.Tx) error {
			got, err := s.UpdateCluster(ctx, tx, id, c.Version, &c.ClusterFields)
			if !slices.Equal(got, []int64{a}) {
				t.Errorf("the change told of %v", got)
			}
			return err
		})
	}
	change(func(c *model.ClusterFields) { c.Issues = false })
	if d := get(t, s, a); len(d.Issues) != 0 || len(d.Nodes) != 1 {
		t.Errorf("no issues of it: %+v %+v", d.Issues, d.Nodes)
	}
	change(func(c *model.ClusterFields) { c.Issues = true })
	if issues() != "critical cluster_node k8s down" {
		t.Errorf("and on again: %s", issues())
	}
	change(func(c *model.ClusterFields) { c.Enabled = false })
	if d := get(t, s, a); len(d.Issues) != 0 || len(d.Nodes) != 0 {
		t.Errorf("turned off: %+v %+v", d.Issues, d.Nodes)
	}
	change(func(c *model.ClusterFields) { c.Enabled = true })
	write(t, s, func(tx *sql.Tx) error {
		c, err := s.GetCluster(ctx, tx, id)
		if err != nil {
			return err
		}
		_, err = s.DeleteCluster(ctx, tx, id, c.Version)
		return err
	})
	if d := get(t, s, a); len(d.Issues) != 0 || len(d.Nodes) != 0 {
		t.Errorf("deleted: %+v %+v", d.Issues, d.Nodes)
	}
}

// The device list is filtered and put in order by what the clusters say.
func TestDevicesByNode(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	for _, n := range []string{"a", "b", "c", "d"} {
		watched(t, s, n)
	}
	id, read := cluster(t, s, "k8s")
	read(node("a", "ready"), node("b", "down"), node("c", "drained"), node("stranger", "down"))
	list := func(f DeviceFilter) string {
		t.Helper()
		v, _, err := s.ListDevices(ctx, s.Read(), f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range v {
			out = append(out, d.Name)
		}
		return strings.Join(out, "")
	}
	type asked struct {
		f    DeviceFilter
		want string
	}
	check := func(all ...asked) {
		t.Helper()
		for _, c := range all {
			if got := list(c.f); got != c.want {
				t.Errorf("%+v: %s, want %s", c.f, got, c.want)
			}
		}
	}
	check([]asked{
		{DeviceFilter{Cluster: id}, "abc"}, {DeviceFilter{Cluster: id + 1}, ""}, {DeviceFilter{Node: "down"}, "b"}, {DeviceFilter{Node: "none"}, "d"},
		{DeviceFilter{Sort: "cluster"}, "acbd"}, {DeviceFilter{Sort: "-cluster"}, "bcad"},
	}...)
	// Another cluster says something else of one: a state asked for in a cluster is that one's.
	other, readOther := cluster(t, s, "hpc")
	readOther(node("a", "down"), node("b", "ready"))
	check([]asked{
		{DeviceFilter{Node: "down"}, "ab"}, {DeviceFilter{Cluster: id, Node: "down"}, "b"}, {DeviceFilter{Cluster: other, Node: "down"}, "a"},
	}...)
	// What one said before it stopped answering is not known to be so now.
	write(t, s, func(tx *sql.Tx) error {
		c, err := s.GetCluster(ctx, tx, other)
		if err != nil {
			return err
		}
		return s.FailClusterReading(ctx, tx, other, c.Version, "timeout", "", model.Now())
	})
	check([]asked{
		{DeviceFilter{Node: "down"}, "b"}, {DeviceFilter{Node: "unknown"}, "ab"}, {DeviceFilter{Cluster: other, Node: "unknown"}, "ab"},
	}...)
}

// A cluster needs what its kind is read with, and nothing else is kept of what was sent.
func TestClusterFields(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	login, _ := watched(t, s, "login")
	check := func(in model.ClusterFields) (*model.Cluster, string) {
		t.Helper()
		var id int64
		err := s.Write(ctx, func(tx *sql.Tx) (err error) { id, err = s.CreateCluster(ctx, tx, &in); return })
		var fe *FieldError
		if errors.As(err, &fe) {
			return nil, fe.Field + " " + fe.Code
		}
		if err != nil {
			t.Fatal(err)
		}
		c, err := s.GetCluster(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		return c, ""
	}
	if _, got := check(model.ClusterFields{Name: "a", Kind: "kubernetes"}); got != "url required" {
		t.Error(got)
	}
	if _, got := check(model.ClusterFields{Name: "a", Kind: "slurm", URL: "https://203.0.113.1"}); got != "device_id required" {
		t.Error(got)
	}
	if _, got := check(model.ClusterFields{Name: "a", Kind: "slurm", DeviceID: ptr(login + 99)}); !strings.HasPrefix(got, "device_id ") {
		t.Error(got)
	}
	c, _ := check(model.ClusterFields{Name: "a", Kind: "slurm", URL: "https://203.0.113.1", CA: "x", Username: "y", Labels: model.Tags{"z"}, DeviceID: &login})
	if c.URL != "" || c.CA != "" || c.Username != "" || len(c.Labels) != 0 || c.DeviceName != "login" {
		t.Errorf("%+v", c)
	}
	c, _ = check(model.ClusterFields{Name: "p", Kind: "prometheus", URL: "https://203.0.113.1", Labels: model.Tags{" node", "node", ""}, DeviceID: &login})
	if c.DeviceID != nil || !slices.Equal(c.Labels, model.Tags{"node"}) {
		t.Errorf("%+v", c)
	}
	if _, got := check(model.ClusterFields{Name: "p", Kind: "kubernetes", URL: "https://203.0.113.1"}); got != "name taken" {
		t.Error(got)
	}
	err := s.Write(ctx, func(tx *sql.Tx) error {
		f := c.ClusterFields
		f.Kind = "kubernetes"
		_, err := s.UpdateCluster(ctx, tx, c.ID, c.Version, &f)
		return err
	})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Field != "kind" {
		t.Errorf("another kind: %v", err)
	}
}

// With the key they were sealed with lost, the secrets of the clusters go with the others.
func TestForgetClusterSecrets(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := cluster(t, s, "k8s")
	cluster(t, s, "without one")
	write(t, s, func(tx *sql.Tx) error { return s.SetClusterSecret(ctx, tx, id, []byte("sealed")) })
	if c, _ := s.GetCluster(ctx, s.Read(), id); !c.HasSecret {
		t.Fatalf("%+v", c)
	}
	write(t, s, func(tx *sql.Tx) error {
		n, err := s.ForgetSecrets(ctx, tx)
		if n != (Forgotten{Clusters: 1}) {
			t.Errorf("forgotten: %+v", n)
		}
		return err
	})
	if c, _ := s.GetCluster(ctx, s.Read(), id); c.HasSecret || c.Version != 2 {
		t.Errorf("%+v", c)
	}
	if b, err := s.ClusterSecret(ctx, s.Read(), id); err != nil || len(b) != 0 {
		t.Errorf("%q, %v", b, err)
	}
}

// However many addresses the nodes of a cluster have, they are looked up in the time a reading has:
// nothing else can be written meanwhile.
func TestNodesWithManyAddresses(t *testing.T) {
	s := open(t)
	in := device("machine")
	in.HostIP = ptr("10.1.56.127")
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevice(context.Background(), tx, &in, false); return err })
	id, read := cluster(t, s, "k8s")
	var nodes []model.NodeFields
	for i := range 2000 {
		n := node(fmt.Sprintf("n%04d", i), "ready")
		for j := range 40 {
			n.Addresses = append(n.Addresses, fmt.Sprintf("10.%d.%d.%d", i>>8, i&255, j), fmt.Sprintf("10.%d.%d.%d", i>>8, i&255, 100+j))
		}
		nodes = append(nodes, n)
	}
	start := time.Now()
	read(nodes...)
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("160,000 addresses took %s", took)
	}
	if got := nodesOf(t, s, NodeFilter{ClusterID: id, DeviceID: 1}); got != "n0312=machine address" {
		t.Errorf("found %s", got)
	}
}
