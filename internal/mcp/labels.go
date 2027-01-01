package mcp

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// labelTools are of the labels that are stuck on devices, racks and cables.
func labelTools() []*tool {
	return []*tool{
		define("list_label_templates", "List label templates",
			"Lists what labels can look like: the templates that people made, and those that dcimsum has by itself, which have a key. It also says what the texts of a template can name in braces, the label printers there are, and which template is the standard.",
			reads, viewer, listLabelTemplates),
		define("save_label_template", "Make or change a label template",
			"Makes a template, or changes one by its name: what is left out stays as it was. lines replaces all of its lines. like begins with another template. With delete it is taken away.",
			0, operator, saveLabelTemplate),
		define("print_labels", "Make labels to print",
			"Labels for devices, racks and both ends of cables. With printer it prints them on that label printer, which is a real one in a real room. Without one it says what stands on each and gives the page of dcimsum where a person prints them: open is its address, after that of dcimsum.",
			outside, operator, printLabels),
	}
}

// labelTemplate is a template in an answer.
type labelTemplate struct {
	ID  int64  `json:"id,omitempty"`
	Key string `json:"key,omitempty"`
	model.LabelTemplateInput
}

func labelTemplateOf(t *model.LabelTemplate) labelTemplate {
	return labelTemplate{ID: t.ID, Key: t.Key, LabelTemplateInput: t.LabelTemplateInput}
}

// labelTemplates are all templates.
func (c *call) labelTemplates(ctx context.Context) ([]model.LabelTemplate, error) {
	return every[model.LabelTemplate](ctx, c, "/label-templates", nil, 5000)
}

// labelTemplate finds one by its name, its key or its id.
func (c *call) labelTemplate(ctx context.Context, field, name string) (*model.LabelTemplate, error) {
	all, err := c.labelTemplates(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Key != "" && same(all[i].Key, name) {
			return &all[i], nil
		}
	}
	return pick(field, "label template", name, all, func(t *model.LabelTemplate) int64 { return t.ID },
		func(t *model.LabelTemplate) bool { return same(t.Name, name) },
		func(t *model.LabelTemplate) string {
			if t.Key != "" {
				return t.Name + " (key " + t.Key + ")"
			}
			return t.Name + " (id " + num(t.ID) + ")"
		})
}

type listLabelTemplatesInput struct {
	For string `json:"for,omitempty" enum:"device,rack,cable" doc:"Only those for these things."`
}

func listLabelTemplates(ctx context.Context, c *call, in *listLabelTemplatesInput) (any, error) {
	all, err := c.labelTemplates(ctx)
	if err != nil {
		return nil, err
	}
	out := []labelTemplate{}
	for i := range all {
		if in.For == "" || all[i].Entity == in.For {
			out = append(out, labelTemplateOf(&all[i]))
		}
	}
	known, err := every[model.LabelField](ctx, c, "/label-fields", nil, 5000)
	if err != nil {
		return nil, err
	}
	fields := map[string][]string{}
	for _, f := range known {
		if in.For == "" || f.Entity == in.For {
			fields[f.Entity] = append(fields[f.Entity], "{"+f.Field+"}")
		}
	}
	printers, err := every[model.LabelPrinter](ctx, c, "/label-printers", nil, 1000)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, p := range printers {
		names = append(names, p.Name)
	}
	return map[string]any{"templates": out, "fields": fields, "printers": names}, nil
}

type saveLabelTemplateInput struct {
	Name     string             `json:"name" minLength:"1" maxLength:"100" doc:"The template's name. One of dcimsum's own is not changed: give a new name, and its key as like."`
	For      *string            `json:"for,omitempty" enum:"device,rack,cable" doc:"What the labels are for; device without it."`
	Like     string             `json:"like,omitempty" doc:"Begin with this template, by its name or key."`
	Rename   *string            `json:"rename,omitempty" minLength:"1" maxLength:"100"`
	WidthMM  *float64           `json:"width_mm,omitempty" minimum:"10" maximum:"300"`
	HeightMM *float64           `json:"height_mm,omitempty" minimum:"10" maximum:"300"`
	Lines    *[]model.LabelLine `json:"lines,omitempty" maxItems:"12" doc:"All of its lines from the top. A text names fields in braces, as S/N {serial}; a line whose fields are all empty is left out of a label."`
	QR       *string            `json:"qr,omitempty" doc:"What the QR code holds: {page} is the thing's page here. Empty for no code."`
	QRSide   *string            `json:"qr_side,omitempty" enum:"left,right"`
	Barcode  *string            `json:"barcode,omitempty" doc:"What the barcode (Code 128) along the foot holds, as {asset_tag}. Empty for none."`
	Align    *string            `json:"align,omitempty" enum:"left,center"`
	Font     *string            `json:"font,omitempty" enum:"sans,mono"`
	Border   *bool              `json:"border,omitempty"`
	Repeat   *int64             `json:"repeat,omitempty" minimum:"1" maximum:"6" doc:"How many times all of it stands on one label, for one that goes round a cable."`
	Standard *bool              `json:"standard,omitempty" doc:"Use it for these things where no other is chosen."`
	Delete   bool               `json:"delete,omitempty" doc:"Take the template away."`
}

// given puts what was given in the place of what is there.
func given[T any](to *T, v *T) {
	if v != nil {
		*to = *v
	}
}

func saveLabelTemplate(ctx context.Context, c *call, in *saveLabelTemplateInput) (any, error) {
	all, err := c.labelTemplates(ctx)
	if err != nil {
		return nil, err
	}
	var was *model.LabelTemplate
	for i := range all {
		if all[i].Key == "" && same(all[i].Name, strings.TrimSpace(in.Name)) {
			was = &all[i]
		}
	}
	if in.Delete {
		if was == nil {
			return nil, wrong("name", "No template that people made has this name.")
		}
		if err := c.send(ctx, http.MethodDelete, byID("/label-templates", was.ID), nil, was.Version, nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": was.Name}, nil
	}
	t := model.LabelTemplateInput{Name: strings.TrimSpace(in.Name), LabelDesign: model.LabelDesign{Entity: "device", WidthMM: 50, HeightMM: 25, Lines: model.LabelLines{}}}
	if was != nil {
		t = was.LabelTemplateInput
	}
	if in.Like != "" {
		like, err := c.labelTemplate(ctx, "like", in.Like)
		if err != nil {
			return nil, err
		}
		t.LabelDesign = like.LabelDesign
	}
	given(&t.Name, in.Rename)
	given(&t.Entity, in.For)
	given(&t.WidthMM, in.WidthMM)
	given(&t.HeightMM, in.HeightMM)
	given(&t.QR, in.QR)
	given(&t.QRSide, in.QRSide)
	given(&t.Barcode, in.Barcode)
	given(&t.Align, in.Align)
	given(&t.Font, in.Font)
	given(&t.Border, in.Border)
	given(&t.Repeat, in.Repeat)
	given(&t.Standard, in.Standard)
	if in.Lines != nil {
		t.Lines = *in.Lines
	}
	var out model.LabelTemplate
	if was == nil {
		err = c.post(ctx, "/label-templates", t, &out)
	} else {
		err = c.send(ctx, http.MethodPut, byID("/label-templates", was.ID), nil, was.Version, t, &out)
	}
	if err != nil {
		return nil, err
	}
	return labelTemplateOf(&out), nil
}

type printLabelsInput struct {
	Devices  []string `json:"devices,omitempty" maxItems:"500" doc:"Devices, by name or id: a label each."`
	Racks    []string `json:"racks,omitempty" maxItems:"500" doc:"Racks, by name or id: a label each."`
	Cables   []string `json:"cables,omitempty" maxItems:"250" doc:"Cables, by label or id: a label for each end."`
	Template []string `json:"template,omitempty" maxItems:"3" doc:"The templates to use, by name or key: one for each kind of thing. Without one the standard is used."`
	WidthMM  float64  `json:"width_mm,omitempty" minimum:"10" maximum:"300" doc:"How wide the labels in the printer are, where that is not as the template says."`
	HeightMM float64  `json:"height_mm,omitempty" minimum:"10" maximum:"300"`
	Printer  string   `json:"printer,omitempty" doc:"The label printer to print on, by its name."`
	Copies   int      `json:"copies,omitempty" minimum:"1" maximum:"100" doc:"How many of each, on a label printer."`
	Base     string   `json:"base,omitempty" maxLength:"500" doc:"Where dcimsum is opened, as https://dcim.example.com, for the QR codes of labels that are printed on a printer; the server's public address without it."`
}

// labelDrawn is what stands on a label.
type labelDrawn struct {
	Entity  string   `json:"entity"`
	ID      int64    `json:"id"`
	Side    string   `json:"side,omitempty"`
	Lines   []string `json:"lines"`
	Codes   []string `json:"codes,omitempty"`
	LeftOut []string `json:"left_out,omitempty"`
	Tight   []string `json:"tight,omitempty"`
}

func printLabels(ctx context.Context, c *call, in *printLabelsInput) (any, error) {
	if len(in.Devices)+len(in.Racks)+len(in.Cables) == 0 {
		return nil, wrong("devices", "Say what the labels are for: devices, racks or cables.")
	}
	ids := map[string][]int64{}
	if len(in.Devices) > 0 {
		devs, err := c.devices(ctx, "devices", in.Devices)
		if err != nil {
			return nil, err
		}
		for _, d := range devs {
			ids["device"] = append(ids["device"], d.ID)
		}
	}
	for _, name := range in.Racks {
		r, err := c.rack(ctx, "racks", name)
		if err != nil {
			return nil, err
		}
		ids["rack"] = append(ids["rack"], r.ID)
	}
	for _, name := range in.Cables {
		found, err := every[model.Cable](ctx, c, "/cables", query("q", name), 5000)
		if err != nil {
			return nil, err
		}
		v, err := pick("cables", "cable", strings.TrimPrefix(strings.TrimSpace(name), "#"), found, func(x *model.Cable) int64 { return x.ID },
			func(x *model.Cable) bool { return same(x.Label, name) },
			func(x *model.Cable) string { return x.Label + " (id " + num(x.ID) + ")" })
		if err != nil {
			return nil, err
		}
		ids["cable"] = append(ids["cable"], v.ID)
	}
	var templates []string
	for _, name := range in.Template {
		t, err := c.labelTemplate(ctx, "template", name)
		if err != nil {
			return nil, err
		}
		if t.Key != "" {
			templates = append(templates, t.Key)
		} else {
			templates = append(templates, num(t.ID))
		}
	}
	if in.Printer != "" {
		all, err := every[model.LabelPrinter](ctx, c, "/label-printers", nil, 1000)
		if err != nil {
			return nil, err
		}
		p, err := pick("printer", "label printer", in.Printer, all, func(p *model.LabelPrinter) int64 { return p.ID },
			func(p *model.LabelPrinter) bool { return same(p.Name, in.Printer) },
			func(p *model.LabelPrinter) string { return p.Name + " (id " + num(p.ID) + ")" })
		if err != nil {
			return nil, err
		}
		body := map[string]any{"copies": max(in.Copies, 1)}
		for k, v := range ids {
			body[k] = v
		}
		if len(templates) > 0 {
			body["template"] = templates
		}
		if in.WidthMM > 0 {
			body["width_mm"] = in.WidthMM
		}
		if in.HeightMM > 0 {
			body["height_mm"] = in.HeightMM
		}
		if in.Base != "" {
			body["base"] = in.Base
		}
		var done struct {
			Labels int `json:"labels"`
		}
		if err := c.post(ctx, byID("/label-printers", p.ID)+"/print", body, &done); err != nil {
			return nil, err
		}
		return map[string]any{"printed": done.Labels, "printer": p.Name}, nil
	}
	q := query()
	open := []string{}
	for _, k := range []string{"cable", "rack", "device"} {
		if len(ids[k]) == 0 {
			continue
		}
		list := make([]string, len(ids[k]))
		for i, id := range ids[k] {
			list[i] = num(id)
		}
		q.Set(k, strings.Join(list, ","))
		open = append(open, k+"="+q.Get(k))
	}
	if len(templates) > 0 {
		q.Set("template", strings.Join(templates, ","))
		open = append(open, "template="+q.Get("template"))
	}
	for k, v := range map[string]float64{"width_mm": in.WidthMM, "height_mm": in.HeightMM} {
		if v > 0 {
			q.Set(k, strconv.FormatFloat(v, 'f', -1, 64))
		}
	}
	// Where dcimsum is opened is the business of the page: here the codes are only said.
	q.Set("base", "https://dcimsum")
	var sheet struct {
		Items []labelDrawn `json:"items"`
	}
	if err := c.get(ctx, "/labels", q, &sheet); err != nil {
		return nil, err
	}
	for _, x := range sheet.Items {
		for i, s := range x.Codes {
			x.Codes[i] = strings.TrimPrefix(s, "https://dcimsum")
		}
	}
	return map[string]any{"labels": sheet.Items, "open": "/labels?" + strings.Join(open, "&")}, nil
}
