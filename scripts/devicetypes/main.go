// Command devicetypes makes internal/catalog/models.gz, the list of device models in the binary, of a
// checkout of https://github.com/netbox-community/devicetype-library, whose definitions are in the
// public domain (CC0-1.0). The pictures of the library are not read: whose they are is not said there.
//
//	devicetypes FOLDER COMMIT DATE > internal/catalog/models.gz
//
// scripts/devicetypes.sh gets the checkout and runs it.
package main

import (
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/kanggu12/dcimsum/internal/catalog"
)

// device is a definition of the library, as far as it is read.
type device struct {
	Maker        string   `yaml:"manufacturer"`
	Model        string   `yaml:"model"`
	Part         string   `yaml:"part_number"`
	Slug         string   `yaml:"slug"`
	Height       float64  `yaml:"u_height"`
	FullDepth    *bool    `yaml:"is_full_depth"`
	Role         string   `yaml:"subdevice_role"`
	Airflow      string   `yaml:"airflow"`
	Weight       float64  `yaml:"weight"`
	WeightUnit   string   `yaml:"weight_unit"`
	Interfaces   []port   `yaml:"interfaces"`
	Power        []port   `yaml:"power-ports"`
	Outlets      []port   `yaml:"power-outlets"`
	Console      []port   `yaml:"console-ports"`
	ConsoleHosts []port   `yaml:"console-server-ports"`
	Front        []port   `yaml:"front-ports"`
	Rear         []port   `yaml:"rear-ports"`
	Bays         []port   `yaml:"module-bays"`
	DeviceBays   []port   `yaml:"device-bays"`
	Mappings     []mapped `yaml:"port-mappings"`
}

type port struct {
	Name      string  `yaml:"name"`
	Type      string  `yaml:"type"`
	Max       float64 `yaml:"maximum_draw"`
	Rear      string  `yaml:"rear_port"`
	Positions int64   `yaml:"positions"`
	Mgmt      bool    `yaml:"mgmt_only"`
}

// mapped is a front port with the rear port it is wired to, as newer definitions write it.
type mapped struct {
	Front string `yaml:"front_port"`
	Rear  string `yaml:"rear_port"`
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: devicetypes FOLDER COMMIT DATE > models.gz")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, "devicetypes:", err)
		os.Exit(1)
	}
}

func run(folder, commit, date string) error {
	var files []string
	err := filepath.WalkDir(filepath.Join(folder, "device-types"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml")) {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	var list []*catalog.Entry
	kinds, left := map[string]int{}, 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		var d device
		if err := yaml.Unmarshal(b, &d); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		if !d.racked() {
			left++
			continue
		}
		e, err := d.entry()
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		kinds[e.Kind]++
		list = append(list, e)
	}
	out, err := catalog.Encode(commit, date, list)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%d models, %d left out as they stand in no rack, %d bytes; by kind %v\n", len(list), left, len(out), kinds)
	_, err = os.Stdout.Write(out)
	return err
}

// racked tells whether a model stands in a rack: it takes units, stands in a chassis that does, or is a
// PDU along the side. Two thirds of the library do not, most of them cameras and access points.
func (d *device) racked() bool {
	return d.Maker != "Testing" && (d.Height > 0 || d.Role == "child" || len(d.Outlets) >= 4 || len(d.Rear) > 0)
}

var (
	// notSocket are the types of interface that no cable goes into.
	notSocket = regexp.MustCompile(`^(lag|virtual|bridge|ieee|other-wireless|lte|[345]g$|gsm|cdma|moca)`)
	// rePSU is a bay for a power supply, by the names the library has for it.
	rePSU = regexp.MustCompile(`(?i)^(.*[ _-])?(psu|psi|psm|pem|pwr|ps|power[ _-]?supply|power supply( unit)?( module)?|power tray|power( module)?)([ _#-]*(slot|bay|module|tray))?([ _#-]*[0-9]{1,2}[a-b]?|[ _#-]*[a-h])?$`)
	// reModule is a part of a name that NetBox fills in, with what it is when nothing is said: the place of
	// a switch in its stack is 1.
	reModule = regexp.MustCompile(`\{vc_position:(\d+)\}`)
	reOutlet = regexp.MustCompile(`(?i)^(power )?outlet[ _-]*`)
	reFan    = regexp.MustCompile(`(?i)\bfan|^fm ?\d|fan$|^ft\d`)
)

// entry is the model as the list has it.
func (d *device) entry() (*catalog.Entry, error) {
	e := &catalog.Entry{Maker: clean(d.Maker), Model: clean(d.Model), Part: clean(d.Part), Airflow: d.Airflow, Half: d.FullDepth != nil && !*d.FullDepth}
	// A part number that is the name again, or the slug, says nothing.
	if strings.EqualFold(e.Part, e.Model) || strings.EqualFold(e.Part, d.Slug) {
		e.Part = ""
	}
	if d.Role != "child" || d.Height > 0 {
		e.HeightU = &d.Height
	}
	kg, ok := map[string]float64{"": 1, "kg": 1, "g": 0.001, "lb": 0.45359237, "oz": 0.028349523}[d.WeightUnit]
	if !ok {
		return nil, fmt.Errorf("a weight in %q", d.WeightUnit)
	}
	e.WeightKG = math.Round(d.Weight*kg*100) / 100
	// The interfaces a cable goes into, those for management at the end as the library has them.
	e.Network = ports(d.Interfaces, func(p port) bool { return !notSocket.MatchString(p.Type) })
	e.Console = ports(append(slices.Clone(d.Console), d.ConsoleHosts...), nil)
	// The supplies are ports where they are built in, and bays where they are taken out.
	psu := func(p port) bool { return rePSU.MatchString(strings.TrimSpace(p.Name)) }
	e.Inlets = ports(d.Power, func(p port) bool { return !strings.HasPrefix(p.Type, "usb") && !strings.Contains(p.Name, "RPS") })
	if len(e.Inlets) == 0 {
		e.Inlets = ports(slices.DeleteFunc(slices.Clone(d.Bays), func(p port) bool { return !psu(p) }), nil)
	}
	e.Bays = ports(d.Bays, func(p port) bool { return !psu(p) && !reFan.MatchString(p.Name) })
	e.Bays = append(e.Bays, ports(d.DeviceBays, nil)...)
	e.Outlets = ports(outlets(d.Outlets), func(p port) bool { return !strings.HasPrefix(p.Type, "usb") })
	e.Front, e.Rear = ports(d.Front, nil), ports(d.Rear, nil)
	e.Kind = d.kind()
	return e, nil
}

// clean is a text on one line, without spaces at its ends.
func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// outlets are the outlets of a PDU with the word before their numbers taken away, as dcimsum has them:
// "Power Outlet 7" is 7. Where that would leave two of one name, they stay as they are.
func outlets(list []port) []port {
	out, seen := slices.Clone(list), map[string]bool{}
	for i := range out {
		out[i].Name = strings.TrimSpace(reOutlet.ReplaceAllString(clean(out[i].Name), ""))
		if out[i].Name == "" || seen[strings.ToLower(out[i].Name)] {
			return list
		}
		seen[strings.ToLower(out[i].Name)] = true
	}
	return out
}

// ports writes the ports of a kind together, those of one type and with one draw that follow each other.
func ports(list []port, keep func(port) bool) []catalog.Ports {
	var out []catalog.Ports
	var names []string
	var last catalog.Ports
	flush := func() {
		for _, n := range catalog.Fold(names) {
			p := last
			p.Names = n
			out = append(out, p)
		}
		names = nil
	}
	seen := map[string]bool{}
	for _, p := range list {
		if keep != nil && !keep(p) {
			continue
		}
		name := clean(reModule.ReplaceAllString(p.Name, "$1"))
		// A name the library has twice, or one that NetBox fills in from a module, is none to plug into.
		if name == "" || seen[strings.ToLower(name)] || strings.Contains(name, "{") {
			continue
		}
		seen[strings.ToLower(name)] = true
		next := catalog.Ports{Type: p.Type, Watts: int64(math.Round(p.Max))}
		if p.Positions > 1 {
			next.Positions = p.Positions
		}
		if next != last {
			flush()
			last = next
		}
		names = append(names, name)
	}
	flush()
	return out
}
