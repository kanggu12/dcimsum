package ipmi

import (
	"context"
	"io"
	"iter"
	"log/slog"
	"testing"
	"time"

	"github.com/bougou/go-ipmi/pkg/client"
	"github.com/bougou/go-ipmi/pkg/types"
)

// loopSDR is an SDR repository whose records point back to an earlier one, walked the way the
// library walks it: each record's next id, until 0xffff, until the context ends.
type loopSDR struct {
	// next and kind by record id; the first read asks for id 0, which is the first record.
	next map[uint16]uint16
	kind map[uint16]types.SDRRecordType
}

func (l *loopSDR) GetSDRHeader(_ context.Context, id uint16) (*types.SDRHeader, uint16, error) {
	return &types.SDRHeader{RecordID: id, RecordType: l.kind[id]}, l.next[id], nil
}

func (l *loopSDR) GetSensorsStream(ctx context.Context, _ ...client.SensorFilterOption) iter.Seq[*types.Result[types.Sensor]] {
	return func(yield func(*types.Result[types.Sensor]) bool) {
		for id := uint16(0); id != 0xffff; id = l.next[id] {
			if ctx.Err() != nil {
				return
			}
			k := l.kind[id]
			if k != types.SDRRecordTypeFullSensor && k != types.SDRRecordTypeCompactSensor {
				continue
			}
			if !yield(&types.Result[types.Sensor]{Ok: &types.Sensor{Number: uint8(id), SDRRecordType: k}}) {
				return
			}
		}
	}
}

// A BMC whose SDR repository points back to a record it had: the walk reads each sensor once
// and ends, where the library alone goes round until the read's time is up.
func TestSDRThatLoops(t *testing.T) {
	for _, c := range []struct {
		name string
		sdr  *loopSDR
		want int
	}{
		{"back to a sensor", &loopSDR{
			next: map[uint16]uint16{0: 1, 1: 2, 2: 1},
			kind: map[uint16]types.SDRRecordType{0: types.SDRRecordTypeFullSensor, 1: types.SDRRecordTypeCompactSensor, 2: types.SDRRecordTypeFullSensor},
		}, 3},
		{"round records that are not sensors", &loopSDR{
			next: map[uint16]uint16{0: 1, 1: 2, 2: 3, 3: 2},
			kind: map[uint16]types.SDRRecordType{0: types.SDRRecordTypeFullSensor, 1: types.SDRRecordTypeCompactSensor, 2: types.SDRRecordTypeFRUDeviceLocator, 3: types.SDRRecordTypeManagementControllerDeviceLocator},
		}, 2},
		{"no loop", &loopSDR{
			next: map[uint16]uint16{0: 1, 1: 0xffff},
			kind: map[uint16]types.SDRRecordType{0: types.SDRRecordTypeFullSensor, 1: types.SDRRecordTypeFullSensor},
		}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			s := &session{sdr: c.sdr, log: slog.New(slog.NewTextHandler(io.Discard, nil)), snap: &Snapshot{Missing: map[string]string{}}}
			start := time.Now()
			err := s.sensors(ctx)
			if took := time.Since(start); err != nil || took > time.Second || len(s.snap.Sensors) != c.want {
				t.Fatalf("%d sensors in %v, want %d; err %v", len(s.snap.Sensors), took.Round(time.Millisecond), c.want, err)
			}
		})
	}
}
