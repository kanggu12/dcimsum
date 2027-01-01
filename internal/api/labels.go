package api

// Labels to print for cables, racks and devices: their templates, drawing them, and the printers that take them.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/labels"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/picture"
	"github.com/kanggu12/dcimsum/internal/store"
)

// LabelsInput says which labels to draw, how large, and with what.
type LabelsInput struct {
	Cable  []int64 `query:"cable" maxItems:"500" uniqueItems:"true" doc:"Cables, a label for each end of each."`
	Rack   []int64 `query:"rack" maxItems:"500" uniqueItems:"true" doc:"Racks, a label each."`
	Device []int64 `query:"device" maxItems:"500" uniqueItems:"true" doc:"Devices, a label each."`
	LabelLook
	// A choice is kept in an address and lives longer than what was chosen.
	SkipMissing bool `query:"skip_missing" doc:"Leave out what was asked for and is gone, and name it in missing; without it one that is gone is an error and no label is drawn."`
}

// LabelLook is how labels are drawn.
type LabelLook struct {
	Template []string `query:"template" maxItems:"3" doc:"The templates to use, by their ids, or the keys of those that dcimsum has by itself (/label-templates): one for each kind of thing at most. Without one for a thing its standard is used, and without that the first of dcimsum's own."`
	// Sizes in millimeters, as the labels of a printer or a sheet are sold.
	WidthMM  float64 `query:"width_mm" minimum:"10" maximum:"300" doc:"How wide a label is, in millimeters; as the template says when left out."`
	HeightMM float64 `query:"height_mm" minimum:"10" maximum:"300" doc:"How tall a label is, in millimeters; as the template says when left out."`
	QR       bool    `query:"qr" doc:"Put a QR code of the thing's page on the labels whose template has no code. A template with one keeps it either way; dcimsum's own first ones have theirs only with this."`
	// Base is where people open dcimsum, for the codes: the server's own public address when left
	// out.
	Base string `query:"base" maxLength:"500" doc:"The address dcimsum is opened at, as https://dcim.example.com, for the QR codes; the server's public address when left out."`
	Lang string `query:"lang" enum:"en,ko" default:"en" doc:"The language of the labels' few words of their own."`
	DPI  int    `query:"dpi" enum:"0,203,300,600" doc:"The dots to an inch of the printer: the codes are drawn in whole dots then, which makes them as sharp as it can print."`
}

// LabelSheet is the labels asked for, in the order asked for: each cable's two ends, then the
// racks, then the devices.
type LabelSheet struct {
	Items   []model.Label  `json:"items" nullable:"false"`
	Missing []LabelMissing `json:"missing,omitempty" doc:"With skip_missing, what was asked for and is not there any more."`
}

// LabelMissing is something a label was asked for that is gone.
type LabelMissing struct {
	Entity string `json:"entity" enum:"cable,rack,device"`
	ID     int64  `json:"id"`
}

// LabelTry is a design to look at before it is kept.
type LabelTry struct {
	Design model.LabelDesign `json:"design"`
	IDs    []int64           `json:"ids,omitempty" maxItems:"20" uniqueItems:"true" doc:"The things to draw it for, of the kind that it is for. Without any it is drawn for one that is made up, which has a value in every field."`
	Base   string            `json:"base,omitempty" maxLength:"500" doc:"As of GET /labels."`
	Lang   string            `json:"lang,omitempty" enum:"en,ko" default:"en"`
	DPI    int               `json:"dpi,omitempty" enum:"0,203,300,600"`
}

// LabelPrint is what to print on a label printer: labels of things, or labels drawn elsewhere.
type LabelPrint struct {
	Cable    []int64     `json:"cable,omitempty" maxItems:"500" uniqueItems:"true" doc:"Cables, a label for each end of each."`
	Rack     []int64     `json:"rack,omitempty" maxItems:"500" uniqueItems:"true"`
	Device   []int64     `json:"device,omitempty" maxItems:"500" uniqueItems:"true"`
	Template []string    `json:"template,omitempty" maxItems:"3" doc:"As of GET /labels."`
	WidthMM  float64     `json:"width_mm,omitempty" minimum:"10" maximum:"300"`
	HeightMM float64     `json:"height_mm,omitempty" minimum:"10" maximum:"300"`
	QR       bool        `json:"qr,omitempty"`
	Base     string      `json:"base,omitempty" maxLength:"500"`
	Lang     string      `json:"lang,omitempty" enum:"en,ko" default:"en"`
	Copies   int         `json:"copies,omitempty" minimum:"1" maximum:"100" default:"1" doc:"How many of each."`
	Dots     []LabelDots `json:"dots,omitempty" maxItems:"200" doc:"Labels that were drawn elsewhere, in place of things: for letters that the printer has no font for."`
}

// LabelDots is a label as the dots of the printer.
type LabelDots struct {
	Width  int    `json:"width" minimum:"8" maximum:"8000" doc:"How many dots wide it is."`
	Height int    `json:"height" minimum:"8" maximum:"8000"`
	Data   []byte `json:"data" doc:"A bit for each dot, 1 for a black one, the first the highest of its byte. Each line begins with a new byte."`
}

// LabelPrinted is how many labels a printer took.
type LabelPrinted struct {
	Labels int `json:"labels" doc:"How many labels were sent, the copies with them."`
}

// labelWords are the few words of a label that are no names.
var labelWords = map[string]map[string]string{
	"en": {"to": "to", "open": "other end not on record", "elsewhere": "other end in another place", "no_rack": "not in a rack", "row": "row %s",
		"server": "Server", "switch": "Switch", "storage": "Storage", "pdu": "PDU", "ups": "UPS", "cooling": "Cooling unit", "patch_panel": "Patch panel", "sensor": "Room sensor", "other": "Other",
		"copper": "Copper", "fiber": "Fiber", "dac": "DAC", "aoc": "AOC", "infiniband": "InfiniBand", "power": "Power", "true": "Yes", "false": "No"},
	"ko": {"to": "상대", "open": "상대 미등록", "elsewhere": "상대는 다른 곳에 있음", "no_rack": "랙 없음", "row": "%s열",
		"server": "서버", "switch": "스위치", "storage": "스토리지", "pdu": "PDU", "ups": "UPS", "cooling": "냉방기", "patch_panel": "패치 패널", "sensor": "환경 센서", "other": "기타",
		"copper": "구리", "fiber": "광", "dac": "DAC", "aoc": "AOC", "infiniband": "InfiniBand", "power": "전원", "true": "예", "false": "아니요"},
}

func (s *Server) registerLabels(api huma.API) {
	const tag = "Labels"
	lo := op("listLabels", http.MethodGet, "/labels", viewer, "Draw labels for cables, racks and devices, to print", tag)
	lo.Description += " Each label is an SVG image, black on white. What stands on it is said by a template, and a cable has a label for each end, which says its own end first."
	huma.Register(api, lo, func(ctx context.Context, in *LabelsInput) (*One[LabelSheet], error) {
		got, err := s.labelsOf(ctx, in)
		if err != nil {
			return nil, err
		}
		out := LabelSheet{Items: make([]model.Label, len(got.items)), Missing: got.missing}
		for i, x := range got.items {
			out.Items[i] = x.label()
		}
		return &One[LabelSheet]{Body: &out}, nil
	})

	type ExportInput struct {
		LabelsInput
		Format string `query:"format" enum:"html,zpl" default:"html" doc:"html: a page to print from a browser. zpl: what a label printer of Zebra, or one that reads its language, takes as it is, at dpi dots to an inch or 203."`
		Sheet  bool   `query:"sheet" doc:"For html: the labels side by side on A4 sheets, in place of a page for each."`
		Copies int    `query:"copies" minimum:"1" maximum:"100" default:"1" doc:"How many of each."`
		Font   string `query:"font" maxLength:"40" doc:"For zpl: a font on the printer, as E:ARIALUNI.TTF, for letters that its own does not have."`
	}
	huma.Register(api, fileOp(op("exportLabels", http.MethodGet, "/labels/export", viewer, "Write labels as a page to print, or for a label printer", tag, "Transfer"), typeHTML, typeZPL),
		func(ctx context.Context, in *ExportInput) (*FileOutput, error) {
			if in.Font != "" && !labels.FontName.MatchString(in.Font) {
				return nil, fieldProblem("font", "invalid", "A font as the printer names it: E:ARIALUNI.TTF.")
			}
			if in.Format == "zpl" && in.DPI == 0 {
				in.DPI = 203
			}
			got, err := s.labelsOf(ctx, &in.LabelsInput)
			if err != nil {
				return nil, err
			}
			if len(got.items) == 0 {
				return nil, problem(http.StatusUnprocessableEntity, "required", "Say what the labels are for.")
			}
			name := "labels-" + time.Now().UTC().Format("2006-01-02")
			if in.Format == "zpl" {
				zpl, err := got.zpl(in.DPI, in.Font, in.Copies)
				if err != nil {
					return nil, err
				}
				return &FileOutput{ContentType: typeZPL, ContentDisposition: `attachment; filename="` + name + `.zpl"`, Body: zpl}, nil
			}
			list := make([]*labels.Drawing, len(got.items))
			for i, x := range got.items {
				list[i] = x.Drawing
			}
			page, err := labels.Page("dcimsum labels", list, in.Copies, in.Sheet)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &FileOutput{ContentType: typeHTML, ContentDisposition: `attachment; filename="` + name + `.html"`, Body: []byte(page)}, nil
		})

	try := op("tryLabel", http.MethodPost, "/labels/try", viewer, "Draw labels from a design that is not kept", tag)
	try.Description += " Nothing is stored: it shows what a template would give."
	huma.Register(api, try, func(ctx context.Context, in *CreateInput[LabelTry]) (*One[LabelSheet], error) {
		d := &in.Body.Design
		labels.Tidy(d)
		if w := labels.Check(d); w != nil {
			return nil, fieldProblem("design."+w.Field, "invalid", w.Detail)
		}
		work := &labelWork{designs: map[string]*model.LabelDesign{d.Entity: d}, lang: in.Body.Lang, dpi: in.Body.DPI, skip: true, sample: len(in.Body.IDs) == 0}
		switch d.Entity {
		case "cable":
			work.cable = in.Body.IDs
		case "rack":
			work.rack = in.Body.IDs
		default:
			work.device = in.Body.IDs
		}
		var err error
		if work.base = sampleBase; !work.sample {
			if work.base, err = s.labelBase(in.Body.Base, work.designs); err != nil {
				return nil, err
			}
		}
		got, err := s.drawLabels(ctx, work)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := LabelSheet{Items: make([]model.Label, len(got.items)), Missing: got.missing}
		for i, x := range got.items {
			out.Items[i] = x.label()
		}
		return &One[LabelSheet]{Body: &out}, nil
	})

	type TemplatesInput struct {
		Entity string `query:"entity" enum:",device,rack,cable" doc:"Only those for these things."`
		Drawn  bool   `query:"drawn" doc:"Have each with a label of it, drawn for a thing that is made up."`
		Lang   string `query:"lang" enum:"en,ko" default:"en" doc:"The language of those labels' few words of their own."`
	}
	list := op("listLabelTemplates", http.MethodGet, "/label-templates", viewer, "List what labels can look like: the templates that are kept, then those that dcimsum has by itself", tag)
	list.Description += " One of dcimsum's own has a key and no id. It is not changed: create a template from it to have one's own."
	huma.Register(api, list, func(ctx context.Context, in *TemplatesInput) (*List[model.LabelTemplate], error) {
		v, err := s.store.ListLabelTemplates(ctx, s.store.Read())
		v = append(v, labels.Own()...)
		if in.Entity != "" {
			v = slices.DeleteFunc(v, func(t model.LabelTemplate) bool { return t.Entity != in.Entity })
		}
		for i := range v {
			if !in.Drawn || err != nil {
				break
			}
			var got *drawnLabels
			if got, err = s.drawLabels(ctx, &labelWork{designs: map[string]*model.LabelDesign{v[i].Entity: &v[i].LabelDesign}, base: sampleBase, lang: in.Lang, sample: true}); err == nil {
				v[i].SVG = got.items[0].SVG()
			}
		}
		return listOf(s, ctx, v, err)
	})
	(&resource[model.LabelTemplateInput, model.LabelTemplate]{
		entity: "label_template", noun: "LabelTemplate", path: "/label-templates", tag: tag,
		get: s.store.GetLabelTemplate, create: s.store.CreateLabelTemplate, update: s.store.UpdateLabelTemplate, remove: s.store.DeleteLabelTemplate,
		name: func(v *model.LabelTemplate) string { return v.Name }, version: func(v *model.LabelTemplate) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	fields := op("listLabelFields", http.MethodGet, "/label-fields", viewer, "List what the texts of a label can name", tag)
	fields.Description += " Each stands in braces in a template, as S/N {serial}. Devices and racks have their custom fields too, as {field.key}."
	huma.Register(api, fields, func(ctx context.Context, in *struct {
		Lang string `query:"lang" enum:"en,ko" default:"en" doc:"The language of the samples."`
	}) (*List[model.LabelField], error) {
		own, err := s.store.ListCustomFields(ctx, s.store.Read(), false)
		var out []model.LabelField
		for _, entity := range model.LabelEntities {
			sample := sampleOf(entity, in.Lang)
			for _, f := range labels.KnownFields(entity) {
				out = append(out, model.LabelField{Entity: entity, Field: f, Sample: sample[f]})
			}
			for _, f := range own {
				if slices.Contains(f.Targets, entity) {
					out = append(out, model.LabelField{Entity: entity, Field: "field." + f.Key, Name: f.Name})
				}
			}
		}
		return listOf(s, ctx, out, err)
	})

	huma.Register(api, op("listLabelPrinters", http.MethodGet, "/label-printers", viewer, "List the label printers", tag), func(ctx context.Context, _ *struct{}) (*List[model.LabelPrinter], error) {
		v, err := s.store.ListLabelPrinters(ctx, s.store.Read())
		return listOf(s, ctx, v, err)
	})
	(&resource[model.LabelPrinterInput, model.LabelPrinter]{
		entity: "label_printer", noun: "LabelPrinter", path: "/label-printers", tag: tag,
		get: s.store.GetLabelPrinter, remove: s.store.DeleteLabelPrinter,
		create: func(ctx context.Context, tx *sql.Tx, in *model.LabelPrinterInput) (int64, error) {
			if err := s.openPrinter(in.Address); err != nil {
				return 0, err
			}
			return s.store.CreateLabelPrinter(ctx, tx, in)
		},
		update: func(ctx context.Context, tx *sql.Tx, id, version int64, in *model.LabelPrinterInput) error {
			if err := s.openPrinter(in.Address); err != nil {
				return err
			}
			return s.store.UpdateLabelPrinter(ctx, tx, id, version, in)
		},
		name: func(v *model.LabelPrinter) string { return v.Name }, version: func(v *model.LabelPrinter) int64 { return v.Version },
		read: viewer, write: admin, del: admin,
	}).register(s, api)

	type PrintInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body LabelPrint
	}
	print := op("printLabels", http.MethodPost, "/label-printers/{id}/print", operator, "Print labels on a label printer", tag)
	print.Description += " They are sent to it in ZPL over the network, and it prints them on the labels that are in it. The answer comes once it has taken them, which is before they are all printed."
	takesUpTo(&print, maxPictureBody)
	huma.Register(api, print, func(ctx context.Context, in *PrintInput) (*One[LabelPrinted], error) {
		p, err := s.store.GetLabelPrinter(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		zpl, n, err := s.printed(ctx, p, &in.Body)
		if err != nil {
			return nil, err
		}
		// From here it goes to its end, also when whoever asked has left the page: half a run of labels is of no use.
		ctx = context.WithoutCancel(ctx)
		begun, stopped := s.sendToPrinter(ctx, p.Address, zpl)
		if !begun && stopped != nil {
			return nil, problem(http.StatusBadGateway, "printer_unreachable", "The printer did not take them: "+stopped.Error())
		}
		// Also of a run that was cut short: some of it is printed.
		if _, err := s.change(ctx, func(*sql.Tx) (*edit, error) {
			// The labels are of what they see, and nothing of the printer is changed.
			store.Theirs(ctx)
			sum := fmt.Sprintf("%s (%d)", p.Name, n)
			if stopped != nil {
				sum = fmt.Sprintf("%s (%d, cut short)", p.Name, n)
			}
			return &edit{Action: "print", Entity: "label_printer", ID: p.ID, Summary: sum}, nil
		}); err != nil {
			return nil, err
		}
		if stopped != nil {
			return nil, problem(http.StatusBadGateway, "printer_stopped", "The printer stopped before it had taken all of them: "+stopped.Error())
		}
		return &One[LabelPrinted]{Body: &LabelPrinted{Labels: n}}, nil
	})
}

// openPrinter refuses an address that is closed to dcimsum, as this host itself is: nothing would ever be printed there.
func (s *Server) openPrinter(address string) error {
	host, _, err := net.SplitHostPort(labels.PrinterAddress(strings.TrimSpace(address)))
	if err != nil {
		// The store says what is wrong with it.
		return nil
	}
	if err := outbound.CheckHost(host, s.cfg.AllowThisHost); err != nil {
		return &store.FieldError{Code: "closed_address", Field: "address", Detail: err.Error()}
	}
	return nil
}

// printed is what is sent to a printer, and how many labels that is.
func (s *Server) printed(ctx context.Context, p *model.LabelPrinter, in *LabelPrint) ([]byte, int, error) {
	copies := max(in.Copies, 1)
	if len(in.Dots) > 0 {
		var b bytes.Buffer
		if len(in.Cable)+len(in.Rack)+len(in.Device) > 0 {
			return nil, 0, fieldProblem("dots", "invalid", "Either things or labels that are drawn already.")
		}
		for i, d := range in.Dots {
			line := (d.Width + 7) / 8
			if len(d.Data) != line*d.Height {
				return nil, 0, fieldProblem(fmt.Sprintf("dots[%d].data", i), "invalid", fmt.Sprintf("%d lines of %d bytes are %d bytes, and these are %d.", d.Height, line, line*d.Height, len(d.Data)))
			}
			b.WriteString(labels.Dots(d.Width, d.Height, d.Data, copies))
		}
		return b.Bytes(), len(in.Dots) * copies, nil
	}
	got, err := s.labelsOf(ctx, &LabelsInput{Cable: in.Cable, Rack: in.Rack, Device: in.Device,
		LabelLook: LabelLook{Template: in.Template, WidthMM: in.WidthMM, HeightMM: in.HeightMM, QR: in.QR, Base: in.Base, Lang: in.Lang, DPI: int(p.DPI)}})
	if err != nil {
		return nil, 0, err
	}
	if len(got.items) == 0 {
		return nil, 0, problem(http.StatusUnprocessableEntity, "required", "Say what the labels are for.")
	}
	zpl, err := got.zpl(int(p.DPI), p.Font, copies)
	return zpl, len(got.items) * copies, err
}

// maxZPL is the most that is written for a printer at once: a logo is in each label, and at 600 dots to an inch a large one
// is some hundred kilobytes of dots.
const maxZPL = 32 << 20

// zpl are the labels for a printer, one after the other.
func (d *drawnLabels) zpl(dpi int, font string, copies int) ([]byte, error) {
	var b bytes.Buffer
	for i, x := range d.items {
		b.WriteString(x.ZPL(dpi, font, copies))
		if b.Len() > maxZPL {
			return nil, problem(http.StatusUnprocessableEntity, "too_many", fmt.Sprintf("These labels are more than %d MB for a printer, for their logo: at most %d of them at once.", maxZPL>>20, max(i, 1)))
		}
	}
	return b.Bytes(), nil
}

// printerWait is how long a printer may take nothing: it does so while it prints what it has, and for good when it is out of
// labels.
const printerWait = time.Minute

// sendToPrinter gives a printer what it is to print, over a connection of its own. begun is whether it took anything.
func (s *Server) sendToPrinter(ctx context.Context, address string, zpl []byte) (begun bool, err error) {
	dial, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, err := outbound.Dialer(s.cfg.AllowThisHost).DialContext(dial, "tcp", labels.PrinterAddress(address))
	if err != nil {
		return false, err
	}
	defer func() { _ = c.Close() }()
	for part := range slices.Chunk(zpl, 32<<10) {
		_ = c.SetWriteDeadline(time.Now().Add(printerWait))
		if n, err := c.Write(part); err != nil {
			return begun || n > 0, err
		}
		begun = true
	}
	t, ok := c.(*net.TCPConn)
	if !ok {
		return true, nil
	}
	// Closed for writing alone. Then a printer closes too, or says nothing and keeps the connection for a while. One that
	// breaks it off had something left that it had not read.
	if err := t.CloseWrite(); err != nil {
		return true, err
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.Copy(io.Discard, io.LimitReader(c, 4096)); err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		return true, err
	}
	return true, nil
}

// labelWork is what is to be drawn.
type labelWork struct {
	cable, rack, device []int64
	designs             map[string]*model.LabelDesign
	base, lang          string
	dpi                 int
	skip                bool
	// sample draws a thing that is made up.
	sample bool
}

// drawnLabel is a label and what it is of.
type drawnLabel struct {
	entity, side, name string
	id                 int64
	*labels.Drawing
}

type drawnLabels struct {
	items   []drawnLabel
	missing []LabelMissing
}

func (x *drawnLabel) label() model.Label {
	return model.Label{Entity: x.entity, ID: x.id, Side: x.side, Name: x.name, WidthMM: x.W, HeightMM: x.H, Lines: append([]string{}, x.Words...), Codes: x.Codes, LeftOut: x.LeftOut, Tight: x.Tight, SVG: x.SVG()}
}

// labelsOf draws the labels that a request asks for.
func (s *Server) labelsOf(ctx context.Context, in *LabelsInput) (*drawnLabels, error) {
	if len(in.Cable)*2+len(in.Rack)+len(in.Device) > 1000 {
		return nil, problem(http.StatusUnprocessableEntity, "too_many", "At most 1000 labels are drawn at once.")
	}
	w := &labelWork{cable: in.Cable, rack: in.Rack, device: in.Device, designs: map[string]*model.LabelDesign{}, lang: in.Lang, dpi: in.DPI, skip: in.SkipMissing}
	if err := s.labelDesigns(ctx, in, w); err != nil {
		return nil, err
	}
	var err error
	if w.base, err = s.labelBase(in.Base, w.designs); err != nil {
		return nil, err
	}
	out, err := s.drawLabels(ctx, w)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return out, nil
}

// labelDesigns finds the template of each thing that there is a label of.
func (s *Server) labelDesigns(ctx context.Context, in *LabelsInput, w *labelWork) error {
	stored, err := s.store.ListLabelTemplates(ctx, s.store.Read())
	if err != nil {
		return s.fail(ctx, err)
	}
	own := labels.Own()
	chosen := map[string]bool{}
	for _, name := range in.Template {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		at := slices.IndexFunc(stored, func(t model.LabelTemplate) bool { return strconv.FormatInt(t.ID, 10) == name })
		list := stored
		if at < 0 {
			list, at = own, slices.IndexFunc(own, func(t model.LabelTemplate) bool { return t.Key == name })
		}
		if at < 0 {
			return fieldProblem("template", "not_found", "There is no template "+name+".")
		}
		t := list[at]
		if chosen[t.Entity] {
			return fieldProblem("template", "duplicate", "Two templates for a "+t.Entity+".")
		}
		chosen[t.Entity] = true
		w.designs[t.Entity] = &t.LabelDesign
	}
	for entity, n := range map[string]int{"cable": len(in.Cable), "rack": len(in.Rack), "device": len(in.Device)} {
		if n == 0 {
			delete(w.designs, entity)
			continue
		}
		if w.designs[entity] == nil {
			at := slices.IndexFunc(stored, func(t model.LabelTemplate) bool { return t.Entity == entity && t.Standard })
			if at >= 0 {
				w.designs[entity] = &stored[at].LabelDesign
			} else {
				d := own[slices.IndexFunc(own, func(t model.LabelTemplate) bool { return t.Entity == entity })].LabelDesign
				// Whoever did not ask for a code is not asked where its page is.
				d.QR = ""
				w.designs[entity] = &d
			}
		}
		d := *w.designs[entity]
		if in.WidthMM > 0 {
			d.WidthMM = in.WidthMM
		}
		if in.HeightMM > 0 {
			d.HeightMM = in.HeightMM
		}
		if in.QR && d.QR == "" {
			d.QR = "{" + labels.PageField + "}"
		}
		w.designs[entity] = &d
	}
	return nil
}

// labelBase is where the pages are that the labels name, when one of them does.
func (s *Server) labelBase(base string, designs map[string]*model.LabelDesign) (string, error) {
	named := false
	for _, d := range designs {
		named = named || slices.Contains(labelFields(d), labels.PageField)
	}
	if !named {
		return "", nil
	}
	if base = strings.TrimRight(base, "/"); base == "" {
		base = strings.TrimRight(s.cfg.PublicURL, "/")
	}
	if base == "" {
		return "", fieldProblem("base", "required", "The server has no public address: say where dcimsum is opened, for the codes.")
	}
	if u, err := url.Parse(base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fieldProblem("base", "invalid", "An address that starts with http:// or https://.")
	}
	return base, nil
}

// labelFields are the fields that a design names anywhere.
func labelFields(d *model.LabelDesign) []string {
	out := append(labels.Fields(d.QR), labels.Fields(d.Barcode)...)
	for _, l := range d.Lines {
		out = append(out, labels.Fields(l.Text)...)
	}
	return out
}

// Above these a logo is taken small: it is in every label of an answer, and is decoded for a printer.
const (
	maxLogo       = 48 << 10
	maxLogoPixels = 2_000_000
)

// labelLogo reads the picture of a design, nil without one.
func (s *Server) labelLogo(ctx context.Context, d *model.LabelDesign) (*labels.Picture, error) {
	if d.Logo == "" {
		return nil, nil
	}
	key := strings.TrimPrefix(d.Logo, store.PicturePath)
	data, err := s.store.TextPictureFile(ctx, s.store.Read(), key, false)
	if err == nil {
		// A printer's dots are made from a PNG or a JPEG.
		if info, bad := picture.Read(data); len(data) > maxLogo || bad != nil || info.Type == "image/webp" || info.W*info.H > maxLogoPixels {
			data, err = s.store.TextPictureFile(ctx, s.store.Read(), key, true)
		}
	}
	if errors.Is(err, store.ErrNotFound) {
		// The label is worth more than the picture that somebody took away.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	info, err := picture.Read(data)
	if err != nil {
		return nil, err
	}
	return &labels.Picture{Type: info.Type, Data: data, W: info.W, H: info.H}, nil
}

// drawLabels draws labels.
func (s *Server) drawLabels(ctx context.Context, w *labelWork) (*drawnLabels, error) {
	q := s.store.Read()
	words := wordsOf(w.lang)
	out := &drawnLabels{}
	// gone notes what is not there any more, when the caller goes on without it.
	gone := func(entity string, id int64, err error) bool {
		if !w.skip || !errors.Is(err, store.ErrNotFound) {
			return false
		}
		out.missing = append(out.missing, LabelMissing{Entity: entity, ID: id})
		return true
	}
	logos := map[string]*labels.Picture{}
	asked := map[string]bool{}
	for entity, d := range w.designs {
		logo, err := s.labelLogo(ctx, d)
		if err != nil {
			return nil, err
		}
		logos[entity] = logo
		for _, f := range labelFields(d) {
			asked[f] = true
		}
	}
	zone, err := time.LoadLocation(s.settings.String("install.timezone"))
	if err != nil {
		zone = time.UTC
	}
	today := time.Now().In(zone).Format("2006-01-02")
	add := func(entity string, id int64, side, page string, v map[string]string) error {
		v["today"], v[labels.PageField] = today, w.base+page
		d, err := labels.Draw(w.designs[entity], v, logos[entity], w.dpi)
		if err != nil {
			return err
		}
		out.items = append(out.items, drawnLabel{entity: entity, id: id, side: side, name: v["name"], Drawing: d})
		return nil
	}
	if w.sample {
		for entity := range w.designs {
			v := sampleOf(entity, w.lang)
			for f := range asked {
				if strings.HasPrefix(f, "field.") {
					v[f] = "12345"
				}
			}
			if err := add(entity, 0, "", labelPage[entity]+"1", v); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	// The racks and the rooms that the things stand in, each read once.
	racks := map[int64]*model.Rack{}
	rackOf := func(id *int64) (*model.Rack, error) {
		if id == nil {
			return nil, nil
		}
		if r, ok := racks[*id]; ok {
			return r, nil
		}
		r, err := s.store.GetRack(ctx, q, *id)
		if errors.Is(err, store.ErrNotFound) {
			// It is of somebody else.
			r, err = nil, nil
		}
		if err == nil {
			racks[*id] = r
		}
		return r, err
	}
	sites := map[int64]string{}
	siteOf := func(room *int64) (string, error) {
		if room == nil || !asked["site"] {
			return "", nil
		}
		if name, ok := sites[*room]; ok {
			return name, nil
		}
		r, err := s.store.GetRoom(ctx, q, *room)
		if errors.Is(err, store.ErrNotFound) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		sites[*room] = r.SiteName
		return r.SiteName, nil
	}
	row := func(r *model.Rack) string {
		if r == nil || r.RowLabel == "" {
			return ""
		}
		return fmt.Sprintf(words["row"], r.RowLabel)
	}

	// Where a device stands: its rack and unit, read once a device; nothing for one in no rack.
	places := map[int64]string{}
	place := func(id int64) (string, error) {
		if p, ok := places[id]; ok {
			return p, nil
		}
		d, err := s.store.GetDevice(ctx, q, id)
		if err != nil {
			return "", err
		}
		places[id] = standsAt(d)
		return places[id], nil
	}
	for _, id := range w.cable {
		c, err := s.store.GetCable(ctx, q, id)
		if gone("cable", id, err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		v := map[string]string{"name": c.Label, "kind": words[c.Kind], "color": c.Color, "length": "", "to": words["to"]}
		if c.Label == "" {
			v["name"] = "#" + strconv.FormatInt(c.ID, 10)
		}
		if c.LengthM != nil {
			v["length"] = strconv.FormatFloat(*c.LengthM, 'f', -1, 64) + " m"
		}
		// Each end has its own label, with its own end first and the other one after.
		type end struct{ all, place, device, port string }
		read := func(e *model.CableEnd) (end, error) {
			p, err := place(e.DeviceID)
			if err != nil {
				return end{}, err
			}
			return end{strings.TrimSpace(p + " " + e.DeviceName + " " + e.Port), p, e.DeviceName, e.Port}, nil
		}
		side := func(side string, here, there end) error {
			v := maps.Clone(v)
			v["here"], v["here_place"], v["here_device"], v["here_port"] = here.all, here.place, here.device, here.port
			v["there_place"], v["there_device"], v["there_port"] = there.place, there.device, there.port
			switch {
			case there.all != "":
				v["there"] = words["to"] + " " + there.all
			case c.Elsewhere:
				// It is at a device that this person does not see: the label says that much and no more.
				v["there"] = words["elsewhere"]
			default:
				v["there"] = words["open"]
			}
			return add("cable", c.ID, side, labelPage["cable"]+strconv.FormatInt(c.ID, 10), v)
		}
		a, err := read(&c.A)
		if err != nil {
			return nil, err
		}
		if c.B == nil {
			if err := side("a", a, end{}); err != nil {
				return nil, err
			}
			continue
		}
		b, err := read(c.B)
		if err != nil {
			return nil, err
		}
		if err := errors.Join(side("a", a, b), side("b", b, a)); err != nil {
			return nil, err
		}
	}
	for _, id := range w.rack {
		r, err := s.store.GetRack(ctx, q, id)
		if gone("rack", id, err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		site, err := siteOf(&r.RoomID)
		if err != nil {
			return nil, err
		}
		v := map[string]string{"name": r.Name, "room": r.RoomName, "row": row(r), "site": site, "height": strconv.FormatInt(r.HeightU, 10) + " U", "tags": strings.Join(r.Tags, ", ")}
		if r.Team != nil {
			v["team"] = r.Team.Name
		}
		customOn(v, r.Fields, words)
		if err := add("rack", r.ID, "", labelPage["rack"]+strconv.FormatInt(r.ID, 10), v); err != nil {
			return nil, err
		}
	}
	for _, id := range w.device {
		d, err := s.store.GetDevice(ctx, q, id)
		if gone("device", id, err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		site, err := siteOf(d.RoomID)
		if err != nil {
			return nil, err
		}
		v := map[string]string{"name": d.Name, "asset_tag": d.AssetTag, "kind": words[d.Kind], "role": d.RoleName, "rack": d.RackName, "room": d.RoomName, "site": site,
			// What it is, as on record or as collection saw it.
			"serial": first(d.RecordedSerial, d.Observed.Serial), "manufacturer": first(d.RecordedManufacturer, d.Observed.Manufacturer), "model": first(d.RecordedModel, d.Observed.Model),
			"hostname": first(d.RecordedHostname, d.Observed.Hostname), "support_contract": d.SupportContract, "tags": strings.Join(d.Tags, ", ")}
		// Its own label says where it is, also that it is in no rack.
		if v["place"] = words["no_rack"]; d.RackID != nil {
			v["place"] = strings.TrimPrefix(d.RoomName+", "+standsAt(d), ", ")
		}
		if asked["row"] {
			r, err := rackOf(d.RackID)
			if err != nil {
				return nil, err
			}
			v["row"] = row(r)
		}
		if d.PositionU != nil {
			v["unit"] = "U" + strconv.FormatInt(*d.PositionU, 10)
		}
		if d.HeightU > 0 {
			v["height"] = strconv.FormatInt(d.HeightU, 10) + " U"
		}
		for field, x := range map[string]*string{"host_ip": d.HostIP, "bmc_ip": d.BMCAddress, "warranty_ends": d.WarrantyEnds} {
			if x != nil {
				v[field] = *x
			}
		}
		if d.Team != nil {
			v["team"] = d.Team.Name
		}
		customOn(v, d.Fields, words)
		if err := add("device", d.ID, "", labelPage["device"]+strconv.FormatInt(d.ID, 10), v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// sampleBase is where the pages of things are that are made up.
const sampleBase = "https://dcim.example.com"

// labelPage is where the page of each thing is.
var labelPage = map[string]string{"cable": "/cables?cable=", "rack": "/racks/", "device": "/devices/"}

// standsAt is the rack and the unit of a device, empty for one in no rack.
func standsAt(d *model.Device) string {
	if d.RackID == nil {
		return ""
	}
	if d.PositionU == nil {
		return d.RackName
	}
	return d.RackName + " U" + strconv.FormatInt(*d.PositionU, 10)
}

// customOn adds the custom fields of a thing to the values of its label.
func customOn(v map[string]string, fields model.FieldValues, words map[string]string) {
	for key, x := range fields {
		switch x := x.(type) {
		case string:
			v["field."+key] = x
		case bool:
			v["field."+key] = words[strconv.FormatBool(x)]
		case float64:
			if x == math.Trunc(x) && math.Abs(x) < 1e15 {
				v["field."+key] = strconv.FormatInt(int64(x), 10)
			} else {
				v["field."+key] = strconv.FormatFloat(x, 'f', -1, 64)
			}
		case nil:
		default:
			v["field."+key] = fmt.Sprint(x)
		}
	}
}

// wordsOf are a label's few words in a language.
func wordsOf(lang string) map[string]string {
	if words := labelWords[lang]; words != nil {
		return words
	}
	return labelWords["en"]
}

// sampleOf is labelSample in a language.
func sampleOf(entity, lang string) map[string]string {
	v, words := maps.Clone(labelSample[entity]), wordsOf(lang)
	if said := words[v["kind"]]; said != "" {
		v["kind"] = said
	}
	if v["row"] != "" {
		v["row"] = fmt.Sprintf(words["row"], v["row"])
	}
	if v["there"] != "" {
		v["there"] = words["to"] + " " + v["there"]
	}
	return v
}

// labelSample is a thing that is made up, with something in every field.
var labelSample = map[string]map[string]string{
	"device": {"name": "cn001", "asset_tag": "A-00417", "serial": "SN7K2M0417", "manufacturer": "Example Systems", "model": "ES-2200", "kind": "server", "role": "Compute", "team": "Platform",
		"place": "Hall A, A01 U12", "rack": "A01", "unit": "U12", "row": "A", "room": "Hall A", "site": "Seoul", "host_ip": "10.10.1.17", "bmc_ip": "10.20.1.17", "hostname": "cn001", "height": "2 U",
		"tags": "slurm", "warranty_ends": "2029-03-31", "support_contract": "Gold"},
	"rack": {"name": "A01", "room": "Hall A", "row": "A", "site": "Seoul", "height": "42 U", "team": "Platform", "tags": "slurm"},
	"cable": {"name": "C-0417", "here": "A01 U12 cn001 eth0", "here_place": "A01 U12", "here_device": "cn001", "here_port": "eth0",
		"there": "A01 U42 leaf-a01 Ethernet12", "there_place": "A01 U42", "there_device": "leaf-a01", "there_port": "Ethernet12", "kind": "dac", "length": "2 m", "color": "black"},
}
