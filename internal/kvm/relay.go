package kvm

import (
	"encoding/binary"
	"io"
	"sync"
)

// Relay passes RFB between a browser and a BMC until either side ends, once both have signed in:
// the browser's next message is its ClientInit. input is called for each key, pointer and
// clipboard message of the browser, which is what tells a console that is used from one that is
// only left open: a viewer asks for the screen again and again on its own. It gives the error
// that ended it and whether the BMC's side ended first.
func Relay(browser, bmc io.ReadWriter, input func()) (err error, byBMC bool) {
	type end struct {
		err   error
		byBMC bool
	}
	done := make(chan end, 2)
	go func() {
		_, err := io.Copy(browser, bmc)
		done <- end{err, true}
	}()
	go func() {
		_, err := io.Copy(bmc, &watched{r: browser, input: input})
		done <- end{err, false}
	}()
	e := <-done
	return e.err, e.byBMC
}

// watched reads the browser's messages as they pass, to find the ones a person makes. RFB has no
// length in front of a message, so each one's length is known from its type; a type it does not
// know makes it stop reading them and take all that comes as made by a person, which keeps a
// console that is used open and can only keep an idle one open longer.
type watched struct {
	r     io.Reader
	input func()
	// need is the bytes of the message that is read, and have how many of them are there.
	need []byte
	have int
	// inited is set once ClientInit, a single byte, has passed.
	inited bool
	blind  bool
	mu     sync.Mutex
}

// Read passes what the browser sends on, and looks at it on the way.
func (w *watched) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	if n > 0 {
		w.mu.Lock()
		w.look(p[:n])
		w.mu.Unlock()
	}
	return n, err
}

// The client messages of RFC 6143 and of the extensions that viewers send when a server offers
// them, by the first byte.
const (
	msgSetPixelFormat     = 0
	msgSetEncodings       = 2
	msgUpdateRequest      = 3
	msgKey                = 4
	msgPointer            = 5
	msgCutText            = 6
	msgContinuousUpdates  = 150
	msgFence              = 248
	msgXvp                = 250
	msgSetDesktopSize     = 251
	msgGII                = 252
	msgQEMU               = 255
	qemuExtendedKey       = 0
	headerLongest         = 8
	cutTextExtendedLength = 1 << 31
)

// look takes the next bytes of the browser's messages.
func (w *watched) look(b []byte) {
	if w.blind {
		w.input()
		return
	}
	if !w.inited {
		w.inited = true
		b = b[1:]
	}
	for len(b) > 0 {
		if w.need == nil {
			w.need = make([]byte, 0, headerLongest+1)
		}
		// The head of a message first, as far as its length is told in it: its type says how much
		// more of it that is.
		for {
			want := w.headLength()
			if want < 0 {
				w.blind = true
				w.input()
				return
			}
			if len(w.need) >= want {
				break
			}
			k := min(want-len(w.need), len(b))
			w.need = append(w.need, b[:k]...)
			b = b[k:]
			if len(w.need) < want {
				return
			}
		}
		// Then what is left of it, which is not kept.
		total := w.length()
		if total < 0 {
			w.blind = true
			w.input()
			return
		}
		k := min(total-len(w.need)-w.have, len(b))
		w.have += k
		b = b[k:]
		if len(w.need)+w.have < total {
			return
		}
		switch w.need[0] {
		case msgKey, msgPointer, msgCutText:
			w.input()
		case msgQEMU:
			if w.need[1] == qemuExtendedKey {
				w.input()
			}
		}
		w.need, w.have = nil, 0
	}
}

// headLength is how much of a message must be there to know its length, -1 for a type it does
// not know.
func (w *watched) headLength() int {
	if len(w.need) == 0 {
		return 1
	}
	switch w.need[0] {
	case msgSetPixelFormat, msgUpdateRequest, msgKey, msgPointer, msgContinuousUpdates, msgXvp:
		return 1
	case msgSetEncodings, msgGII:
		return 4
	case msgCutText, msgSetDesktopSize:
		return 8
	case msgFence:
		return 9
	case msgQEMU:
		return 2
	}
	return -1
}

// length is the whole length of the message whose head is there, -1 for one it does not know.
func (w *watched) length() int {
	h := w.need
	switch h[0] {
	case msgSetPixelFormat:
		return 20
	case msgSetEncodings:
		return 4 + 4*int(binary.BigEndian.Uint16(h[2:4]))
	case msgUpdateRequest, msgContinuousUpdates:
		return 10
	case msgKey:
		return 8
	case msgPointer:
		return 6
	case msgCutText:
		n := binary.BigEndian.Uint32(h[4:8])
		if n&cutTextExtendedLength != 0 {
			// The extended clipboard sends the length as a negative number.
			n = -n
		}
		if n > 1<<24 {
			return -1
		}
		return 8 + int(n)
	case msgFence:
		return 9 + int(h[8])
	case msgXvp:
		return 4
	case msgSetDesktopSize:
		return 8 + 16*int(h[6])
	case msgGII:
		// Its subtype's high bit says whether the length is big-endian.
		if h[1]&0x80 != 0 {
			return 4 + int(binary.BigEndian.Uint16(h[2:4]))
		}
		return 4 + int(binary.LittleEndian.Uint16(h[2:4]))
	case msgQEMU:
		if h[1] == qemuExtendedKey {
			return 12
		}
	}
	return -1
}
