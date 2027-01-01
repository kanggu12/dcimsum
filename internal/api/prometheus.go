package api

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// metricsKept is how long one answer of /metrics is given again. Prometheus asks every 15
// seconds or less often; two of them asking together are answered by one reading of the devices.
const metricsKept = 5 * time.Second

// Counter is a collector that counts its runs since the start, by source and outcome.
type Counter interface {
	Counts() map[[2]string]int64
}

// Metrics is /metrics: how the devices are and what they last read, how full the racks are, and
// the server's own state, in the text format of Prometheus. It is not under /api as its path is one that every such
// server has, and it takes an API token and nothing else: the one who asks is a program, and a
// browser that is signed in has the pages.
func (s *Server) Metrics() http.Handler {
	return asDeclared(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "This is read with GET.", http.StatusMethodNotAllowed)
			return
		}
		text, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="dcimsum"`)
			http.Error(w, "This takes an API token: Authorization: Bearer dcs_... A token that can only read is enough.", http.StatusUnauthorized)
			return
		}
		p, err := s.tokenPrincipal(r.Context(), strings.TrimSpace(text))
		switch {
		case errors.As(err, new(*unreadError)):
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		case err != nil || !p.Can(viewer):
			w.Header().Set("WWW-Authenticate", `Bearer realm="dcimsum", error="invalid_token"`)
			http.Error(w, "The token is not one this server takes; it may have been revoked, have expired or be mistyped.", http.StatusUnauthorized)
			return
		}
		// Who reads each of several servers by itself gets what is of the installation from the one
		// that leads, and not from each once more.
		what, read := "all", s.metricsText
		if r.URL.Query().Has("each") && !s.leadsNow(r.Context()) {
			what, read = "own", s.ownText
		}
		if s.cfg.Peers != nil && !r.URL.Query().Has("each") && s.metricsOfLeader(w, r) {
			return
		}
		// What the token's owner sees, and no more.
		body, err := s.metrics.get(store.WithAccess(r.Context(), p.Access), what, metricsKept, read)
		if err != nil {
			// The scraper shows the status and nothing of the text; the reason is for the log.
			if r.Context().Err() == nil {
				s.log.Error("reading the devices for /metrics", "error", err)
			}
			http.Error(w, "The devices could not be read.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Write(body)
	}))
}

// exposition writes the text format of Prometheus.
type exposition struct{ b []byte }

// family starts a metric: what it is and of which type. Its samples follow.
func (e *exposition) family(name, kind, help string) {
	e.b = append(e.b, "# HELP "+name+" "+help+"\n# TYPE "+name+" "+kind+"\n"...)
}

// sample writes one value with its labels, given as name and value by turns.
func (e *exposition) sample(name string, value float64, labels ...string) {
	e.b = append(e.b, name...)
	for i := 0; i+1 < len(labels); i += 2 {
		if i == 0 {
			e.b = append(e.b, '{')
		} else {
			e.b = append(e.b, ',')
		}
		e.b = append(append(e.b, labels[i]...), `="`...)
		// The format escapes these three and takes everything else as it is.
		for j := 0; j < len(labels[i+1]); j++ {
			switch c := labels[i+1][j]; c {
			case '\\':
				e.b = append(e.b, `\\`...)
			case '"':
				e.b = append(e.b, `\"`...)
			case '\n':
				e.b = append(e.b, `\n`...)
			default:
				e.b = append(e.b, c)
			}
		}
		e.b = append(e.b, '"')
	}
	if len(labels) > 1 {
		e.b = append(e.b, '}')
	}
	e.b = append(e.b, ' ')
	// Whole numbers without an exponent, which are easier to read by eye and shorter.
	e.b = strconv.AppendFloat(e.b, value, 'f', -1, 64)
	e.b = append(e.b, '\n')
}

// healthValue is a device's state as a number that can be compared: more is worse, and below
// nought is not known.
var healthValue = map[string]float64{"unknown": -1, "ok": 0, "warning": 1, "critical": 2}

// metricsText reads everything and writes it out.
func (s *Server) metricsText(ctx context.Context) ([]byte, error) {
	devices, err := s.store.AllDeviceMetrics(ctx, s.store.Read())
	if err != nil {
		return nil, err
	}
	racks, err := s.store.AllRackMetrics(ctx, s.store.Read())
	if err != nil {
		return nil, err
	}
	plant, err := s.store.AllPlantMetrics(ctx, s.store.Read())
	if err != nil {
		return nil, err
	}
	own, err := s.store.GetServerMetrics(ctx, s.store.Read())
	if err != nil {
		return nil, err
	}
	clusters, err := s.store.ListClusters(ctx, s.store.Read())
	if err != nil {
		return nil, err
	}
	nodes, _, err := s.store.ListClusterNodes(ctx, s.store.Read(), store.NodeFilter{})
	if err != nil {
		return nil, err
	}
	systems, err := s.store.Systems(ctx, s.store.Read(), 0)
	if err != nil {
		return nil, err
	}
	bmcs, err := s.store.BMCs(ctx, s.store.Read(), 0)
	if err != nil {
		return nil, err
	}
	// About 600 bytes a device and 250 a rack, so that a large site does not grow the buffer a
	// dozen times.
	e := &exposition{b: make([]byte, 0, 4096+700*len(devices)+300*len(racks)+400*len(systems)+600*len(bmcs))}

	// Where a device is stands in one metric of its own: in the labels of every other, a device
	// moved to another rack would end all of its series and begin new ones. A query joins them:
	// dcimsum_device_power_watts * on (device) group_left (site, room, rack) dcimsum_device_info
	e.family("dcimsum_device_info", "gauge", "A device, with where it is. Always 1.")
	for i := range devices {
		d := &devices[i]
		labels := []string{"device", d.Name, "id", strconv.FormatInt(d.ID, 10), "kind", d.Kind, "status", d.Status, "site", d.Site, "room", d.Room, "rack", d.Rack}
		if d.Team != "" {
			labels = append(labels, "team", d.Team)
		}
		e.sample("dcimsum_device_info", 1, labels...)
	}
	e.family("dcimsum_device_health", "gauge", "How a device is: 0 healthy, 1 warning, 2 critical, -1 not known.")
	for i := range devices {
		e.sample("dcimsum_device_health", healthValue[devices[i].Health], "device", devices[i].Name)
	}
	e.family("dcimsum_device_issues", "gauge", "Open issues of a device, the acknowledged ones too.")
	for i := range devices {
		e.sample("dcimsum_device_issues", float64(devices[i].Issues), "device", devices[i].Name)
	}
	e.family("dcimsum_device_read_timestamp_seconds", "gauge", "When a device was last read, by way.")
	for i := range devices {
		d := &devices[i]
		if d.SSHSeenAt != nil {
			e.sample("dcimsum_device_read_timestamp_seconds", float64(*d.SSHSeenAt)/1000, "device", d.Name, "source", "ssh")
		}
		if d.BMCSeenAt != nil {
			e.sample("dcimsum_device_read_timestamp_seconds", float64(*d.BMCSeenAt)/1000, "device", d.Name, "source", "bmc")
		}
		if d.SNMPSeenAt != nil {
			e.sample("dcimsum_device_read_timestamp_seconds", float64(*d.SNMPSeenAt)/1000, "device", d.Name, "source", "snmp")
		}
	}
	for _, g := range []struct {
		name, help string
		// scale turns the stored percent into the ratio that Prometheus counts in.
		scale float64
		of    func(d *store.DeviceMetrics) *float64
	}{
		{"power_watts", "Power a device draws.", 1, func(d *store.DeviceMetrics) *float64 { return d.Watts }},
		{"inlet_temperature_celsius", "Temperature of the air a device takes in.", 1, func(d *store.DeviceMetrics) *float64 { return d.InletC }},
		{"cpu_usage_ratio", "Processor time in use, from 0 to 1.", 100, func(d *store.DeviceMetrics) *float64 { return d.CPUBusy }},
		{"load1", "Load average over one minute.", 1, func(d *store.DeviceMetrics) *float64 { return d.Load }},
		{"cpu_temperature_celsius", "Temperature of the processors.", 1, func(d *store.DeviceMetrics) *float64 { return d.CPUTemp }},
		{"memory_usage_ratio", "Memory in use, from 0 to 1.", 100, func(d *store.DeviceMetrics) *float64 { return d.Memory }},
		{"filesystem_usage_ratio", "Space in use on the fullest filesystem, from 0 to 1.", 100, func(d *store.DeviceMetrics) *float64 { return d.Disk }},
		{"gpu_usage_ratio", "Work of the GPUs on average, from 0 to 1.", 100, func(d *store.DeviceMetrics) *float64 { return d.GPUBusy }},
		{"gpu_memory_usage_ratio", "Memory of the GPUs in use on average, from 0 to 1.", 100, func(d *store.DeviceMetrics) *float64 { return d.GPUMemory }},
		{"gpu_temperature_celsius", "Temperature of the hottest GPU.", 1, func(d *store.DeviceMetrics) *float64 { return d.GPUTemp }},
	} {
		name := "dcimsum_device_" + g.name
		e.family(name, "gauge", g.help)
		for i := range devices {
			if v := g.of(&devices[i]); v != nil {
				e.sample(name, *v/g.scale, "device", devices[i].Name)
			}
		}
	}

	watched(e, systems, bmcs)

	// What a PDU, a UPS and a cooling unit say, each under the name of what it is.
	for _, g := range []struct {
		name, help, key string
		scale           float64
	}{
		{"pdu_power_watts", "Power a PDU measures, all its outlets together.", "pdu.power_watts", 1},
		{"pdu_current_amperes", "Current of the phase of a PDU that carries the most.", "pdu.current_amps", 1},
		{"ups_battery_charge_ratio", "How full the battery of a UPS is, from 0 to 1.", "ups.charge_pct", 100},
		{"ups_battery_runtime_seconds", "How long the battery of a UPS lasts at its present load.", "ups.runtime_seconds", 1},
		{"ups_on_battery", "Whether a UPS runs on its battery: 1 or 0.", "ups.on_battery", 1},
		{"ups_load_ratio", "Load of a UPS as a share of what it can give, of its line that carries the most.", "ups.load_pct", 100},
		{"ups_output_watts", "Power a UPS gives.", "ups.output_watts", 1},
		{"ups_input_watts", "Power a UPS takes, with its own losses.", "ups.input_watts", 1},
		{"cooling_supply_temperature_celsius", "Temperature of the air a cooling unit gives.", "cooling.supply_c", 1},
		{"cooling_return_temperature_celsius", "Temperature of the air a cooling unit takes back.", "cooling.return_c", 1},
		{"cooling_inlet_temperature_celsius", "Temperature of the air in front of the racks beside a cooling unit.", "cooling.inlet_c", 1},
		{"cooling_fan_ratio", "Speed of the fans of a cooling unit, from 0 to 1.", "cooling.fan_pct", 100},
		{"cooling_heat_watts", "Heat a cooling unit takes away.", "cooling.output_watts", 1},
		{"ups_battery_replace", "Whether a UPS says that its battery is to be replaced: 1 or 0.", "ups.battery_replace", 1},
		{"ups_temperature_celsius", "Temperature inside a UPS.", "ups.temperature_c", 1},
		{"cooling_humidity_ratio", "Relative humidity of the air a cooling unit takes back, from 0 to 1.", "cooling.humidity_pct", 100},
		{"cooling_leak", "Whether a cooling unit has water under it: 1 or 0.", "cooling.leak", 1},
	} {
		e.family("dcimsum_"+g.name, "gauge", g.help)
		for i := range plant {
			if v, ok := plant[i].Values[g.key]; ok {
				e.sample("dcimsum_"+g.name, v/g.scale, "device", plant[i].Name)
			}
		}
	}
	e.family("dcimsum_pdu_rated_watts", "gauge", "Power a PDU can give, for those whose volts and amperes are recorded.")
	for i := range plant {
		if p := &plant[i]; p.Kind == "pdu" && p.RatedW != nil {
			e.sample("dcimsum_pdu_rated_watts", *p.RatedW, "device", p.Name)
		}
	}

	// The phases and breakers of a PDU, and the sensors of the room, each by its name on its device.
	for _, g := range []struct {
		name, help string
		scale      float64
		of         func(l *store.PlantLoad) *float64
	}{
		{"pdu_part_current_amperes", "Current of a phase or a breaker of a PDU.", 1, func(l *store.PlantLoad) *float64 { return l.Amps }},
		{"pdu_part_rated_amperes", "Current that a phase or a breaker of a PDU may carry.", 1, func(l *store.PlantLoad) *float64 { return l.Rated }},
		{"pdu_part_load_ratio", "Load of a part of a PDU as a share of what it may carry.", 100, func(l *store.PlantLoad) *float64 { return l.Percent }},
	} {
		e.family("dcimsum_"+g.name, "gauge", g.help)
		for i := range plant {
			for j := range plant[i].Loads {
				if l := &plant[i].Loads[j]; g.of(l) != nil {
					e.sample("dcimsum_"+g.name, *g.of(l)/g.scale, "device", plant[i].Name, "part", l.Name, "kind", l.Kind)
				}
			}
		}
	}
	for _, g := range []struct {
		name, help, kind string
		scale            float64
	}{
		{"sensor_temperature_celsius", "Temperature at a sensor of the room.", "temperature", 1},
		{"sensor_humidity_ratio", "Relative humidity at a sensor of the room, from 0 to 1.", "humidity", 100},
	} {
		e.family("dcimsum_"+g.name, "gauge", g.help)
		for i := range plant {
			for _, r := range plant[i].Room {
				if r.Kind == g.kind && r.Value != nil {
					e.sample("dcimsum_"+g.name, *r.Value/g.scale, "device", plant[i].Name, "sensor", r.Name)
				}
			}
		}
	}
	e.family("dcimsum_sensor_found", "gauge", "Whether a sensor of the room has found what it is there to find: water, smoke, an open door, motion. 1 or 0.")
	for i := range plant {
		for _, r := range plant[i].Room {
			if r.State == "" {
				continue
			}
			found := 1.0
			switch r.State {
			case "dry", "clear", "closed", "quiet", "normal":
				found = 0
			}
			e.sample("dcimsum_sensor_found", found, "device", plant[i].Name, "sensor", r.Name, "kind", r.Kind)
		}
	}

	// A room is named once in its site and a rack once in its room, so a rack is all three.
	e.family("dcimsum_rack_power_watts", "gauge", "Power a rack draws: what its PDUs measure when all of them do, or else its devices added up.")
	for i := range racks {
		if r := &racks[i]; r.Watts != nil {
			e.sample("dcimsum_rack_power_watts", *r.Watts, "site", r.Site, "room", r.Room, "rack", r.Rack)
		}
	}
	e.family("dcimsum_rack_power_limit_watts", "gauge", "Power a rack may draw, for the racks that have a limit.")
	for i := range racks {
		if r := &racks[i]; r.LimitW != nil {
			e.sample("dcimsum_rack_power_limit_watts", float64(*r.LimitW), "site", r.Site, "room", r.Room, "rack", r.Rack)
		}
	}
	e.family("dcimsum_rack_units", "gauge", "Height of a rack in units.")
	for i := range racks {
		r := &racks[i]
		e.sample("dcimsum_rack_units", float64(r.Units), "site", r.Site, "room", r.Room, "rack", r.Rack)
	}
	e.family("dcimsum_rack_units_used", "gauge", "Units of a rack that have a device in them, on either face.")
	for i := range racks {
		r := &racks[i]
		e.sample("dcimsum_rack_units_used", float64(r.Used), "site", r.Site, "room", r.Room, "rack", r.Rack)
	}

	e.family("dcimsum_rack_units_reserved", "gauge", "Units of a rack that are reserved and have no device in them yet.")
	for i := range racks {
		r := &racks[i]
		e.sample("dcimsum_rack_units_reserved", float64(r.Reserved), "site", r.Site, "room", r.Room, "rack", r.Rack)
	}

	e.family("dcimsum_rack_weight_limit_kilograms", "gauge", "Weight a rack may hold, for the racks that have a limit.")
	for i := range racks {
		if r := &racks[i]; r.MaxKG != nil {
			e.sample("dcimsum_rack_weight_limit_kilograms", *r.MaxKG, "site", r.Site, "room", r.Room, "rack", r.Rack)
		}
	}
	// No line for a rack of which no weight is known: nought would say that its devices weigh nothing.
	e.family("dcimsum_rack_weight_kilograms", "gauge", "Weight of the devices in a rack, of those whose weight is recorded.")
	for i := range racks {
		if r := &racks[i]; r.KG != nil {
			e.sample("dcimsum_rack_weight_kilograms", *r.KG, "site", r.Site, "room", r.Room, "rack", r.Rack)
		}
	}
	e.family("dcimsum_rack_devices_without_weight", "gauge", "Devices in a rack whose weight is not recorded.")
	for i := range racks {
		r := &racks[i]
		e.sample("dcimsum_rack_devices_without_weight", float64(r.Without), "site", r.Site, "room", r.Room, "rack", r.Rack)
	}
	// Only what is read: one that is turned off says nothing.
	clusters = slices.DeleteFunc(clusters, func(c model.Cluster) bool { return !c.Enabled })
	e.family("dcimsum_cluster_up", "gauge", "Whether a cluster answered the last time it was read: 1 or 0.")
	for i := range clusters {
		up := 0.0
		if c := &clusters[i]; c.Error == "" && c.AnsweredAt != nil {
			up = 1
		}
		e.sample("dcimsum_cluster_up", up, "cluster", clusters[i].Name, "kind", clusters[i].Kind)
	}
	e.family("dcimsum_cluster_nodes", "gauge", "Nodes of a cluster by state, as of the last time it answered.")
	for i := range clusters {
		n := clusters[i].Nodes
		for _, v := range []struct {
			state string
			n     int64
		}{{model.NodeReady, n.Ready}, {model.NodeDrained, n.Drained}, {model.NodeDown, n.Down}, {model.NodeUnknown, n.Unknown}, {model.NodeFiring, n.Firing}} {
			e.sample("dcimsum_cluster_nodes", float64(v.n), "cluster", clusters[i].Name, "state", v.state)
		}
	}
	e.family("dcimsum_device_node", "gauge", "What a cluster says of a device, in the label state. Always 1.")
	for i := range nodes {
		// An old word of a cluster that is silent now would go on as if it still said so.
		if n := &nodes[i]; n.DeviceID != nil && !n.Stale {
			e.sample("dcimsum_device_node", 1, "device", n.DeviceName, "cluster", n.ClusterName, "node", n.Name, "state", n.State)
		}
	}

	e.family("dcimsum_issues", "gauge", "Open issues by kind and level.")
	for _, k := range slices.SortedFunc(maps.Keys(own.Issues), pairs) {
		e.sample("dcimsum_issues", float64(own.Issues[k]), "code", k[0], "level", k[1])
	}
	if err := s.reliabilityMetrics(ctx, e); err != nil {
		return nil, err
	}
	if store.AccessOf(ctx).Narrow() {
		// The state of the servers and of the database is for those who run them.
		return e.b, nil
	}
	e.family("dcimsum_jobs", "gauge", "Jobs that are not done, by state.")
	e.sample("dcimsum_jobs", float64(own.JobsQueued), "state", "queued")
	e.sample("dcimsum_jobs", float64(own.JobsRunning), "state", "running")
	e.family("dcimsum_alerts_waiting", "gauge", "Alerts that are still to be sent.")
	e.sample("dcimsum_alerts_waiting", float64(own.AlertsWaiting))
	data, err := s.store.Storage(ctx)
	if err != nil {
		return nil, err
	}
	e.family("dcimsum_database_size_bytes", "gauge", "Size of the database, with what is free inside its file.")
	e.sample("dcimsum_database_size_bytes", float64(data.Bytes))
	e.family("dcimsum_database_bytes", "gauge", "What each kind of data takes, as looked at once a day.")
	for _, k := range data.Kinds {
		e.sample("dcimsum_database_bytes", float64(k.Bytes), "kind", k.Kind)
	}
	return s.serverMetrics(ctx, e)
}

// reliabilityKept is how long the gauges of the last thirty days stand: they move by a day's worth in a day.
const reliabilityKept = 5 * time.Minute

// reliabilityMetrics adds how dependable the devices were in the last thirty days, of everything, each site, each room and
// each team. What there is no number for, as a time to repair where nothing was repaired, has no sample.
func (s *Server) reliabilityMetrics(ctx context.Context, e *exposition) error {
	r, err := s.dependable.get(ctx, "gauges", reliabilityKept, func(ctx context.Context) (*model.Reliability, error) {
		return s.reliability(ctx, &ReliabilityInput{Days: 30}, false)
	})
	if err != nil {
		return err
	}
	if r.Since == nil {
		return nil
	}
	type line struct {
		labels []string
		n      *model.ReliabilityNumbers
	}
	lines := []line{{[]string{"of", "all"}, &r.All}}
	for i := range r.Places {
		p := &r.Places[i]
		of := line{[]string{"of", p.Kind, p.Kind, p.Name}, &p.ReliabilityNumbers}
		if p.Kind == "room" {
			of.labels = []string{"of", "room", "site", p.SiteName, "room", p.Name}
		}
		lines = append(lines, of)
	}
	seconds := func(l *model.Lasted) (float64, bool) {
		if l == nil {
			return 0, false
		}
		return float64(l.MeanS), true
	}
	for _, m := range []struct {
		name, help string
		of         func(n *model.ReliabilityNumbers) (float64, bool)
	}{
		{"dcimsum_availability_ratio", "For how much of the last 30 days the devices of a place were there, 0 to 1.", func(n *model.ReliabilityNumbers) (float64, bool) {
			if n.Availability == nil {
				return 0, false
			}
			return *n.Availability / 100, true
		}},
		{"dcimsum_availability_target_ratio", "For how much of the time they are to be there.", func(n *model.ReliabilityNumbers) (float64, bool) { return n.Target / 100, true }},
		{"dcimsum_allowed_downtime_used_ratio", "How much of the downtime that the target allows was used in the last 30 days: 1 is all of it.", func(n *model.ReliabilityNumbers) (float64, bool) {
			return n.DownEachS / n.AllowedEachS, n.AllowedEachS > 0
		}},
		{"dcimsum_mttr_seconds", "How long a critical issue of the last 30 days took until it was over, on average.", func(n *model.ReliabilityNumbers) (float64, bool) { return seconds(n.Repair) }},
		{"dcimsum_mtta_seconds", "How long it took until somebody acknowledged one, on average.", func(n *model.ReliabilityNumbers) (float64, bool) { return seconds(n.Ack) }},
		{"dcimsum_mtbf_seconds", "How long a device ran between two of them, on average.", func(n *model.ReliabilityNumbers) (float64, bool) {
			if n.BetweenS == nil {
				return 0, false
			}
			return float64(*n.BetweenS), true
		}},
	} {
		begun := false
		for _, l := range lines {
			v, ok := m.of(l.n)
			if !ok {
				continue
			}
			if !begun {
				begun = true
				e.family(m.name, "gauge", m.help)
			}
			// Without the last digits of a division, which say nothing.
			e.sample(m.name, math.Round(v*1e8)/1e8, l.labels...)
		}
	}
	return nil
}

// metricsOfLeader answers with what the server that leads says, and says whether it did. Who reads the
// one address of several servers is given the counts of one of them, whichever is asked: of others by
// turns, a counter would go up and down.
func (s *Server) metricsOfLeader(w http.ResponseWriter, r *http.Request) bool {
	if s.cfg.Peers.Passed(r) {
		return false
	}
	all, err := s.cfg.Peers.Servers(r.Context())
	if err != nil {
		return false
	}
	for _, v := range all {
		if v.Leads && !v.Self {
			return s.cfg.Peers.Pass(w, r, "", v, "")
		}
	}
	return false
}

// leadsNow is whether this server leads, as the only one does.
func (s *Server) leadsNow(ctx context.Context) bool {
	if s.cfg.Peers == nil {
		return true
	}
	all, err := s.cfg.Peers.Servers(ctx)
	return err == nil && slices.ContainsFunc(all, func(v model.Server) bool { return v.Self && v.Leads })
}

// ownText is what there is to say of this server alone.
func (s *Server) ownText(ctx context.Context) ([]byte, error) {
	if store.AccessOf(ctx).Narrow() {
		return nil, nil
	}
	return s.serverMetrics(ctx, &exposition{})
}

// serverMetrics adds the state of the server itself.
func (s *Server) serverMetrics(ctx context.Context, e *exposition) ([]byte, error) {
	if c, ok := s.collect.(Counter); ok {
		counts := c.Counts()
		e.family("dcimsum_collections_total", "counter", "Reads of devices since the server started, by way and outcome.")
		for _, k := range slices.SortedFunc(maps.Keys(counts), pairs) {
			// The source is the way, named as in the time of the last read; a BMC is read in one of two
			// protocols, which have a label of their own.
			source := k[0]
			if source == "redfish" || source == "ipmi" {
				source = "bmc"
			}
			e.sample("dcimsum_collections_total", float64(counts[k]), "source", source, "protocol", k[0], "outcome", k[1])
		}
	}
	if s.alerts != nil {
		sent, failed := s.alerts.Counts()
		e.family("dcimsum_alerts_total", "counter", "Alerts since the server started, by how they ended.")
		e.sample("dcimsum_alerts_total", float64(sent), "outcome", "sent")
		e.sample("dcimsum_alerts_total", float64(failed), "outcome", "failed")
	}
	if s.cfg.Peers != nil {
		// Of each server by itself: whoever reads all of them sees which one leads.
		all, err := s.cfg.Peers.Servers(ctx)
		if err != nil {
			return nil, err
		}
		alive, leads := 0, 0
		for _, v := range all {
			if v.Alive {
				alive++
			}
			if v.Self && v.Leads {
				leads = 1
			}
		}
		e.family("dcimsum_servers", "gauge", "Servers at work on the database.")
		e.sample("dcimsum_servers", float64(alive))
		e.family("dcimsum_leader", "gauge", "Whether this server is the one that collects, sends alerts and makes backups.")
		e.sample("dcimsum_leader", float64(leads))
	}
	if s.backups != nil {
		if all, free, err := store.Disk(s.backups.Data()); err == nil {
			e.family("dcimsum_data_disk_size_bytes", "gauge", "Size of the disk with the data folder of this server.")
			e.sample("dcimsum_data_disk_size_bytes", float64(all))
			e.family("dcimsum_data_disk_free_bytes", "gauge", "What is free on it.")
			e.sample("dcimsum_data_disk_free_bytes", float64(free))
		}
	}
	e.family("dcimsum_build_info", "gauge", "The version of dcimsum. Always 1.")
	e.sample("dcimsum_build_info", 1, "version", s.cfg.Version)
	e.family("dcimsum_database_info", "gauge", "The database the data is in, and the version of its server. Always 1.")
	e.sample("dcimsum_database_info", 1, "kind", string(s.store.Kind()), "version", s.store.ServerVersion())
	e.family("process_start_time_seconds", "gauge", "When the server started.")
	e.sample("process_start_time_seconds", float64(s.started.UnixMilli())/1000)
	return e.b, nil
}

// pairs orders labels, so that two answers about the same things have the same lines.
func pairs(a, b [2]string) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) }

// watched is what only the operating system of a machine and what only its BMC says, of those that answer.
func watched(e *exposition, systems []store.SystemRow, bmcs []store.BMCRow) {
	systems = slices.DeleteFunc(systems, func(r store.SystemRow) bool { return !r.Answers })
	bmcs = slices.DeleteFunc(bmcs, func(r store.BMCRow) bool { return !r.Answers })
	e.family("dcimsum_device_waiting_ratio", "gauge", "Share of the time in which something on a device waited for a processor, for memory or for a disk, from 0 to 1.")
	for i := range systems {
		r := &systems[i]
		for _, w := range []struct {
			what string
			v    *float64
		}{{"cpu", r.StallCPU}, {"memory", r.StallMemory}, {"io", r.StallIO}} {
			if w.v != nil {
				e.sample("dcimsum_device_waiting_ratio", *w.v/100, "device", r.Name, "resource", w.what)
			}
		}
	}
	e.family("dcimsum_device_network_bytes_per_second", "gauge", "What all ports of a device carry together, by direction.")
	for i := range systems {
		r := &systems[i]
		if r.Rx != nil {
			e.sample("dcimsum_device_network_bytes_per_second", *r.Rx, "device", r.Name, "direction", "receive")
		}
		if r.Tx != nil {
			e.sample("dcimsum_device_network_bytes_per_second", *r.Tx, "device", r.Name, "direction", "transmit")
		}
	}
	e.family("dcimsum_device_boot_timestamp_seconds", "gauge", "When the operating system of a device started.")
	for i := range systems {
		if r := &systems[i]; r.BootedAt != nil {
			e.sample("dcimsum_device_boot_timestamp_seconds", float64(*r.BootedAt)/1000, "device", r.Name)
		}
	}
	e.family("dcimsum_device_powered_on", "gauge", "Whether a device is on, as its BMC says: 1 or 0.")
	for i := range bmcs {
		if r := &bmcs[i]; r.Power != "" {
			on := 0.0
			if r.Power == "on" {
				on = 1
			}
			e.sample("dcimsum_device_powered_on", on, "device", r.Name)
		}
	}
	e.family("dcimsum_device_temperature_margin_celsius", "gauge", "Degrees that the sensor of a device nearest to the limit of its maker has left to it.")
	for i := range bmcs {
		if r := &bmcs[i]; r.MarginC != nil {
			e.sample("dcimsum_device_temperature_margin_celsius", *r.MarginC, "device", r.Name)
		}
	}
	for _, g := range []struct {
		name, help string
		all, ok    func(r *store.BMCRow) int64
	}{
		{"power_supplies", "Power supplies of a device, by whether they work.", func(r *store.BMCRow) int64 { return r.PSUs }, func(r *store.BMCRow) int64 { return r.PSUsOK }},
		{"fans", "Fans of a device, by whether they turn as they should.", func(r *store.BMCRow) int64 { return r.Fans }, func(r *store.BMCRow) int64 { return r.FansOK }},
	} {
		name := "dcimsum_device_" + g.name
		e.family(name, "gauge", g.help)
		for i := range bmcs {
			if r := &bmcs[i]; g.all(r) > 0 {
				e.sample(name, float64(g.ok(r)), "device", r.Name, "state", "ok")
				e.sample(name, float64(g.all(r)-g.ok(r)), "device", r.Name, "state", "failed")
			}
		}
	}
	e.family("dcimsum_device_bmc_info", "gauge", "The BMC of a device, with the versions of its firmware and of the BIOS. Always 1.")
	for i := range bmcs {
		if r := &bmcs[i]; r.Firmware != "" || r.BIOS != "" {
			e.sample("dcimsum_device_bmc_info", 1, "device", r.Name, "model", r.Model, "firmware", r.Firmware, "bios", r.BIOS)
		}
	}
}
