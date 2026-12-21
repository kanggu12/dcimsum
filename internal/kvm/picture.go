package kvm

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"io"
)

// Picture serves a still picture over RFB from the side of a BMC, past the sign-in: what a
// machine of the example shows on its screen, and what the tests look for. It speaks version 3.8
// without a password, sends the picture whole in raw pixels when it is asked for all of it, and
// nothing when it is asked for what changed. It ends when the connection does.
func Picture(c io.ReadWriter, name string, pic image.Image) error {
	if _, err := io.WriteString(c, "RFB 003.008\n"); err != nil {
		return err
	}
	var line [12]byte
	if _, err := io.ReadFull(c, line[:]); err != nil {
		return err
	}
	if _, err := c.Write([]byte{1, secNone}); err != nil {
		return err
	}
	var b [1]byte
	if _, err := io.ReadFull(c, b[:]); err != nil {
		return err
	}
	if err := binary.Write(c, binary.BigEndian, uint32(0)); err != nil {
		return err
	}
	// ClientInit: whether it shares the screen, which a picture does anyway.
	if _, err := io.ReadFull(c, b[:]); err != nil {
		return err
	}
	r := pic.Bounds()
	f := format{bits: 32, depth: 24, trueColor: true, redMax: 255, greenMax: 255, blueMax: 255, redShift: 16, greenShift: 8, blueShift: 0}
	init := make([]byte, 0, 24+len(name))
	init = binary.BigEndian.AppendUint16(init, uint16(r.Dx()))
	init = binary.BigEndian.AppendUint16(init, uint16(r.Dy()))
	init = append(init, f.bytes()...)
	init = binary.BigEndian.AppendUint32(init, uint32(len(name)))
	init = append(init, name...)
	if _, err := c.Write(init); err != nil {
		return err
	}
	for {
		if _, err := io.ReadFull(c, b[:]); err != nil {
			return err
		}
		switch b[0] {
		case msgSetPixelFormat:
			var m [19]byte
			if _, err := io.ReadFull(c, m[:]); err != nil {
				return err
			}
			f = readFormat(m[3:])
		case msgSetEncodings:
			var m [3]byte
			if _, err := io.ReadFull(c, m[:]); err != nil {
				return err
			}
			// Raw is what every viewer takes; the others it asks for are not used.
			if _, err := io.CopyN(io.Discard, c, 4*int64(binary.BigEndian.Uint16(m[1:]))); err != nil {
				return err
			}
		case msgUpdateRequest:
			var m [9]byte
			if _, err := io.ReadFull(c, m[:]); err != nil {
				return err
			}
			if m[0] != 0 {
				// What changed: nothing ever does.
				continue
			}
			if err := sendRaw(c, f, pic); err != nil {
				return err
			}
		case msgKey:
			if _, err := io.CopyN(io.Discard, c, 7); err != nil {
				return err
			}
		case msgPointer:
			if _, err := io.CopyN(io.Discard, c, 5); err != nil {
				return err
			}
		case msgCutText:
			var m [7]byte
			if _, err := io.ReadFull(c, m[:]); err != nil {
				return err
			}
			n := binary.BigEndian.Uint32(m[3:])
			if n&cutTextExtendedLength != 0 {
				n = -n
			}
			if _, err := io.CopyN(io.Discard, c, int64(n)); err != nil {
				return err
			}
		default:
			// Nothing else was offered, so nothing else is to come.
			return fmt.Errorf("a message of type %d, which was not offered", b[0])
		}
	}
}

// format is RFB's PIXEL_FORMAT, for true colour.
type format struct {
	bits, depth                     byte
	bigEndian, trueColor            bool
	redMax, greenMax, blueMax       uint16
	redShift, greenShift, blueShift byte
}

func (f format) bytes() []byte {
	b := []byte{f.bits, f.depth, flag(f.bigEndian), flag(f.trueColor)}
	b = binary.BigEndian.AppendUint16(b, f.redMax)
	b = binary.BigEndian.AppendUint16(b, f.greenMax)
	b = binary.BigEndian.AppendUint16(b, f.blueMax)
	return append(b, f.redShift, f.greenShift, f.blueShift, 0, 0, 0)
}

func readFormat(b []byte) format {
	return format{bits: b[0], depth: b[1], bigEndian: b[2] != 0, trueColor: b[3] != 0,
		redMax: binary.BigEndian.Uint16(b[4:]), greenMax: binary.BigEndian.Uint16(b[6:]), blueMax: binary.BigEndian.Uint16(b[8:]),
		redShift: b[10], greenShift: b[11], blueShift: b[12]}
}

func flag(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// sendRaw sends the whole picture as one rectangle of raw pixels in the viewer's format.
func sendRaw(w io.Writer, f format, pic image.Image) error {
	r := pic.Bounds()
	head := []byte{0, 0, 0, 1}
	head = binary.BigEndian.AppendUint16(head, 0)
	head = binary.BigEndian.AppendUint16(head, 0)
	head = binary.BigEndian.AppendUint16(head, uint16(r.Dx()))
	head = binary.BigEndian.AppendUint16(head, uint16(r.Dy()))
	head = binary.BigEndian.AppendUint32(head, 0)
	size := int(f.bits) / 8
	if size != 1 && size != 2 && size != 4 {
		size = 4
	}
	px := make([]byte, 0, r.Dx()*r.Dy()*size)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := color.NRGBAModel.Convert(pic.At(x, y)).(color.NRGBA)
			v := uint32(c.R)*uint32(f.redMax)/255<<f.redShift | uint32(c.G)*uint32(f.greenMax)/255<<f.greenShift | uint32(c.B)*uint32(f.blueMax)/255<<f.blueShift
			switch {
			case size == 4 && f.bigEndian:
				px = binary.BigEndian.AppendUint32(px, v)
			case size == 4:
				px = binary.LittleEndian.AppendUint32(px, v)
			case size == 2 && f.bigEndian:
				px = binary.BigEndian.AppendUint16(px, uint16(v))
			case size == 2:
				px = binary.LittleEndian.AppendUint16(px, uint16(v))
			default:
				px = append(px, byte(v))
			}
		}
	}
	if _, err := w.Write(head); err != nil {
		return err
	}
	_, err := w.Write(px)
	return err
}
