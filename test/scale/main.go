// Command scale measures a dcimsum server that holds a large installation: how long each read of
// the API takes, how large its answer is and what the server's memory comes to. The installation
// is made up: rooms of racks full of servers, each with two power cables to PDUs on two ways of
// power and a link through a patch panel to a switch. scripts/scale.sh runs it in a throwaway
// container beside a server.
//
//	scale make -devices 20000 >site.json    the installation, as a file to take in
//	scale take -url URL -data DIR site.json set the server up and take the file in
//	scale fill -data DIR                     what the machines say, with the server stopped
//	scale fields -data DIR                   twenty custom fields, filled in on every device and rack
//	scale use -url URL                       work orders and rack checks, over the API
//	scale rolled -data DIR                   waits until the server has added up the hours of every rack
//	scale read -url URL -pid PID [-n 15]     the reads, one line each; -as room, team or site as somebody who sees that alone
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		fail(errors.New("say what to do: make, take, fill, fields, use, rolled or read"))
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	devices := fs.Int("devices", 20000, "how many servers")
	url := fs.String("url", "http://127.0.0.1:8740", "the server")
	data := fs.String("data", "", "the server's data folder")
	where := fs.String("database", "", "the database, where it is not the file in the data folder")
	pid := fs.Int("pid", 0, "the server's process, for its memory")
	n := fs.Int("n", 15, "how often each read is made")
	as := fs.String("as", "", "who reads: room, team, both or site for somebody who sees one room, what is of one team, the two together or every site by itself; empty for the admin")
	fs.Parse(os.Args[2:])
	var err error
	switch os.Args[1] {
	case "make":
		err = json.NewEncoder(os.Stdout).Encode(site(*devices))
	case "take":
		err = take(*url, *data, fs.Arg(0))
	case "fill":
		if *where == "" {
			*where = filepath.Join(*data, "dcimsum.db")
		}
		err = fill(*where, fs.Arg(0))
	case "fields":
		if *where == "" {
			*where = filepath.Join(*data, "dcimsum.db")
		}
		err = fields(*where)
	case "use":
		err = use(*url)
	case "rolled":
		err = rolled(*data)
	case "read":
		err = read(*url, *as, *pid, *n, fs.Args())
	default:
		err = fmt.Errorf("no %q", os.Args[1])
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "scale:", err)
	os.Exit(1)
}

// The installation's measures: racks in a row, rows in a room, servers in a rack.
const (
	perRow  = 20
	perRoom = 10 * perRow
	perRack = 25
)

func ref[T any](v T) *T { return &v }

// site is an installation with n servers.
func site(n int) *importer.Document {
	doc := &importer.Document{Format: "dcimsum", Version: 1, Sites: []importer.Site{{Name: "North"}}}
	for _, r := range []string{"Compute", "Storage", "Network", "Power"} {
		doc.Roles = append(doc.Roles, importer.Role{Name: r})
	}
	racks := (n + perRack - 1) / perRack
	made := 0
	address := func(net string, i int) string { return fmt.Sprintf("2001:db8:%s::%x", net, i+1) }
	day := func(days int) string { return time.Now().AddDate(0, 0, days).Format(time.DateOnly) }
	var spine string
	for r := range racks {
		room := fmt.Sprintf("Hall %d", r/perRoom+1)
		if r%perRoom == 0 {
			doc.Rooms = append(doc.Rooms, importer.Room{Site: "North", Name: room, WidthMM: 18_000, DepthMM: 32_000})
			for _, side := range []string{"A", "B"} {
				source := fmt.Sprintf("UPS %d%s", r/perRoom+1, side)
				doc.PowerSources = append(doc.PowerSources, importer.PowerSource{Name: source, Kind: "ups", Side: side, RatedW: ref(int64(2_000_000))})
				for p := range 4 {
					doc.PowerPanels = append(doc.PowerPanels, importer.PowerPanel{Site: "North", Room: room, Name: fmt.Sprintf("RPP-%s%d", side, p+1), Source: source, Volts: ref(int64(400)), Amps: ref(int64(800)), Phases: 3})
				}
			}
			for s := range 40 {
				doc.Spares = append(doc.Spares, importer.Spare{Site: "North", Room: room, Name: fmt.Sprintf("Part %d", s+1), Quantity: int64(s % 7), Minimum: 2})
			}
			// What the leaves of the room go up to.
			spine = fmt.Sprintf("spine-%d", r/perRoom+1)
		}
		in := r % perRoom
		name := fmt.Sprintf("%c%02d", 'A'+in/perRow, in%perRow+1)
		row := string(rune('A' + in/perRow))
		doc.Racks = append(doc.Racks, importer.Rack{
			Site: "North", Room: room, Name: name, RowLabel: &row, XMM: ref(int64(2000 + 600*(in%perRow))), YMM: ref(int64(2000 + 2800*(in/perRow))),
			HeightU: 47, PowerBudgetW: ref(int64(24_000)), MaxWeightKG: ref(1200.0),
		})
		add := func(d importer.Device) {
			d.Site, d.Room, d.Rack = "North", room, name
			if d.Face == "" {
				d.Face = "front"
			}
			doc.Devices = append(doc.Devices, d)
		}
		cable := func(c importer.Cable) { doc.Cables = append(doc.Cables, c) }
		tail := fmt.Sprintf("%d-%s", r/perRoom+1, strings.ToLower(name))
		for i, side := range []string{"a", "b"} {
			pdu := "pdu-" + tail + "-" + side
			add(importer.Device{Name: pdu, Kind: "pdu", Role: "Power", Manufacturer: "Example", Model: "EX-PDU48", SNMPEnabled: ref(true), SNMPAddress: address("5"+strconv.Itoa(i), r),
				PDUVolts: ref(int64(230)), PDUAmps: ref(int64(63)), PDUPhases: 3, PDUOutlets: ref(int64(48))})
			doc.PowerCircuits = append(doc.PowerCircuits, importer.PowerCircuit{Site: "North", Room: room, Panel: fmt.Sprintf("RPP-%s%d", strings.ToUpper(side), in*4/perRoom+1),
				Name: name + strings.ToUpper(side), Volts: 400, Amps: 63, Phases: 3, PDUs: []string{pdu}})
		}
		leaf, panel := "leaf-"+tail, "pp-"+tail
		add(importer.Device{Name: leaf, Kind: "switch", Role: "Network", Manufacturer: "Example", Model: "EX-T48", Serial: fmt.Sprintf("SW%06d", r), PositionU: ref(int64(46)), HeightU: ref(int64(1)), HostIP: address("30", r)})
		add(importer.Device{Name: panel, Kind: "patch_panel", Role: "Network", Manufacturer: "Example", Model: "EX-PP48", PositionU: ref(int64(45)), HeightU: ref(int64(1)), PanelPorts: ref(int64(48))})
		if in == 0 {
			add(importer.Device{Name: spine, Kind: "switch", Role: "Network", Manufacturer: "Example", Model: "EX-S64", Serial: fmt.Sprintf("SP%06d", r), PositionU: ref(int64(47)), HeightU: ref(int64(1)), HostIP: address("31", r)})
		}
		cable(importer.Cable{Kind: "fiber", A: importer.End{Device: leaf, Port: "Ethernet49"}, B: &importer.End{Device: spine, Port: "Ethernet" + strconv.Itoa(in+1)}})
		for i := 0; i < perRack && made < n; i++ {
			server := fmt.Sprintf("cn%05d", made+1)
			d := importer.Device{
				Name: server, Kind: "server", Role: "Compute", Manufacturer: "Example", Model: "EX-2200", Serial: fmt.Sprintf("EX%07d", made+1),
				PositionU: ref(int64(1 + i)), HeightU: ref(int64(1)), WeightKG: ref(17.5), HostIP: address("10", made), BMCAddress: address("20", made), BMCProtocol: "redfish",
				BoughtOn: day(-900 + made%800), WarrantyEnds: day(-40 + made%1400), Tags: model.Tags{fmt.Sprintf("group%d", made%30)},
			}
			// One in five is of an older make, whose support is over.
			if made%5 == 0 {
				d.Model = "EX-2100"
			}
			add(d)
			port := strconv.Itoa(i + 1)
			cable(importer.Cable{Kind: "copper", A: importer.End{Device: server, Port: "eth0"}, B: &importer.End{Device: panel, Port: "F" + port}})
			cable(importer.Cable{Kind: "copper", A: importer.End{Device: panel, Port: "R" + port}, B: &importer.End{Device: leaf, Port: "Ethernet" + port}})
			cable(importer.Cable{Kind: "power", A: importer.End{Device: server, Port: "PSU1"}, B: &importer.End{Device: "pdu-" + tail + "-a", Port: port}})
			// One in fifty has both its power supplies on one side.
			b, second := "-b", port
			if made%50 == 7 {
				b, second = "-a", strconv.Itoa(i+21)
			}
			if made%50 != 7 || i+21 > perRack {
				cable(importer.Cable{Kind: "power", A: importer.End{Device: server, Port: "PSU2"}, B: &importer.End{Device: "pdu-" + tail + b, Port: second}})
			}
			made++
		}
	}
	doc.Models = []importer.Model{{Manufacturer: "Example", Model: "EX-2100", EndOfSale: day(-1500), EndOfSupport: day(-30)}, {Manufacturer: "Example", Model: "EX-2200", EndOfSupport: day(900)}}
	// Most machines are off the first and none off the second.
	doc.Firmware = []importer.Firmware{{Part: "bmc", Manufacturer: "Example", Model: "EX-2200", Version: "1.21.4", Rule: "least"}, {Part: "disk", Model: "EN-R9 RAID", Version: "1.0", Rule: "least"}}
	for i := range 160 {
		doc.Prefixes = append(doc.Prefixes, importer.Prefix{CIDR: fmt.Sprintf("10.%d.%d.0/24", 20+i/200, i%200), Name: fmt.Sprintf("net %d", i), Site: "North"})
	}
	return doc
}

// client is a signed-in browser: its cookie and its CSRF value.
type client struct {
	base string
	http *http.Client
	csrf string
}

func newClient(base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{base: base, http: &http.Client{Jar: jar, Timeout: 20 * time.Minute}}
}

// do makes a request and returns its status and answer.
func (c *client) do(method, path string, body []byte) (int, []byte, error) {
	req, err := http.NewRequest(method, c.base+"/api/v1"+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return res.StatusCode, b, err
}

// send is do with a value for a body and one to read the answer into, and any refusal an error.
func (c *client) send(method, path string, body, into any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	st, answer, err := c.do(method, path, b)
	if err != nil {
		return err
	}
	if st >= 300 {
		return fmt.Errorf("%s %s: %d %.800s", method, path, st, answer)
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(answer, into)
}

const password = "scale test password"

// signIn signs in as the admin that take made.
func signIn(base string) (*client, error) { return signInAs(base, "admin") }

func signInAs(base, name string) (*client, error) {
	c := newClient(base)
	var me struct{ CSRF string }
	if err := c.send("POST", "/auth/login", map[string]string{"username": name, "password": password}, &me); err != nil {
		return nil, err
	}
	c.csrf = me.CSRF
	return c, nil
}

// somebody is a viewer who does not see everything, made by the admin when they are not there yet: of the first room, of a
// team that has every eighth rack, of the two, or of every site.
func somebody(base, as string, admin *client) (*client, error) {
	type list struct {
		Items []struct {
			ID int64 `json:"id"`
		}
	}
	name := "scale-" + as
	if c, err := signInAs(base, name); err == nil {
		return c, nil
	}
	places := []map[string]any{}
	switch as {
	case "team":
	case "room", "both", "site":
		kind := map[string]string{"site": "site"}[as]
		if kind == "" {
			kind = "room"
		}
		var all list
		if err := admin.send("GET", "/"+kind+"s", nil, &all); err != nil {
			return nil, err
		}
		if kind == "room" {
			all.Items = all.Items[:1]
		}
		for _, x := range all.Items {
			places = append(places, map[string]any{kind + "_id": x.ID, "role": "viewer"})
		}
	default:
		return nil, fmt.Errorf("nobody is of a %q", as)
	}
	var user, team struct{ ID int64 }
	if err := admin.send("POST", "/users", map[string]any{"username": name, "password": password, "role": "viewer", "everywhere": false, "places": places}, &user); err != nil {
		return nil, err
	}
	if as == "team" || as == "both" {
		var racks list
		if err := admin.send("GET", "/racks", nil, &racks); err != nil {
			return nil, err
		}
		var own []int64
		// Each of the two teams has racks of its own.
		first := 0
		if as == "both" {
			first = 4
		}
		for i := first; i < len(racks.Items); i += 8 {
			own = append(own, racks.Items[i].ID)
		}
		if err := admin.send("POST", "/teams", map[string]any{"name": name, "members": []int64{user.ID}}, &team); err != nil {
			return nil, err
		}
		if err := admin.send("POST", "/teams/assign", map[string]any{"team_id": team.ID, "racks": own, "devices": []int64{}}, nil); err != nil {
			return nil, err
		}
	}
	return signInAs(base, name)
}

// take sets the server up with the code in its data folder and takes the file in.
func take(base, data, file string) error {
	code, err := os.ReadFile(filepath.Join(data, "setup-code"))
	if err != nil {
		return err
	}
	c := newClient(base)
	var me struct{ CSRF string }
	if err := c.send("POST", "/setup/admin", map[string]string{"code": strings.TrimSpace(string(code)), "username": "admin", "password": password}, &me); err != nil {
		return err
	}
	c.csrf = me.CSRF
	if err := c.send("PUT", "/setup/install", map[string]string{"name": "Scale", "timezone": "UTC"}, nil); err != nil {
		return err
	}
	if err := c.send("POST", "/setup/finish", map[string]string{"start": "empty"}, nil); err != nil {
		return err
	}
	doc, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	start := time.Now()
	st, answer, err := c.do("POST", "/import", doc)
	if err != nil {
		return err
	}
	if st != http.StatusOK {
		return fmt.Errorf("the import: %d %.1200s", st, answer)
	}
	took := time.Since(start)
	// Problems come with a 200 as well, as an answer about the file.
	var result struct {
		Problems []json.RawMessage
	}
	if err := json.Unmarshal(answer, &result); err != nil {
		return err
	}
	if len(result.Problems) > 0 {
		return fmt.Errorf("the import: %d problems, the first %s", len(result.Problems), result.Problems[0])
	}
	fmt.Printf("%-44s %9.0f ms %9d KB\n", "POST /import", ms(took), len(doc)/1024)
	return nil
}

// fill stores what every machine says now and what it said over the last day and two weeks, by
// the example's machines. One in fifty does not answer.
func fill(where, file string) error {
	ctx := context.Background()
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	world, err := example.New(raw, func(context.Context, int64) bool { return true })
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, where)
	if err != nil {
		return err
	}
	defer st.Close()
	var devices []model.Device
	if devices, _, err = st.ListDevices(ctx, st.Read(), store.DeviceFilter{}); err != nil {
		return err
	}
	now := time.Now()
	type said struct {
		d       *model.Device
		source  string
		outcome string
		obs     *store.Observation
		past    []model.Millis
		reading [][]metrics.Reading
		class   string
		detail  string
	}
	work, done := make(chan *said), make(chan *said, 256)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for s := range work {
				res, rerr := world.Read(s.d, s.source, collect.Full, now)
				if s.d.ID%50 == 3 {
					res, rerr = nil, collect.Errorf(collect.Unreachable, "no answer")
				}
				if rerr != nil {
					s.class, s.detail = collect.ClassOf(rerr), rerr.Error()
				}
				s.outcome, s.obs = collect.Judge(res, rerr, s.source, false)
				// The hours of two weeks: the graphs of a whole room add them up.
				for at := now.Add(-14 * 24 * time.Hour).Truncate(time.Hour); at.Before(now); at = at.Add(time.Hour) {
					if f := world.Facts(s.d, s.source, at); f != nil {
						s.past, s.reading = append(s.past, model.Millis(at.UnixMilli())), append(s.reading, metrics.From(f))
					}
				}
				done <- s
			}
		})
	}
	go func() {
		for i := range devices {
			d := &devices[i]
			for _, source := range []string{collect.SourceSSH, collect.SourceBMC, collect.SourceSNMP} {
				if example.Answers(d) && answers(d, source) {
					work <- &said{d: d, source: source}
				}
			}
		}
		close(work)
		wg.Wait()
		close(done)
	}()
	// A transaction for each few hundred reads, as one for all of them would hold the log of all.
	total := 0
	for batch := range chunks(done, 400) {
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			ids := map[metrics.Series]uint64{}
			for _, s := range batch {
				var each iter.Seq2[model.Millis, []metrics.Reading] = func(yield func(model.Millis, []metrics.Reading) bool) {
					for i := range s.past {
						if !yield(s.past[i], s.reading[i]) {
							return
						}
					}
				}
				if err := st.FillSamples(ctx, tx, s.d.ID, s.source, model.Millis(now.Add(-25*time.Hour).UnixMilli()), ids, each); err != nil {
					return err
				}
				id, err := st.StartRun(ctx, tx, s.d.ID, collect.RunSource(s.source), collect.Full.String(), nil)
				if err != nil {
					return err
				}
				if err := st.FinishRun(ctx, tx, id, s.d.ID, collect.RunSource(s.source), s.obs, s.outcome, s.class, s.detail, 1200); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		total += len(batch)
	}
	fmt.Printf("%-44s %9.0f ms %9d reads\n", "what the machines say", ms(time.Since(now)), total)
	return nil
}

// answers tells whether a device is read a way.
func answers(d *model.Device, source string) bool {
	set := func(s *string) bool { return s != nil && *s != "" }
	switch source {
	case collect.SourceSSH:
		return set(d.HostIP)
	case collect.SourceBMC:
		return set(d.BMCAddress)
	}
	return d.SNMPEnabled
}

// chunks gives what comes over a channel n at a time.
func chunks[T any](in <-chan T, n int) iter.Seq[[]T] {
	return func(yield func([]T) bool) {
		batch := make([]T, 0, n)
		for v := range in {
			if batch = append(batch, v); len(batch) == n {
				if !yield(batch) {
					return
				}
				batch = batch[:0]
			}
		}
		if len(batch) > 0 {
			yield(batch)
		}
	}
}

// fields defines twenty custom fields of all kinds and fills them in on every device and rack, with the server stopped.
func fields(where string) error {
	ctx := context.Background()
	st, err := store.Open(ctx, where)
	if err != nil {
		return err
	}
	defer st.Close()
	both := model.Tags{model.OfDevice, model.OfRack}
	kinds := []string{"text", "text", "text", "text", "text", "text", "text", "text", "number", "number", "number", "date", "date", "date", "choice", "choice", "choice", "boolean", "boolean", "link"}
	names := []string{"cost_center", "contract", "team", "vendor", "purpose", "ledger", "seat", "remark", "kw", "rent", "term", "installed", "audited", "returned", "grade", "region", "tier", "leased", "shared", "runbook"}
	start := time.Now()
	rows := 0
	err = st.Write(ctx, func(tx *sql.Tx) error {
		ids := make([]int64, len(kinds))
		for i, kind := range kinds {
			in := &model.CustomFieldWrite{CustomFieldInput: model.CustomFieldInput{Key: names[i], Name: "Field " + names[i], Kind: kind, Targets: both}}
			if kind == "choice" {
				in.Choices = model.Tags{"Public", "Internal", "Confidential", "Secret"}
			}
			if ids[i], err = st.CreateCustomField(ctx, tx, in); err != nil {
				return err
			}
		}
		for _, target := range []struct{ table, column string }{{"devices", "device_id"}, {"racks", "rack_id"}} {
			var things []int64
			found, err := tx.QueryContext(ctx, "SELECT id FROM "+target.table+" ORDER BY id")
			if err != nil {
				return err
			}
			for found.Next() {
				var id int64
				if err := found.Scan(&id); err != nil {
					return err
				}
				things = append(things, id)
			}
			if err := found.Close(); err != nil {
				return err
			}
			for n, id := range things {
				var values []string
				var args []any
				for i, kind := range kinds {
					text, number := "", any(nil)
					switch kind {
					case "text":
						// A few hundred cost centers and teams, and a contract of its own for each.
						text = fmt.Sprintf("%s-%05d", names[i], n%(300+i*4000))
					case "number":
						text, number = strconv.Itoa(n%977), float64(n%977)
					case "date":
						text = time.Now().AddDate(0, 0, -(n*7+i)%3000).Format(time.DateOnly)
					case "choice":
						at := (n + i) % 4
						text, number = []string{"Public", "Internal", "Confidential", "Secret"}[at], float64(at)
					case "boolean":
						text, number = strconv.FormatBool(n%3 == 0), map[bool]float64{true: 1, false: 0}[n%3 == 0]
					case "link":
						text = fmt.Sprintf("https://wiki.example.com/machines/%d", id)
					}
					values, args = append(values, "(?, ?, ?, ?, ?)"), append(args, ids[i], id, text, strings.ToLower(text), number)
				}
				if _, err := tx.ExecContext(ctx, "INSERT INTO field_values (field_id, "+target.column+", value, words, number) VALUES "+strings.Join(values, ", "), args...); err != nil {
					return err
				}
				rows += len(values)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("%-44s %9.0f ms %9d values\n", "twenty custom fields", ms(time.Since(start)), rows)
	return nil
}

// use makes work orders of a few steps and checks of some racks, as people would.
func use(base string) error {
	c, err := signIn(base)
	if err != nil {
		return err
	}
	var list struct {
		Items []struct{ ID int64 }
	}
	if err := c.send("GET", "/devices?kind=server&limit=600", nil, &list); err != nil {
		return err
	}
	start := time.Now()
	for i := range 200 {
		var order struct{ ID int64 }
		if err := c.send("POST", "/work-orders", map[string]any{"title": fmt.Sprintf("Round %d", i+1), "kind": "other", "state": "planned"}, &order); err != nil {
			return err
		}
		for s := range 5 {
			step := map[string]any{"kind": "note", "text": "Look at the cables"}
			if s < 2 && len(list.Items) > 2*i+s {
				step = map[string]any{"kind": "remove", "device_id": list.Items[2*i+s].ID}
			}
			if err := c.send("POST", fmt.Sprintf("/work-orders/%d/steps", order.ID), step, nil); err != nil {
				return err
			}
		}
	}
	fmt.Printf("%-44s %9.0f ms %9d orders\n", "work orders of five steps", ms(time.Since(start)), 200)
	if err := c.send("GET", "/racks", nil, &list); err != nil {
		return err
	}
	start = time.Now()
	checked := 0
	for i, r := range list.Items {
		if i%4 != 0 {
			continue
		}
		var check struct{ ID int64 }
		if err := c.send("POST", "/rack-checks", map[string]any{"rack_id": r.ID}, &check); err != nil {
			return err
		}
		if err := c.send("POST", fmt.Sprintf("/rack-checks/%d/end", check.ID), map[string]any{"rest": "as_recorded"}, nil); err != nil {
			return err
		}
		checked++
	}
	fmt.Printf("%-44s %9.0f ms %9d checks\n", "rack checks begun and ended", ms(time.Since(start)), checked)
	return nil
}

// rolled waits until the hours that were there before are added up (store.RollPlaces), and says how long
// that took and how much there is of them. It reads the file beside the server.
func rolled(data string) error {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(data, "dcimsum.db")+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	for start := time.Now(); ; time.Sleep(200 * time.Millisecond) {
		var v string
		var first, last, n int64
		if err := db.QueryRow("SELECT value FROM meta WHERE key = 'places.rolled'").Scan(&v); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := fmt.Sscan(v, &first, &last); err == nil && first == 0 {
			if err := db.QueryRow("SELECT count(*) FROM place_hours").Scan(&n); err != nil {
				return err
			}
			fmt.Printf("the hours of every rack, room and of everything are added up after %.1f s: %d rows\n", time.Since(start).Seconds(), n)
			return nil
		}
		if time.Since(start) > 20*time.Minute {
			return errors.New("the hours of the racks are not added up after 20 minutes")
		}
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

var lastHours = regexp.MustCompile(`hours=(\d+)`)

// read makes each read n times after one that warms it up, and prints the middle and the slow end
// of how long they took, with the answer's size and the server's memory after them.
func read(base, as string, pid, n int, only []string) error {
	c, err := signIn(base)
	if err == nil && as != "" {
		c, err = somebody(base, as, c)
	}
	if err != nil {
		return err
	}
	// The things the reads of one thing are of: the first of each list.
	first := func(path string) string {
		var list struct {
			Items []struct{ ID int64 }
		}
		if c.send("GET", path, nil, &list) != nil || len(list.Items) == 0 {
			return "1"
		}
		return strconv.FormatInt(list.Items[0].ID, 10)
	}
	var chain struct {
		Sources []struct{ ID int64 }
		Panels  []struct{ ID int64 }
	}
	c.send("GET", "/power", nil, &chain)
	source := "1"
	if len(chain.Sources) > 0 {
		source = strconv.FormatInt(chain.Sources[0].ID, 10)
	}
	server, pdu, leaf, panel := first("/devices?q=cn00011&limit=1"), first("/devices?kind=pdu&limit=1"), first("/devices?kind=switch&q=leaf&limit=1"), first("/devices?kind=patch_panel&limit=1")
	room, rack := first("/rooms"), first("/racks")
	paths := []string{
		"/overview", "/wall", "/issues?limit=50", "/issues?limit=50&acked=no", "/issues?limit=50&q=cn0123", "/drift?limit=50",
		"/devices?limit=50", "/devices?limit=50&sort=-rack", "/devices?limit=50&q=cn0123", "/devices?limit=50&health=warning", "/devices?limit=50&warranty_within=90", "/devices?limit=50&sort=warranty_ends",
		"/devices?limit=50&support_ended=true", "/devices?limit=50&power=on", "/devices?limit=50&field=cost_center%3Dcost_center-00017", "/devices?limit=50&field=kw%3E%3D970", "/devices?limit=50&field=grade%3DSecret&field=leased%3Dtrue", "/devices?limit=50&sort=field.contract", "/devices?limit=50&sort=-field.kw", "/devices?limit=50&sort=field.grade", "/devices?limit=5000", "/devices/export", "/fields", "/fields?counts=true", "/devices?room=" + room + "&limit=5000", "/devices?rack=" + rack,
		"/devices/" + server, "/devices/" + server + "/facts", "/devices/" + server + "/graph?hours=24", "/devices/" + server + "/trace?port=eth0", "/devices/" + server + "/ports", "/devices/" + server + "/feeds",
		"/devices/" + pdu + "/pdu", "/devices/" + leaf + "/ports", "/devices/" + panel + "/ports",
		"/racks", "/racks/" + rack, "/racks/" + rack + "/uplinks", "/rooms", "/rooms/" + room + "/plan.svg", "/room-objects?room=" + room, "/graph?hours=24", "/graph?hours=168", "/graph?hours=4320", "/graph?room=" + room + "&hours=336", "/graph?rack=" + rack + "&hours=24", "/graph?rack=" + rack + "&hours=6",
		"/graph/racks?hours=24", "/graph/racks?hours=168&measure=power", "/racks/" + rack + "/graph?hours=24", "/racks/" + rack + "/graph?hours=4320",
		"/devices/" + server + "/graph?hours=4320", "/devices/" + server + "/timeline?hours=24", "/devices/" + server + "/timeline?hours=4320", "/devices/" + server + "/forecast", "/issues/graph?hours=24", "/issues/graph?hours=4320",
		"/space?count=8&height_u=2&power_w=800&weight_kg=25", "/space?count=200&height_u=2&power_w=800&spread=true", "/space?count=8&model=EX-2200", "/rack-reservations", "/power", "/power?room_id=" + room, "/power?rack_id=" + rack, "/power/failure?level=source&id=" + source, "/plant", "/warranties", "/spares", "/device-models", "/device-models?seen=true", "/device-models/facts?manufacturer=Dell&model=R760", "/device-models/library?q=r76",
		"/firmware", "/firmware?part=bmc&differ=true", "/firmware/devices?part=bios&model=EX-2200&limit=200", "/firmware/devices?part=bmc&model=EX-2200&differ=true&limit=200", "/firmware/devices?device=" + server, "/firmware/export?of=models", "/firmware/export?of=devices",
		"/cables?limit=50", "/cables?limit=50&q=cn0123", "/cables?limit=50&open=true", "/cables?device_id=" + leaf, "/cables/map?room_id=" + room, "/cables/map?device_id=" + leaf, "/cables/links",
		"/search?q=cn0123", "/search?limit=4&kind=room,cable,power_source,power_panel,power_circuit,work_order,spare&q=cn0123", "/work-orders", "/rack-checks", "/rack-checks/racks", "/prefixes", "/audit?limit=100", "/jobs", "/facts", "/export", "/metrics",
	}
	if len(only) > 0 {
		paths = only
	}
	fmt.Printf("%-44s %9s %12s %10s %8s\n", "GET", "p50 ms", "p95 ms", "KB", "RSS MiB")
	for _, p := range paths {
		var took []time.Duration
		size, status := 0, 0
		for i := range n + 1 {
			// The graphs of places are kept for a minute: of another minute each time, they are worked out.
			ask := p
			if m := lastHours.FindStringSubmatch(p); m != nil && strings.HasPrefix(p, "/graph") {
				hours, _ := strconv.Atoi(m[1])
				to := time.Now().Add(-time.Duration(i) * 2 * time.Minute)
				ask = strings.Replace(p, m[0], fmt.Sprintf("from=%d&to=%d", to.Add(-time.Duration(hours)*time.Hour).UnixMilli(), to.UnixMilli()), 1)
			}
			// The list of firmware is kept until something is written: with other spaces it is worked out again.
			if p == "/firmware" {
				ask += "?q=" + strings.Repeat("%20", i+1)
			}
			start := time.Now()
			st, b, err := c.do("GET", ask, nil)
			if err != nil {
				return err
			}
			d := time.Since(start)
			size, status = len(b), st
			if i > 0 {
				took = append(took, d)
			}
			// One that is this slow says so with fewer.
			if i >= 3 && d > 2*time.Second {
				break
			}
		}
		slices.Sort(took)
		note := ""
		if status != http.StatusOK {
			note = " status " + strconv.Itoa(status)
		}
		fmt.Printf("%-44s %9.1f %12.1f %10.1f %8.0f%s\n", p, ms(took[len(took)/2]), ms(took[len(took)*95/100]), float64(size)/1024, resident(pid), note)
	}
	return nil
}

// resident is a process's memory in MiB, from the kernel; 0 where it cannot be read.
func resident(pid int) float64 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			kb, _ := strconv.ParseFloat(strings.Fields(v)[0], 64)
			return kb / 1024
		}
	}
	return 0
}
