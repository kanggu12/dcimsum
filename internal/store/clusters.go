package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/drift"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Clusters and what they say of their nodes. A node is put on the device that it is, found by its
// name or address or picked by a person, and from then on the device shows its state.

// clusterStale is how old the last answer of a cluster is when its nodes' states are shown as old:
// it is read every minute.
const clusterStale = 10 * time.Minute

// ListClusters lists the clusters by name, with how many nodes each has.
func (s *Store) ListClusters(ctx context.Context, q querier) ([]model.Cluster, error) {
	out, err := queryAll[model.Cluster](ctx, q, selectFrom[model.Cluster]("clusters")+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	return out, fillClusters(ctx, q, out)
}

// GetCluster is one cluster.
func (s *Store) GetCluster(ctx context.Context, q querier, id int64) (*model.Cluster, error) {
	v, err := queryOne[model.Cluster](ctx, q, selectFrom[model.Cluster]("clusters")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Cluster{*v}
	err = fillClusters(ctx, q, one)
	return &one[0], err
}

// fillClusters adds the counts of the nodes and the name of the device a Slurm is asked on.
func fillClusters(ctx context.Context, q querier, list []model.Cluster) error {
	by := map[int64]*model.Cluster{}
	for i := range list {
		c := &list[i]
		by[c.ID] = c
		if c.DeviceID != nil {
			// A handful of clusters at most, one look-up each.
			if err := q.QueryRowContext(ctx, "SELECT name FROM devices WHERE id = ?", *c.DeviceID).Scan(&c.DeviceName); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT cluster_id, state, matched IN ('', 'many'), count(*) FROM cluster_nodes GROUP BY cluster_id, state, matched IN ('', 'many')")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, n int64
		var state string
		var loose bool
		if err := rows.Scan(&id, &state, &loose, &n); err != nil {
			rows.Close()
			return err
		}
		c := by[id]
		if c == nil {
			continue
		}
		c.Nodes.Total += n
		if loose {
			c.Nodes.Unmatched += n
		}
		switch state {
		case model.NodeReady:
			c.Nodes.Ready += n
		case model.NodeDrained:
			c.Nodes.Drained += n
		case model.NodeDown:
			c.Nodes.Down += n
		case model.NodeFiring:
			c.Nodes.Firing += n
		default:
			c.Nodes.Unknown += n
		}
	}
	return closeRows(rows)
}

// tidyCluster empties the fields that the cluster's kind has no use for, so that a hidden field of a
// form cannot hold something nobody sees, and asks for those it needs.
func tidyCluster(ctx context.Context, tx querier, in *model.ClusterFields) error {
	missing := func(field, detail string) error { return &FieldError{Code: "required", Field: field, Detail: detail} }
	in.URL, in.CA, in.Username = strings.TrimSpace(in.URL), strings.TrimSpace(in.CA), strings.TrimSpace(in.Username)
	labels := model.Tags{}
	for _, l := range in.Labels {
		if l = strings.TrimSpace(l); l != "" && !slices.Contains(labels, l) {
			labels = append(labels, l)
		}
	}
	in.Labels = labels
	if in.Kind != "prometheus" {
		in.Username, in.Labels = "", model.Tags{}
	} else {
		// Alerts have no nodes to take out of work.
		in.Drain = false
	}
	if in.Kind == "slurm" {
		in.URL, in.CA = "", ""
		if in.DeviceID == nil {
			return missing("device_id", "the device to ask is missing")
		}
		return mustExist(ctx, tx, "devices", in.DeviceID, "device_id")
	}
	in.DeviceID = nil
	if in.URL == "" {
		return missing("url", "the address is missing")
	}
	return nil
}

// CheckCluster is what CreateCluster checks of a cluster besides its name, for one that is tried and
// not stored.
func (s *Store) CheckCluster(ctx context.Context, in *model.ClusterFields) error {
	return tidyCluster(ctx, s.Read(), in)
}

// CreateCluster adds a cluster without its secret, which the caller seals with the new id bound in
// and stores with SetClusterSecret in the same write.
func (s *Store) CreateCluster(ctx context.Context, tx *sql.Tx, in *model.ClusterFields) (int64, error) {
	if err := tidyCluster(ctx, tx, in); err != nil {
		return 0, err
	}
	return insertRow(ctx, tx, "clusters", in)
}

// UpdateCluster replaces a cluster's fields, not its secret, if it is still at version, and gives the
// devices it changes something for: one that is turned off says nothing any more.
func (s *Store) UpdateCluster(ctx context.Context, tx *sql.Tx, id, version int64, in *model.ClusterFields) ([]int64, error) {
	if err := tidyCluster(ctx, tx, in); err != nil {
		return nil, err
	}
	cur, err := s.GetCluster(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	// Its secret and its nodes are of the kind it was made as.
	if cur.Kind != in.Kind {
		return nil, &FieldError{Code: "invalid", Field: "kind", Detail: "a cluster stays of the kind it was made as"}
	}
	if err := updateRow(ctx, tx, "clusters", id, version, in, func() (any, error) { return s.GetCluster(ctx, seen{tx}, id) }); err != nil {
		return nil, err
	}
	if cur.Enabled == in.Enabled && cur.Issues == in.Issues {
		return nil, nil
	}
	devices, err := clusterDevices(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	return devices, recomputeAll(ctx, tx, devices)
}

// DeleteCluster deletes a cluster with its nodes, and gives the devices that were among them.
func (s *Store) DeleteCluster(ctx context.Context, tx *sql.Tx, id, version int64) ([]int64, error) {
	devices, err := clusterDevices(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := deleteRow(ctx, tx, "clusters", id, version, func() (any, error) { return s.GetCluster(ctx, seen{tx}, id) }); err != nil {
		return nil, err
	}
	return devices, recomputeAll(ctx, tx, devices)
}

// clusterDevices are the devices that are nodes of a cluster.
func clusterDevices(ctx context.Context, q querier, id int64) ([]int64, error) {
	return ids(ctx, q, "SELECT DISTINCT device_id FROM cluster_nodes WHERE cluster_id = ? AND device_id IS NOT NULL ORDER BY device_id", id)
}

// ids reads a query of one column of ids.
func ids(ctx context.Context, q querier, query string, args ...any) ([]int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, id)
	}
	return out, closeRows(rows)
}

// recomputeAll finds the faults of some devices again.
func recomputeAll(ctx context.Context, tx *sql.Tx, devices []int64) error {
	for _, id := range devices {
		if err := recomputeIssues(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// ClusterSecret is a cluster's sealed token or password; empty when it has none.
func (s *Store) ClusterSecret(ctx context.Context, q querier, cluster int64) ([]byte, error) {
	var b []byte
	err := q.QueryRowContext(ctx, "SELECT sealed FROM cluster_secrets WHERE cluster_id = ?", cluster).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// SetClusterSecret stores a cluster's sealed secret; nil takes it away.
func (s *Store) SetClusterSecret(ctx context.Context, tx *sql.Tx, cluster int64, sealed []byte) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM cluster_secrets WHERE cluster_id = ?", cluster); err != nil {
		return err
	}
	if sealed != nil {
		if _, err := tx.ExecContext(ctx, "INSERT INTO cluster_secrets (cluster_id, sealed) VALUES (?, ?)", cluster, sealed); err != nil {
			return mapError(err)
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE clusters SET has_secret = ? WHERE id = ?", sealed != nil, cluster)
	return err
}

// nodeRow is a node as it is stored.
type nodeRow struct {
	ID        int64 `db:"id"`
	ClusterID int64 `db:"cluster_id"`
	model.NodeFields
	DeviceID *int64 `db:"device_id"`
	Matched  string `db:"matched"`
}

// text is a node's words as one text, to tell whether anything changed.
func (n *nodeRow) text() string {
	b, _ := json.Marshal(struct {
		model.NodeFields
		D *int64
		M string
	}{n.NodeFields, n.DeviceID, n.Matched})
	return string(b)
}

// shown is the part of a node that a device's faults and colors come from. How many pods and
// processors are in use changes all the time and is not part of it.
func (n *nodeRow) shown() string {
	about := n.About
	about.Pods, about.CPUsUsed = nil, 0
	b, _ := json.Marshal([]any{n.State, n.Says, n.Reason, n.SetBy, n.Since, about})
	return string(b)
}

// ErrChanged is for what was read with settings that are not the present ones any more.
var ErrChanged = errors.New("it was changed in the meantime")

// StoreClusterReading keeps what a cluster said at a time, if it is still at the version it was read
// with, and gives the devices that something changed for.
func (s *Store) StoreClusterReading(ctx context.Context, tx *sql.Tx, id, version int64, r *model.ClusterReading, now model.Millis) ([]int64, error) {
	res, err := tx.ExecContext(ctx, "UPDATE clusters SET asked_at = ?, answered_at = ?, error = '', detail = '', software = ?, left_out = ? WHERE id = ? AND version = ?",
		now, now, r.Software, r.LeftOut, id, version)
	if err != nil {
		return nil, err
	}
	// No row is a cluster that was changed or deleted while it was read.
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil, errors.Join(err, ErrChanged)
	}
	stored, err := queryAll[nodeRow](ctx, tx, selectFrom[nodeRow]("cluster_nodes")+" WHERE cluster_id = ?", id)
	if err != nil {
		return nil, err
	}
	old := map[string]*nodeRow{}
	for i := range stored {
		old[stored[i].Name] = &stored[i]
	}
	changed := map[int64]bool{}
	touch := func(id *int64) {
		if id != nil {
			changed[*id] = true
		}
	}
	next := make([]nodeRow, len(r.Nodes))
	for i, n := range r.Nodes {
		next[i] = nodeRow{ClusterID: id, NodeFields: n}
		was := old[n.Name]
		if was != nil {
			next[i].ID = was.ID
		}
		// A cluster that does not say since when: since it was first seen like this.
		if n.Since == 0 {
			next[i].Since = now
			if was != nil && was.State == n.State {
				next[i].Since = was.Since
			}
		}
	}
	if err := matchNodes(ctx, tx, id, next); err != nil {
		return nil, err
	}
	for i := range next {
		n := &next[i]
		was := old[n.Name]
		delete(old, n.Name)
		if was == nil {
			// The same columns as an update sets, with the node's name and cluster.
			if _, err := tx.ExecContext(ctx, `INSERT INTO cluster_nodes (cluster_id, name, hostname, addresses, state, says, since, reason, set_by, about, device_id, matched)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, n.Name, n.Hostname, n.Addresses, n.State, n.Says, n.Since, n.Reason, n.SetBy, n.About, n.DeviceID, n.Matched); err != nil {
				return nil, mapError(err)
			}
			touch(n.DeviceID)
			continue
		}
		if was.text() == n.text() {
			continue
		}
		if err := updateNode(ctx, tx, n); err != nil {
			return nil, err
		}
		if !sameID(was.DeviceID, n.DeviceID) {
			touch(was.DeviceID)
			touch(n.DeviceID)
		} else if was.shown() != n.shown() {
			touch(n.DeviceID)
		}
	}
	// What the cluster no longer names is no node of it any more.
	for _, n := range old {
		if _, err := tx.ExecContext(ctx, "DELETE FROM cluster_nodes WHERE id = ?", n.ID); err != nil {
			return nil, err
		}
		touch(n.DeviceID)
	}
	devices := slices.Sorted(maps.Keys(changed))
	return devices, recomputeAll(ctx, tx, devices)
}

func updateNode(ctx context.Context, tx *sql.Tx, n *nodeRow) error {
	_, err := tx.ExecContext(ctx, `UPDATE cluster_nodes SET hostname = ?, addresses = ?, state = ?, says = ?, since = ?, reason = ?, set_by = ?, about = ?, device_id = ?, matched = ? WHERE id = ?`,
		n.Hostname, n.Addresses, n.State, n.Says, n.Since, n.Reason, n.SetBy, n.About, n.DeviceID, n.Matched, n.ID)
	return mapError(err)
}

// FailClusterReading notes why a cluster could not be read. The states of its nodes stay as they were,
// with the time they are of.
func (s *Store) FailClusterReading(ctx context.Context, tx *sql.Tx, id, version int64, class, detail string, now model.Millis) error {
	res, err := tx.ExecContext(ctx, "UPDATE clusters SET asked_at = ?, error = ?, detail = ? WHERE id = ? AND version = ?", now, class, truncate(detail, 1000), id, version)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrChanged)
	}
	return nil
}

// nameOf is one name of a device.
type nameOf struct {
	device int64
	name   string
}

// finder finds the device that a node is.
type finder struct {
	// names and hosts are the devices' names and their hostnames, recorded and collected, by the
	// short form of each.
	names, hosts map[string][]nameOf
	// The devices by address: those they are reached at, those seen on them, and those of their BMC
	// and of SNMP.
	reached, seen, beside map[string][]int64
}

// newFinder reads what the devices are called and their addresses. wanted are the addresses that will
// be looked for: those seen on devices are many, and only these of them are read.
func newFinder(ctx context.Context, q querier, wanted []string) (*finder, error) {
	f := &finder{names: map[string][]nameOf{}, hosts: map[string][]nameOf{}, reached: map[string][]int64{}, seen: map[string][]int64{}, beside: map[string][]int64{}}
	name := func(into map[string][]nameOf, id int64, v string) {
		if k := drift.ShortHost(v); k != "" && k != "localhost" {
			into[k] = append(into[k], nameOf{id, v})
		}
	}
	address := func(into map[string][]int64, id int64, v sql.NullString) {
		if a := hostAddress(v.String); a != "" && !slices.Contains(into[a], id) {
			into[a] = append(into[a], id)
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT id, name, recorded_hostname, host_ip, bmc_address, snmp_address FROM devices ORDER BY id")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var called, recorded string
		var host, bmc, snmp sql.NullString
		if err := rows.Scan(&id, &called, &recorded, &host, &bmc, &snmp); err != nil {
			rows.Close()
			return nil, err
		}
		name(f.names, id, called)
		name(f.hosts, id, recorded)
		address(f.reached, id, host)
		address(f.beside, id, bmc)
		address(f.beside, id, snmp)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// The list of keys is the index's own (facts_search), in its order, so that SQLite can use it.
	rows, err = q.QueryContext(ctx, `SELECT device_id, ifnull(json_extract(value, '$'), '') FROM facts
		WHERE key IN ('os.hostname', 'os.fqdn', 'system.serial', 'bmc.system.serial', 'system.product') AND (key = 'os.hostname' OR key = 'os.fqdn')`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var v string
		if err := rows.Scan(&id, &v); err != nil {
			rows.Close()
			return nil, err
		}
		name(f.hosts, id, v)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// Addresses seen are stored with their prefix length ("10.0.0.5/24"), and '0' follows '/'. Each is
	// a search of its own in the index: of a long condition SQLite reads the whole table instead.
	for part := range slices.Chunk(wanted, 100) {
		args := make([]any, 0, 2*len(part))
		for _, a := range part {
			args = append(args, a, a+"0")
		}
		one := "SELECT device_id, address FROM observed_addresses WHERE address >= ? AND address < ?"
		rows, err := q.QueryContext(ctx, one+strings.Repeat(" UNION ALL "+one, len(part)-1), args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var a string
			if err := rows.Scan(&id, &a); err != nil {
				rows.Close()
				return nil, err
			}
			a, _, _ = strings.Cut(a, "/")
			f.seen[a] = append(f.seen[a], id)
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// hostAddress is the address in what is recorded for a device, which may have a port or be a URL:
// empty when it is a name.
func hostAddress(v string) string {
	v = strings.TrimSpace(v)
	if strings.Contains(v, "://") {
		if u, err := url.Parse(v); err == nil {
			v = u.Hostname()
		}
	}
	if at, err := netip.ParseAddrPort(v); err == nil {
		return at.Addr().Unmap().String()
	}
	if ip, err := netip.ParseAddr(v); err == nil {
		return ip.Unmap().String()
	}
	return ""
}

// find is the device that a node is, with how it was found: by its name, then by its hostname, then by
// its address. Where several fit at one step the next may still tell which; when none does it is
// many.
func (f *finder) find(n *model.NodeFields) (*int64, string) {
	var called []string
	addresses := slices.Clone([]string(n.Addresses))
	for _, v := range []string{n.Name, n.Hostname} {
		if a := hostAddress(v); a != "" {
			// A node that is called by its address is found by it and not by the first number of it.
			addresses = append(addresses, a)
		} else if v != "" {
			called = append(called, v)
		}
	}
	many := false
	one := func(found []int64, how string) (*int64, string) {
		slices.Sort(found)
		found = slices.Compact(found)
		if len(found) == 1 {
			return &found[0], how
		}
		many = many || len(found) > 1
		return nil, ""
	}
	for _, by := range []struct {
		names map[string][]nameOf
		how   string
	}{{f.names, "name"}, {f.hosts, "hostname"}} {
		for _, v := range called {
			var exact, same []int64
			for _, c := range by.names[drift.ShortHost(v)] {
				if strings.EqualFold(strings.TrimSpace(c.name), v) {
					exact = append(exact, c.device)
				} else if drift.SameHost(c.name, v) {
					same = append(same, c.device)
				}
			}
			// web1.a and web1.b are both the same as web1, and web1 itself is better than either.
			if id, how := one(exact, by.how); id != nil {
				return id, how
			}
			if len(exact) == 0 {
				if id, how := one(same, by.how); id != nil {
					return id, how
				}
			}
		}
	}
	for _, by := range []map[string][]int64{f.reached, f.seen, f.beside} {
		var found []int64
		for _, a := range addresses {
			found = append(found, by[CanonicalAddress(a)]...)
		}
		if id, how := one(found, "address"); id != nil {
			return id, how
		}
	}
	if many {
		return nil, "many"
	}
	return nil, ""
}

// matchNodes sets the device of each node of a cluster: the one a person picked, or the one it is
// found to be.
func matchNodes(ctx context.Context, q querier, cluster int64, nodes []nodeRow) error {
	if len(nodes) == 0 {
		return nil
	}
	type pick struct{ device *int64 }
	picks := map[string]pick{}
	rows, err := q.QueryContext(ctx, "SELECT node, device_id FROM cluster_picks WHERE cluster_id = ?", cluster)
	if err != nil {
		return err
	}
	for rows.Next() {
		var node string
		var p pick
		if err := rows.Scan(&node, &p.device); err != nil {
			rows.Close()
			return err
		}
		picks[node] = p
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, n := range nodes {
		for _, a := range append([]string{n.Name, n.Hostname}, n.Addresses...) {
			if a = hostAddress(a); a != "" {
				wanted[a] = true
			}
		}
	}
	f, err := newFinder(ctx, q, slices.Sorted(maps.Keys(wanted)))
	if err != nil {
		return err
	}
	for i := range nodes {
		n := &nodes[i]
		if p, ok := picks[n.Name]; ok {
			if n.DeviceID, n.Matched = p.device, "picked"; p.device == nil {
				n.Matched = "none"
			}
			continue
		}
		n.DeviceID, n.Matched = f.find(&n.NodeFields)
	}
	return nil
}

// UnmatchedNodes are the names of the nodes that no device would be found for, as nodes of a cluster
// that has the id, or of a new one with 0.
func (s *Store) UnmatchedNodes(ctx context.Context, q querier, cluster int64, nodes []model.NodeFields) ([]string, error) {
	rows := make([]nodeRow, len(nodes))
	for i, n := range nodes {
		rows[i].NodeFields = n
	}
	if err := matchNodes(ctx, q, cluster, rows); err != nil {
		return nil, err
	}
	out := []string{}
	for _, n := range rows {
		if n.DeviceID == nil && n.Matched != "none" {
			out = append(out, n.Name)
		}
	}
	return out, nil
}

// RematchCluster finds the devices of a cluster's nodes again, as they may have been renamed or added
// since, and gives the devices that something changed for.
func (s *Store) RematchCluster(ctx context.Context, tx *sql.Tx, id int64) ([]int64, error) {
	stored, err := queryAll[nodeRow](ctx, tx, selectFrom[nodeRow]("cluster_nodes")+" WHERE cluster_id = ?", id)
	if err != nil {
		return nil, err
	}
	next := slices.Clone(stored)
	if err := matchNodes(ctx, tx, id, next); err != nil {
		return nil, err
	}
	changed := map[int64]bool{}
	for i := range next {
		was, n := &stored[i], &next[i]
		if sameID(was.DeviceID, n.DeviceID) && was.Matched == n.Matched {
			continue
		}
		if err := updateNode(ctx, tx, n); err != nil {
			return nil, err
		}
		for _, d := range []*int64{was.DeviceID, n.DeviceID} {
			if d != nil {
				changed[*d] = true
			}
		}
	}
	devices := slices.Sorted(maps.Keys(changed))
	return devices, recomputeAll(ctx, tx, devices)
}

// Pick is the word of a person on which device a node is.
type Pick struct {
	// Device is the device; nil with None says that the node is none of them, and nil without takes
	// back what was picked, for the node to be found by its name again.
	Device *int64
	None   bool
}

// PickNode keeps which device a node is and gives the devices that something changed for.
func (s *Store) PickNode(ctx context.Context, tx *sql.Tx, node int64, p Pick) ([]int64, error) {
	n, err := queryOne[nodeRow](ctx, tx, selectFrom[nodeRow]("cluster_nodes")+" WHERE id = ?", node)
	if err != nil {
		return nil, err
	}
	if err := mustExist(ctx, tx, "devices", p.Device, "device_id"); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM cluster_picks WHERE cluster_id = ? AND node = ?", n.ClusterID, n.Name); err != nil {
		return nil, err
	}
	if p.Device != nil || p.None {
		if _, err := tx.ExecContext(ctx, "INSERT INTO cluster_picks (cluster_id, node, device_id) VALUES (?, ?, ?)", n.ClusterID, n.Name, p.Device); err != nil {
			return nil, mapError(err)
		}
	}
	return s.RematchCluster(ctx, tx, n.ClusterID)
}

// NodeFilter selects nodes.
type NodeFilter struct {
	ID        int64
	ClusterID int64
	DeviceID  int64
	State     string
	// Unmatched keeps those no device was found for and nobody said are none.
	Unmatched bool
	Q         string
	Limit     int
	Offset    int
}

// nodeRank puts the worst state first.
const nodeRank = "CASE n.state WHEN 'down' THEN 0 WHEN 'firing' THEN 1 WHEN 'drained' THEN 2 WHEN 'unknown' THEN 3 ELSE 4 END"

// ListClusterNodes lists nodes, the worst first, with how many there are before the page is cut.
func (s *Store) ListClusterNodes(ctx context.Context, q querier, f NodeFilter) ([]model.ClusterNode, int64, error) {
	where, args := " WHERE 1 = 1", []any{}
	add := func(cond string, v ...any) { where, args = where+" AND "+cond, append(args, v...) }
	if f.ID != 0 {
		add("n.id = ?", f.ID)
	}
	if f.ClusterID != 0 {
		add("n.cluster_id = ?", f.ClusterID)
	}
	if f.DeviceID != 0 {
		add("n.device_id = ?", f.DeviceID)
	}
	if f.State != "" {
		add("n.state = ?", f.State)
	}
	if f.Unmatched {
		add("n.matched IN ('', 'many')")
	}
	for _, w := range strings.Fields(f.Q) {
		like := "%" + likeEscape(w) + "%"
		add(`(n.name LIKE ? ESCAPE '\' OR n.hostname LIKE ? ESCAPE '\' OR n.addresses LIKE ? ESCAPE '\' OR n.reason LIKE ? ESCAPE '\' OR n.says LIKE ? ESCAPE '\' OR ifnull(d.name, '') LIKE ? ESCAPE '\')`, like, like, like, like, like, like)
	}
	from := " FROM cluster_nodes n JOIN clusters c ON c.id = n.cluster_id LEFT JOIN devices d ON d.id = n.device_id LEFT JOIN racks r ON r.id = d.rack_id"
	var total int64
	if err := q.QueryRowContext(ctx, "SELECT count(*)"+from+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := `SELECT n.id, n.cluster_id, n.name, n.hostname, n.addresses, n.state, n.says, n.since, n.reason, n.set_by, n.about, n.device_id, n.matched,
		c.name, c.kind, ifnull(d.name, ''), ifnull(r.name, ''), c.answered_at, c.error <> '' OR c.enabled = 0` + from + where + " ORDER BY " + nodeRank + ", c.name, n.name"
	if f.Limit > 0 {
		query += " LIMIT " + itoa(f.Limit) + " OFFSET " + itoa(max(f.Offset, 0))
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	out := []model.ClusterNode{}
	for rows.Next() {
		var n model.ClusterNode
		if err := rows.Scan(&n.ID, &n.ClusterID, &n.Name, &n.Hostname, &n.Addresses, &n.State, &n.Says, &n.Since, &n.Reason, &n.SetBy, &n.About, &n.DeviceID, &n.Matched,
			&n.ClusterName, &n.ClusterKind, &n.DeviceName, &n.RackName, &n.AnsweredAt, &n.Stale); err != nil {
			rows.Close()
			return nil, 0, err
		}
		n.Stale = n.Stale || isStale(n.AnsweredAt)
		out = append(out, n)
	}
	return out, total, closeRows(rows)
}

// isStale tells whether a cluster's last answer is older than readings that succeed leave it.
func isStale(at *model.Millis) bool {
	return at == nil || *at < model.Now()-model.Millis(clusterStale.Milliseconds())
}

// GetClusterNode is one node.
func (s *Store) GetClusterNode(ctx context.Context, q querier, id int64) (*model.ClusterNode, error) {
	out, _, err := s.ListClusterNodes(ctx, q, NodeFilter{ID: id})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return &out[0], nil
}

// deviceNodes is what the clusters that are read say of the devices that a condition keeps, by device:
// the worst first.
func deviceNodes(ctx context.Context, q querier, cond string, args ...any) (map[int64][]model.DeviceNode, error) {
	rows, err := q.QueryContext(ctx, `SELECT n.device_id, c.id, c.name, c.kind, n.name, n.state, n.says, n.since, n.reason, n.set_by, n.about, c.answered_at, c.error <> ''
		FROM cluster_nodes n JOIN clusters c ON c.id = n.cluster_id WHERE c.enabled = 1 AND `+cond+" ORDER BY "+nodeRank+", c.name, n.name", args...)
	if err != nil {
		return nil, err
	}
	out := map[int64][]model.DeviceNode{}
	for rows.Next() {
		var id int64
		var n model.DeviceNode
		if err := rows.Scan(&id, &n.ClusterID, &n.Cluster, &n.Kind, &n.Node, &n.State, &n.Says, &n.Since, &n.Reason, &n.SetBy, &n.About, &n.AnsweredAt, &n.Stale); err != nil {
			rows.Close()
			return nil, err
		}
		n.Stale = n.Stale || isStale(n.AnsweredAt)
		out[id] = append(out[id], n)
	}
	return out, closeRows(rows)
}
