package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strings"
)

// LabelEntities are the things that labels are made for.
var LabelEntities = []string{"device", "rack", "cable"}

// LabelDesign is what stands on a label and where. What is in braces in its texts is filled in from the thing that the
// label is for: {name}, {serial}, {field.cost_centre}.
type LabelDesign struct {
	Entity   string     `db:"entity" json:"entity" enum:"device,rack,cable" doc:"What the labels are for."`
	WidthMM  float64    `db:"width_mm" json:"width_mm,omitempty" minimum:"10" maximum:"300" default:"50" doc:"How wide the label is, in millimeters."`
	HeightMM float64    `db:"height_mm" json:"height_mm,omitempty" minimum:"10" maximum:"300" default:"25" doc:"How tall it is, in millimeters."`
	Lines    LabelLines `db:"words" json:"lines" maxItems:"12" nullable:"false" doc:"The lines of words, from the top. One whose fields are all empty is left out."`
	QR       string     `db:"qr" json:"qr,omitempty" maxLength:"300" doc:"What the QR code holds, as {page}, the address of the thing's page here, or {asset_tag}. Empty for no code."`
	QRSide   string     `db:"qr_side" json:"qr_side,omitempty" enum:"left,right" default:"left"`
	Barcode  string     `db:"barcode" json:"barcode,omitempty" maxLength:"200" doc:"What the barcode (Code 128) along the foot holds, as {asset_tag} or {serial}. Empty for none. It takes the letters, digits and signs of ASCII."`
	Logo     string     `db:"logo" json:"logo,omitempty" maxLength:"100" pattern:"^(/pictures/[a-z0-9-]+)?$" doc:"A picture at the top, by its address (POST /pictures gives one): /pictures/... Empty for none."`
	LogoSide string     `db:"logo_side" json:"logo_side,omitempty" enum:"left,right" default:"right"`
	Align    string     `db:"align" json:"align,omitempty" enum:"left,center" default:"left" doc:"Where the lines stand in their room."`
	Font     string     `db:"font" json:"font,omitempty" enum:"sans,mono" default:"sans"`
	Border   bool       `db:"border" json:"border,omitempty" doc:"A line all round."`
	Repeat   int64      `db:"repeats" json:"repeat,omitempty" minimum:"1" maximum:"6" default:"1" doc:"How many times all of it stands under each other on one label: for one that goes round a cable, which is then read from every side."`
}

// LabelLine is one line of words on a label.
type LabelLine struct {
	Text string `json:"text" minLength:"1" maxLength:"200" doc:"The words, with fields in braces, as S/N {serial}."`
	Size string `json:"size,omitempty" enum:"small,normal,large,huge" default:"normal"`
	Bold bool   `json:"bold,omitempty"`
}

// LabelLines are the lines of a label.
type LabelLines []LabelLine

// Value and Scan store them as JSON.
func (l LabelLines) Value() (driver.Value, error) {
	if l == nil {
		l = LabelLines{}
	}
	b, err := json.Marshal([]LabelLine(l))
	return strings.ReplaceAll(string(b), `\u0000`, ""), err
}

// Scan reads them back.
func (l *LabelLines) Scan(src any) error {
	switch v := src.(type) {
	case string:
		return json.Unmarshal([]byte(v), (*[]LabelLine)(l))
	case []byte:
		return json.Unmarshal(v, (*[]LabelLine)(l))
	}
	return errors.New("the lines of a label: not text")
}

// LabelTemplateInput is a design that is kept by a name.
type LabelTemplateInput struct {
	Name string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"What people call it. Unique, in any case."`
	LabelDesign
	Standard bool `db:"standard" json:"standard,omitempty" doc:"The one that is used for these things where nobody chose another. There is one for each at most: the one before it is none any more."`
}

// LabelTemplate is a stored one, or one that dcimsum has by itself.
type LabelTemplate struct {
	Meta
	LabelTemplateInput
	// Key is for those that are in no database: they have no id.
	Key string `db:"-" json:"key,omitempty" doc:"The name of one that dcimsum has by itself, which takes the place of its id and is not changed or deleted. Empty for a stored one."`
	SVG string `db:"-" json:"svg,omitempty" doc:"With drawn: a label of it, for a thing that is made up."`
}

// LabelField is something that the texts of a label can name.
type LabelField struct {
	Entity string `json:"entity" enum:"device,rack,cable"`
	Field  string `json:"field" doc:"What stands in braces: serial for {serial}."`
	Name   string `json:"name,omitempty" doc:"The name of a custom field. The others are called in the language of whoever reads."`
	Sample string `json:"sample,omitempty" doc:"What it is in a label for a thing that is made up."`
}

// Label is one label to print: a cable's end, a rack or a device, drawn to size.
type Label struct {
	Entity string `json:"entity" enum:"cable,rack,device"`
	ID     int64  `json:"id"`
	// Side is the end of a cable the label goes on, a or b; empty for a rack or a device.
	Side string `json:"side,omitempty" enum:"a,b" doc:"The end of the cable the label goes on; left out for a rack or a device."`
	// Name is what people call the thing: the cable's label or number, the rack's or the device's name.
	Name     string   `json:"name"`
	WidthMM  float64  `json:"width_mm"`
	HeightMM float64  `json:"height_mm"`
	Lines    []string `json:"lines" nullable:"false" doc:"Its lines, as they read."`
	Codes    []string `json:"codes,omitempty" doc:"What its QR code and its barcode hold."`
	LeftOut  []string `json:"left_out,omitempty" enum:"qr,barcode,logo" doc:"What the template has and this label does not: there is no room for it at this size, or a barcode cannot hold the text."`
	Tight    []string `json:"tight,omitempty" doc:"The lines that are too long for it: at the smallest size that can still be read, their letters are pressed to less than two thirds of their width."`
	// SVG is the label drawn in millimeters.
	SVG string `json:"svg" doc:"The label as an SVG image, sized in millimeters, black on white."`
}

// LabelPrinterInput is a label printer on the network, which takes ZPL.
type LabelPrinterInput struct {
	Name    string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"What people call it. Unique, in any case."`
	Address string `db:"address" json:"address" minLength:"1" maxLength:"255" doc:"Its address or name, with :port for a port that is not 9100."`
	DPI     int64  `db:"dpi" json:"dpi,omitempty" enum:"203,300,600" default:"203" doc:"The dots to an inch that it prints."`
	Font    string `db:"font" json:"font,omitempty" maxLength:"40" pattern:"^([A-Z]:[A-Z0-9_]{1,16}\\.(TTF|TTE|FNT|OTF))?$" doc:"A font on the printer, as E:ARIALUNI.TTF, for letters that its own does not have: Hangul, Chinese characters. The pages here do not need it, as they send each label as a picture."`
}

// LabelPrinter is a stored one.
type LabelPrinter struct {
	Meta
	LabelPrinterInput
}
