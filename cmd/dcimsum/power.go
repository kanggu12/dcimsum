package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

// orders are the words of "dcimsum power", the order each gives, and what it does, as the
// question before it says.
var orders = map[string]struct {
	action, does string
	// forced asks for the name, not only for a yes: nothing on the machine is saved first.
	forced bool
	// ends is an order that ends the work of whoever is signed in.
	ends bool
}{
	"on":            {"on", "Turn on", false, false},
	"off":           {"shutdown", "Shut down the operating system and turn off", false, true},
	"restart":       {"restart", "Restart the operating system", false, true},
	"force-off":     {"force_off", "Cut the power, without shutting down the operating system", true, true},
	"force-restart": {"force_restart", "Reset, without shutting down the operating system", true, true},
	"bmc-restart":   {"bmc_restart", "Restart the BMC (the machine goes on running)", false, false},
}

// powerAction is the part of an order the command line shows.
type powerAction struct {
	Device string `json:"device_name"`
	Action string `json:"action"`
	State  string `json:"state"`
	Before string `json:"power_before"`
	After  string `json:"power_after"`
	Class  string `json:"error_class"`
	Detail string `json:"error_detail"`
	JobID  *int64 `json:"job_id"`
	// Via is bmc, or outlets and outlet for one switched at PDUs, whose end the PDU confirmed.
	Via    string `json:"via,omitempty"`
	Outlet string `json:"outlet,omitempty"`
}

// powerState is what a BMC says now.
type powerState struct {
	Device      string `json:"device_name"`
	Power       string `json:"power"`
	BootDevice  string `json:"boot_device"`
	BootAlways  bool   `json:"boot_always"`
	Identify    string `json:"identify"`
	Source      string `json:"source"`
	ErrorClass  string `json:"error_class"`
	ErrorDetail string `json:"error_detail"`
}

// powerCmd turns devices on and off and restarts them, or asks their BMCs how they are.
func powerCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum power", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rack := fs.String("rack", "", "every device with a BMC in this rack but planned ones, besides those named")
	room := fs.String("room", "", "the rack's room, when racks of two rooms have the name")
	yes := fs.Bool("yes", false, "do not ask")
	noWait := fs.Bool("no-wait", false, "do not wait for the result; print the job")
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	// The devices' nodes in their clusters (ops.go), and the outlets of PDUs (outlets.go).
	nodes := addNodeFlags(fs)
	way := addWayFlags(fs)
	words, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	const takes = "power takes status, on, off, restart, force-off, force-restart, bmc-restart or put-back, and then the devices"
	if len(words) == 0 {
		return errors.New(takes)
	}
	order, known := orders[words[0]]
	if !known && words[0] != "status" && words[0] != "put-back" {
		return fmt.Errorf("%s; %q is none of them", takes, words[0])
	}
	if len(words) == 1 && *rack == "" {
		return errors.New("name the devices, or give --rack")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	devs, err := c.pick(words[1:], *rack, *room)
	if err != nil {
		return err
	}
	if words[0] == "status" {
		return c.powerStatus(devs, *asJSON, stdout)
	}
	if words[0] == "put-back" {
		if !*yes {
			if err := confirm(stdin, stderr, "Put back into work the nodes that dcimsum took out", devs, false); err != nil {
				return err
			}
		}
		return c.putBack(devs, stdout, stderr)
	}
	body := nodes.body(order.action)
	if err := way.add(body, devs); err != nil {
		return err
	}
	if !*yes {
		if order.ends {
			c.signedIn(devs, stderr)
			c.nodes(devs, stderr)
		}
		if *way.outlets {
			c.outlets(devs, stderr)
		}
		if err := confirm(stdin, stderr, order.does, devs, order.forced); err != nil {
			return err
		}
	}
	return c.order(devs, body, *noWait, *asJSON, stdout, stderr)
}

// bootCmd sets what a device starts from.
func bootCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum boot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	always := fs.Bool("always", false, "at every start from now on, not only the next")
	yes := fs.Bool("yes", false, "do not ask")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	words, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	devices := []string{"none", "network", "disk", "cd", "bios"}
	if len(words) != 2 || !slices.Contains(devices, words[1]) {
		return fmt.Errorf("boot takes a device's name and one of %s", strings.Join(devices, ", "))
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	devs, err := c.pick(words[:1], "", "")
	if err != nil {
		return err
	}
	does := "Start from " + words[1] + " the next time"
	switch {
	case words[1] == "none":
		does = "Start as the machine itself is set to"
	case *always:
		does = "Start from " + words[1] + " every time"
	}
	if !*yes {
		if err := confirm(stdin, stderr, does, devs, false); err != nil {
			return err
		}
	}
	return c.order(devs, map[string]any{"action": "boot", "boot_device": words[1], "boot_always": *always && words[1] != "none"}, false, *asJSON, stdout, stderr)
}

// identifyCmd switches the light that tells a machine from its neighbours.
func identifyCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum identify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	yes := fs.Bool("yes", false, "do not ask")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	words, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 2 || words[1] != "on" && words[1] != "off" {
		return errors.New("identify takes a device's name, and on or off")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	devs, err := c.pick(words[:1], "", "")
	if err != nil {
		return err
	}
	if !*yes {
		if err := confirm(stdin, stderr, "Turn the identify light "+words[1], devs, false); err != nil {
			return err
		}
	}
	return c.order(devs, map[string]any{"action": "identify_" + words[1]}, false, *asJSON, stdout, stderr)
}

// pick finds the devices named, and those of a rack that have a BMC.
func (c *apiClient) pick(names []string, rack, room string) ([]mounted, error) {
	var out []mounted
	if len(names) > 0 {
		var err error
		if out, err = c.devicesNamed(names); err != nil {
			return nil, err
		}
	}
	if rack == "" {
		return out, nil
	}
	in, err := c.inRack(rack, room)
	if err != nil {
		return nil, err
	}
	for _, d := range in {
		// A planned device is not there yet, and one without a BMC has nothing to ask. Named
		// beside its rack, it is still one device.
		if d.Status != "planned" && d.BMCAddress != nil && *d.BMCAddress != "" && !slices.ContainsFunc(out, func(o mounted) bool { return o.ID == d.ID }) {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no device in rack %q has a BMC", rack)
	}
	return out, nil
}

// signedIn says who was signed in to the devices when they were last collected, where anybody was.
func (c *apiClient) signedIn(devs []mounted, stderr io.Writer) {
	ids := make([]int64, len(devs))
	names := map[int64]string{}
	for i, d := range devs {
		ids[i], names[d.ID] = d.ID, visible(d.Name)
	}
	var page struct {
		Items []struct {
			DeviceID   int64     `json:"device_id"`
			Users      []string  `json:"users"`
			ObservedAt time.Time `json:"observed_at"`
		} `json:"items"`
	}
	if _, err := c.do(http.MethodPost, "/power/signed-in", map[string]any{"device_ids": ids}, &page); err != nil {
		// Not a reason to refuse the order: a server of an earlier version does not know the question.
		fmt.Fprintf(stderr, "Who is signed in is not known: %v\n", err)
		return
	}
	for _, d := range page.Items {
		if len(d.Users) > 0 {
			fmt.Fprintf(stderr, "%s has %d signed in as of %s: %s\n", names[d.DeviceID], len(d.Users), d.ObservedAt.Local().Format("2006-01-02 15:04"), visible(strings.Join(d.Users, ", ")))
		}
	}
}

// confirm shows what is about to happen to which devices and asks. One device that is not
// forced takes a yes; anything more takes the device's name, or how many there are, typed out.
func confirm(stdin io.Reader, stderr io.Writer, does string, devs []mounted, forced bool) error {
	names := make([]string, len(devs))
	for i, d := range devs {
		names[i] = visible(d.Name)
	}
	fmt.Fprintf(stderr, "%s:\n  %s\n", does, strings.Join(names, "\n  "))
	want, ask := "", "Go on? [y/N] "
	switch {
	case len(devs) > 1:
		want = strconv.Itoa(len(devs))
		ask = "Type how many devices that is to go on: "
	case forced:
		want = devs[0].Name
		ask = "Type the device's name to go on: "
	}
	fmt.Fprint(stderr, ask)
	line, err := bufio.NewReader(stdin).ReadString('\n')
	line = strings.TrimSpace(line)
	if err != nil && line == "" {
		fmt.Fprintln(stderr)
		return errors.New("nobody answered, so nothing was done (--yes goes on without asking)")
	}
	if want == "" && (strings.EqualFold(line, "y") || strings.EqualFold(line, "yes")) || want != "" && strings.EqualFold(line, want) {
		return nil
	}
	return errors.New("nothing was done")
}

// powerStatus asks the BMCs of devices how they are, a few at a time.
func (c *apiClient) powerStatus(devs []mounted, asJSON bool, stdout io.Writer) error {
	list := make([]powerState, len(devs))
	errs := make([]error, len(devs))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, d := range devs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			_, errs[i] = c.do(http.MethodGet, "/devices/"+strconv.FormatInt(d.ID, 10)+"/power", nil, &list[i])
			list[i].Device = d.Name
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if asJSON {
		return printJSON(stdout, list)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tPOWER\tNEXT START\tLIGHT\tPROTOCOL\tPROBLEM")
	failed := 0
	for _, s := range list {
		boot := s.BootDevice
		if boot != "" && boot != "none" {
			boot += " (once)"
			if s.BootAlways {
				boot = s.BootDevice + " (always)"
			}
		}
		if s.ErrorClass != "" {
			failed++
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", visible(s.Device), strings.ReplaceAll(visible(or(s.Power, "not known")), "_", " "), visible(boot), visible(s.Identify), visible(s.Source), visible(s.ErrorDetail))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d could not be read", failed, len(list))
	}
	return nil
}

func or(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

// results are the ends of an order in words.
var results = map[string]string{
	"already":     "it was that way already, nothing was sent",
	"confirmed":   "done, the BMC shows it",
	"sent":        "sent, but the change was not seen",
	"failed":      "failed",
	"canceled":    "canceled, nothing was sent",
	"interrupted": "interrupted, as the server stopped",
}

// order gives an order, waits for its end unless told not to, and says what became of each
// device.
func (c *apiClient) order(devs []mounted, body map[string]any, noWait, asJSON bool, stdout, stderr io.Writer) error {
	ids := make([]int64, len(devs))
	for i, d := range devs {
		ids[i] = d.ID
	}
	body["device_ids"] = ids
	var job struct {
		JobID int64 `json:"job_id"`
	}
	if _, err := c.do(http.MethodPost, "/power", body, &job); err != nil {
		return err
	}
	if noWait {
		if asJSON {
			return printJSON(stdout, job)
		}
		fmt.Fprintf(stdout, "Job %d.\n", job.JobID)
		return nil
	}
	fmt.Fprintf(stderr, "Job %d is at work; it goes on when this command is stopped.\n", job.JobID)
	for {
		var j struct {
			State string `json:"state"`
		}
		if _, err := c.do(http.MethodGet, "/jobs/"+strconv.FormatInt(job.JobID, 10), nil, &j); err != nil {
			return err
		}
		if j.State != "queued" && j.State != "running" {
			break
		}
		time.Sleep(waitPause)
	}
	list := []powerAction{}
	for {
		var page struct {
			Items []powerAction `json:"items"`
			Total int           `json:"total"`
		}
		if _, err := c.do(http.MethodGet, "/power/actions?limit=1000&job_id="+strconv.FormatInt(job.JobID, 10)+"&offset="+strconv.Itoa(len(list)), nil, &page); err != nil {
			return err
		}
		list = append(list, page.Items...)
		if len(page.Items) == 0 || len(list) >= page.Total {
			break
		}
	}
	failed := 0
	for _, a := range list {
		if a.State == "failed" || a.State == "interrupted" {
			failed++
		}
	}
	if asJSON {
		if err := printJSON(stdout, list); err != nil {
			return err
		}
	} else {
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		for _, a := range list {
			text := or(results[a.State], visible(a.State))
			if a.State == "confirmed" && a.Via != "" && a.Via != "bmc" {
				text = "done, the PDU shows it"
			}
			if a.Detail != "" {
				text += ": " + visible(a.Detail)
			}
			fmt.Fprintf(w, "%s\t%s\n", visible(a.Device), text)
		}
		if err := w.Flush(); err != nil {
			return err
		}
		// What the job did besides switching, as taking nodes out of work (ops.go).
		if err := c.steps(job.JobID, devs, stdout); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d failed", failed, len(list))
	}
	return nil
}

// waitPause is the time between two looks at a job; tests shorten it.
var waitPause = time.Second
