package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/catalog"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Device models. What is known of one comes from three places, in this order: what was entered here for
// the model (device_models), what its devices here are recorded with, and the library in the binary
// (internal/catalog). Of its height and depth the library goes before the devices: a height is a fact of
// the model, and one unit is what a device has whose height nobody looked at.

// ModelBook is what is known of every model as of one moment: a sheet of a thousand devices asks once.
type ModelBook struct {
	rows []model.DeviceModel
	// at leads from a maker and a name as they are on record to the row, and same from their one spelling
	// (catalog.Key), for a machine that calls its maker "Dell Inc." where the record has "Dell".
	at, same map[string]int
	// Beside each row its ports and what its devices are held against.
	ports    []model.ModelPortList
	measures []modelMeasure
}

// modelMeasure is what the devices of a model are held against: what was entered here or what the library has,
// and not what most of them have, which is what is looked over.
type modelMeasure struct {
	kg             *float64
	height, inlets *int64
}

// ModelFacts is what is known of the model of this maker and name, for a new device of it or to find a
// place for one: its height, its weight, what it draws, its ports. It is never ErrNotFound: what nobody
// knows is nil.
func (s *Store) ModelFacts(ctx context.Context, q querier, maker, name string) (*model.ModelFacts, error) {
	b, err := s.ModelBook(ctx, q)
	if err != nil {
		return nil, err
	}
	return b.Facts(maker, name), nil
}

// ModelBook reads what is known of all models.
func (s *Store) ModelBook(ctx context.Context, q querier) (*ModelBook, error) {
	return s.modelBook(ctx, q, false)
}

// DeviceModels lists the models devices are recorded with, the most used first, and those entered here
// that no device is of. A model written in two cases (PowerEdge, POWEREDGE) is one, in the way most devices
// have it. seen adds the models of devices with none on record, as the machines call themselves.
func (s *Store) DeviceModels(ctx context.Context, q querier, seen bool) ([]model.DeviceModel, error) {
	b, err := s.modelBook(ctx, q, seen)
	if err != nil {
		return nil, err
	}
	return b.rows, nil
}

// stood is how a device is recorded to stand.
type stood struct {
	kind   string
	height int64
	deep   bool
	bays   int64
}

// tally counts how many devices have each value.
type tally[K comparable] map[K]int64

// most is the value that the most have, and of several the least by order. ok is false for none.
func (t tally[K]) most(order func(a, b K) int) (v K, ok bool) {
	for k, n := range t {
		if !ok || n > t[v] || n == t[v] && order(k, v) < 0 {
			v, ok = k, true
		}
	}
	return v, ok
}

// modelCount is what the devices of one model have on record.
type modelCount struct {
	names                          tally[[2]string]
	mounts                         tally[stood]
	weights                        tally[float64]
	inlets, outlets, pairs         tally[int64]
	devices, unweighed, unrecorded int64
	noInlets                       int64
}

func newModelCount() *modelCount {
	return &modelCount{names: tally[[2]string]{}, mounts: tally[stood]{}, weights: tally[float64]{}, inlets: tally[int64]{}, outlets: tally[int64]{}, pairs: tally[int64]{}}
}

func (s *Store) modelBook(ctx context.Context, q querier, seen bool) (*ModelBook, error) {
	counts, order, err := countModels(ctx, q)
	if err != nil {
		return nil, err
	}
	if seen {
		if order, err = countSaid(ctx, q, counts, order); err != nil {
			return nil, err
		}
	}
	kept, err := queryAll[model.StoredModel](ctx, q, selectFrom[model.StoredModel]("device_models")+" ORDER BY model, manufacturer, id")
	if err != nil {
		return nil, err
	}
	// The models entered here that no device is of come at the end, so that they can be seen and changed.
	own, ownSame := map[string]*model.StoredModel{}, map[string]*model.StoredModel{}
	for i := range kept {
		k := &kept[i]
		key := modelKey(k.Manufacturer, k.Model)
		own[key] = k
		if same := catalog.Key(k.Manufacturer, k.Model); ownSame[same] == nil {
			ownSame[same] = k
		}
		if counts[key] == nil {
			counts[key] = newModelCount()
			counts[key].names[[2]string{k.Manufacturer, k.Model}]++
			order = append(order, key)
		}
	}
	watts, err := seenWatts(ctx, q)
	if err != nil {
		return nil, err
	}
	b := &ModelBook{at: map[string]int{}, same: map[string]int{}}
	for _, key := range order[:min(len(order), maxModels)] {
		c := counts[key]
		name, _ := c.names.most(func(a, b [2]string) int { return cmp.Or(cmp.Compare(a[1], b[1]), cmp.Compare(a[0], b[0])) })
		m := model.DeviceModel{Manufacturer: name[0], Model: name[1], HeightU: 1, Bays: 1, Devices: c.devices}
		m.From = map[string]string{}
		same := catalog.Key(name[0], name[1])
		// What was entered for the same model as another spelling of its maker has it holds for this one too.
		mine := own[key]
		if mine != nil {
			m.ModelRecord = model.ModelRecord{ID: mine.ID, Version: mine.Version, EndOfSale: mine.EndOfSale, EndOfSupport: mine.EndOfSupport}
			m.Own = mine.ModelSpec
		} else if mine = ownSame[same]; mine == nil {
			mine = &model.StoredModel{}
		}
		var lib *catalog.Entry
		if mine.LibraryModel != "" {
			lib = catalog.Get(mine.LibraryManufacturer, mine.LibraryModel)
		}
		if lib == nil {
			var likely []*catalog.Entry
			lib, likely = catalog.Find(name[0], name[1])
			for _, e := range likely {
				m.Likely = append(m.Likely, *libraryModel(e, false))
			}
		}
		if lib != nil {
			m.Library = libraryModel(lib, false)
		}
		b.measures = append(b.measures, know(&m, &mine.ModelSpec, c))
		if w, ok := watts[key]; ok {
			m.SeenWatts = &w
		}
		b.at[key] = len(b.rows)
		if _, ok := b.same[same]; !ok {
			b.same[same] = len(b.rows)
		}
		b.rows, b.ports = append(b.rows, m), append(b.ports, mine.Ports)
	}
	return b, nil
}

// countModels counts what the devices of each model have on record, by modelKey, and gives the models in
// the order of how many devices are of them, and then of their names.
func countModels(ctx context.Context, q querier) (map[string]*modelCount, []string, error) {
	rows, err := q.QueryContext(ctx, `SELECT recorded_manufacturer, recorded_model, kind, height_u, full_depth, bays, weight_kg, power_inlets, pdu_outlets, panel_ports, count(*)
		FROM devices WHERE recorded_model <> '' GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9, 10`)
	if err != nil {
		return nil, nil, err
	}
	counts := map[string]*modelCount{}
	var order []string
	for rows.Next() {
		var maker, name string
		var m stood
		var kg sql.NullFloat64
		var inlets, outlets, pairs sql.NullInt64
		var n int64
		if err := rows.Scan(&maker, &name, &m.kind, &m.height, &m.deep, &m.bays, &kg, &inlets, &outlets, &pairs, &n); err != nil {
			rows.Close()
			return nil, nil, err
		}
		key := modelKey(maker, name)
		c := counts[key]
		if c == nil {
			c = newModelCount()
			counts[key], order = c, append(order, key)
		}
		c.devices += n
		c.names[[2]string{maker, name}] += n
		c.mounts[m] += n
		if kg.Valid {
			c.weights[kg.Float64] += n
		} else {
			c.unweighed += n
		}
		for _, v := range []struct {
			n  sql.NullInt64
			to tally[int64]
		}{{inlets, c.inlets}, {outlets, c.outlets}, {pairs, c.pairs}} {
			if v.n.Valid {
				v.to[v.n.Int64] += n
			}
		}
		if !inlets.Valid && hasInlets(m.kind) {
			c.noInlets += n
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, nil, err
	}
	slices.SortFunc(order, func(a, b string) int {
		// The keys are the maker and the name in small letters.
		am, an, _ := strings.Cut(a, "\x00")
		bm, bn, _ := strings.Cut(b, "\x00")
		return cmp.Or(cmp.Compare(counts[b].devices, counts[a].devices), cmp.Compare(an, bn), cmp.Compare(am, bm))
	})
	return counts, order, nil
}

// saysOf is what a device with no model on record calls itself.
type saysOf struct {
	id          int64
	maker, name string
}

// saidModels are the devices with no model on record that say what they are.
func saidModels(ctx context.Context, q querier) ([]saysOf, error) {
	// The keys are written out, for the index that has these facts by device.
	rows, err := q.QueryContext(ctx, `SELECT f.device_id, f.key, f.value FROM devices d JOIN facts f ON f.device_id = d.id AND f.key IN (`+glanceKeys+`)
		WHERE d.recorded_model = '' AND f.key IN ('system.manufacturer', 'system.product', 'bmc.system.manufacturer', 'bmc.system.model') ORDER BY f.device_id`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	facts := map[int64]map[string]json.RawMessage{}
	for rows.Next() {
		var id int64
		var key, value string
		if err := rows.Scan(&id, &key, &value); err != nil {
			rows.Close()
			return nil, err
		}
		if facts[id] == nil {
			facts[id], ids = map[string]json.RawMessage{}, append(ids, id)
		}
		facts[id][key] = json.RawMessage(value)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	var out []saysOf
	for _, id := range ids {
		f := facts[id]
		// As a device's glance has them: the system's own word before its BMC's.
		v := saysOf{id, strings.TrimSpace(firstOf(factString(f, "system.manufacturer"), factString(f, "bmc.system.manufacturer"))),
			strings.TrimSpace(firstOf(factString(f, "system.product"), factString(f, "bmc.system.model")))}
		if catalog.Says(v.name) {
			if !catalog.Says(v.maker) {
				v.maker = ""
			}
			out = append(out, v)
		}
	}
	return out, nil
}

// countSaid counts the devices with no model on record into the model they say they are of.
func countSaid(ctx context.Context, q querier, counts map[string]*modelCount, order []string) ([]string, error) {
	list, err := saidModels(ctx, q)
	if err != nil {
		return nil, err
	}
	same := map[string]string{}
	for i := len(order) - 1; i >= 0; i-- {
		name, _ := counts[order[i]].names.most(func(a, b [2]string) int { return cmp.Compare(a[1], b[1]) })
		same[catalog.Key(name[0], name[1])] = order[i]
	}
	for _, v := range list {
		key := modelKey(v.maker, v.name)
		if counts[key] == nil {
			as := catalog.Key(v.maker, v.name)
			if k, ok := same[as]; ok {
				key = k
			} else {
				counts[key], order, same[as] = newModelCount(), append(order, key), key
			}
		}
		c := counts[key]
		c.unrecorded++
		if c.devices == 0 {
			c.names[[2]string{v.maker, v.name}]++
		}
	}
	return order, nil
}

// seenWatts is the most power that any device of each model drew in the last 30 days, by modelKey.
func seenWatts(ctx context.Context, q querier) (map[string]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT d.recorded_manufacturer, d.recorded_model, max(p.watts) FROM device_peaks p JOIN devices d ON d.id = p.device_id
		WHERE d.recorded_model <> '' GROUP BY 1, 2`)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for rows.Next() {
		var maker, name string
		var w float64
		if err := rows.Scan(&maker, &name, &w); err != nil {
			rows.Close()
			return nil, err
		}
		key := modelKey(maker, name)
		out[key] = max(out[key], int64(math.Ceil(w)))
	}
	return out, closeRows(rows)
}

// know fills in what is known of a model: own is what was entered here for it, and c what its devices have.
// It gives what those are held against.
func know(m *model.DeviceModel, own *model.ModelSpec, c *modelCount) modelMeasure {
	lib := m.Library
	from := func(field, where string) { m.From[field] = where }
	how, mounted := c.mounts.most(func(a, b stood) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.height, b.height), compareBool(a.deep, b.deep), cmp.Compare(a.bays, b.bays))
	})
	switch {
	case own.Kind != "":
		m.Kind = own.Kind
		from("kind", model.FromOwn)
	case mounted:
		m.Kind = how.kind
		from("kind", model.FromDevices)
	case lib != nil:
		m.Kind = lib.Kind
		from("kind", model.FromLibrary)
	}
	if mounted {
		m.Bays = how.bays
	}
	// Devices that share their units have those of their chassis, whatever the library has them as.
	shared := mounted && how.bays > 1
	switch {
	case own.HeightU != nil:
		m.HeightU = *own.HeightU
		from("height_u", model.FromOwn)
	case lib != nil && lib.HeightU != nil && !shared:
		m.HeightU = *lib.HeightU
		from("height_u", model.FromLibrary)
	case mounted:
		m.HeightU = how.height
		from("height_u", model.FromDevices)
	}
	switch {
	case own.FullDepth != nil:
		m.FullDepth = *own.FullDepth
		from("full_depth", model.FromOwn)
	case lib != nil && !shared:
		m.FullDepth = lib.FullDepth
		from("full_depth", model.FromLibrary)
	case mounted:
		m.FullDepth = how.deep
		from("full_depth", model.FromDevices)
	default:
		m.FullDepth = true
	}
	if kg, ok := c.weights.most(cmp.Compare[float64]); own.WeightKG != nil {
		m.WeightKG = own.WeightKG
		from("weight_kg", model.FromOwn)
	} else if ok {
		m.WeightKG = &kg
		from("weight_kg", model.FromDevices)
	} else if lib != nil && lib.WeightKG != nil {
		m.WeightKG = lib.WeightKG
		from("weight_kg", model.FromLibrary)
	}
	// number is one of the counts: as entered, as the devices have it, or as the library does.
	number := func(field string, to **int64, own *int64, here tally[int64], theirs *int64) {
		n, ok := here.most(cmp.Compare[int64])
		switch {
		case own != nil:
			*to = own
			from(field, model.FromOwn)
		case ok:
			*to = &n
			from(field, model.FromDevices)
		case theirs != nil:
			*to = theirs
			from(field, model.FromLibrary)
		}
	}
	if lib == nil {
		lib = &model.LibraryModel{}
	}
	number("max_watts", &m.MaxWatts, own.MaxWatts, nil, lib.MaxWatts)
	number("power_inlets", &m.PowerInlets, cmp.Or(own.PowerInlets, countPorts(own.Ports, "inlet")), c.inlets, lib.PowerInlets)
	if m.Kind == "pdu" {
		number("pdu_outlets", &m.PDUOutlets, countPorts(own.Ports, "outlet"), c.outlets, lib.PDUOutlets)
	}
	if m.Kind == "patch_panel" {
		number("panel_ports", &m.PanelPorts, pairsIn(own.Ports), c.pairs, lib.PanelPorts)
	}
	text := func(field string, to *string, own, theirs string) {
		if own != "" {
			*to = own
			from(field, model.FromOwn)
		} else if theirs != "" {
			*to = theirs
			from(field, model.FromLibrary)
		}
	}
	text("airflow", &m.Airflow, own.Airflow, lib.Airflow)
	text("part_number", &m.PartNumber, own.PartNumber, lib.PartNumber)

	// What its devices lack, or have otherwise.
	to := modelMeasure{cmp.Or(own.WeightKG, lib.WeightKG), cmp.Or(own.HeightU, lib.HeightU), cmp.Or(own.PowerInlets, countPorts(own.Ports, "inlet"), lib.PowerInlets)}
	m.Unweighed, m.Unrecorded = c.unweighed, c.unrecorded
	if to.kg != nil {
		for v, n := range c.weights {
			if !sameWeight(v, *to.kg) {
				m.OtherWeight += n
			}
		}
	}
	// One of no height is so on purpose, as a chassis is whose nodes have its units, and one unit is right
	// for what may stand along the rack or in it.
	if to.height != nil && *to.height > 0 {
		for v, n := range c.mounts {
			if v.height != *to.height && v.height > 0 && v.bays <= 1 {
				m.OtherHeight += n
			}
		}
	}
	if to.inlets != nil {
		m.NoInlets = c.noInlets
	}
	return to
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// sameWeight tells whether two weights are the same as a scale says it: the library has some in pounds,
// which come to a few grams more or less.
func sameWeight(a, b float64) bool { return math.Abs(a-b) < 0.1 }

// countPorts is how many ports of a group a list has, nil for none.
func countPorts(list []model.ModelPorts, group string) *int64 {
	var n int64
	for _, p := range list {
		if p.Group == group {
			n += int64(catalog.Count(p.Names))
		}
	}
	if n == 0 {
		return nil
	}
	return &n
}

// pairsIn is how many pairs the ports of a patch panel are, nil when there are not as many in front as at
// the rear.
func pairsIn(list []model.ModelPorts) *int64 {
	front, rear := countPorts(list, "front"), countPorts(list, "rear")
	if front == nil || rear == nil || *front != *rear {
		return nil
	}
	return front
}

// libraryModel is a model of the library as the API has it.
func libraryModel(e *catalog.Entry, ports bool) *model.LibraryModel {
	some := func(n int64) *int64 {
		if n == 0 {
			return nil
		}
		return &n
	}
	m := &model.LibraryModel{Manufacturer: e.Maker, Model: e.Model, PartNumber: e.Part, Kind: e.Kind, HeightU: e.Units(), FullDepth: !e.Half, MaxWatts: some(e.Watts()),
		PowerInlets: some(int64(catalog.CountAll(e.Inlets))), Airflow: e.Airflow}
	if e.WeightKG > 0 {
		m.WeightKG = &e.WeightKG
	}
	if m.PowerInlets != nil && *m.PowerInlets > mostInlets {
		m.PowerInlets = nil
	}
	if n := int64(catalog.CountAll(e.Outlets)); e.Kind == "pdu" && n <= mostOutlets {
		m.PDUOutlets = some(n)
	}
	if n := int64(e.Pairs()); e.Kind == "patch_panel" && n <= maxPairs {
		m.PanelPorts = some(n)
	}
	if ports {
		m.Ports = libraryPorts(e)
	}
	return m
}

// The most of each that a device has on record, as the schema has it.
const (
	mostInlets  = 32
	mostOutlets = 200
	maxPairs    = 512
)

// libraryPorts are the ports of a model of the library as the API has them.
func libraryPorts(e *catalog.Entry) []model.ModelPorts {
	out := []model.ModelPorts{}
	for _, g := range []struct {
		group string
		ports []catalog.Ports
	}{{"network", e.Network}, {"console", e.Console}, {"inlet", e.Inlets}, {"outlet", e.Outlets}, {"front", e.Front}, {"rear", e.Rear}} {
		for _, p := range g.ports {
			out = append(out, model.ModelPorts{Group: g.group, Names: p.Names, Type: p.Type})
		}
	}
	return out
}

// Facts is what is known of the model of this maker and name.
func (b *ModelBook) Facts(maker, name string) *model.ModelFacts {
	maker, name = strings.TrimSpace(maker), strings.TrimSpace(name)
	f := &model.ModelFacts{Manufacturer: maker, Model: name, Bays: 1, Ports: []model.ModelPorts{}}
	f.From = map[string]string{}
	if !catalog.Says(name) {
		return f
	}
	i, ok := b.at[modelKey(maker, name)]
	if !ok {
		i, ok = b.same[catalog.Key(maker, name)]
	}
	// With no maker given, the model of the name that the most devices here are of: whose it is stands there.
	if !ok && maker == "" {
		if i = slices.IndexFunc(b.rows, func(m model.DeviceModel) bool { return strings.EqualFold(m.Model, name) }); i >= 0 {
			ok, f.Manufacturer = true, b.rows[i].Manufacturer
		}
	}
	var m model.DeviceModel
	var own []model.ModelPorts
	if ok {
		m, own = b.rows[i], b.ports[i]
	} else {
		// A model nobody has here: what the library has of it.
		m = model.DeviceModel{Manufacturer: maker, Model: name, Bays: 1}
		m.From = map[string]string{}
		lib, likely := catalog.Find(maker, name)
		if lib != nil {
			m.Library = libraryModel(lib, false)
		}
		for _, e := range likely {
			m.Likely = append(m.Likely, *libraryModel(e, false))
		}
		know(&m, &model.ModelSpec{}, newModelCount())
	}
	f.Devices, f.Kind, f.Bays, f.WeightKG, f.ModelKnown, f.EndOfSale, f.EndOfSupport = m.Devices, m.Kind, m.Bays, m.WeightKG, m.ModelKnown, m.EndOfSale, m.EndOfSupport
	// A value that nobody gave is not known, whatever stands in the list for it.
	if f.From["height_u"] != "" {
		f.HeightU = &m.HeightU
	}
	if f.From["full_depth"] != "" {
		f.FullDepth = &m.FullDepth
	}
	switch {
	case len(own) > 0:
		f.Ports = own
		f.From["ports"] = model.FromOwn
	case m.Library != nil:
		if e := catalog.Get(m.Library.Manufacturer, m.Library.Model); e != nil {
			f.Ports = libraryPorts(e)
			if len(f.Ports) > 0 {
				f.From["ports"] = model.FromLibrary
			}
		}
	}
	return f
}

// Names are the maker and the model that a machine's own words for them are recorded as: those that devices
// of the model have here, or the library's, or the words as they are.
func (b *ModelBook) Names(maker, name string) (string, string) {
	maker, name = strings.TrimSpace(maker), strings.TrimSpace(name)
	if !catalog.Says(maker) {
		maker = ""
	}
	if !catalog.Says(name) {
		return maker, ""
	}
	if i, ok := b.same[catalog.Key(maker, name)]; ok {
		return b.rows[i].Manufacturer, b.rows[i].Model
	}
	if e, _ := catalog.Find(maker, name); e != nil {
		return e.Maker, e.Model
	}
	return maker, name
}

// SearchLibrary gives the models of the library that have every word, those of one maker alone when it is
// given.
func SearchLibrary(maker, words string, most int) []model.LibraryModel {
	out := []model.LibraryModel{}
	for _, e := range catalog.Search(maker, words, most) {
		out = append(out, *libraryModel(e, false))
	}
	return out
}

// hasInlets says whether power supplies are counted for a kind of device: a PDU is fed by its circuit, and a
// patch panel by nothing.
func hasInlets(kind string) bool { return kind != "pdu" && kind != "patch_panel" }

// FillFrom puts what is known of a new device's model into the fields that were not given. given tells
// which were, by their names in the API; what came to be another than it was comes back by the same names.
func FillFrom(in *model.DeviceInput, f *model.ModelFacts, given func(field string) bool) []string {
	var out []string
	fill := func(field string, known bool, set func()) {
		if known && !given(field) {
			set()
			out = append(out, field)
		}
	}
	fill("kind", f.Kind != "" && f.Kind != in.Kind, func() { in.Kind = f.Kind })
	fill("height_u", f.HeightU != nil && *f.HeightU != in.HeightU, func() { in.HeightU = *f.HeightU })
	fill("full_depth", f.FullDepth != nil && *f.FullDepth != in.FullDepth, func() { in.FullDepth = *f.FullDepth })
	fill("weight_kg", f.WeightKG != nil, func() { in.WeightKG = f.WeightKG })
	fill("power_inlets", f.PowerInlets != nil && hasInlets(in.Kind), func() { in.PowerInlets = f.PowerInlets })
	fill("pdu_outlets", f.PDUOutlets != nil && in.Kind == "pdu", func() { in.PDUOutlets = f.PDUOutlets })
	fill("panel_ports", f.PanelPorts != nil && in.Kind == "patch_panel", func() { in.PanelPorts = f.PanelPorts })
	return out
}

// checkSpec tidies what is entered of a model itself and checks it.
func checkSpec(s *model.ModelSpec) error {
	for _, t := range []*string{&s.PartNumber, &s.Airflow, &s.LibraryManufacturer, &s.LibraryModel} {
		*t = strings.TrimSpace(*t)
	}
	if s.Ports == nil {
		s.Ports = model.ModelPortList{}
	}
	total, seen := 0, map[string]bool{}
	for i := range s.Ports {
		p := &s.Ports[i]
		p.Names, p.Type = strings.TrimSpace(p.Names), strings.TrimSpace(p.Type)
		field := "ports[" + strconv.Itoa(i) + "].names"
		n := catalog.Count(p.Names)
		if n == 0 {
			return &FieldError{Code: "invalid", Field: field, Detail: "not the names of ports: a count goes up, as in Ethernet1/[1-48]"}
		}
		if total += n; total > catalog.MostPorts {
			return &FieldError{Code: "too_many", Field: field, Detail: fmt.Sprintf("a model has at most %d ports", catalog.MostPorts)}
		}
		for _, name := range catalog.Unfold(p.Names) {
			// A front and a rear port may have one name, as both sides of a panel are numbered.
			k := p.Group + "\x00" + strings.ToLower(name)
			if p.Group == "network" || p.Group == "console" {
				k = "\x00" + strings.ToLower(name)
			}
			if seen[k] {
				return &FieldError{Code: "taken", Field: field, Detail: name + " is there twice"}
			}
			seen[k] = true
		}
	}
	if s.LibraryModel == "" {
		s.LibraryManufacturer = ""
		return nil
	}
	e := catalog.Get(s.LibraryManufacturer, s.LibraryModel)
	if e == nil {
		return &FieldError{Code: "not_found", Field: "library_model", Detail: "the library has no model of this maker and name"}
	}
	// As the library writes it.
	s.LibraryManufacturer, s.LibraryModel = e.Maker, e.Model
	return nil
}

// modelPorts are the ports a device of a model has, by their names in the order of the list, for one that
// nothing is read from: as entered here, or as the library has them.
func (s *Store) modelPorts(ctx context.Context, q querier, d *model.Device) ([]model.ModelPorts, error) {
	if d.RecordedModel == "" {
		return nil, nil
	}
	kept, err := queryAll[model.StoredModel](ctx, q, selectFrom[model.StoredModel]("device_models")+" ORDER BY id")
	if err != nil {
		return nil, err
	}
	var mine *model.StoredModel
	for i := range kept {
		k := &kept[i]
		if modelKey(k.Manufacturer, k.Model) == modelKey(d.RecordedManufacturer, d.RecordedModel) {
			mine = k
			break
		}
		if mine == nil && catalog.Same(k.Manufacturer, k.Model, d.RecordedManufacturer, d.RecordedModel) {
			mine = k
		}
	}
	if mine != nil && len(mine.Ports) > 0 {
		return mine.Ports, nil
	}
	var e *catalog.Entry
	if mine != nil && mine.LibraryModel != "" {
		e = catalog.Get(mine.LibraryManufacturer, mine.LibraryModel)
	}
	if e == nil {
		if e, _ = catalog.Find(d.RecordedManufacturer, d.RecordedModel); e == nil {
			return nil, nil
		}
	}
	return libraryPorts(e), nil
}

// Filling the devices that are there already.

// FillModel puts what is known of a model into its devices, as f asks, and says what changed and what was
// left. The height of a device changes only where it fits: one that would lie over another, or reach out of
// its rack, is left with why. changed are the devices before and after. The caller takes the write back for a
// dry run.
func (s *Store) FillModel(ctx context.Context, tx *sql.Tx, f *model.ModelFill) (out *model.ModelFilled, changed [][2]model.Device, err error) {
	b, err := s.modelBook(ctx, tx, false)
	if err != nil {
		return nil, nil, err
	}
	maker, name := strings.TrimSpace(f.Manufacturer), strings.TrimSpace(f.Model)
	facts := b.Facts(maker, name)
	want := func(field string) bool { return slices.Contains(f.Fields, field) }
	var to modelMeasure
	if i, ok := b.at[modelKey(maker, name)]; ok {
		to = b.measures[i]
	} else if lib := facts.Library; lib != nil {
		to = modelMeasure{lib.WeightKG, lib.HeightU, lib.PowerInlets}
	}
	// A weight for those with none may also be the one that the others have.
	if to.kg == nil && !want("other_weight") {
		to.kg = facts.WeightKG
	}
	devs, err := s.devicesOf(ctx, tx, maker, name, want("model"))
	if err != nil {
		return nil, nil, err
	}
	versions := map[int64]int64{}
	for _, it := range f.Items {
		versions[it.ID] = it.Version
	}
	out = &model.ModelFilled{Items: []model.ModelFilledDevice{}, Left: []model.ModelFilledDevice{}}
	var conflicts []model.Device
	for _, d := range devs {
		if len(f.Items) > 0 {
			v, ok := versions[d.ID]
			if !ok {
				continue
			}
			if v != d.Version {
				conflicts = append(conflicts, d)
				continue
			}
		}
		in := d.DeviceInput
		row := model.ModelFilledDevice{ID: d.ID, Version: d.Version, Name: d.Name, RackID: d.RackID, RackName: d.RackName, RoomName: d.RoomName, PositionU: d.PositionU}
		change := func(field, from, to string) {
			row.Changes = append(row.Changes, model.ModelChange{Field: field, From: from, To: to})
		}
		if in.RecordedModel == "" {
			change("recorded_manufacturer", in.RecordedManufacturer, maker)
			change("recorded_model", "", name)
			in.RecordedManufacturer, in.RecordedModel = maker, name
		}
		if to.kg != nil && (in.WeightKG == nil && want("weight") || in.WeightKG != nil && !sameWeight(*in.WeightKG, *to.kg) && want("other_weight")) {
			change("weight_kg", kilos(in.WeightKG), kilos(to.kg))
			in.WeightKG = to.kg
		}
		if to.inlets != nil && in.PowerInlets == nil && hasInlets(in.Kind) && want("inlets") {
			change("power_inlets", "", strconv.FormatInt(*to.inlets, 10))
			in.PowerInlets = to.inlets
		}
		// One that shares its units has those of its chassis, and one of no height has none on purpose.
		if to.height != nil && *to.height > 0 && in.HeightU > 0 && in.HeightU != *to.height && in.Bays <= 1 && want("height") {
			change("height_u", strconv.FormatInt(in.HeightU, 10), strconv.FormatInt(*to.height, 10))
			in.HeightU = *to.height
		}
		if len(row.Changes) == 0 {
			continue
		}
		err := s.Try(ctx, tx, func() error { return s.UpdateDevice(ctx, tx, d.ID, d.Version, &in, false) })
		var fe *FieldError
		if errors.As(err, &fe) && slices.Contains([]string{"overlap", "out_of_rack", "reserved"}, fe.Code) {
			row.Why = fe.Detail
			if len(fe.Blockers) > 0 {
				names := make([]string, len(fe.Blockers))
				for i, x := range fe.Blockers {
					names[i] = x.Name
				}
				row.Why = strings.Join(names, ", ")
			}
			// The rest of what was asked for goes in without the height.
			rest := slices.DeleteFunc(slices.Clone(row.Changes), func(c model.ModelChange) bool { return c.Field == "height_u" })
			out.Left = append(out.Left, row)
			if len(rest) == 0 {
				continue
			}
			row.Changes, row.Why, in.HeightU = rest, "", d.HeightU
			err = s.UpdateDevice(ctx, tx, d.ID, d.Version, &in, false)
		}
		if err != nil {
			return nil, nil, err
		}
		after, err := s.GetDevice(ctx, tx, d.ID)
		if err != nil {
			return nil, nil, err
		}
		out.Items, changed = append(out.Items, row), append(changed, [2]model.Device{d, *after})
	}
	if len(conflicts) > 0 {
		return nil, nil, &ModelConflict{conflicts}
	}
	return out, changed, nil
}

// ModelConflict is some devices of a model that changed since they were looked at.
type ModelConflict struct{ Devices []model.Device }

func (e *ModelConflict) Error() string {
	return fmt.Sprintf("%d devices changed since they were looked at", len(e.Devices))
}

// kilos writes a weight as a person does, and none as nothing.
func kilos(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

// devicesOf are the devices recorded with a maker and a model, and with said those that have no model on
// record and say they are of it, by their names.
func (s *Store) devicesOf(ctx context.Context, q querier, maker, name string, alsoSaid bool) ([]model.Device, error) {
	of, err := ids(ctx, q, "SELECT id FROM devices WHERE lower(recorded_manufacturer) = lower(?) AND lower(recorded_model) = lower(?) ORDER BY name", maker, name)
	if err != nil {
		return nil, err
	}
	if alsoSaid {
		list, err := saidModels(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, v := range list {
			if modelKey(v.maker, v.name) == modelKey(maker, name) || catalog.Same(v.maker, v.name, maker, name) {
				of = append(of, v.id)
			}
		}
	}
	out := make([]model.Device, 0, len(of))
	for _, id := range of {
		d, err := s.GetDevice(ctx, q, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, nil
}
