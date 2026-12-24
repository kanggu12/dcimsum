package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The definitions of SNMP devices that no maker's list fits, which the Access page shows as well: what each
// object of such a device is, tried on one, and kept in a small file for another installation.

const snmpUsage = `Usage:
  dcimsum snmp list [--json]            the definitions of devices that dcimsum has no list for
  dcimsum snmp facts [--json]           what an object of a device can be in one, with its unit and
                                        the words of a state
  dcimsum snmp walk DEVICE OID [--after OID] [--json]
                                        what a device answers below a place in its tree, 200 values
                                        at a time; 1.3.6.1.4.1 is where makers have their own
  dcimsum snmp try DEVICE NAME | --file FILE [--json]
                                        ask a device for what a definition names, and show what came
                                        back beside each entry; nothing is stored
  dcimsum snmp export NAME [--out FILE] write one as a file
  dcimsum snmp import FILE [--replace]  take one in from a file; --replace the one of the same name
  dcimsum snmp pick NAME DEVICE...      read these devices by it, whatever their sysObjectID says
  dcimsum snmp unpick NAME DEVICE...    read these devices by it no longer
  dcimsum snmp remove NAME [--yes]      delete one
`

// snmpFile is a definition as a file has it: without the devices, which another installation has not.
type snmpFile struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	ObjectID    string            `json:"object_id,omitempty"`
	Entries     []model.SNMPEntry `json:"entries"`
}

func snmpCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("snmp", snmpUsage, args, stdout)
	if err != nil {
		return err
	}
	l := newLook("snmp "+what, stdout, stderr)
	switch what {
	case "list":
		return snmpList(l, rest)
	case "facts":
		return snmpFacts(l, rest)
	case "walk":
		return snmpWalk(l, rest)
	case "try":
		return snmpTry(l, rest, stdin)
	}
	fs := flag.NewFlagSet("dcimsum snmp "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "export":
		return snmpExport(fs, rest, stdout)
	case "import":
		return snmpImport(fs, rest, stdin, stdout)
	case "pick", "unpick":
		return snmpPick(fs, what == "pick", rest, stdout)
	case "remove":
		return snmpRemove(fs, rest, stdin, stdout, stderr)
	}
	return fmt.Errorf("snmp has no %q\n\n%s", what, strings.TrimRight(snmpUsage, "\n"))
}

// definitionNamed is the definition of a name.
func (c *apiClient) definitionNamed(name string) (*model.SNMPDefinition, error) {
	list, _, err := listOf[model.SNMPDefinition](c, "/snmp/definitions")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Name, strings.TrimSpace(name)) {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("there is no definition %q (dcimsum snmp list shows them)", name)
}

func snmpList(l *look, args []string) error {
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[model.SNMPDefinition](c, "/snmp/definitions")
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, d := range list {
		var picked []string
		for _, p := range d.Devices {
			picked = append(picked, p.Name)
		}
		rows = append(rows, []string{d.Name, d.ObjectID, strconv.Itoa(len(d.Entries)), strconv.FormatInt(d.Fits, 10), strings.Join(picked, ", ")})
	}
	if err := l.table([]string{"DEFINITION", "SYSOBJECTID", "ENTRIES", "FITS", "PICKED"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "definition", "definitions")
	return nil
}

func snmpFacts(l *look, args []string) error {
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	type fact struct {
		Fact   string   `json:"fact"`
		Unit   string   `json:"unit"`
		States []string `json:"states"`
		Column bool     `json:"column"`
	}
	list, raw, err := listOf[fact](c, "/snmp/facts")
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, f := range list {
		of := "one value"
		if f.Column {
			of = "a column"
		}
		rows = append(rows, []string{f.Fact, of, f.Unit, strings.Join(f.States, ", ")})
	}
	return l.table([]string{"FACT", "OF", "UNIT", "WORDS"}, rows)
}

func snmpWalk(l *look, args []string) error {
	after := l.String("after", "", "go on after this object, as the end of the answer before says")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 2 {
		return errors.New("snmp walk takes a device and a place in its tree, as 1.3.6.1.4.1")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	device, err := findDevice(c, names[0])
	if err != nil {
		return err
	}
	var got model.SNMPWalk
	if _, err := c.do(http.MethodPost, "/snmp/walk", map[string]any{"device_id": device, "oid": names[1], "after": *after}, &got); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(got)
	}
	var rows [][]string
	for _, v := range got.Values {
		rows = append(rows, []string{v.OID, v.Type, v.Value})
	}
	if err := l.table([]string{"OID", "TYPE", "VALUE"}, rows); err != nil {
		return err
	}
	l.counted(len(got.Values), "value", "values")
	if got.Next != "" {
		fmt.Fprintf(l.stderr, "There is more: --after %s goes on.\n", got.Next)
	}
	return nil
}

// tryProblems are the words for what an entry came to when it was nothing.
var tryProblems = map[string]string{
	"no_answer": "no answer", "not_there": "the device has nothing there", "no_number": "not a number", "no_word": "no word for this answer in states",
	"too_many": fmt.Sprintf("only the first %d rows are read", model.MaxSNMPRows),
}

func snmpTry(l *look, args []string, stdin io.Reader) error {
	file := l.String("file", "", "try the definition in this file instead of a stored one; - is standard input")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 2 && (*file == "" || len(names) != 1) {
		return errors.New("snmp try takes a device, and the name of a definition or --file FILE")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var entries []model.SNMPEntry
	if *file != "" {
		in, err := readDefinition(*file, stdin)
		if err != nil {
			return err
		}
		entries = in.Entries
	} else {
		d, err := c.definitionNamed(names[1])
		if err != nil {
			return err
		}
		entries = d.Entries
	}
	device, err := findDevice(c, names[0])
	if err != nil {
		return err
	}
	var got model.SNMPTryResult
	if _, err := c.do(http.MethodPost, "/snmp/try", map[string]any{"device_id": device, "entries": entries}, &got); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(got)
	}
	var rows [][]string
	for i, e := range got.Entries {
		if i >= len(entries) {
			break
		}
		var raw []string
		for _, a := range e.Answers {
			raw = append(raw, a.Value)
		}
		more := ""
		if e.Rows > len(e.Answers) {
			more = ", ..."
		}
		rows = append(rows, []string{entries[i].Fact, entries[i].OID, strconv.Itoa(e.Rows), strings.Join(raw, ", ") + more, strings.Join(e.Read, ", ") + more, tryProblems[e.Problem]})
	}
	if err := l.table([]string{"FACT", "OID", "ROWS", "ANSWERED", "READ AS", "PROBLEM"}, rows); err != nil {
		return err
	}
	if got.Error != "" {
		return errors.New(got.Error)
	}
	fmt.Fprintf(l.stderr, "%s in %d ms. A reading every few minutes asks for %s.\n", count(int64(got.Questions), "question"), got.Took, count(int64(got.Short), "value"))
	return nil
}

// readDefinition reads a definition out of a file.
func readDefinition(name string, stdin io.Reader) (*snmpFile, error) {
	text, err := fileText(name, stdin)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(strings.NewReader(text))
	d.DisallowUnknownFields()
	var in snmpFile
	if err := d.Decode(&in); err != nil {
		return nil, fmt.Errorf("%s is not a definition: %w", name, err)
	}
	return &in, nil
}

func snmpExport(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	out := fs.String("out", "", "the file to write; standard output when not given")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("snmp export takes the name of one definition")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	d, err := c.definitionNamed(names[0])
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(snmpFile{d.Name, d.Description, d.ObjectID, d.Entries}, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if *out == "" {
		_, err = stdout.Write(visibleJSON(b))
		return err
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Wrote %s.\n", *out)
	return nil
}

func snmpImport(fs *flag.FlagSet, args []string, stdin io.Reader, stdout io.Writer) error {
	replace := fs.Bool("replace", false, "put it in the place of the definition of the same name")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("snmp import takes one file; - is standard input")
	}
	in, err := readDefinition(names[0], stdin)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	body := model.SNMPDefinitionInput{Name: in.Name, Description: in.Description, ObjectID: in.ObjectID, Entries: in.Entries}
	method, path, version, did := http.MethodPost, "/snmp/definitions", int64(0), "Added"
	if *replace {
		if was, err := c.definitionNamed(in.Name); err == nil {
			// The devices that were picked for it stay with it.
			method, path, version, did = http.MethodPut, fmt.Sprintf("%s/%d", path, was.ID), was.Version, "Changed"
			body.DeviceIDs = was.DeviceIDs
		}
	}
	var got model.SNMPDefinition
	if _, err := c.ask(method, path, version, body, &got); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s %s: %s, and it fits %s.\n", did, visible(got.Name), count(int64(len(got.Entries)), "object"), count(got.Fits, "device"))
	return nil
}

func snmpPick(fs *flag.FlagSet, pick bool, args []string, stdout io.Writer) error {
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) < 2 {
		return fmt.Errorf("%s takes the name of a definition, and one device or more", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	d, err := c.definitionNamed(names[0])
	if err != nil {
		return err
	}
	in := d.SNMPDefinitionInput
	in.DeviceIDs = nil
	named := map[int64]bool{}
	for _, n := range names[1:] {
		id, err := findDevice(c, n)
		if err != nil {
			return err
		}
		if named[id] = true; pick {
			in.DeviceIDs = append(in.DeviceIDs, id)
		}
	}
	for _, id := range d.DeviceIDs {
		if !named[id] {
			in.DeviceIDs = append(in.DeviceIDs, id)
		}
	}
	var got model.SNMPDefinition
	if _, err := c.ask(http.MethodPut, "/snmp/definitions/"+strconv.FormatInt(d.ID, 10), d.Version, in, &got); err != nil {
		return err
	}
	var all []string
	for _, p := range got.Devices {
		all = append(all, visible(p.Name))
	}
	if len(all) == 0 {
		all = []string{"no device"}
	}
	fmt.Fprintf(stdout, "%s is picked for %s.\n", visible(got.Name), strings.Join(all, ", "))
	return nil
}

func snmpRemove(fs *flag.FlagSet, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	yes := fs.Bool("yes", false, "do not ask")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("snmp remove takes the name of one definition")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	d, err := c.definitionNamed(names[0])
	if err != nil {
		return err
	}
	if !*yes {
		fmt.Fprintf(stderr, "Delete the definition %s? [y/N] ", visible(d.Name))
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if line = strings.TrimSpace(line); err != nil && line == "" {
			fmt.Fprintln(stderr)
			return errors.New("nobody answered, so nothing was done (--yes goes on without asking)")
		}
		if !strings.EqualFold(line, "y") && !strings.EqualFold(line, "yes") {
			return errors.New("nothing was done")
		}
	}
	if _, err := c.ask(http.MethodDelete, "/snmp/definitions/"+strconv.FormatInt(d.ID, 10), d.Version, nil, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Deleted %s.\n", visible(d.Name))
	return nil
}
