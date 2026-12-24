package alerts

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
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
	// brokenTries is how often a message to a ticket is tried in a row that its service answers with an error of its own.
	brokenTries = 4
	// unheard is how long a service is left alone after a ticket that it did not say it opened: it may still be at it,
	// and what it opened takes a while to be found.
	unheard = time.Minute
	// keepTrying is how old a message gets before it is given up.
	keepTrying = 24 * time.Hour
	// probe is how often a channel whose message was given up is tried with a new one, which says what is wrong then.
	probe = time.Hour
	// aliveAt is the hour at which a sign that comes once a day is sent.
	aliveAt = 9
)

// gaps are the waits between the tries of a message; the last one repeats.
var gaps = []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour}

// gapAfter is the wait after the nth try.
func gapAfter(n int64) time.Duration { return gaps[min(max(n, 1), int64(len(gaps)))-1] }

// Engine finds what is to be told and sends it.
type Engine struct {
	real     func(ctx context.Context, secret string) (string, error)
	store    *store.Store
	vault    *vault.Vault
	settings *settings.Cache
	log      *slog.Logger
	sender   *Sender
	// changed is told when a message was queued or sent, so that open pages show it, and ticketed when a ticket
	// was opened or has another state.
	changed  func(channel int64)
	ticketed func()
	// standin answers for the channels of the example, which lead nowhere.
	standin Standin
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
	// reads is how the reading of each channel's tickets goes, and owed when each was last asked for what it still has
	// to hear of what was deleted.
	reads map[int64]*reading
	owed  map[int64]time.Time
	// working are the work orders that a ticket is being opened for, and late until when none is opened for one whose
	// service did not say whether it did.
	working map[int64]bool
	late    map[int64]time.Time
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
	Ticketed func()
	Standin  Standin
	// Real reads what a channel has in a secret store; nil where nothing is.
	Real func(ctx context.Context, secret string) (string, error)
}

// New makes an engine. Start starts it; a test message can be sent without.
func New(o Options) *Engine {
	if o.Changed == nil {
		o.Changed = func(int64) {}
	}
	if o.Ticketed == nil {
		o.Ticketed = func() {}
	}
	e := &Engine{ticketed: o.Ticketed, standin: o.Standin, reads: map[int64]*reading{}, owed: map[int64]time.Time{}, working: map[int64]bool{}, late: map[int64]time.Time{}, real: o.Real, store: o.Store, vault: o.Vault, settings: o.Settings, log: o.Log, sender: o.Sender, url: o.URL, changed: o.Changed, now: time.Now,
		seen: map[int64]map[news]time.Time{}, unsaved: map[int64]store.AlertResult{}, busy: map[int64]bool{}, next: map[int64]time.Time{},
		slots: make(chan struct{}, atOnce), wake: make(chan struct{}, 1)}
	e.store.OnLeft(e.left)
	return e
}

// Standin answers in the place of a service that is not there.
type Standin interface {
	// AnswersFor is whether a channel is one of those.
	AnswersFor(ctx context.Context, c *model.AlertChannel) bool
}

// Start looks at the faults and sends what is in the queue until Stop.
func (e *Engine) Start(ctx context.Context) {
	ctx, e.cancel = context.WithCancel(ctx)
	e.wg.Add(3)
	go func() {
		defer e.wg.Done()
		e.readAll(ctx)
	}()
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
	never, err := e.store.NeverOpened(ctx, e.store.Read())
	if err != nil {
		return err
	}
	if err := e.store.Write(ctx, func(tx *sql.Tx) error {
		for _, id := range never {
			// Its issues are over, and nobody waits for it any more.
			if err := e.store.DropTicket(ctx, tx, id); err != nil {
				return err
			}
		}
		return e.store.SettleAlerts(ctx, tx, channels, at)
	}); err != nil {
		return err
	}
	if len(never) > 0 {
		e.ticketed()
	}
	var errs []error
	for i := range channels {
		c := &channels[i]
		pace, err := e.store.PaceOf(ctx, e.store.Read(), c.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := e.alive(ctx, c, pace, now); err != nil {
			errs = append(errs, err)
		}
		if err := e.queueOwed(ctx, c, pace, now); err != nil {
			errs = append(errs, err)
		}
		news, err := e.store.AlertsDue(ctx, e.store.Read(), c, at)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !e.ripe(c.ID, news, pace.Last.Time(), now) {
			continue
		}
		// While one is on its way, or tried again and again, what comes after it gathers for the next: a receiver that
		// was away gets one message about how things are then, and not all that there were.
		if pace.Waiting > 0 || c.FailedAt != nil && now.Sub(pace.Tried.Time()) < probe {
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
	for id := range e.owed {
		if !hasChannel(channels, id) {
			delete(e.owed, id)
		}
	}
	return errors.Join(errs...)
}

// aliveSince is when the last sign was due that dcimsum works, at now: every so many minutes from midnight on, by the
// clock of the installation, and once a day in the morning.
func aliveSince(minutes int64, now time.Time) time.Time {
	if minutes >= 24*60 {
		at := time.Date(now.Year(), now.Month(), now.Day(), aliveAt, 0, 0, 0, now.Location())
		if at.After(now) {
			at = time.Date(now.Year(), now.Month(), now.Day()-1, aliveAt, 0, 0, 0, now.Location())
		}
		return at
	}
	return now.Add(-time.Duration(int64(now.Hour()*60+now.Minute())%minutes)*time.Minute - time.Duration(now.Second())*time.Second).Truncate(time.Second)
}

// alive queues a sign that dcimsum works when one is due: whoever waits for it is told by its absence. It comes also in
// a quiet time and outside of the channel's hours. One that is not taken is not tried again, as the next one follows.
func (e *Engine) alive(ctx context.Context, c *model.AlertChannel, pace store.AlertPace, now time.Time) error {
	if !c.Enabled || c.AliveMinutes <= 0 || pace.AliveWaits || !pace.Alive.Time().Before(aliveSince(c.AliveMinutes, now.In(e.zone()))) {
		return nil
	}
	m := e.message(ctx, "alive", model.Millis(now.UnixMilli()))
	var err error
	if m.Critical, m.Warning, err = e.store.OpenIssueCounts(ctx, e.store.Read()); err != nil {
		return err
	}
	content, err := json.Marshal(m)
	if err != nil {
		return err
	}
	err = e.store.Write(ctx, func(tx *sql.Tx) error {
		w := m.words(how{lang: c.Language, zone: e.zone()})
		_, err := e.store.QueueAlive(ctx, tx, &store.AlertMessage{Content: content, AlertSend: model.AlertSend{ChannelID: c.ID, Kind: "alive", Key: NewKey(), Title: w.Title, CreatedAt: m.At}})
		return err
	})
	if err == nil {
		e.changed(c.ID)
		e.Wake()
	}
	return err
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
func (e *Engine) ripe(channel int64, n *store.AlertNews, last, now time.Time) bool {
	before := e.seen[channel]
	seen := make(map[news]time.Time, n.Len())
	// What the faults are of, each device, each rack and each room once: a rack's own fault (check.overdue)
	// has no device, and twenty racks overdue at once are a wave as twenty devices are. One of the
	// installation is of none of them.
	type thing struct{ device, rack, room int64 }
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
		} else if i.DeviceID == 0 && i.RoomID != nil {
			of = thing{room: *i.RoomID}
		}
		things[of] = true
		if first.IsZero() || at.Before(first) {
			first = at
		}
		if at.After(newest) {
			newest = at
		}
	}
	for i := range n.Opened {
		note(&n.Opened[i], n.Opened[i].Level)
	}
	for _, l := range []struct {
		list []model.Issue
		what string
	}{{n.Again, "again"}, {n.Ended, "ended"}, {n.Acked, "acked"}} {
		for i := range l.list {
			note(&l.list[i], l.what)
		}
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
		due, err := e.store.AlertsDue(ctx, tx, cur, at)
		if err != nil || due.Len() == 0 {
			return err
		}
		switch {
		case model.OpensTickets(cur.Kind):
			queued, err = e.queueTickets(ctx, tx, cur, due, at)
			return err
		case model.OfEach(cur.Kind):
			if err := e.name(ctx, tx); err != nil {
				return err
			}
			firstOf(due, eachAtOnce)
		}
		m := e.message(ctx, "issues", at)
		if err := m.fill(ctx, tx, e.store, cur.ID, due); err != nil {
			return err
		}
		content, err := json.Marshal(m)
		if err != nil {
			return err
		}
		_, err = e.store.QueueAlert(ctx, tx, &store.AlertMessage{Content: content, AlertSend: model.AlertSend{
			ChannelID: c.ID, Kind: m.Event, Key: NewKey(), Title: m.title(how{lang: cur.Language, title: cur.TitleTemplate}), Opened: m.OpenedCount, Ended: m.EndedCount, CreatedAt: at,
		}}, due)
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

// address is where people open dcimsum, for the links: as the server was told, or as whoever saved a channel last had
// it open.
func (e *Engine) address(ctx context.Context) string {
	if e.url != "" {
		return e.url
	}
	at, err := e.store.GetMeta(ctx, e.store.Read(), store.AlertsOpenedAt)
	if err != nil {
		// Without it the messages have no links.
		return ""
	}
	return at
}

// message is a message with who sends it filled in.
func (e *Engine) message(ctx context.Context, event string, at model.Millis) Message {
	site := e.settings.String("install.name")
	if site == "" {
		site = "dcimsum"
	}
	return Message{Event: event, Site: plain(site), URL: e.address(ctx), At: at}
}

// fill puts what a channel is to be told into a message.
func (m *Message) fill(ctx context.Context, tx *sql.Tx, s *store.Store, channel int64, n *store.AlertNews) error {
	m.OpenedCount, m.EndedCount, m.AgainCount, m.AckedCount = int64(len(n.Opened)), int64(len(n.Ended)), int64(len(n.Again)), int64(len(n.Acked))
	m.Opened, m.Ended, m.Again, m.Acked = faultsOf(n.Opened, m.URL), faultsOf(n.Ended, m.URL), faultsOf(n.Again, m.URL), faultsOf(n.Acked, m.URL)
	if len(n.Via) > 0 {
		names, err := s.AlertChannelNames(ctx, tx)
		if err != nil {
			return err
		}
		for i := range m.Opened {
			m.Opened[i].PassedBy = plain(names[n.Via[m.Opened[i].ID]])
		}
	}
	var err error
	m.Refs, err = s.AlertThreads(ctx, tx, channel, n)
	return err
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
	next := now.Add(gap)
	if m.TicketID != nil {
		// What asks a Jira for a ticket and hears nothing may have it all the same, a little later.
		next = now.Add(eachWait + max(gap, unheard))
	}
	// Noted before it is sent: were the server to die now, the try counts, and the next one waits
	// its time. Without the note the message is not sent at all.
	err := e.store.Write(ctx, func(tx *sql.Tx) error {
		return e.store.TryAlert(ctx, tx, m.ID, model.Millis(now.UnixMilli()), model.Millis(next.UnixMilli()))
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
	if d != nil && m.TicketID != nil {
		if d.Ticket, err = e.store.GetTicket(ctx, e.store.Read(), *m.TicketID); err != nil && !errors.Is(err, store.ErrNotFound) {
			d, out = nil, outcome{Error: "protocol", Detail: err.Error(), Again: true}
		}
		if d != nil && d.Ticket != nil && (d.Ticket.ChannelID == nil || *d.Ticket.ChannelID != m.ChannelID) {
			// The channel was pointed at another server a moment ago, which put an end to the message.
			return true
		}
	}
	if d != nil {
		d.Step, d.Said = m.Step, m.Detail
		// What one ticket breaks its service with is not tried many times in a row: the others wait behind it.
		if d.Ticket != nil && d.Ticket.Key != "" {
			if d.Last = m.Attempts+1 >= brokenTries; !d.Last {
				refuses, err := e.store.RefusingTickets(ctx, e.store.Read(), m.ChannelID)
				d.Last = err == nil && refuses[d.Ticket.ID]
			}
		}
		// A ticket that is older than its message was to be opened by another one, which was given up.
		d.Tried = m.Attempts > 0 || d.Ticket != nil && d.Ticket.CreatedAt < m.CreatedAt
		out = e.sender.Send(ctx, d)
		if out.Status == http.StatusInternalServerError && d.Last {
			out.Again = false
		}
	}
	if ctx.Err() != nil && out.Error != "" {
		// Stopped on the way, which says nothing of the receiver.
		return true
	}
	r := store.AlertResult{Error: out.Error, Detail: out.Detail, Status: int64(out.Status), Step: out.Step, Ticket: out.Ticket}
	if out.Error != "" && out.Again && m.Kind != "alive" && now.Sub(m.CreatedAt.Time()) < keepTrying {
		if m.TicketID != nil && (d == nil || d.Ticket == nil || d.Ticket.Key == "") {
			gap = max(gap, unheard)
		}
		// From when the answer came, or was waited for in vain: a try may take longer than the wait after it.
		r.NextAt = model.Millis(e.now().Add(max(gap, out.After)).UnixMilli())
	}
	switch {
	case out.More:
		r.NextAt = model.Millis(e.now().UnixMilli())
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
	if out.Ticket != nil {
		e.ticketed()
	}
	return true
}

// delivery reads what a message needs on its way. Without it, the outcome says why.
func (e *Engine) delivery(ctx context.Context, channel int64, key string, content model.RawJSON) (*Delivery, outcome) {
	d, out := e.way(ctx, channel, key)
	if d == nil {
		return nil, out
	}
	if err := json.Unmarshal(content, &d.Message); err != nil {
		return nil, outcome{Error: "protocol", Detail: err.Error()}
	}
	return d, outcome{}
}

// way is a delivery with nothing in it yet.
func (e *Engine) way(ctx context.Context, channel int64, key string) (*Delivery, outcome) {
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
	if secret, err = e.realSecret(ctx, secret); err != nil {
		// The store may answer again, as an address does.
		return nil, outcome{Error: "secret", Detail: err.Error(), Again: true}
	}
	return e.bring(ctx, c, secret, key), outcome{}
}

// bring is a delivery by a channel, stored or not.
func (e *Engine) bring(ctx context.Context, c *model.AlertChannel, secret vault.ChannelSecret, key string) *Delivery {
	d := &Delivery{Channel: c, Secret: secret, Key: key, Zone: e.zone()}
	// Without it, as before the first message, the issues of two installations are not apart.
	d.Install, _ = e.store.GetMeta(ctx, e.store.Read(), installName)
	d.Made = e.standin != nil && c.ID != 0 && e.standin.AnswersFor(ctx, c)
	return d
}

// installName is the key in meta of a name of the installation that no other has.
const installName = "install.id"

// name gives the installation that name when it has none.
func (e *Engine) name(ctx context.Context, tx *sql.Tx) error {
	if had, err := e.store.GetMeta(ctx, tx, installName); err != nil || had != "" {
		return err
	}
	return e.store.SetMeta(ctx, tx, installName, NewKey()[:16])
}

// firstOf leaves the first so many of what is due, the worst first: the rest comes with the next message.
func firstOf(due *store.AlertNews, n int) {
	for _, l := range []*[]model.Issue{&due.Opened, &due.Again, &due.Ended, &due.Acked} {
		*l = (*l)[:min(n, len(*l))]
		n -= len(*l)
	}
}

// realSecret is an address and a secret as they are used, of a channel that may have them in a secret store.
func (e *Engine) realSecret(ctx context.Context, s vault.ChannelSecret) (vault.ChannelSecret, error) {
	if e.real == nil {
		return s, nil
	}
	var err error
	if s.Address, err = e.real(ctx, s.Address); err == nil {
		s.Secret, err = e.real(ctx, s.Secret)
	}
	return s, err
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
	// What was sent is noted also when the server is being stopped, and when another one leads by now: that one would
	// send it once more when its time to be tried again comes.
	ctx = store.NotLeading(context.WithoutCancel(ctx))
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
// It works for a channel that is turned off, so that one can be tried before it is turned on. One that opens
// tickets opens one, which is of no issue and is not read again.
func (e *Engine) Test(ctx context.Context, channel int64, by string) (int64, error) {
	c, err := e.store.GetAlertChannel(ctx, e.store.Read(), channel)
	if err != nil {
		return 0, err
	}
	now := model.Millis(e.now().UnixMilli())
	m := e.sample(ctx, "test", c.Language, now)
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
		ChannelID: channel, Kind: "test", Key: key, Title: m.words(how{lang: c.Language, zone: e.zone()}).Title, State: "sent", Attempts: 1, TriedAt: &now,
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
	if out.Ticket != nil && out.Ticket.Key != "" {
		// Its key is said beside what went wrong after it, if anything did.
		v.Title += ": " + out.Ticket.Key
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

// Try sends a test message by a channel that is not stored, as it stands in a form, and says how it went. It is not in
// the log, which is that of the channels there are.
func (e *Engine) Try(ctx context.Context, c *model.AlertChannel, secret vault.ChannelSecret) store.AlertResult {
	secret, err := e.realSecret(ctx, secret)
	if err != nil {
		return store.AlertResult{Error: "secret", Detail: err.Error()}
	}
	d := e.bring(ctx, c, secret, NewKey())
	d.Message = e.sample(ctx, "test", c.Language, model.Millis(e.now().UnixMilli()))
	out := e.sender.Send(ctx, d)
	return store.AlertResult{Error: out.Error, Detail: out.Detail, Status: int64(out.Status), Ticket: out.Ticket}
}

// MessagePreview is a message as a channel would send it.
type MessagePreview struct {
	MessageText
	// Plain is it as text alone, Payload what a webhook gets, and HTML a mail's.
	Plain   string        `json:"plain"`
	Subject string        `json:"subject" doc:"A mail's."`
	Payload model.RawJSON `json:"payload" doc:"What the webhook would get, or the service's API would be sent; null for mail."`
	HTML    string        `json:"html" doc:"The mail as HTML; empty for a webhook."`
	// Real is whether it is made of faults there were, and not of an example.
	Real bool `json:"real"`
}

// PreviewOf puts a message about some faults into the form of a channel, or one of an example without any.
func (e *Engine) PreviewOf(ctx context.Context, c *model.AlertChannel, open, over []model.Issue) (*MessagePreview, error) {
	m := e.sample(ctx, "issues", c.Language, model.Millis(e.now().UnixMilli()))
	out := &MessagePreview{Real: len(open)+len(over) > 0}
	if out.Real {
		m.Opened, m.Ended = faultsOf(open, m.URL), faultsOf(over, m.URL)
		m.OpenedCount, m.EndedCount = int64(len(open)), int64(len(over))
	}
	d := &Delivery{Channel: c, Key: "0123456789abcdef0123456789abcdef", Message: m, Zone: e.zone(), Install: "example"}
	if c.Kind == "pagerduty" {
		// It is in each of its events.
		d.Secret.Secret = "…"
	}
	if model.OpensTickets(c.Kind) {
		// One ticket, which begins with what is wrong.
		m.Ended, m.EndedCount = nil, 0
		if groups := together(open); len(groups) > 0 {
			m.Opened, m.OpenedCount = faultsOf(groups[0], m.URL), int64(len(groups[0]))
		} else if out.Real {
			m.Opened, m.OpenedCount = faultsOf(over[:1], m.URL), 1
			m.Opened[0].EndedAt = nil
		}
		d.Message = m
	}
	out.MessageText = d.words()
	if model.OpensTickets(c.Kind) {
		// Nobody acknowledges it there, and its link is among its words.
		out.Ack, out.AckText = "", ""
	}
	out.Plain = out.plainText()
	if c.Kind == "email" {
		out.Subject, out.HTML = plain("["+out.Site+"] "+out.Title), out.html()
		return out, nil
	}
	b, err := json.MarshalIndent(payload(d), "", "  ")
	out.Payload = model.RawJSON(b)
	return out, err
}

// sample is a message about a fault and the end of another, both made up.
func (e *Engine) sample(ctx context.Context, event, lang string, at model.Millis) Message {
	m := e.message(ctx, event, at)
	v := func(n float64) *float64 { return &n }
	const minute = 60_000
	ended := at - 2*minute
	m.Opened = []Fault{{Device: "server-01", Room: sampleRoom[lang], Rack: "A01", Code: health.Inlet, Group: "power", Level: health.Critical, Value: v(41.2), Limit: v(40), Unit: "celsius", OpenedAt: at - 5*minute}}
	m.Ended = []Fault{{Device: "server-02", Room: sampleRoom[lang], Rack: "A01", Code: health.Filesystem, Group: "capacity", Level: health.Warning, Subject: "/data", Value: v(87), Limit: v(90), Unit: "percent", OpenedAt: at - 90*minute, EndedAt: &ended}}
	m.OpenedCount, m.EndedCount = 1, 1
	if m.URL != "" {
		m.Opened[0].URL, m.Ended[0].URL = m.URL+"/issues", m.URL+"/issues"
	}
	return m
}

var sampleRoom = map[string]string{"en": "Room A", "ko": "서버룸 A"}
