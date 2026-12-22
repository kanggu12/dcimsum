package main

// dcimsum wall draws every rack in letters, as the front page draws them in colour: a column for
// each rack, a row for each unit, and in it how the device there is doing. dcimsum rack-metrics is
// the front page's strips of the racks over time.

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// wallDevice is a device as GET /wall gives it.
type wallDevice struct {
	RackID int64    `json:"rack_id"`
	U      int64    `json:"u"`
	H      int64    `json:"h"`
	Status string   `json:"status"`
	Health string   `json:"health"`
	Watts  *float64 `json:"watts"`
	InletC *float64 `json:"inlet_c"`
	Busy   *float64 `json:"busy"`
}

// wallSigns are the letters of each way to look at the wall, the worst first: where two devices
// share a unit the one that comes first here is shown.
var wallSigns = map[string]string{"health": "X!=?", "busy": "9876543210?", "power": "9876543210?", "inlet": "9876543210?"}

// wallHelp says what the letters mean, under the drawing.
var wallHelp = map[string]string{
	"health": "= well  ! warning  X critical  ? not known  . empty",
	"busy":   "0 idle to 9 busy, by GPU or CPU  ? not known  . empty",
	"power":  "0 to 9, of the most that a device here draws for each unit  ? not known  . empty",
	"inlet":  "0 to 9, from 15 to 45 degrees  ? not known  . empty",
}

// sign is the letter of one device. most is the highest draw for each unit among those shown.
func (d wallDevice) sign(by string, most float64) byte {
	tenth := func(v *float64, lo, hi float64) byte {
		if v == nil || hi <= lo {
			return '?'
		}
		n := int((*v - lo) / (hi - lo) * 10)
		return byte('0' + min(9, max(0, n)))
	}
	switch by {
	case "busy":
		return tenth(d.Busy, 0, 100)
	case "inlet":
		return tenth(d.InletC, 15, 45)
	case "power":
		if d.Watts == nil {
			return '?'
		}
		each := *d.Watts / float64(d.H)
		return tenth(&each, 0, most)
	}
	// A device recorded as failed is as bad as one with a critical fault, whatever was read of it.
	switch {
	case d.Status == "failed" || d.Health == "critical":
		return 'X'
	case d.Health == "warning":
		return '!'
	case d.Health == "ok":
		return '='
	}
	return '?'
}

// wallCmd draws the racks of a room, or of every room.
func wallCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum wall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("room", "", "only this room, as ROOM or SITE/ROOM")
	by := fs.String("by", "health", "what to show: health, busy, power or inlet")
	width := fs.Int("width", 100, "how many letters wide a row of racks may be")
	asJSON := fs.Bool("json", false, "print the devices as JSON, one array, for scripts")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("there is nothing to name: dcimsum wall --room ROOM")
	}
	order, ok := wallSigns[*by]
	if !ok {
		return fmt.Errorf("--by is health, busy, power or inlet, not %q", *by)
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if *in != "" {
		r, err := findRoom(c, *in)
		if err != nil {
			return err
		}
		q.Set("room", strconv.FormatInt(r.ID, 10))
	}
	devices, raw, err := listOf[wallDevice](c, "/wall?"+q.Encode())
	if err != nil {
		return err
	}
	if *asJSON {
		return printItems(stdout, raw)
	}
	all := url.Values{}
	if id := q.Get("room"); id != "" {
		all.Set("room_id", id)
	}
	racks, _, err := listOf[rackRow](c, "/racks?"+all.Encode())
	if err != nil {
		return err
	}
	drawWall(stdout, racks, devices, *by, order, *width)
	return nil
}

// drawWall writes each room's racks side by side, in as many rows as the width needs.
func drawWall(w io.Writer, racks []rackRow, devices []wallDevice, by, order string, width int) {
	byRack := map[int64][]wallDevice{}
	most := 0.0
	for _, d := range devices {
		byRack[d.RackID] = append(byRack[d.RackID], d)
		if d.Watts != nil && d.H > 0 {
			most = max(most, *d.Watts/float64(d.H))
		}
	}
	rooms := map[int64][]rackRow{}
	var ids []int64
	for _, r := range racks {
		if rooms[r.RoomID] == nil {
			ids = append(ids, r.RoomID)
		}
		rooms[r.RoomID] = append(rooms[r.RoomID], r)
	}
	sort.SliceStable(ids, func(a, b int) bool { return rooms[ids[a]][0].RoomName < rooms[ids[b]][0].RoomName })
	for i, id := range ids {
		if i > 0 {
			fmt.Fprintln(w)
		}
		list := rooms[id]
		fmt.Fprintln(w, visible(list[0].RoomName))
		// A column is as wide as the longest name of the room, and a gap.
		col := 3
		for _, r := range list {
			col = max(col, len([]rune(visible(r.Name))))
		}
		per := max(1, (width-4)/(col+1))
		for len(list) > 0 {
			n := min(per, len(list))
			wallRow(w, list[:n], byRack, by, order, most, col)
			list = list[n:]
		}
	}
	if len(ids) > 0 {
		fmt.Fprintf(w, "\n%s\n", wallHelp[by])
	}
}

// wallRow writes racks that stand beside each other, the top unit first and their names under them.
func wallRow(w io.Writer, racks []rackRow, byRack map[int64][]wallDevice, by, order string, most float64, col int) {
	high := int64(0)
	for _, r := range racks {
		high = max(high, r.HeightU)
	}
	signs := make([][]byte, len(racks))
	for i, r := range racks {
		signs[i] = []byte(strings.Repeat(".", int(r.HeightU)))
		for _, d := range byRack[r.ID] {
			s := d.sign(by, most)
			for u := d.U; u < d.U+d.H && u <= r.HeightU; u++ {
				if old := signs[i][u-1]; old == '.' || strings.IndexByte(order, s) < strings.IndexByte(order, old) {
					signs[i][u-1] = s
				}
			}
		}
	}
	for u := high; u >= 1; u-- {
		line := fmt.Sprintf("%3d", u)
		for i := range racks {
			cell := ""
			if u <= racks[i].HeightU {
				cell = strings.Repeat(string(signs[i][u-1]), col)
			}
			line += fmt.Sprintf(" %-*s", col, cell)
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	line := "   "
	for _, r := range racks {
		line += fmt.Sprintf(" %-*s", col, visible(r.Name))
	}
	fmt.Fprintln(w, strings.TrimRight(line, " "))
}

// rackMetricsCmd prints the hottest inlet or the power of each rack over a time.
func rackMetricsCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum rack-metrics", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("room", "", "only the racks of this room, as ROOM or SITE/ROOM")
	measure := fs.String("measure", "inlet", "inlet, the hottest among a rack's devices, or power, theirs added up")
	at := spanFlags(fs)
	asCSV := fs.Bool("csv", false, "print every point as CSV: time, room, rack, value")
	asJSON := fs.Bool("json", false, "print the server's answer as JSON")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		return fmt.Errorf("name one rack for each of its devices, or none for every rack: dcimsum rack-metrics [RACK] [--room ROOM]")
	}
	if *measure != "inlet" && *measure != "power" {
		return fmt.Errorf("--measure is inlet or power, not %q", *measure)
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"measure": {*measure}}
	if err := at.into(q); err != nil {
		return err
	}
	unit := map[string]string{"inlet": "celsius", "power": "watts"}[*measure]
	if len(rest) == 1 {
		return rackDevicesMetrics(c, rest[0], *in, unit, q, *asCSV, *asJSON, stdout)
	}
	if *in != "" {
		r, err := findRoom(c, *in)
		if err != nil {
			return err
		}
		q.Set("room", strconv.FormatInt(r.ID, 10))
	}
	path := "/graph/racks?" + q.Encode()
	if *asJSON {
		var raw json.RawMessage
		if _, err := c.do(http.MethodGet, path, nil, &raw); err != nil {
			return err
		}
		return printJSON(stdout, raw)
	}
	var g struct {
		From  time.Time `json:"from"`
		Step  int64     `json:"step"`
		Racks []struct {
			RackID int64      `json:"rack_id"`
			Values []*float64 `json:"values"`
		} `json:"racks"`
	}
	if _, err := c.do(http.MethodGet, path, nil, &g); err != nil {
		return err
	}
	racks, _, err := listOf[rackRow](c, "/racks")
	if err != nil {
		return err
	}
	of := map[int64]rackRow{}
	for _, r := range racks {
		of[r.ID] = r
	}
	// By room and name, as the list of racks is.
	sort.SliceStable(g.Racks, func(a, b int) bool {
		x, y := of[g.Racks[a].RackID], of[g.Racks[b].RackID]
		if x.RoomName != y.RoomName {
			return x.RoomName < y.RoomName
		}
		return x.Name < y.Name
	})
	if *asCSV {
		w := csv.NewWriter(stdout)
		_ = w.Write([]string{"time", "room", "rack", unit})
		for _, l := range g.Racks {
			for i, v := range l.Values {
				if v != nil {
					when := g.From.Add(time.Duration(int64(i)*g.Step) * time.Millisecond).UTC().Format(time.RFC3339)
					_ = w.Write([]string{when, cell(of[l.RackID].RoomName), cell(of[l.RackID].Name), strconv.FormatFloat(*v, 'f', -1, 64)})
				}
			}
		}
		w.Flush()
		return w.Error()
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "RACK\tROOM\tLAST\tLOWEST\tAVERAGE\tHIGHEST")
	for _, l := range g.Racks {
		if s := course(l.Values, unit); s != "" {
			fmt.Fprintf(w, "%s\t%s\t%s\n", visible(of[l.RackID].Name), visible(of[l.RackID].RoomName), s)
		}
	}
	return w.Flush()
}

// course is the last, the lowest, the average and the highest of a line's values as cells, or nothing for
// a line without any.
func course(values []*float64, unit string) string {
	var last, lo, hi *float64
	sum, n := 0.0, 0
	for _, v := range values {
		if v == nil {
			continue
		}
		last, sum, n = v, sum+*v, n+1
		if lo == nil || *v < *lo {
			lo = v
		}
		if hi == nil || *v > *hi {
			hi = v
		}
	}
	if n == 0 {
		return ""
	}
	avg := sum / float64(n)
	return reading(last, unit) + "\t" + reading(lo, unit) + "\t" + reading(&avg, unit) + "\t" + reading(hi, unit)
}

// rackDevicesMetrics prints the inlet or the power of each device of one rack over a time.
func rackDevicesMetrics(c *apiClient, name, room, unit string, q url.Values, asCSV, asJSON bool, stdout io.Writer) error {
	r, err := c.rackNamed(name, room)
	if err != nil {
		return err
	}
	path := "/racks/" + strconv.FormatInt(r.ID, 10) + "/graph?" + q.Encode()
	if asJSON {
		return printAnswer(c, path, stdout)
	}
	var g struct {
		From    time.Time `json:"from"`
		Step    int64     `json:"step"`
		Devices []struct {
			Name   string     `json:"name"`
			Unit   *int64     `json:"u"`
			Values []*float64 `json:"values"`
		} `json:"devices"`
	}
	if _, err := c.do(http.MethodGet, path, nil, &g); err != nil {
		return err
	}
	if asCSV {
		w := csv.NewWriter(stdout)
		_ = w.Write([]string{"time", "device", unit})
		for _, l := range g.Devices {
			for i, v := range l.Values {
				if v != nil {
					when := g.From.Add(time.Duration(int64(i)*g.Step) * time.Millisecond).UTC().Format(time.RFC3339)
					_ = w.Write([]string{when, cell(l.Name), strconv.FormatFloat(*v, 'f', -1, 64)})
				}
			}
		}
		w.Flush()
		return w.Error()
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "DEVICE\tU\tLAST\tLOWEST\tAVERAGE\tHIGHEST")
	for _, l := range g.Devices {
		if s := course(l.Values, unit); s != "" {
			fmt.Fprintf(w, "%s\t%s\t%s\n", visible(l.Name), whole64(l.Unit), s)
		}
	}
	return w.Flush()
}

func whole64(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}
