package labels

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// known are the fields that the texts of a label can name, for each thing, in the order they are offered.
var known = map[string][]string{
	"device": {"name", "asset_tag", "serial", "manufacturer", "model", "kind", "role", "team", "place", "rack", "unit", "row", "room", "site",
		"host_ip", "bmc_ip", "hostname", "height", "tags", "warranty_ends", "support_contract", "today", PageField},
	"rack": {"name", "room", "row", "site", "height", "team", "tags", "today", PageField},
	"cable": {"name", "here", "here_place", "here_device", "here_port", "there", "there_place", "there_device", "there_port",
		"kind", "length", "color", "today", PageField},
}

// KnownFields are the fields of a thing, without its custom fields, which are field. and their key.
func KnownFields(entity string) []string { return slices.Clone(known[entity]) }

var anyBraces = regexp.MustCompile(`\{([^{}]*)\}`)

// Wrong is what is wrong with a part of a design.
type Wrong struct {
	Field, Detail string
}

// Check looks at a design before it is kept or drawn, nil when nothing is wrong with it.
func Check(d *model.LabelDesign) *Wrong {
	if known[d.Entity] == nil {
		return &Wrong{"entity", "one of " + strings.Join(model.LabelEntities, ", ")}
	}
	if (Size{d.WidthMM, d.HeightMM}).Check() != nil {
		return &Wrong{"width_mm", fmt.Sprintf("a label is %d to %d mm wide and tall", MinMM, MaxMM)}
	}
	text := func(field, s string) *Wrong {
		for _, m := range anyBraces.FindAllStringSubmatch(s, -1) {
			if slices.Contains(known[d.Entity], m[1]) || d.Entity != "cable" && strings.HasPrefix(m[1], "field.") && inBraces.MatchString(m[0]) {
				continue
			}
			return &Wrong{field, fmt.Sprintf("a %s has no field %s: it has %s", d.Entity, m[0], strings.Join(known[d.Entity], ", "))}
		}
		return nil
	}
	for i, l := range d.Lines {
		if w := text(fmt.Sprintf("lines[%d].text", i), l.Text); w != nil {
			return w
		}
	}
	for field, s := range map[string]string{"qr": d.QR, "barcode": d.Barcode} {
		if w := text(field, s); w != nil {
			return w
		}
	}
	if len(d.Lines) == 0 && d.QR == "" && d.Barcode == "" && d.Logo == "" {
		return &Wrong{"lines", "a label needs something on it"}
	}
	return nil
}

// Tidy trims the texts of a design and fills in what was left out.
func Tidy(d *model.LabelDesign) {
	lines := model.LabelLines{}
	for _, l := range d.Lines {
		if l.Text = strings.TrimSpace(l.Text); l.Text == "" {
			continue
		}
		if l.Size == "" {
			l.Size = "normal"
		}
		lines = append(lines, l)
	}
	d.Lines = lines
	d.QR, d.Barcode = strings.TrimSpace(d.QR), strings.TrimSpace(d.Barcode)
	either := func(s *string, other string) {
		if *s == "" {
			*s = other
		}
	}
	either(&d.QRSide, "left")
	either(&d.LogoSide, "right")
	either(&d.Align, "left")
	either(&d.Font, "sans")
	d.Repeat = max(d.Repeat, 1)
	if d.WidthMM == 0 {
		d.WidthMM = 50
	}
	if d.HeightMM == 0 {
		d.HeightMM = 25
	}
}

// own are the templates that dcimsum has by itself: what most labels are, to take as they are or to begin one's own with.
// The first of each thing is the one that is used where nobody chose.
var own = []model.LabelTemplate{
	one("device", "name", "Name and place", 50, 25, model.LabelDesign{QR: "{page}"}, large("{name}"), "{place}", "{model} {serial}"),
	one("device", "asset", "Asset label", 62, 29, model.LabelDesign{Barcode: "{asset_tag}"}, large("{name}"), "{manufacturer} {model}", "S/N {serial}"),
	one("device", "network", "Name and addresses", 50, 25, model.LabelDesign{}, large("{name}"), "IP {host_ip}", "BMC {bmc_ip}", "{place}"),
	one("device", "full", "Everything", 100, 50, model.LabelDesign{QR: "{page}", QRSide: "right", Barcode: "{serial}", Border: true}, large("{name}"), "{manufacturer} {model}", "Asset {asset_tag}", "{place}", "IP {host_ip}", "BMC {bmc_ip}"),
	one("device", "small", "Name alone", 25, 12, model.LabelDesign{Align: "center"}, large("{name}")),
	one("rack", "name", "Name and room", 50, 25, model.LabelDesign{QR: "{page}"}, large("{name}"), "{room}, {row}", "{height}"),
	one("rack", "sign", "Rack sign", 100, 50, model.LabelDesign{Align: "center"}, model.LabelLine{Text: "{name}", Size: "huge", Bold: true}, "{room}, {row}"),
	one("cable", "name", "Both ends", 50, 25, model.LabelDesign{QR: "{page}"}, large("{name}"), "{here}", "{there}"),
	one("cable", "wrap", "Round the cable", 25, 38, model.LabelDesign{Align: "center", Repeat: 3}, large("{name}"), model.LabelLine{Text: "{there_device} {there_port}", Size: "small"}),
}

func large(text string) model.LabelLine {
	return model.LabelLine{Text: text, Size: "large", Bold: true}
}

// one is a template of dcimsum's own. Its lines are texts, or lines with a size.
func one(entity, key, name string, w, h float64, d model.LabelDesign, lines ...any) model.LabelTemplate {
	d.Entity, d.WidthMM, d.HeightMM = entity, w, h
	for _, l := range lines {
		switch l := l.(type) {
		case string:
			d.Lines = append(d.Lines, model.LabelLine{Text: l})
		case model.LabelLine:
			d.Lines = append(d.Lines, l)
		}
	}
	Tidy(&d)
	return model.LabelTemplate{Key: entity + "-" + key, LabelTemplateInput: model.LabelTemplateInput{Name: name, LabelDesign: d}}
}

// Own are the templates that dcimsum has by itself.
func Own() []model.LabelTemplate {
	out := slices.Clone(own)
	for i := range out {
		out[i].Lines = slices.Clone(out[i].Lines)
	}
	return out
}
