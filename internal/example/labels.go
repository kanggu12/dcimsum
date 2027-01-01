package example

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Labels are the templates of labels that the example's people made: the first is the standard one of its devices, with the
// company's mark, whose picture is kept first and named in it.
func Labels() []model.LabelTemplateInput {
	return []model.LabelTemplateInput{
		{Name: "Server front", Standard: true, LabelDesign: model.LabelDesign{Entity: "device", WidthMM: 62, HeightMM: 29,
			Lines: model.LabelLines{{Text: "{name}", Size: "large", Bold: true}, {Text: "{model}"}, {Text: "S/N {serial}"}, {Text: "{place}", Bold: true}},
			QR:    "{page}"}},
		{Name: "Patch cable, both ends", LabelDesign: model.LabelDesign{Entity: "cable", WidthMM: 38, HeightMM: 25, Font: "mono", Repeat: 2,
			Lines: model.LabelLines{{Text: "{here_device} {here_port}", Bold: true}, {Text: "{there_device} {there_port}"}}}},
	}
}

// Mark is the mark of the example's company, for its labels: an E of three bars in a square, as a PNG.
func Mark() []byte {
	const side = 240
	img := image.NewGray(image.Rect(0, 0, side, side))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{Y: 20}), image.Point{}, draw.Src)
	for _, r := range []image.Rectangle{
		image.Rect(56, 52, 184, 80), image.Rect(56, 106, 160, 134), image.Rect(56, 160, 184, 188), image.Rect(56, 52, 84, 188),
	} {
		draw.Draw(img, r, image.White, image.Point{}, draw.Src)
	}
	var b bytes.Buffer
	// A picture in memory is always written.
	_ = png.Encode(&b, img)
	return b.Bytes()
}
