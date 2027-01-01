package main

// RMA: parts and devices that go back to their maker.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/kanggu12/dcimsum/internal/hwparts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/prose"
)

const rmaUsage = `Usage:
  dcimsum rma [list] [TEXT] [--open] [--closed] [--late] [--out FILE.csv|FILE.xlsx] [--json]
                                        the parts and devices that go back to their maker; TEXT is a
                                        vendor, a number, a device or a serial number
  dcimsum rma parts DEVICE [--json]     the parts of a device with their serial numbers, those that are
                                        not well first
  dcimsum rma add DEVICE --vendor WHO [--serial SERIAL ...] [--fault TEXT] [--evidence TEXT]
                  [--kind KIND] [--spare PART] [--ship-to ADDRESS] [--contact WHO] [--note TEXT]
                                        write one down for the parts with these serial numbers, or for
                                        the whole device; --kind is advance (the new part comes
                                        first), repair, onsite or credit, --evidence the lines of a
                                        log that show the fault, and --spare the spare part that was
                                        put in meanwhile
  dcimsum rma show RMA [--json]         one with its steps, its items and its notes
  dcimsum rma sheet RMA [--out FILE.csv|FILE.xlsx]
                                        the statement for the vendor, as text for a mail or as a file
  dcimsum rma step RMA STEP [--on DAY] [--case NO] [--number NO] [--due DAY] [--carrier WHO]
                  [--tracking NO] [--new-serial SERIAL ...] [--put-spares] [--outcome HOW] [--note TEXT]
                                        a step is done: requested, approved, sent, received or closed
  dcimsum rma note RMA TEXT             write down what was said
  dcimsum rma delete RMA

An RMA is named by its number, by the vendor's number for the case, or by its id here (#4).
`

// rmaNamed finds a return by one of its numbers.
func (c *apiClient) rmaNamed(name string) (*model.RMA, error) {
	name = strings.TrimSpace(name)
	list, _, err := everyOf[model.RMA](c, "/rmas", url.Values{}, 5000)
	if err != nil {
		return nil, err
	}
	var found []model.RMA
	for _, r := range list {
		if name != "" && ("#"+strconv.FormatInt(r.ID, 10) == name || strings.EqualFold(r.RMANumber, name) || strings.EqualFold(r.CaseNumber, name) || strings.EqualFold(r.Name, name)) {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no RMA has the number %q (dcimsum rma lists them)", name)
	case 1:
		var one model.RMA
		_, err := c.do(http.MethodGet, "/rmas/"+strconv.FormatInt(found[0].ID, 10), nil, &one)
		return &one, err
	}
	var ids []string
	for _, r := range found {
		ids = append(ids, "#"+strconv.FormatInt(r.ID, 10))
	}
	return nil, fmt.Errorf("%d have the number %q: say which with %s", len(found), name, strings.Join(ids, " or "))
}

// itemWords is an item in a line: what it is, of which device.
func itemWords(it model.RMAItem) string {
	what := strings.TrimSpace(strings.ReplaceAll(it.Part, "_", " ") + " " + it.Slot)
	if it.Part == hwparts.Device {
		what = ""
	}
	return strings.TrimSpace(it.DeviceName + " " + what)
}

func (c *apiClient) partsOf(id int64) ([]hwparts.Part, error) {
	var out struct {
		Parts []hwparts.Part `json:"parts"`
	}
	_, err := c.do(http.MethodGet, "/devices/"+strconv.FormatInt(id, 10)+"/parts", nil, &out)
	return out.Parts, err
}

func rmaCmd(args []string, stdout, stderr io.Writer) error {
	if asksHelp(args) {
		fmt.Fprint(stderr, rmaUsage)
		return flag.ErrHelp
	}
	what := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "list", "parts", "add", "show", "sheet", "step", "note", "delete":
			what, args = args[0], args[1:]
		}
	}
	fs := flag.NewFlagSet("dcimsum rma "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list":
		open := fs.Bool("open", false, "only those that are not closed")
		closed := fs.Bool("closed", false, "only those that are closed")
		late := fs.Bool("late", false, "only those whose old part should have been sent back by now")
		out := fs.String("out", "", "write them into this file, .csv or .xlsx")
		asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
		text, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		q := url.Values{"q": {strings.Join(text, " ")}}
		n := 0
		for state, on := range map[string]bool{"open": *open, "closed": *closed, "late": *late} {
			if on {
				q.Set("state", state)
				n++
			}
		}
		if n > 1 {
			return errors.New("--open, --closed or --late, one of them")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		if *out != "" {
			return sheetTo(c, "/rmas/export", q, *out, stdout, stderr)
		}
		list, raw, err := everyOf[model.RMA](c, "/rmas", q, 5000)
		if err != nil {
			return err
		}
		if *asJSON {
			return printItems(stdout, raw)
		}
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "#\tVENDOR\tNUMBER\tWHAT\tSERIAL\tSTAGE\tNEXT\tSEND BACK BY")
		for _, r := range list {
			number := r.RMANumber
			if number == "" {
				number = r.CaseNumber
			}
			due := ""
			if r.Owes() {
				if due = *r.ReturnDue; r.Late {
					due += " (late)"
				}
			}
			it := r.Items[0]
			words := itemWords(it)
			if len(r.Items) > 1 {
				words += " and " + strconv.Itoa(len(r.Items)-1) + " more"
			}
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, visible(r.Vendor), visible(number), visible(words), visible(it.Serial), r.Stage, r.Next, due)
		}
		if err := w.Flush(); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%d RMA\n", len(list))
		return nil
	case "parts":
		asJSON := fs.Bool("json", false, "print JSON, for scripts")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one device")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		devs, err := c.devicesNamed(names)
		if err != nil {
			return err
		}
		list, err := c.partsOf(devs[0].ID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(stdout, list)
		}
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "PART\tSLOT\tMAKER\tMODEL\tPART NUMBER\tSERIAL\tFIRMWARE\tSAYS")
		for _, p := range list {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", strings.ReplaceAll(p.Kind, "_", " "), visible(p.Slot), visible(p.Manufacturer), visible(p.Model), visible(p.PartNumber), visible(p.Serial), visible(p.Firmware), visible(p.Says))
		}
		if err := w.Flush(); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%d %s\n", len(list), plural(len(list), "part"))
		return nil
	case "add":
		return addRMA(fs, args, stdout)
	case "show":
		asJSON := fs.Bool("json", false, "print JSON, for scripts")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one RMA")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		r, err := c.rmaNamed(names[0])
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(stdout, r)
		}
		return showRMA(stdout, r)
	case "sheet":
		out := fs.String("out", "", "write it into this file, .csv or .xlsx")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one RMA")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		r, err := c.rmaNamed(names[0])
		if err != nil {
			return err
		}
		if *out != "" {
			return sheetTo(c, "/rmas/export", url.Values{"id": {strconv.FormatInt(r.ID, 10)}}, *out, stdout, stderr)
		}
		return sheetOf(stdout, r)
	case "step":
		on := fs.String("on", "", "the day of it, as 2027-03-31; today when left out")
		caseNumber := fs.String("case", "", "the vendor's number for the fault")
		number := fs.String("number", "", "the vendor's number for the return")
		due := fs.String("due", "", "the last day to send the old part back")
		carrier := fs.String("carrier", "", "who carries what is sent or received")
		tracking := fs.String("tracking", "", "its tracking number")
		var serials mapFlags
		fs.Var(&serials, "new-serial", "the serial number of what came, in the order of the items; may be given more than once")
		put := fs.Bool("put-spares", false, "with received: put back one of each spare part that was put in meanwhile")
		outcome := fs.String("outcome", "", "with closed: replaced, repaired, credited, refused or withdrawn")
		note := fs.String("note", "", "something to write down with it")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 2 {
			return errors.New("name one RMA and the step that is done")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		r, err := c.rmaNamed(names[0])
		if err != nil {
			return err
		}
		step := model.RMAStep{Step: names[1], On: *on, CaseNumber: *caseNumber, RMANumber: *number, ReturnDue: *due, Carrier: *carrier, Tracking: *tracking, NewSerials: serials, PutSpares: *put, Outcome: *outcome, Note: *note}
		if err := c.sendStep(r, step, stdout); err != nil {
			return err
		}
		return nil
	case "note":
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) < 2 {
			return errors.New("name one RMA, and say what to write down")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		r, err := c.rmaNamed(names[0])
		if err != nil {
			return err
		}
		_, err = c.do(http.MethodPost, "/rmas/"+strconv.FormatInt(r.ID, 10)+"/notes", map[string]any{"text": strings.Join(names[1:], " ")}, nil)
		return err
	case "delete":
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one RMA")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		r, err := c.rmaNamed(names[0])
		if err != nil {
			return err
		}
		if _, err := c.ask(http.MethodDelete, "/rmas/"+strconv.FormatInt(r.ID, 10), r.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is deleted.\n", visible(r.Name))
	}
	return nil
}

func (c *apiClient) sendStep(r *model.RMA, step model.RMAStep, stdout io.Writer) error {
	var out model.RMA
	if _, err := c.ask(http.MethodPost, "/rmas/"+strconv.FormatInt(r.ID, 10)+"/steps", r.Version, step, &out); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %s.", visible(out.Name), out.Stage)
	if out.Next != "" {
		fmt.Fprintf(stdout, " Next: %s.", out.Next)
	}
	fmt.Fprintln(stdout)
	return nil
}

// addRMA writes a return down, for parts of a device or for the whole of it.
func addRMA(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	vendor := fs.String("vendor", "", "who it goes to")
	kind := fs.String("kind", "advance", "advance, repair, onsite or credit")
	var serials mapFlags
	fs.Var(&serials, "serial", "the serial number of a part; may be given more than once")
	fault := fs.String("fault", "", "what is wrong with it")
	evidence := fs.String("evidence", "", "what shows it: the lines of a log, a reading")
	spareName := fs.String("spare", "", "the spare part that was put in meanwhile: one of each is taken out of its room")
	shipTo := fs.String("ship-to", "", "the address that the new part goes to")
	contact := fs.String("contact", "", "who asks for it, with telephone and mail")
	note := fs.String("note", "", "what the statement says besides")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 || *vendor == "" {
		return errors.New("name one device, and say with --vendor who it goes to")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	devs, err := c.devicesNamed(names)
	if err != nil {
		return err
	}
	in := struct {
		model.RMAInput
		TakeSpares bool `json:"take_spares,omitempty"`
	}{RMAInput: model.RMAInput{Vendor: *vendor, Kind: *kind, ShipTo: *shipTo, Contact: *contact, Note: *note}, TakeSpares: *spareName != ""}
	var spareID *int64
	if *spareName != "" {
		p, err := c.spareNamed(*spareName, "")
		if err != nil {
			return err
		}
		spareID = &p.ID
	}
	id := devs[0].ID
	if len(serials) == 0 {
		in.Items = append(in.Items, model.RMAItem{DeviceID: &id, Part: hwparts.Device, Fault: *fault, Evidence: *evidence, SpareID: spareID})
	} else {
		parts, err := c.partsOf(id)
		if err != nil {
			return err
		}
		for _, s := range serials {
			it := model.RMAItem{DeviceID: &id, Part: hwparts.Other, Serial: s, Fault: *fault, Evidence: *evidence, SpareID: spareID}
			if i := slices.IndexFunc(parts, func(p hwparts.Part) bool { return hwparts.Same(p.Serial, s) }); i >= 0 {
				p := parts[i]
				it.Part, it.Slot, it.Manufacturer, it.Model, it.PartNumber, it.Serial, it.Firmware = p.Kind, p.Slot, p.Manufacturer, p.Model, p.PartNumber, p.Serial, p.Firmware
			}
			in.Items = append(in.Items, it)
		}
	}
	var out model.RMA
	if _, err := c.do(http.MethodPost, "/rmas", in, &out); err != nil {
		return err
	}
	for _, it := range out.Items {
		fmt.Fprintf(stdout, "%s: %s %s\n", visible(out.Name), visible(itemWords(it)), visible(it.Serial))
	}
	return nil
}

// showRMA prints a return.
func showRMA(stdout io.Writer, r *model.RMA) error {
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "RMA\t%s\nKind\t%s\n", visible(r.Name), r.Kind)
	in := r.RMAInput
	for _, s := range r.Steps {
		mark := ""
		if s == r.Next {
			mark = "next"
		}
		on := map[string]*string{model.RMARequested: in.RequestedOn, model.RMAApproved: in.ApprovedOn, model.RMASent: in.SentOn, model.RMAReceived: in.ReceivedOn, model.RMAClosed: in.ClosedOn}[s]
		if on != nil {
			mark = *on
		}
		fmt.Fprintf(w, "%s\t%s\n", strings.ToUpper(s[:1])+s[1:], mark)
	}
	for _, line := range [][2]string{{"Send back by", day(r.ReturnDue)}, {"Case", r.CaseNumber}, {"Number", r.RMANumber}, {"Contract", r.Contract}, {"Sent with", strings.TrimSpace(r.SentCarrier + " " + r.SentTracking)},
		{"Received with", strings.TrimSpace(r.ReceivedCarrier + " " + r.ReceivedTracking)}, {"Outcome", r.Outcome}, {"Note", r.Note}} {
		if line[1] != "" {
			fmt.Fprintf(w, "%s\t%s\n", line[0], visible(line[1]))
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(stdout)
	w = tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "WHAT\tMODEL\tSERIAL\tNEW SERIAL\tIN THE DEVICE\tFAULT")
	for _, it := range r.Items {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", visible(itemWords(it)), visible(strings.TrimSpace(it.Manufacturer+" "+it.Model)), visible(it.Serial), visible(it.NewSerial), it.Found, inWords(it.Fault))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	for i, n := range r.Notes {
		if i == 0 {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintf(stdout, "%s  %s: %s\n", when(n.At.Time().UTC().Format("2006-01-02T15:04:05Z")), visible(n.Actor), inWords(n.Text))
	}
	return nil
}

// sheetTo writes what an operation gives as a sheet into a file, whose name says which kind.
func sheetTo(c *apiClient, path string, q url.Values, out string, stdout, stderr io.Writer) error {
	for k, v := range q {
		if v[0] == "" {
			q.Del(k)
		}
	}
	q.Set("format", "csv")
	if strings.HasSuffix(strings.ToLower(out), ".xlsx") {
		q.Set("format", "xlsx")
	}
	return download(c, path+"?"+q.Encode(), out, stdout, stderr, func(b []byte) []byte { return []byte(visibleText(string(b))) })
}

// sheetOf prints the statement for the vendor, a line for each thing they ask for: what the page's statement has.
func sheetOf(stdout io.Writer, r *model.RMA) error {
	say := func(label, text string) {
		if text != "" {
			// An address has lines of its own, each set under the first.
			fmt.Fprintf(stdout, "%-16s %s\n", label+":", strings.ReplaceAll(text, "\n", "\n"+strings.Repeat(" ", 17)))
		}
	}
	say("To", r.Vendor)
	say("Case", r.CaseNumber)
	say("RMA", r.RMANumber)
	say("Kind", map[string]string{"advance": "advance replacement", "repair": "return and repair", "onsite": "on-site replacement", "credit": "return for credit"}[r.Kind])
	say("Contract", r.Contract)
	// The statement goes out before it is asked for, and is of the day it is written.
	on := day(r.RequestedOn)
	if on == "" {
		on = time.Now().Format(time.DateOnly)
	}
	say("Date", on)
	say("Contact", r.Contact)
	say("Vendor contact", r.VendorContact)
	if r.Kind != "credit" {
		say("Ship to", r.ShipTo)
	}
	if r.Kind != "onsite" {
		say("Return to", r.ReturnTo)
	}
	for i, it := range r.Items {
		fmt.Fprintf(stdout, "\nItem %d\n", i+1)
		say("Device", strings.TrimSpace(it.DeviceName+" "+it.DeviceModel))
		say("Device serial", it.DeviceSerial)
		say("Asset tag", it.AssetTag)
		say("Stands at", it.Place)
		say("Warranty until", day(it.WarrantyEnds))
		if it.Part != hwparts.Device {
			say("Part", strings.TrimSpace(strings.ReplaceAll(it.Part, "_", " ")+" "+it.Slot))
			say("Model", strings.TrimSpace(it.Manufacturer+" "+it.Model))
			say("Part number", it.PartNumber)
			say("Serial number", it.Serial)
		}
		say("Firmware", it.Firmware)
		say("Fault", prose.Text(it.Fault))
		say("Evidence", prose.Text(it.Evidence))
	}
	if r.Note != "" {
		fmt.Fprintf(stdout, "\n%s\n", prose.Text(r.Note))
	}
	return nil
}
