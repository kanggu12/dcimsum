// Package alerts tells people of the faults of their devices: it works out what each channel is
// to be told, gathers what belongs together into one message, and sends the messages from a queue
// in the database, so that none is lost when a receiver or this server is away for a while.
package alerts

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/prose"
)

// maxFaults is how many faults of each kind a message carries, the worst first; the counts are of
// all of them. The machine room of a large site losing its power is tens of thousands of faults,
// and receivers refuse a message of megabytes.
const maxFaults = 1000

// maxLines is how many lines a person gets to read of each kind in one message.
const maxLines = 15

// Message is what happened, as it is kept in the queue. It is put into words only when it is
// sent, and a plain webhook gets it as it is, with the words beside it.
type Message struct {
	// Event is issues, test, or alive for a sign that dcimsum works.
	Event string `json:"event"`
	// Site is the installation's name and URL its address, empty when it is not known.
	Site string       `json:"site"`
	URL  string       `json:"url"`
	At   model.Millis `json:"at"`
	// The counts are of every fault; the lists hold at most maxFaults. Opened are new, or worse than they were;
	// Again were told of before and are still there; Ended are over; and Acked are those that someone has said they
	// know of since they were told.
	OpenedCount int64   `json:"opened_count"`
	EndedCount  int64   `json:"ended_count"`
	AgainCount  int64   `json:"again_count"`
	AckedCount  int64   `json:"acked_count"`
	Opened      []Fault `json:"opened"`
	Ended       []Fault `json:"ended"`
	Again       []Fault `json:"again"`
	Acked       []Fault `json:"acked"`
	// Critical and Warning count the open faults of the installation that nobody has said they know of, in a sign
	// that it works.
	Critical int64 `json:"critical,omitempty"`
	Warning  int64 `json:"warning,omitempty"`
	// Refs are the keys of the messages that these faults were told of in before, which a mail answers.
	Refs []string `json:"refs,omitempty"`
	// Of a message to a ticket: how many of the ticket's faults are still there, and how many it is about in all.
	TicketOpen int64 `json:"ticket_open,omitempty"`
	TicketAll  int64 `json:"ticket_all,omitempty"`
}

// Fault is one fault in a message.
type Fault struct {
	ID       int64  `json:"id"`
	DeviceID int64  `json:"device_id"`
	Device   string `json:"device"`
	Room     string `json:"room"`
	Rack     string `json:"rack"`
	Code     string `json:"code"`
	// Group is the group that kind of fault is in, as access.
	Group    string        `json:"group"`
	Level    string        `json:"level"`
	Subject  string        `json:"subject"`
	Value    *float64      `json:"value"`
	Limit    *float64      `json:"limit"`
	Unit     string        `json:"unit"`
	Detail   string        `json:"detail"`
	OpenedAt model.Millis  `json:"opened_at"`
	EndedAt  *model.Millis `json:"ended_at"`
	// URL is where the fault is seen, empty when the address of the installation is not known.
	URL     string `json:"url"`
	AckedBy string `json:"acked_by,omitempty"`
	AckNote string `json:"ack_note,omitempty"`
	// PassedBy is the channel in which nobody said that they know of it, and that passed it on.
	PassedBy string `json:"passed_by,omitempty"`
	// Changed says of a new fault that a ticket has it already: worse than it was, or back after it was over. Of one
	// that ended it says that what it was of is deleted.
	Changed string `json:"changed,omitempty"`
}

// What a ticket is told of a fault that it has.
const (
	worse   = "worse"
	back    = "back"
	removed = "removed"
)

// itself is what a fault of the installation as a whole is of.
const itself = "dcimsum"

// faultsOf are the first maxFaults of a list, as a message has them. url is the address of the installation.
func faultsOf(list []model.Issue, url string) []Fault {
	out := make([]Fault, 0, min(len(list), maxFaults))
	for _, i := range list[:min(len(list), maxFaults)] {
		// A fault of a rack (one not checked in time) has no device: the rack stands in its place, then the room, and
		// dcimsum for one of the installation.
		f := Fault{ID: i.ID, DeviceID: i.DeviceID, Device: plain(cmp.Or(i.DeviceName, i.RackName, i.RoomName, itself)), Room: plain(i.RoomName), Rack: plain(i.RackName),
			Code: i.Code, Level: i.Level, Subject: plain(i.Subject), Value: i.Value, Limit: i.Limit, Unit: i.Unit, Detail: plain(i.Detail), OpenedAt: i.OpenedAt, EndedAt: i.ClosedAt,
			AckedBy: plain(i.AckedBy), AckNote: plain(prose.Text(i.AckNote))}
		for _, g := range health.Groups {
			if slices.Contains(g.Codes, i.Code) {
				f.Group = g.Name
			}
		}
		if url != "" {
			f.URL = url + "/issues?id=" + strconv.FormatInt(i.ID, 10)
		}
		out = append(out, f)
	}
	return out
}

// plain is a text from a device with what does not show taken out, and of a length that leaves
// room for the others: a service's name with a line break in it would start a line of its own.
func plain(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}

// MessageText is a message in words, in parts that each kind of channel sets in its own way.
type MessageText struct {
	// Site is who says it and Title the message in one line: what, where and how serious.
	Site  string `json:"site"`
	Title string `json:"title"`
	// Tone is the worst of its parts.
	Tone string `json:"tone" enum:"critical,warning,good,plain"`
	// Body is a sentence under the title, of a test and of a sign that dcimsum works.
	Body  string        `json:"body"`
	Parts []MessagePart `json:"parts" nullable:"false"`
	// Link is where to read more and LinkText what to call it; Ack is where to say that one knows of the faults.
	// Empty without an address.
	Link     string `json:"link"`
	LinkText string `json:"link_text"`
	Ack      string `json:"ack"`
	AckText  string `json:"ack_text"`
}

// MessagePart is the new faults, those that are still there, those someone knows of, or the ended ones.
type MessagePart struct {
	// Head is over the lines, empty over the new ones: the title has said it.
	Head  string        `json:"head"`
	Lines []MessageLine `json:"lines" nullable:"false"`
	// Rest says how many faults there was no line for.
	Rest string `json:"rest"`
	// rest is that number, and lang the language it is said in, for a service that takes fewer lines.
	rest int64
	lang string
}

// MessageLine is one fault, or many of one kind.
type MessageLine struct {
	Tone string `json:"tone" enum:"critical,warning,good,plain"`
	// Level is in words, What the fault and Where its place and time.
	Level string `json:"level"`
	What  string `json:"what"`
	Where string `json:"where"`
	URL   string `json:"url"`
	// faults is how many faults it says.
	faults int64
}

// drop takes the last line off the part with the most of them, and counts it with the rest. It is false when there
// is none left.
func (t *MessageText) drop() bool {
	most := -1
	for i := range t.Parts {
		if n := len(t.Parts[i].Lines); n > 0 && (most < 0 || n >= len(t.Parts[most].Lines)) {
			most = i
		}
	}
	if most < 0 {
		return false
	}
	p := &t.Parts[most]
	last := len(p.Lines) - 1
	p.rest += p.Lines[last].faults
	p.Lines, p.Rest = p.Lines[:last], count(p.lang, "rest", p.rest)
	return true
}

// fit writes a message for a service that takes only so much: with fewer lines until it fits.
func fit[T any](t MessageText, write func(t *MessageText) (T, bool)) T {
	// The lines are the caller's too.
	t.Parts = slices.Clone(t.Parts)
	for {
		out, fits := write(&t)
		if fits || !t.drop() {
			return out
		}
	}
}

// The states of a fault in a message.
const (
	opened = ""
	again  = "again"
	acked  = "acked"
	ended  = "over"
)

// how is what a message is put into words with.
type how struct {
	lang string
	zone *time.Location
	// key names the message, for the link by which one says that one knows of its faults.
	key string
	// title and line are the channel's own templates, empty for the usual ones.
	title, line string
}

// words puts a message into a language, with times as they are in the zone.
func (m *Message) words(h how) MessageText {
	t := MessageText{Site: m.Site, Tone: "plain", Parts: []MessagePart{}}
	if m.URL != "" {
		t.Link, t.LinkText = m.URL+"/issues", say(h.lang, "open")
	}
	for _, p := range []struct {
		state string
		list  []Fault
		n     int64
	}{{opened, m.Opened, m.OpenedCount}, {again, m.Again, m.AgainCount}, {acked, m.Acked, m.AckedCount}, {ended, m.Ended, m.EndedCount}} {
		if len(p.list) == 0 {
			continue
		}
		q := lines(p.list, p.n, p.state, h)
		// Alone, the title has said what they are.
		if p.state != opened && p.n < m.count() {
			q.Head = say(h.lang, p.state)
		}
		t.Parts = append(t.Parts, q)
		for _, l := range q.Lines {
			if worseTone(l.Tone, t.Tone) {
				t.Tone = l.Tone
			}
		}
	}
	switch m.Event {
	case "test":
		t.Title, t.Body = say(h.lang, "test"), say(h.lang, "test.body", "name", m.Site)
		if t.Tone = "plain"; m.URL != "" {
			t.Link = m.URL
		}
		return t
	case "alive":
		t.Title, t.Tone = say(h.lang, "alive"), "good"
		t.Body = say(h.lang, "alive.body", "critical", number(float64(m.Critical), 0), "warning", number(float64(m.Warning), 0))
		return t
	}
	t.Title = m.title(h)
	if m.URL != "" && m.OpenedCount+m.AgainCount > 0 && h.key != "" {
		// Only a page is opened by it, on which someone who is signed in says so: a messenger that looks at every link
		// changes nothing.
		t.Ack, t.AckText = m.URL+"/issues?told="+h.key+"&ack=1", say(h.lang, "ack")
	}
	if m.URL != "" && h.key != "" {
		t.Link = m.URL + "/issues?state=all&told=" + h.key
	}
	return t
}

func (m *Message) count() int64 { return m.OpenedCount + m.AgainCount + m.AckedCount + m.EndedCount }

// tones from the worst on.
var tones = []string{"critical", "warning", "good", "plain"}

func worseTone(a, b string) bool { return slices.Index(tones, a) < slices.Index(tones, b) }

// toneOf is the tone of a fault in a state.
func toneOf(state, level string) string {
	switch state {
	case ended:
		return "good"
	case acked:
		return "plain"
	}
	if level == health.Critical {
		return "critical"
	}
	return "warning"
}

// title is a message in one line: the fault itself with how serious it is and where when there is one, else how
// many there are.
func (m *Message) title(h how) string {
	usual := m.usualTitle(h)
	if h.title == "" {
		return usual
	}
	critical, warning := m.levels()
	return strings.TrimSpace(fill(h.title, "title", usual, "opened", m.OpenedCount, "ended", m.EndedCount, "critical", critical, "warning", warning, "site", m.Site))
}

// levels are how many of the new faults are critical and how many warnings.
func (m *Message) levels() (critical, warning int64) {
	for i := range m.Opened {
		if m.Opened[i].Level == health.Critical {
			critical++
		}
	}
	// Past maxFaults the worst are in the list, and the rest are taken for warnings.
	return critical, m.OpenedCount - critical
}

func (m *Message) usualTitle(h how) string {
	lang := h.lang
	for _, p := range []struct {
		state string
		list  []Fault
		n     int64
	}{{opened, m.Opened, m.OpenedCount}, {again, m.Again, m.AgainCount}, {acked, m.Acked, m.AckedCount}, {ended, m.Ended, m.EndedCount}} {
		if p.n != m.count() || p.n != int64(len(p.list)) {
			continue
		}
		if one := joinSilent(p.list); len(one) == 1 {
			e := &one[0]
			if p.state == ended {
				// How bad it was is over.
				return stateName(lang, p.state, &e.Fault) + ": " + joined(e.Device+" "+e.name(lang), e.place())
			}
			return stateName(lang, p.state, &e.Fault) + ": " + joined(e.what(lang), e.place())
		}
	}
	var out []string
	if m.OpenedCount > 0 {
		s := count(lang, "opened", m.OpenedCount)
		if critical, _ := m.levels(); critical > 0 {
			s += " (" + count(lang, "critical", critical) + ")"
		}
		out = append(out, s)
	}
	for _, p := range []struct {
		key string
		n   int64
	}{{"again_n", m.AgainCount}, {"acked_n", m.AckedCount}, {m.endedAs(), m.EndedCount}} {
		if p.n > 0 {
			out = append(out, count(lang, p.key, p.n))
		}
	}
	s := strings.Join(out, ", ")
	if at := m.onePlace(); at != "" {
		s += ": " + at
	}
	return s
}

// endedAs is the name of the text for how many faults ended: over, or gone with what they were of.
func (m *Message) endedAs() string {
	if len(m.Ended) > 0 && !slices.ContainsFunc(m.Ended, func(f Fault) bool { return f.Changed != removed }) {
		return "removed_n"
	}
	return "ended"
}

// onePlace is the rack or else the room that all faults of a message are in, empty when they are in several.
func (m *Message) onePlace() string {
	rooms, racks := map[string]bool{}, map[string]bool{}
	for _, list := range [][]Fault{m.Opened, m.Again, m.Acked, m.Ended} {
		for i := range list {
			rooms[list[i].Room], racks[list[i].Room+"\x00"+list[i].Rack] = true, true
		}
	}
	if len(rooms) != 1 {
		return ""
	}
	for r := range racks {
		if room, rack, _ := strings.Cut(r, "\x00"); len(racks) == 1 {
			return place(room, rack)
		} else {
			return room
		}
	}
	return ""
}

// stateName is how a line begins: how serious the fault is, or that it is over, still there, or known of.
func stateName(lang, state string, f *Fault) string {
	switch state {
	case opened:
		if f.Changed != "" {
			return say(lang, f.Changed+"."+f.Level)
		}
		return levelNames[lang][f.Level]
	case acked:
		return say(lang, "acked.by", "who", f.AckedBy)
	case ended:
		if f.Changed == removed {
			return say(lang, removed)
		}
	}
	return say(lang, state)
}

// entry is a fault, or those of one device that say the same thing: that it is not answering, over SSH and by its
// BMC, is one thing that happened.
type entry struct {
	Fault
	// with are all of them, when there are several.
	with []Fault
}

// waysIn are the ways in to a device.
var waysIn = map[string]string{health.NoSSH: "SSH", health.NoBMC: "BMC", health.NoSNMP: "SNMP"}

// joinSilent puts those together, in the order they come.
func joinSilent(list []Fault) []entry {
	out := make([]entry, 0, len(list))
	at := map[int64]int{}
	for _, f := range list {
		if waysIn[f.Code] == "" || f.DeviceID == 0 {
			out = append(out, entry{Fault: f})
			continue
		}
		n, ok := at[f.DeviceID]
		if !ok {
			at[f.DeviceID] = len(out)
			out = append(out, entry{Fault: f})
			continue
		}
		e := &out[n]
		if e.with == nil {
			e.with = []Fault{e.Fault}
		}
		e.with = append(e.with, f)
		slices.SortStableFunc(e.with, func(a, b Fault) int {
			return cmp.Compare(slices.Index(health.Codes, a.Code), slices.Index(health.Codes, b.Code))
		})
		if f.Level == health.Critical {
			e.Level = f.Level
		}
		e.OpenedAt = min(e.OpenedAt, f.OpenedAt)
		if e.EndedAt != nil && f.EndedAt != nil && *f.EndedAt > *e.EndedAt {
			e.EndedAt = f.EndedAt
		}
	}
	return out
}

// place is where it is; nothing for a fault of a room, whose name it begins with.
func (e *entry) place() string {
	if e.DeviceID == 0 && e.Rack == "" && e.Device == e.Room {
		return ""
	}
	return place(e.Room, e.Rack)
}

// kind tells the kinds of entries apart.
func (e *entry) kind() string {
	s := e.Code
	for i := range e.with {
		s += "+" + e.with[i].Code + (e.with[i].Detail)
	}
	return s
}

// name is what kind of fault it is.
func (e *entry) name(lang string) string {
	if len(e.with) == 0 {
		return faultName(lang, e.Code)
	}
	// One that refuses a sign-in is there.
	key, ways := "silent", []string{}
	for i := range e.with {
		ways = append(ways, waysIn[e.with[i].Code])
		if !(health.Run{Outcome: "failed", Class: e.with[i].Detail}).Silent() {
			key = "unread"
		}
	}
	return say(lang, key, "ways", strings.Join(ways, ", "))
}

// detail is how bad it is.
func (e *entry) detail(lang string) string {
	if len(e.with) == 0 {
		i := model.Issue{Code: e.Code, Value: e.Value, Limit: e.Limit, Unit: e.Unit, Detail: e.Detail}
		return faultDetail(lang, &i)
	}
	var out []string
	for i := range e.with {
		f := &e.with[i]
		v := faultDetail(lang, &model.Issue{Code: f.Code, Detail: f.Detail})
		if len(out) == 0 || e.with[i].Detail != e.with[0].Detail {
			out = append(out, waysIn[f.Code]+" "+v)
		}
	}
	if len(out) == 1 {
		// All for the same reason.
		return faultDetail(lang, &model.Issue{Code: e.with[0].Code, Detail: e.with[0].Detail})
	}
	return strings.Join(out, ", ")
}

// what is the fault with what it is of: "gpu05 High GPU temperature, GPU 3 93 °C (limit 92 °C)".
func (e *entry) what(lang string) string {
	return joined(e.Device+" "+e.name(lang), strings.TrimSpace(subjectOf(lang, e.Code, e.Subject)+" "+e.detail(lang)))
}

// group is faults that one line can say: of one kind and level, in one place.
type group struct {
	key    string
	faults []entry
}

// gather puts the faults with the same key together, in the order they come.
func gather(list []entry, key func(f *entry) string) []group {
	var out []group
	at := map[string]int{}
	for i := range list {
		k := key(&list[i])
		n, ok := at[k]
		if !ok {
			n, at[k] = len(out), len(out)
			out = append(out, group{key: k})
		}
		out[n].faults = append(out[n].faults, list[i])
	}
	return out
}

// devices are the names of a group's devices, each once.
func (g *group) devices() []string {
	var out []string
	// By id and name: the faults of racks all have device 0, and are told apart by their racks.
	type who struct {
		id   int64
		name string
	}
	seen := map[who]bool{}
	for i := range g.faults {
		if f := &g.faults[i]; !seen[who{f.DeviceID, f.Device}] {
			seen[who{f.DeviceID, f.Device}] = true
			out = append(out, f.Device)
		}
	}
	return out
}

// few is how many devices with the same fault in one rack still get a line each.
const few = 2

// lines writes the faults as lines. Those of one kind in one rack are one line, as a rack that
// lost its power is one thing that happened; when that still makes too many lines, those of one
// kind anywhere are.
func lines(list []Fault, total int64, state string, h how) MessagePart {
	all := joinSilent(list)
	groups := gather(all, func(f *entry) string {
		return f.Level + "\x00" + f.Changed + "\x00" + f.kind() + "\x00" + f.Room + "\x00" + f.Rack
	})
	n := 0
	for i := range groups {
		if len(groups[i].devices()) > few {
			n++
		} else {
			n += len(groups[i].faults)
		}
	}
	if n > maxLines {
		groups = gather(all, func(f *entry) string { return f.Level + "\x00" + f.Changed + "\x00" + f.kind() })
	}
	// The worst first, then what the most devices have.
	slices.SortStableFunc(groups, func(a, b group) int {
		if d := cmp.Compare(serious(b.faults[0].Level), serious(a.faults[0].Level)); d != 0 {
			return d
		}
		return cmp.Compare(len(b.faults), len(a.faults))
	})
	p := MessagePart{Lines: []MessageLine{}}
	said := int64(0)
	for i := range groups {
		g := &groups[i]
		if len(g.devices()) > few {
			if len(p.Lines) < maxLines {
				l := g.line(state, h)
				for j := range g.faults {
					l.faults += int64(max(len(g.faults[j].with), 1))
				}
				p.Lines = append(p.Lines, l)
				said += l.faults
			}
			continue
		}
		for j := range g.faults {
			if len(p.Lines) < maxLines {
				l := g.faults[j].line(state, h)
				l.faults = int64(max(len(g.faults[j].with), 1))
				p.Lines = append(p.Lines, l)
				said += l.faults
			}
		}
	}
	p.rest, p.lang = max(total-said, 0), h.lang
	if p.rest > 0 {
		p.Rest = count(h.lang, "rest", p.rest)
	}
	return p
}

func serious(level string) int {
	if level == health.Critical {
		return 1
	}
	return 0
}

// line is one fault: "gpu05 High GPU temperature, GPU 3 93 °C (limit 92 °C)", and where and when.
func (e *entry) line(state string, h how) MessageLine {
	l := MessageLine{Tone: toneOf(state, e.Level), Level: stateName(h.lang, state, &e.Fault), URL: e.URL}
	since := when(h.lang, e.OpenedAt, e.EndedAt, h.zone)
	if h.line != "" {
		limit := ""
		if e.Limit != nil {
			limit = withUnit(h.lang, *e.Limit, e.Unit)
		}
		value := e.detail(h.lang)
		if e.Value != nil && e.Limit != nil {
			value = withUnit(h.lang, *e.Value, e.Unit)
		}
		l.What = strings.Join(strings.Fields(fill(h.line, "level", l.Level, "device", e.Device, "what", e.name(h.lang), "part", subjectOf(h.lang, e.Code, e.Subject), "value", value, "limit", limit,
			"room", e.Room, "rack", e.Rack, "since", since, "url", e.URL)), " ")
		l.Level = ""
		return l
	}
	l.What, l.Where = e.what(h.lang), joined(e.place(), since)
	if e.PassedBy != "" {
		l.Where = joined(l.Where, say(h.lang, "passed", "name", e.PassedBy))
	}
	if state == acked && e.AckNote != "" {
		l.Where = joined(l.Where, e.AckNote)
	}
	return l
}

// line is many faults of one kind: "SSH collection failed: 24 devices (cn001, cn002 and 22 more)".
func (g *group) line(state string, h how) MessageLine {
	const named = 6
	lang := h.lang
	names := g.devices()
	list := strings.Join(names[:min(len(names), named)], ", ")
	if len(names) > named {
		list += " " + count(lang, "more", int64(len(names)-named))
	}
	rooms, racks := map[string]bool{}, map[string]bool{}
	first, last := g.faults[0].OpenedAt, g.faults[0].EndedAt
	for i := range g.faults {
		f := &g.faults[i]
		if f.Rack != "" {
			rooms[f.Room], racks[f.Room+"\x00"+f.Rack] = true, true
		}
		first = min(first, f.OpenedAt)
		if last != nil && f.EndedAt != nil && *f.EndedAt > *last {
			last = f.EndedAt
		}
	}
	where := ""
	switch f := &g.faults[0]; {
	case len(racks) == 1:
		where = place(f.Room, f.Rack)
	case len(rooms) == 1 && f.Room != "":
		where = f.Room + ", " + count(lang, "racks", int64(len(racks)))
	case len(racks) > 1:
		where = count(lang, "rooms", int64(len(rooms))) + ", " + count(lang, "racks", int64(len(racks)))
	}
	f := &g.faults[0]
	return MessageLine{Tone: toneOf(state, f.Level), Level: stateName(lang, state, &f.Fault), What: f.name(lang) + ": " + count(lang, "devices", int64(len(names))) + " (" + list + ")",
		Where: joined(where, when(lang, first, last, h.zone))}
}

func place(room, rack string) string { return strings.Trim(room+" / "+rack, " /") }

func joined(a, b string) string { return strings.Trim(a+", "+b, " ,") }

// clock is a day and a time of it.
func clock(lang string, m model.Millis, zone *time.Location) string {
	t := m.Time().In(zone)
	if lang == "ko" {
		return t.Format("1월 2일 15:04")
	}
	return t.Format("Jan 2 15:04")
}

// when is since when a fault has been there, or from when to when it was.
func when(lang string, from model.Millis, to *model.Millis, zone *time.Location) string {
	if to == nil {
		return say(lang, "since", "at", clock(lang, from, zone))
	}
	end := clock(lang, *to, zone)
	// The day is said once when it is the same one.
	if a, b := from.Time().In(zone), to.Time().In(zone); a.YearDay() == b.YearDay() && a.Year() == b.Year() {
		end = b.Format("15:04")
	}
	return say(lang, "lasted", "from", clock(lang, from, zone), "to", end)
}

// plainText is a message as text with nothing but line breaks, for mail and for a webhook's
// receiver that only wants something to show.
func (t *MessageText) plainText() string {
	var b strings.Builder
	if t.Body != "" {
		b.WriteString(t.Body + "\n")
	}
	for i, p := range t.Parts {
		if i > 0 || t.Body != "" {
			b.WriteString("\n")
		}
		if p.Head != "" {
			b.WriteString(p.Head + "\n")
		}
		for _, l := range p.Lines {
			if l.Level != "" {
				b.WriteString("[" + l.Level + "] ")
			}
			b.WriteString(l.What + "\n")
			for _, more := range []string{l.Where, l.URL} {
				if more != "" {
					b.WriteString("    " + more + "\n")
				}
			}
		}
		if p.Rest != "" {
			b.WriteString(p.Rest + "\n")
		}
	}
	for _, l := range [][2]string{{t.AckText, t.Ack}, {t.LinkText, t.Link}} {
		if l[1] != "" {
			b.WriteString("\n" + l[0] + ": " + l[1])
		}
	}
	if t.Link != "" {
		b.WriteString("\n")
	}
	return b.String()
}
