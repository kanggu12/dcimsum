package api

import (
	"bufio"
	"context"
	"mime"
	"net/http"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/console"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// What the serial ports print is kept for the devices that are set to it (serial_log). It is read by whoever
// may open a console there: it says what they would have seen.

// trimEvery is after how much more of a device the oldest of it is looked at.
const trimEvery = 1 << 20

// counts are numbers by device, which many add to.
type counts struct {
	mu sync.Mutex
	n  map[int64]int
}

func newCounts() *counts { return &counts{n: map[int64]int{}} }

func (c *counts) add(id int64, n int) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n[id] += n
	return c.n[id]
}

func (c *counts) reset(id int64) { c.mu.Lock(); delete(c.n, id); c.mu.Unlock() }

// newRecorder makes the one that keeps it, which works on the server that leads (KeepSerial).
func (s *Server) newRecorder() *console.Recorder {
	// How much each has grown since the oldest of it was last looked at.
	grown := newCounts()
	return console.NewRecorder(s.consoles, s.log, func(ctx context.Context) ([]console.Port, error) {
		list, err := s.store.SerialPorts(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]console.Port, len(list))
		for i, p := range list {
			out[i] = console.Port{Device: p.ID, Name: p.Name, To: p.To, Version: p.Version}
		}
		return out, nil
	}, func(ctx context.Context, p console.Port) (console.Open, error) {
		term, ok := s.collect.(Terminals)
		if !ok {
			return console.Open{}, collect.Errorf(collect.Unsupported, "this server collects nothing")
		}
		d, err := s.store.GetDevice(ctx, s.store.Read(), p.Device)
		if err != nil {
			return console.Open{}, err
		}
		to, err := s.store.SerialTo(ctx, d.ID)
		if err != nil {
			return console.Open{}, err
		}
		size := collect.Size{Cols: 80, Rows: 24}
		way := collect.SerialWay(d, "")
		return console.Open{
			Info: console.Info{DeviceID: d.ID, Device: d.Name, Kind: collect.ConsoleSerial, Way: way, Shared: true, Cols: size.Cols, Rows: size.Rows},
			To:   to,
			By:   console.Person{Name: "dcimsum"},
			Dial: func(ctx context.Context) (collect.Terminal, string, error) {
				return term.Console(ctx, collect.ConsoleAsk{Device: d.ID, Kind: collect.ConsoleSerial, Way: way, Size: size})
			},
		}, nil
	}, func(ctx context.Context, device int64, at model.Millis, b []byte) error {
		if err := s.store.AddSerial(ctx, device, at, b); err != nil {
			return err
		}
		if grown.add(device, len(b)) >= trimEvery {
			grown.reset(device)
			if err := s.store.TrimSerial(ctx, device); err != nil {
				s.log.Warn("deleting the oldest of a serial log", "device", device, "error", err)
			}
		}
		return nil
	}, func(int64) {})
}

// KeepSerial keeps what the serial ports print until ctx ends.
func (s *Server) KeepSerial(ctx context.Context) { s.recorder.Run(ctx) }

func (s *Server) registerSerialLog(api huma.API) {
	const needs = " Needs the role that the console.role setting names (admin unless it was changed)."
	type Input struct {
		ID     int64  `path:"id" minimum:"1"`
		Before int64  `query:"before" minimum:"0" doc:"What was printed before this place, which the part after it gives as before."`
		Find   string `query:"q" maxLength:"200" doc:"Only lines with these words, the last 1000 of all that is kept."`
	}
	type Output struct {
		Body struct {
			Kept   bool            `json:"kept" doc:"The device is set to have it kept (its serial_log)."`
			Record *console.Record `json:"record,omitempty" doc:"How the keeping goes now; left out where it is not kept, or was only just set to be."`
			// From is null when there is nothing.
			From  *model.Millis `json:"from" doc:"When the first of what is there was printed; null when there is nothing."`
			Bytes int64         `json:"bytes" doc:"How much is kept of it."`
			store.SerialPage
		}
	}
	get := op("getSerialLog", http.MethodGet, "/devices/{id}/serial-log", operator, "What the serial port of a device printed", "Consoles")
	get.Description += needs + " It is kept for a device with serial_log set, for the days of retention.serial_days and at most 16 MiB of each. Lines are as they were printed, without the control codes of a terminal, the last part of them first."
	huma.Register(api, get, func(ctx context.Context, in *Input) (*Output, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		d, err := s.store.GetDevice(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := &Output{}
		out.Body.Kept = d.SerialLog
		if r, ok := s.recorder.State(d.ID); ok {
			out.Body.Record = &r
		} else if d.SerialLog && !s.recorder.Running() {
			// A copy of a database that is only looked at.
			out.Body.Record = &console.Record{Since: model.Now(), Class: "not_running", Detail: "this server collects nothing"}
		}
		page, err := s.store.SerialLog(ctx, d.ID, in.Before, in.Find)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		// After the lines: the other way round the first there ever was could be among them and not counted.
		if out.Body.From, out.Body.Bytes, err = s.store.SerialKept(ctx, d.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		out.Body.SerialPage = *page
		return out, nil
	})

	file := op("downloadSerialLog", http.MethodGet, "/devices/{id}/serial-log/file", operator, "All that is kept of a device's serial port, as a text file", "Consoles")
	file.Description += needs + " Each line has the time it was printed at before it."
	file.Responses = map[string]*huma.Response{"200": {Description: "The file", Content: map[string]*huma.MediaType{"text/plain": {}}}}
	huma.Register(api, file, func(ctx context.Context, in *struct {
		ID int64 `path:"id" minimum:"1"`
	}) (*huma.StreamResponse, error) {
		if err := s.mayConsole(ctx); err != nil {
			return nil, err
		}
		d, err := s.store.GetDevice(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", "text/plain; charset=utf-8")
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": d.Name + "-serial.txt"}))
			// Said before the first byte, as for a backup.
			hc.SetStatus(http.StatusOK)
			w := bufio.NewWriterSize(hc.BodyWriter(), 64<<10)
			err := s.store.EachSerialLine(ctx, d.ID, func(l store.SerialLine) error {
				w.WriteString(l.At.Time().UTC().Format(time.RFC3339))
				w.WriteByte(' ')
				w.WriteString(l.Text)
				return w.WriteByte('\n')
			})
			if err == nil {
				err = w.Flush()
			}
			if err != nil && ctx.Err() == nil {
				s.log.Warn("sending a serial log", "device", d.Name, "error", err)
			}
		}}, nil
	})
}
