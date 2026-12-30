package main

// Devices that leave: which way, when, and what was done with their disks.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/kanggu12/dcimsum/internal/model"
)

const disposalsUsage = `Usage:
  dcimsum disposals [list] [TEXT] [--open] [--done] [--from DAY] [--to DAY]
                   [--out FILE.csv|FILE.xlsx [--disks]] [--json]
                                        the devices that are to leave and those that have left, with
                                        --from and --to those that left on these days or between;
                                        TEXT is also found in the serial numbers of their disks, and
                                        --disks writes a row for each disk
  dcimsum disposals show NAME [--json]  what one was, how it leaves and what was done with its disks
  dcimsum disposals add DEVICE ... [--way WAY] [--on DAY] [--to WHO] [--note TEXT]
                                        write down that devices are to leave: recycled (when nothing is
                                        said), sold, donated, returned, destroyed or other
  dcimsum disposals erase NAME --how HOW [--disk SERIAL ...] [--on DAY] [--by WHO] [--certificate NO]
                                        what was done with its disks, or with those of these serial
                                        numbers: wiped, crypto, degaussed, destroyed, removed or none.
                                        It is of today without --on
  dcimsum disposals finish NAME ... [--on DAY] [--to WHO] [--by WHO] [--document NO] [--keep] [--yes]
                                        they have left: their devices are taken off the record with
                                        their cables, and these records stay; --keep leaves the devices
  dcimsum disposals delete NAME         delete the record, and leave the device as it is

A disposal is named by its device's name or by its number (#4).
`

// disposalNamed finds a disposal by the name of its device or its number; one that is still to leave goes first.
func (c *apiClient) disposalNamed(name string) (*model.Disposal, error) {
	name = strings.TrimSpace(name)
	list, _, err := everyOf[model.Disposal](c, "/disposals", url.Values{}, 5000)
	if err != nil {
		return nil, err
	}
	var found []model.Disposal
	for _, d := range list {
		if "#"+strconv.FormatInt(d.ID, 10) == name {
			found = []model.Disposal{d}
			break
		}
		// The open ones come first, and one that is open is meant before those that have left.
		if strings.EqualFold(d.Name, name) && (len(found) == 0 || found[0].DoneOn != nil) {
			found = append(found, d)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no disposal is named %q (dcimsum disposals lists them)", name)
	case 1:
		var one model.Disposal
		_, err := c.do(http.MethodGet, "/disposals/"+strconv.FormatInt(found[0].ID, 10), nil, &one)
		return &one, err
	}
	var numbers []string
	for _, d := range found {
		numbers = append(numbers, "#"+strconv.FormatInt(d.ID, 10))
	}
	return nil, fmt.Errorf("%d devices named %q have left: say which with %s", len(found), name, strings.Join(numbers, " or "))
}

// bytesOf writes a size as people say it of a disk.
func bytesOf(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n >= 1e12:
		return strconv.FormatFloat(float64(n)/1e12, 'f', 2, 64) + " TB"
	}
	return strconv.FormatFloat(float64(n)/1e9, 'f', 0, 64) + " GB"
}

func disposalsCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if asksHelp(args) {
		fmt.Fprint(stderr, disposalsUsage)
		return flag.ErrHelp
	}
	what := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "list", "show", "add", "erase", "finish", "delete":
			what, args = args[0], args[1:]
		}
	}
	fs := flag.NewFlagSet("dcimsum disposals "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list":
		open := fs.Bool("open", false, "only those that are still to leave")
		done := fs.Bool("done", false, "only those that have left")
		from := fs.String("from", "", "only those that left on this day or after it, as 2027-01-01")
		to := fs.String("to", "", "only those that left on this day or before it")
		out := fs.String("out", "", "write them into this file, .csv or .xlsx")
		disks := fs.Bool("disks", false, "with --out: a row for each disk, with what was done with it")
		asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
		text, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if *open && *done {
			return errors.New("--open or --done, not both")
		}
		if *disks && *out == "" {
			return errors.New("--disks goes with --out")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		q := url.Values{"q": {strings.Join(text, " ")}}
		if *open {
			q.Set("state", "open")
		}
		if *done {
			q.Set("state", "done")
		}
		for k, v := range map[string]string{"from": *from, "to": *to} {
			if v != "" {
				q.Set(k, v)
			}
		}
		if *out != "" {
			if *disks {
				q.Set("rows", "disks")
			}
			return sheetTo(c, "/disposals/export", q, *out, stdout, stderr)
		}
		list, raw, err := everyOf[model.Disposal](c, "/disposals", q, 5000)
		if err != nil {
			return err
		}
		if *asJSON {
			return printItems(stdout, raw)
		}
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "#\tNAME\tMODEL\tSERIAL\tWAY\tPLANNED\tLEFT\tDISKS\tTO")
		for _, d := range list {
			disks := strconv.FormatInt(d.DiskCount-d.Unerased, 10) + "/" + strconv.FormatInt(d.DiskCount, 10)
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", d.ID, visible(d.Name), visible(strings.TrimSpace(d.Manufacturer+" "+d.Model)), visible(d.Serial), d.Way, day(d.PlannedOn), day(d.DoneOn), disks, visible(d.Receiver))
		}
		if err := w.Flush(); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%d %s\n", len(list), plural(len(list), "disposal"))
		return nil
	case "show":
		asJSON := fs.Bool("json", false, "print JSON, for scripts")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one disposal")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		d, err := c.disposalNamed(names[0])
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(stdout, d)
		}
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		for _, line := range [][2]string{{"Device", d.Name}, {"Model", strings.TrimSpace(d.Manufacturer + " " + d.Model)}, {"Serial number", d.Serial}, {"Asset tag", d.AssetTag}, {"Place", d.Place}, {"Bought", day(d.BoughtOn)},
			{"Way", d.Way}, {"Planned", day(d.PlannedOn)}, {"Left", day(d.DoneOn)}, {"To", d.Receiver}, {"Document", d.Document}, {"Handed over by", d.DoneBy}, {"Note", d.Note}} {
			if line[1] != "" {
				fmt.Fprintf(w, "%s\t%s\n", line[0], visible(line[1]))
			}
		}
		if err := w.Flush(); err != nil {
			return err
		}
		if d.Disks == nil || len(*d.Disks) == 0 {
			return nil
		}
		fmt.Fprintln(stdout)
		w = tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "DISK\tMODEL\tSERIAL\tSIZE\tERASED\tON\tBY\tCERTIFICATE")
		for _, k := range *d.Disks {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", visible(k.Name), visible(k.Model), visible(k.Serial), bytesOf(k.SizeBytes), k.Erased, day(k.ErasedOn), visible(k.ErasedBy), visible(k.Certificate))
		}
		return w.Flush()
	case "add":
		way := fs.String("way", "recycled", "recycled, sold, donated, returned, destroyed or other")
		on := fs.String("on", "", "the day they are to leave, as 2027-03-31")
		to := fs.String("to", "", "who gets them")
		note := fs.String("note", "", "a line about it")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			return errors.New("name the devices that are to leave")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		devs, err := c.devicesNamed(names)
		if err != nil {
			return err
		}
		ids := make([]int64, len(devs))
		for i, d := range devs {
			ids[i] = d.ID
		}
		body := map[string]any{"device_ids": ids, "way": *way, "receiver": *to, "note": *note}
		if *on != "" {
			body["planned_on"] = *on
		}
		var out struct {
			Items []model.Disposal `json:"items"`
		}
		if _, err := c.do(http.MethodPost, "/disposals/batch", body, &out); err != nil {
			return err
		}
		for _, d := range out.Items {
			fmt.Fprintf(stdout, "#%d %s is to leave, with %d %s.\n", d.ID, visible(d.Name), d.DiskCount, plural(int(d.DiskCount), "disk"))
		}
		return nil
	case "erase":
		how := fs.String("how", "", "wiped, crypto, degaussed, destroyed, removed or none")
		var serials mapFlags
		fs.Var(&serials, "disk", "the serial number of a disk; may be given more than once, all of them when left out")
		on := fs.String("on", "", "the day it was done, as 2027-03-31")
		by := fs.String("by", "", "who did it")
		certificate := fs.String("certificate", "", "the number of the paper that says so")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 || *how == "" {
			return errors.New("name one disposal, and say --how its disks were erased")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		d, err := c.disposalNamed(names[0])
		if err != nil {
			return err
		}
		if d.Disks == nil || len(*d.Disks) == 0 {
			return fmt.Errorf("no disks are on record of %s", visible(d.Name))
		}
		n := 0
		left := map[string]bool{}
		for _, s := range serials {
			left[strings.ToLower(s)] = true
		}
		for i := range *d.Disks {
			k := &(*d.Disks)[i]
			if len(serials) > 0 && !left[strings.ToLower(k.Serial)] {
				continue
			}
			delete(left, strings.ToLower(k.Serial))
			// Something else was done with it than what is written: without a day, the server says today.
			if k.Erased != *how {
				k.ErasedOn = nil
			}
			if *on != "" {
				k.ErasedOn = on
			}
			k.Erased, n = *how, n+1
			if *by != "" {
				k.ErasedBy = *by
			}
			if *certificate != "" {
				k.Certificate = *certificate
			}
		}
		for s := range left {
			return fmt.Errorf("%s has no disk %q", visible(d.Name), s)
		}
		if _, err := c.ask(http.MethodPut, "/disposals/"+strconv.FormatInt(d.ID, 10), d.Version, d.DisposalInput, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%d %s of %s: %s.\n", n, plural(n, "disk"), visible(d.Name), *how)
		return nil
	case "finish":
		on := fs.String("on", "", "the day they left, as 2027-03-31; today when left out")
		to := fs.String("to", "", "who got them")
		by := fs.String("by", "", "who handed them over")
		document := fs.String("document", "", "the number of the paper they gave for them")
		keep := fs.Bool("keep", false, "leave the devices on record")
		yes := fs.Bool("yes", false, "do not ask")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			return errors.New("name the disposals of the devices that have left")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var items []map[string]any
		var devs []mounted
		for _, name := range names {
			d, err := c.disposalNamed(name)
			if err != nil {
				return err
			}
			items = append(items, map[string]any{"id": d.ID, "version": d.Version})
			if d.DeviceID != nil && !*keep {
				devs = append(devs, mounted{device: device{ID: *d.DeviceID, Name: d.Name}})
			}
		}
		if len(devs) > 0 && !*yes {
			if err := confirm(stdin, stderr, "These devices are taken off the record, with their cables and what was collected of them", devs, false); err != nil {
				return err
			}
		}
		body := map[string]any{"items": items, "receiver": *to, "done_by": *by, "document": *document, "keep_devices": *keep, "with_cables": true}
		if *on != "" {
			body["done_on"] = *on
		}
		var out struct {
			Items []model.Disposal `json:"items"`
		}
		if _, err := c.do(http.MethodPost, "/disposals/finish", body, &out); err != nil {
			return err
		}
		for _, d := range out.Items {
			fmt.Fprintf(stdout, "%s left on %s.\n", visible(d.Name), day(d.DoneOn))
		}
		return nil
	case "delete":
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one disposal")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		d, err := c.disposalNamed(names[0])
		if err != nil {
			return err
		}
		if _, err := c.ask(http.MethodDelete, "/disposals/"+strconv.FormatInt(d.ID, 10), d.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "The disposal of %s is deleted.\n", visible(d.Name))
	}
	return nil
}
