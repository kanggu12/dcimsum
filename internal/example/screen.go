package example

import (
	"image"
	"image/color"
	"io"
	"net"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/kvm"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The screen of a machine of the example, as its BMC's graphical console shows it: the text
// console of a server that has started, black with lines of grey, drawn as bars where letters
// would be. The sizes are those of a BMC's KVM at its smallest.
const (
	screenWidth  = 800
	screenHeight = 600
	// A line of text is 16 pixels high, its letters 12, and 8 pixels wide each.
	lineHeight = 16
	letterTall = 12
	letterWide = 8
)

// screenGrey is the grey of a text console's letters, VGA's light grey.
var screenGrey = color.NRGBA{0xaa, 0xaa, 0xaa, 0xff}

// Graphical opens the graphical console of a machine of the example: a picture of its screen,
// served over RFB from this side of a pipe, as kvm.Open would give it from a BMC.
func (w *World) Graphical(d *model.Device) (io.ReadWriteCloser, error) {
	m := w.machineAt(d, time.Now())
	if m.kind == "pdu" || d.BMCAddress == nil {
		return nil, collect.Errorf(collect.NotConfigured, "%s has no BMC", d.Name)
	}
	if m.bmcAway {
		return nil, collect.Errorf(collect.Unreachable, "%s", noAnswer(d.BMCAddress))
	}
	ours, theirs := net.Pipe()
	pic := screenOf(d.Name)
	go func() {
		defer theirs.Close()
		_ = kvm.Picture(theirs, d.Name, pic)
	}()
	// The sign-in of RFB is the BMC's part, which kvm.SignIn does with a real one.
	if err := kvm.SignIn(ours, ""); err != nil {
		ours.Close()
		return nil, err
	}
	return ours, nil
}

// screenOf draws the screen of a machine: a login prompt under the lines a kernel prints, of
// lengths that follow from its name, so that two machines do not look alike.
func screenOf(name string) image.Image {
	pic := image.NewNRGBA(image.Rect(0, 0, screenWidth, screenHeight))
	for i := 3; i < len(pic.Pix); i += 4 {
		// Black, and opaque.
		pic.Pix[i] = 0xff
	}
	seed := uint32(2166136261)
	for _, c := range []byte(name) {
		seed = (seed ^ uint32(c)) * 16777619
	}
	lines := 24
	for row := range lines {
		seed = seed*1664525 + 1013904223
		letters := 12 + int(seed>>24)%70
		if row == lines-1 {
			// The prompt, "name login: ", and the cursor after it.
			letters = len(name) + 8
		}
		bar(pic, letterWide, letterWide+row*lineHeight, letters*letterWide, letterTall)
	}
	return pic
}

// bar fills a rectangle with the letters' grey.
func bar(pic *image.NRGBA, x, y, w, h int) {
	for yy := y; yy < y+h && yy < screenHeight; yy++ {
		for xx := x; xx < x+w && xx < screenWidth; xx++ {
			pic.SetNRGBA(xx, yy, screenGrey)
		}
	}
}
