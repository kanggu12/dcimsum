package alerts

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Times of the engine.
const (
	// lookEvery is how often the faults are looked at. They come from collections minutes apart.
	lookEvery = 10 * time.Second
	// settle is how long a message waits for what belongs with it when little has happened.
	settle = 30 * time.Second
	// A rack that lost its power is found over several rounds of collection, which start a minute
	// apart: once wave devices, or racks with a fault of their own, have something new, the
	// message waits until waveGap has passed without another, and no longer than waveMax.
	wave    = 3
	waveGap = 70 * time.Second
	waveMax = 3 * time.Minute
	// between is the least time from one message about faults to the next on the same channel.
	between = 2 * time.Minute
	// atOnce is how many channels are sent to at the same time, one message each.
	atOnce = 4
	// spacing is the pause between two messages to one channel: Slack takes about one a second.
	spacing = time.Second
	// keepTrying is how old a message gets before it is given up.
	keepTrying = 24 * time.Hour
)

// gaps are the waits between the tries of a message; the last one repeats.
var gaps = []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour}

// gapAfter is the wait after the nth try.
func gapAfter(n int64) time.Duration { return gaps[min(max(n, 1), int64(len(gaps)))-1] }

// Engine finds what is to be told and sends it.
type Engine struct {
	store    *store.Store
	vault    *vault.Vault
	settings *settings.Cache
	log      *slog.Logger
	sender   *Sender
	// changed is told when a message was queued or sent, so that open pages show it.
	changed func(channel int64)
	// url is the address people open dcimsum at, for the links; empty leaves them out.
	url string
	now func() time.Time

	// seen is when each new fault (or end of one) was first found to be due, by channel: a
	// message waits from there for what belongs with it.
	seen map[int64]map[news]time.Time
	// unsaved are the results that could not be stored, as when the disk is full. Their messages
	// are not sent again for it; mu guards them, busy and next.
	mu      sync.Mutex
	unsaved map[int64]store.AlertResult
	busy    map[int64]bool
	next    map[int64]time.Time
	slots   chan struct{}
	wake    chan struct{}
	wg      sync.WaitGroup
	cancel  context.CancelFunc
	// counts since the start, for /metrics.
	sent, failed atomic.Int64
}

// news is one thing a channel is to be told: a fault at a level, or that it is over.
type news struct {
	issue int64
	what  string
}

// Options are the parts an engine works with.
type Options struct {
	Store    *store.Store
	Vault    *vault.Vault
	Settings *settings.Cache
	Log      *slog.Logger
	Sender   *Sender
	URL      string
	Changed  func(channel int64)
}

// New makes an engine. Start starts it; a test message can be sent without.
func New(o Options) *Engine {
	if o.Changed == nil {
		o.Changed = func(int64) {}
	}
	return &Engine{store: o.Store, vault: o.Vault, settings: o.Settings, log: o.Log, sender: o.Sender, url: o.URL, changed: o.Changed, now: time.Now,
		seen: map[int64]map[news]time.Time{}, unsaved: map[int64]store.AlertResult{}, busy: map[int64]bool{}, next: map[int64]time.Time{},
		slots: make(chan struct{}, atOnce), wake: make(chan struct{}, 1)}
}

// Start looks at the faults and sends what is in the queue until Stop.
func (e *Engine) Start(ctx context.Context) {
	ctx, e.cancel = context.WithCancel(ctx)
	e.wg.Add(2)
	go func() {
		defer e.wg.Done()
		t := time.NewTicker(lookEvery)
		defer t.Stop()
		for {
			if err := e.look(ctx); err != nil && ctx.Err() == nil {
				e.log.Error("working out what to alert", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	go func() {
		defer e.wg.Done()
		for {
			wait, err := e.dispatch(ctx)
			if err != nil && ctx.Err() == nil {
				e.log.Error("reading the alerts to send", "error", err)
			}
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			case <-e.wake:
				t.Stop()
			}
		}
	}()
}

// Stop ends the engine and waits for what is being sent, which gives up at once. A message cut
// off on its way stays in the queue, and goes again with the same key after the next start.
func (e *Engine) Stop() {
	if e.cancel == nil {
		return
	}
	e.cancel()
	e.wg.Wait()
}

// Wake has the queue looked at now, after something was put in it.
func (e *Engine) Wake() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Running is whether the queue is being sent.
func (e *Engine) Running() bool { return e.cancel != nil }

// ThisHost is whether alerts may go to this host's own addresses.
func (e *Engine) ThisHost() bool { return e.sender.ThisHost }

// Counts are how many messages were sent and given up since the start.
func (e *Engine) Counts() (sent, failed int64) { return e.sent.Load(), e.failed.Load() }

// look works out what each channel is to be told and queues the messages whose time has come.
func (e *Engine) look(ctx context.Context) error {
	channels, err := e.store.ListAlertChannels(ctx, e.store.Read())
	if err != nil || len(channels) == 0 {
		return err
	}
	now := e.now()
	at := model.Millis(now.UnixMilli())
	if err := e.store.Write(ctx, func(tx *sql.Tx) error { return e.store.SettleAlerts(ctx, tx, channels, at) }); err != nil {
		return err
	}
	var errs []error
	for i := range channels {
		c := &channels[i]
		opened, ended, err := e.store.AlertsDue(ctx, e.store.Read(), c, at)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		last, err := e.store.LastAlertAt(ctx, e.store.Read(), c.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !e.ripe(c.ID, opened, ended, last.Time(), now) {
			continue
		}
		if err := e.queue(ctx, c, at); err != nil {
			errs = append(errs, err)
		}
	}
	// What was gathered for a channel that is gone is not kept.
	for id := range e.seen {
		if !hasChannel(channels, id) {
			delete(e.seen, id)
		}
	}
	return errors.Join(errs...)
}

func hasChannel(list []model.AlertChannel, id int64) bool {
	for i := range list {
		if list[i].ID == id {
			return true
		}
	}
	return false
}

// ripe tells whether a channel's news go out now, or wait for what may belong with them.
func (e *Engine) ripe(channel int64, opened, ended []model.Issue, last, now time.Time) bool {
	before := e.seen[channel]
	seen := make(map[news]time.Time, len(opened)+len(ended))
	// What the faults are of, each device and each rack once: a rack's own fault (check.overdue) has
	// no device, and twenty racks overdue at once are a wave as twenty devices are.
	type thing struct{ device, rack int64 }
	things := map[thing]bool{}
	var first, newest time.Time
	note := func(i *model.Issue, what string) {
		k := news{i.ID, what}
		at, ok := before[k]
		// A clock that was set back makes the time of the first look one still to come.
		if !ok || at.After(now) {
			at = now
		}
		seen[k] = at
		// A device's fault is the device's, whatever rack it is in; one of no device is its rack's.
		of := thing{device: i.DeviceID}
		if i.DeviceID == 0 && i.RackID != nil {
			of = thing{rack: *i.RackID}
		}
		things[of] = true
		if first.IsZero() || at.Before(first) {
			first = at
		}
		if at.After(newest) {
			newest = at
		}
	}
	for i := range opened {
		note(&opened[i], opened[i].Level)
	}
	for i := range ended {
		note(&ended[i], "ended")
	}
	// What is no longer due (over again within the wait, acknowledged) is forgotten with before.
	e.seen[channel] = seen
	if len(seen) == 0 {
		return false
	}
	if since := now.Sub(last); since >= 0 && since < between {
		return false
	}
	if len(things) >= wave {
		return now.Sub(newest) >= waveGap || now.Sub(first) >= waveMax
	}
	return now.Sub(first) >= settle
}

// queue puts what a channel is to be told in the queue, as one message.
func (e *Engine) queue(ctx context.Context, c *model.AlertChannel, at model.Millis) error {
	queued := false
	err := e.store.Write(ctx, func(tx *sql.Tx) error {
		queued = false
		// Asked again inside the write: what is told and what is noted as told are the same.
		cur, err := e.store.GetAlertChannel(ctx, tx, c.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		opened, ended, err := e.store.AlertsDue(ctx, tx, cur, at)
		if err != nil || len(opened)+len(ended) == 0 {
			return err
		}
		m := e.message("issues", at)
		m.OpenedCount, m.EndedCount, m.Opened, m.Ended = int64(len(opened)), int64(len(ended)), faultsOf(opened), faultsOf(ended)
		content, err := json.Marshal(m)
		if err != nil {
			return err
		}
		_, err = e.store.QueueAlert(ctx, tx, &store.AlertMessage{Content: content, AlertSend: model.AlertSend{
			ChannelID: c.ID, Kind: m.Event, Key: NewKey(), Title: m.title(cur.Language), Opened: m.OpenedCount, Ended: m.EndedCount,
		}}, opened, ended)
		queued = err == nil
		return err
	})
	if queued && err == nil {
		delete(e.seen, c.ID)
		e.changed(c.ID)
		e.Wake()
	}
	return err
}

// message is a message with who sends it filled in.
func (e *Engine) message(event string, at model.Millis) Message {
	site := e.settings.String("install.name")
	if site == "" {
		site = "dcimsum"
	}
	return Message{Event: event, Site: plain(site), URL: e.url, At: at}
}

// NewKey names a message apart from every other.
func NewKey() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// dispatch starts sending what is due, and says how long until there may be more to do.
func (e *Engine) dispatch(ctx context.Context) (time.Duration, error) {
	const idle = 30 * time.Second
	e.saveResults(ctx)
	now := e.now()
	list, err := e.store.WaitingAlerts(ctx, e.store.Read(), model.Millis(now.UnixMilli()))
	if err != nil {
		return idle, err
	}
	wait := idle
	for i := range list {
		m := &list[i]
		e.mu.Lock()
		_, unsaved := e.unsaved[m.ID]
		skip := unsaved || e.busy[m.ChannelID]
		if pause := e.next[m.ChannelID].Sub(now); !skip && pause > 0 {
			skip, wait = true, min(wait, pause)
		}
		if !skip {
			e.busy[m.ChannelID] = true
		}
		e.mu.Unlock()
		if skip {
			// One being sent wakes this up when it is done.
			continue
		}
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			pause := spacing
			select {
			case e.slots <- struct{}{}:
				if !e.deliver(ctx, m) {
					pause = idle
				}
				<-e.slots
			case <-ctx.Done():
			}
			e.mu.Lock()
			delete(e.busy, m.ChannelID)
			e.next[m.ChannelID] = e.now().Add(pause)
			e.mu.Unlock()
			e.Wake()
		}()
	}
	next, err := e.store.NextAlertAt(ctx, e.store.Read())
	if err != nil {
		return wait, err
	}
	// What is due and not started waits for the one before it, or for its channel's pause.
	if until := next.Time().Sub(now); next > 0 && until > 0 {
		wait = min(wait, until)
	}
	return max(wait, 50*time.Millisecond), nil
}

// deliver makes one try at a message and notes how it went. It is false when the database would
// not have it noted, and nothing was sent: that is not asked again every second.
func (e *Engine) deliver(ctx context.Context, m *store.AlertMessage) bool {
	now := e.now()
	gap := gapAfter(m.Attempts + 1)
	// Noted before it is sent: were the server to die now, the try counts, and the next one waits
	// its time. Without the note the message is not sent at all.
	err := e.store.Write(ctx, func(tx *sql.Tx) error {
		return e.store.TryAlert(ctx, tx, m.ID, model.Millis(now.UnixMilli()), model.Millis(now.Add(gap).UnixMilli()))
	})
	if errors.Is(err, store.ErrNotFound) {
		return true
	}
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("noting an alert before sending it", "alert", m.ID, "error", err)
		}
		return false
	}
	d, out := e.delivery(ctx, m.ChannelID, m.Key, m.Content)
	if d != nil {
		out = e.sender.Send(ctx, d)
	}
	if ctx.Err() != nil && out.Error != "" {
		// Stopped on the way, which says nothing of the receiver.
		return true
	}
	r := store.AlertResult{Error: out.Error, Detail: out.Detail, Status: int64(out.Status)}
	if out.Error != "" && out.Again && now.Sub(m.CreatedAt.Time()) < keepTrying {
		r.NextAt = model.Millis(now.Add(max(gap, out.After)).UnixMilli())
	}
	switch {
	case out.Error == "":
		e.sent.Add(1)
		e.log.Debug("alert sent", "alert", m.ID, "channel", m.ChannelID)
	case r.NextAt == 0:
		e.failed.Add(1)
		e.log.Warn("an alert was not sent and is given up", "alert", m.ID, "channel", m.ChannelID, "reason", out.Error, "detail", out.Detail)
	default:
		e.log.Info("an alert was not sent, trying again later", "alert", m.ID, "channel", m.ChannelID, "reason", out.Error, "detail", out.Detail, "next", r.NextAt.Time())
	}
	e.mu.Lock()
	e.unsaved[m.ID] = r
	e.mu.Unlock()
	e.saveResults(ctx)
	e.changed(m.ChannelID)
	return true
}

// delivery reads what a message needs on its way. Without it, the outcome says why.
func (e *Engine) delivery(ctx context.Context, channel int64, key string, content model.RawJSON) (*Delivery, outcome) {
	c, err := e.store.GetAlertChannel(ctx, e.store.Read(), channel)
	if err != nil {
		return nil, outcome{Error: "protocol", Detail: err.Error(), Again: true}
	}
	sealed, err := e.store.AlertSecret(ctx, e.store.Read(), channel)
	if err != nil {
		return nil, outcome{Error: "protocol", Detail: err.Error(), Again: true}
	}
	secret, err := e.vault.OpenChannel(channel, sealed)
	if err != nil {
		return nil, outcome{Error: "secret", Detail: err.Error()}
	}
	d := &Delivery{Channel: c, Secret: secret, Key: key, Zone: e.zone()}
	if err := json.Unmarshal(content, &d.Message); err != nil {
		return nil, outcome{Error: "protocol", Detail: err.Error()}
	}
	return d, outcome{}
}

// zone is the time zone of the installation.
func (e *Engine) zone() *time.Location {
	if z, err := time.LoadLocation(e.settings.String("install.timezone")); err == nil {
		return z
	}
	return time.UTC
}

// saveResults stores how tries went. One that cannot be stored is kept, and its message not sent
// again, until it can: a full disk would otherwise send the same alert every half minute.
func (e *Engine) saveResults(ctx context.Context) {
	// What was sent is noted also when the server is being stopped.
	ctx = context.WithoutCancel(ctx)
	e.mu.Lock()
	results := make(map[int64]store.AlertResult, len(e.unsaved))
	for id, r := range e.unsaved {
		results[id] = r
	}
	e.mu.Unlock()
	for id, r := range results {
		err := e.store.Write(ctx, func(tx *sql.Tx) error {
			return e.store.EndAlert(ctx, tx, id, r, model.Millis(e.now().UnixMilli()))
		})
		if err != nil {
			e.log.Error("storing how an alert went", "alert", id, "error", err)
			return
		}
		e.mu.Lock()
		delete(e.unsaved, id)
		e.mu.Unlock()
	}
}

// Test sends a test message to a channel now, past the queue, and puts how it went in the log.
// It works for a channel that is turned off, so that one can be tried before it is turned on.
func (e *Engine) Test(ctx context.Context, channel int64, by string) (int64, error) {
	c, err := e.store.GetAlertChannel(ctx, e.store.Read(), channel)
	if err != nil {
		return 0, err
	}
	now := model.Millis(e.now().UnixMilli())
	m := e.message("test", now)
	content, err := json.Marshal(m)
	if err != nil {
		return 0, err
	}
	key := NewKey()
	d, out := e.delivery(ctx, channel, key, content)
	if d != nil {
		out = e.sender.Send(ctx, d)
	}
	v := store.AlertMessage{Content: content, AlertSend: model.AlertSend{
		ChannelID: channel, Kind: "test", Key: key, Title: m.title(c.Language), State: "sent", Attempts: 1, TriedAt: &now,
		Error: out.Error, Detail: out.Detail, By: by, CreatedAt: now,
	}}
	done := model.Millis(e.now().UnixMilli())
	v.DoneAt = &done
	if out.Error != "" {
		v.State = "failed"
	}
	if out.Status != 0 {
		n := int64(out.Status)
		v.Status = &n
	}
	var id int64
	// The message is out: whoever asked may have closed the page, and the log says it all the same.
	ctx = context.WithoutCancel(ctx)
	err = e.store.Write(ctx, func(tx *sql.Tx) (err error) { id, err = e.store.LogAlert(ctx, tx, &v); return })
	if err == nil {
		e.changed(channel)
	}
	return id, err
}
