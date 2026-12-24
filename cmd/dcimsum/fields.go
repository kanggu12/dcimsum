package main

// Custom fields: what an installation keeps of its devices and racks beside what there is a field for. Here they are
// listed and defined, and read by the commands that take --field.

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

	"github.com/kanggu12/dcimsum/internal/model"
)

// customField is a custom field as the server has it.
type customField struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
	model.CustomFieldInput
	Devices int64 `json:"devices"`
	Racks   int64 `json:"racks"`
}

// fields are all of them, in their order, with how many devices and racks have a value in each when counted is set.
func (c *apiClient) fields(counted bool) ([]customField, error) {
	path := "/fields"
	if counted {
		path += "?counts=true"
	}
	list, _, err := listOf[customField](c, path)
	return list, err
}

// fieldNamed finds one by its key, or by the name people read.
func fieldNamed(all []customField, name string) (*customField, error) {
	name = strings.TrimSpace(name)
	i := slices.IndexFunc(all, func(f customField) bool { return f.Key == name })
	if i < 0 {
		i = slices.IndexFunc(all, func(f customField) bool { return strings.EqualFold(f.Name, name) })
	}
	if i < 0 {
		return nil, fmt.Errorf("there is no custom field %q (dcimsum fields lists them)", name)
	}
	return &all[i], nil
}

// fieldSetFlag adds the flag that gives custom fields their values, and gives back what it says as the server takes
// it, for devices or for racks. A field with nothing after its = loses its value.
func fieldSetFlag(fs *flag.FlagSet) func(c *apiClient) (map[string]any, error) {
	var given wordsFlag
	fs.Var(&given, "field", "a custom field and its value, as cost_center=4711; KEY= takes the value away; may be given more than once")
	return func(c *apiClient) (map[string]any, error) {
		if len(given) == 0 {
			return nil, nil
		}
		all, err := c.fields(false)
		if err != nil {
			return nil, err
		}
		out := map[string]any{}
		for _, g := range given {
			name, text, ok := strings.Cut(g, "=")
			if !ok {
				return nil, fmt.Errorf("--field takes a key, = and a value, as cost_center=4711, not %q", g)
			}
			f, err := fieldNamed(all, name)
			if err != nil {
				return nil, err
			}
			v, wrong := f.FromText(text)
			if wrong != "" {
				return nil, fmt.Errorf("--field %s: %s %s", f.Key, f.Name, wrong)
			}
			out[f.Key] = v
		}
		return out, nil
	}
}

// fieldFilterFlag adds the flag that narrows a list by custom fields.
func fieldFilterFlag(fs *flag.FlagSet) func(q url.Values) {
	var given wordsFlag
	fs.Var(&given, "field", "only those whose custom field is so: cost_center=4711, != for any other, ~ for text in it, >= and <= for numbers and days, and KEY= for none; may be given more than once")
	return func(q url.Values) {
		for _, g := range given {
			q.Add("field", g)
		}
	}
}

// fieldLines are the values of a device or a rack as a person reads them, by the names of the fields.
func (c *apiClient) fieldLines(values model.FieldValues) ([][]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	all, err := c.fields(false)
	if err != nil {
		return nil, err
	}
	var out [][]string
	for _, f := range all {
		if v, ok := values[f.Key]; ok {
			out = append(out, []string{f.Name, fieldText(&f.CustomFieldInput, v)})
		}
	}
	return out, nil
}

// fieldText is a value with its unit; yes and no are said so.
func fieldText(f *model.CustomFieldInput, v any) string {
	if b, ok := v.(bool); ok {
		return map[bool]string{true: "yes", false: "no"}[b]
	}
	s := model.FieldString(v)
	if f.Unit != "" {
		s += " " + f.Unit
	}
	return s
}

// fieldsHelp is what the commands under fields are.
const fieldsHelp = `Usage: dcimsum fields [--json]
       dcimsum fields add KEY --name NAME [--kind KIND] [--for device,rack] [--unit UNIT]
                          [--description TEXT] [--choice VALUE]...
       dcimsum fields set KEY [the flags of add] [--rename OLD=NEW]... [--drop VALUE]... [--with-values]
       dcimsum fields order KEY...
       dcimsum fields remove KEY [--with-values]

The custom fields of devices and racks. KIND is text, number, date, choice, boolean or link. A field
is named by its key or by its name. set changes what it is told; --choice adds a value to pick, and
--rename gives one another name, on everything that has it. A change that would take values away says
how many there are, and goes through with --with-values.
`

// fieldsCmd lists the custom fields, or adds, changes, orders and removes them.
func fieldsCmd(args []string, stdout, stderr io.Writer) error {
	if asksHelp(args) {
		fmt.Fprint(stderr, fieldsHelp)
		return flag.ErrHelp
	}
	verb := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		verb, args = args[0], args[1:]
	}
	switch verb {
	case "", "list":
		return fieldsList(args, stdout, stderr)
	case "add", "set":
		return fieldsSave(verb, args, stdout, stderr)
	case "order":
		return fieldsOrder(args, stdout, stderr)
	case "remove":
		return fieldsRemove(args, stdout, stderr)
	}
	return fmt.Errorf("fields takes list, add, set, order or remove, not %q", verb)
}

func fieldsList(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum fields", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return errors.New("fields takes no names; it lists all of them")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	if *asJSON {
		_, raw, err := listOf[customField](c, "/fields?counts=true")
		if err != nil {
			return err
		}
		return printItems(stdout, raw)
	}
	all, err := c.fields(true)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "KEY\tNAME\tKIND\tOF\tDEVICES\tRACKS\tCHOICES")
	for _, f := range all {
		kind := f.Kind
		if f.Unit != "" {
			kind += " (" + f.Unit + ")"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", visible(f.Key), visible(f.Name), visible(kind), strings.Join(f.Targets, ", "), some(f.Devices), some(f.Racks), visible(strings.Join(f.Choices, ", ")))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d custom %s\n", len(all), plural(len(all), "field"))
	return nil
}

// fieldsSave adds a field, or changes one.
func fieldsSave(verb string, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum fields "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "the name people read")
	kind := fs.String("kind", "text", "text, number, date, choice, boolean or link")
	unit := fs.String("unit", "", "what a number is of, as kW")
	description := fs.String("description", "", "what goes in, shown in the forms")
	of := fs.String("for", "device", "what has it: device, rack or device,rack")
	var choices, renames, drops wordsFlag
	fs.Var(&choices, "choice", "a value to pick, for a choice; given once for each, in their order")
	withValues := false
	if verb == "set" {
		fs.Var(&renames, "rename", "a choice that gets another name, as OLD=NEW, on everything that has it too")
		fs.Var(&drops, "drop", "a choice to take away")
		fs.BoolVar(&withValues, "with-values", false, "take away the values that the field cannot have any more")
	}
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one field by its key, in lower-case letters, digits and underscores")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	in := model.CustomFieldWrite{CustomFieldInput: model.CustomFieldInput{Key: strings.TrimSpace(names[0]), Name: strings.TrimSpace(names[0]), Kind: "text"}}
	var was *customField
	if verb == "set" {
		if len(given) == 0 || len(given) == 1 && withValues {
			return errors.New("say what to change: --name, --kind, --unit, --description, --for, --choice, --rename or --drop")
		}
		all, err := c.fields(false)
		if err != nil {
			return err
		}
		if was, err = fieldNamed(all, names[0]); err != nil {
			return err
		}
		in.CustomFieldInput = was.CustomFieldInput
	}
	for flag, x := range map[string]struct{ to, v *string }{"name": {&in.Name, name}, "kind": {&in.Kind, kind}, "unit": {&in.Unit, unit}, "description": {&in.Description, description}} {
		if given[flag] {
			*x.to = *x.v
		}
	}
	if given["for"] || was == nil {
		in.Targets = nil
		for _, t := range strings.FieldsFunc(*of, func(r rune) bool { return r == ',' || r == ' ' }) {
			in.Targets = append(in.Targets, strings.TrimSuffix(t, "s"))
		}
	}
	in.Choices = slices.Clone(in.Choices)
	for _, r := range renames {
		old, now, ok := strings.Cut(r, "=")
		i := slices.Index(in.Choices, old)
		if !ok || i < 0 {
			return fmt.Errorf("--rename takes a choice there is, = and its new name, not %q", r)
		}
		if in.Renamed == nil {
			in.Renamed = map[string]string{}
		}
		in.Renamed[old], in.Choices[i] = strings.TrimSpace(now), strings.TrimSpace(now)
	}
	for _, d := range drops {
		i := slices.Index(in.Choices, d)
		if i < 0 {
			return fmt.Errorf("there is no choice %q to take away", d)
		}
		in.Choices = slices.Delete(in.Choices, i, i+1)
	}
	for _, x := range choices {
		if !slices.Contains(in.Choices, x) {
			in.Choices = append(in.Choices, x)
		}
	}
	// Two choices that are one now are in the list once.
	in.Choices = uniqueWords(in.Choices)
	var out customField
	if was == nil {
		if _, err := c.do(http.MethodPost, "/fields", in, &out); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Added %s (%s).\n", visible(out.Name), visible(out.Key))
		return nil
	}
	path := "/fields/" + strconv.FormatInt(was.ID, 10)
	if withValues {
		path += "?with_values=true"
	}
	if _, err := c.ask(http.MethodPut, path, was.Version, in, &out); err != nil {
		return fieldInUse(err, withValues)
	}
	fmt.Fprintf(stdout, "Changed %s (%s).\n", visible(out.Name), visible(out.Key))
	return nil
}

// uniqueWords is a list with each of its words once.
func uniqueWords(list []string) []string {
	out := []string{}
	for _, s := range list {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// fieldInUse adds how a change goes through that would take values away.
func fieldInUse(err error, withValues bool) error {
	var p *apiError
	if errors.As(err, &p) && p.Code == "in_use" && !withValues && len(p.Blockers) == 0 {
		return fmt.Errorf("%w (--with-values takes them away)", err)
	}
	return err
}

// fieldsOrder puts the fields named first, in the order they are named in.
func fieldsOrder(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum fields order", flag.ContinueOnError)
	fs.SetOutput(stderr)
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("name the fields that come first, in their order; the others stay after them")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	all, err := c.fields(false)
	if err != nil {
		return err
	}
	var ids []int64
	var said []string
	add := func(f *customField) {
		if !slices.Contains(ids, f.ID) {
			ids, said = append(ids, f.ID), append(said, visible(f.Name))
		}
	}
	for _, n := range names {
		f, err := fieldNamed(all, n)
		if err != nil {
			return err
		}
		add(f)
	}
	for i := range all {
		add(&all[i])
	}
	if _, err := c.do(http.MethodPost, "/fields/order", map[string]any{"ids": ids}, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "The order is %s.\n", strings.Join(said, ", "))
	return nil
}

func fieldsRemove(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum fields remove", flag.ContinueOnError)
	fs.SetOutput(stderr)
	withValues := fs.Bool("with-values", false, "delete its values too")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one field by its key or its name")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	all, err := c.fields(true)
	if err != nil {
		return err
	}
	f, err := fieldNamed(all, names[0])
	if err != nil {
		return err
	}
	path := "/fields/" + strconv.FormatInt(f.ID, 10)
	if *withValues {
		path += "?with_values=true"
	}
	if _, err := c.ask(http.MethodDelete, path, f.Version, nil, nil); err != nil {
		return fieldInUse(err, *withValues)
	}
	fmt.Fprintf(stdout, "Removed %s and its values on %s and %s.\n", visible(f.Name), count(f.Devices, "device"), count(f.Racks, "rack"))
	return nil
}
