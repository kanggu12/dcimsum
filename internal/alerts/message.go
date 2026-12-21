// Package alerts tells people of the faults of their devices: it works out what each channel is
// to be told, gathers what belongs together into one message, and sends the messages from a queue
// in the database, so that none is lost when a receiver or this server is away for a while.
package alerts

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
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
	// Event is issues or test.
	Event string `json:"event"`
	// Site is the installation's name and URL its address, empty when it is not known.
	Site string       `json:"site"`
	URL  string       `json:"url"`
	At   model.Millis `json:"at"`
	// OpenedCount and EndedCount count every fault; Opened and Ended hold at most maxFaults.
	OpenedCount int64   `json:"opened_count"`
	EndedCount  int64   `json:"ended_count"`
	Opened      []Fault `json:"opened"`
	Ended       []Fault `json:"ended"`
}

// Fault is one fault in a message.
type Fault struct {
	ID       int64         `json:"id"`
	DeviceID int64         `json:"device_id"`
	Device   string        `json:"device"`
	Room     string        `json:"room"`
	Rack     string        `json:"rack"`
	Code     string        `json:"code"`
	Level    string        `json:"level"`
	Subject  string        `json:"subject"`
	Value    *float64      `json:"value"`
	Unit     string        `json:"unit"`
	Detail   string        `json:"detail"`
	OpenedAt model.Millis  `json:"opened_at"`
	EndedAt  *model.Millis `json:"ended_at"`
}

// faultsOf are the first maxFaults of a list, as a message has them.
func faultsOf(list []model.Issue) []Fault {
	out := make([]Fault, 0, min(len(list), maxFaults))
	for _, i := range list[:min(len(list), maxFaults)] {
		// A fault of a rack (one not checked in time) has no device: the rack stands in its place.
		out = append(out, Fault{ID: i.ID, DeviceID: i.DeviceID, Device: plain(cmp.Or(i.DeviceName, i.RackName)), Room: plain(i.RoomName), Rack: plain(i.RackName),
			Code: i.Code, Level: i.Level, Subject: plain(i.Subject), Value: i.Value, Unit: i.Unit, Detail: plain(i.Detail), OpenedAt: i.OpenedAt, EndedAt: i.ClosedAt})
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

// text is a message in words, in parts that each kind of channel sets in its own way.
type text struct {
	// Site is who says it and Title the message in one line.
	Site, Title string
	// Body is a sentence under the title, of a test.
	Body  string
	Parts []part
	// Link is where to read more, and LinkText what to call it; empty without an address.
	Link, LinkText string
}

// part is the new faults or the ended ones.
type part struct {
	// Head is over the lines, empty over the new ones: the title has said it.
	Head  string
	Lines []line
	// Rest says how many faults there was no line for.
	Rest string
}

// line is one fault, or many of one kind.
type line struct {
	// Level is in words, What the fault and Where its place and time.
	Level, What, Where string
}

// words puts a message into a language, with times as they are in zone.
func (m *Message) words(lang string, zone *time.Location) text {
	t := text{Site: m.Site, Title: m.title(lang)}
	if m.URL != "" {
		t.Link, t.LinkText = m.URL+"/issues", say(lang, "open")
	}
	if m.Event == "test" {
		t.Body = say(lang, "test.body", "name", m.Site)
		if m.URL != "" {
			t.Link = m.URL
		}
		return t
	}
	if len(m.Opened) > 0 {
		t.Parts = append(t.Parts, lines(m.Opened, m.OpenedCount, "", lang, zone))
	}
	if len(m.Ended) > 0 {
		head := ""
		// With nothing new above them the title has said that they are over.
		if len(m.Opened) > 0 {
			head = say(lang, "over")
		}
		t.Parts = append(t.Parts, lines(m.Ended, m.EndedCount, head, lang, zone))
	}
	return t
}

// title is a message in one line: the fault itself when there is one, else how many.
func (m *Message) title(lang string) string {
	switch {
	case m.Event == "test":
		return say(lang, "test")
	case m.OpenedCount+m.EndedCount == 1 && len(m.Opened) == 1:
		return m.Opened[0].Device + ": " + faultName(lang, m.Opened[0].Code)
	case m.OpenedCount+m.EndedCount == 1 && len(m.Ended) == 1:
		return m.Ended[0].Device + ": " + faultName(lang, m.Ended[0].Code) + ", " + strings.ToLower(say(lang, "over"))
	case m.EndedCount == 0:
		return count(lang, "opened", m.OpenedCount)
	case m.OpenedCount == 0:
		return count(lang, "ended", m.EndedCount)
	}
	return count(lang, "opened", m.OpenedCount) + ", " + count(lang, "ended", m.EndedCount)
}

// group is faults that one line can say: of one kind and level, in one place.
type group struct {
	key    string
	faults []Fault
}

// gather puts the faults with the same key together, in the order they come.
func gather(list []Fault, key func(f *Fault) string) []group {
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
func lines(list []Fault, total int64, head, lang string, zone *time.Location) part {
	groups := gather(list, func(f *Fault) string { return f.Level + "\x00" + f.Code + "\x00" + f.Room + "\x00" + f.Rack })
	n := 0
	for i := range groups {
		if len(groups[i].devices()) > few {
			n++
		} else {
			n += len(groups[i].faults)
		}
	}
	if n > maxLines {
		groups = gather(list, func(f *Fault) string { return f.Level + "\x00" + f.Code })
	}
	// The worst first, then what the most devices have.
	slices.SortStableFunc(groups, func(a, b group) int {
		if d := cmp.Compare(serious(b.faults[0].Level), serious(a.faults[0].Level)); d != 0 {
			return d
		}
		return cmp.Compare(len(b.faults), len(a.faults))
	})
	p := part{Head: head}
	said := int64(0)
	for i := range groups {
		g := &groups[i]
		if len(g.devices()) > few {
			if len(p.Lines) < maxLines {
				p.Lines = append(p.Lines, g.line(lang, zone))
				said += int64(len(g.faults))
			}
			continue
		}
		for j := range g.faults {
			if len(p.Lines) < maxLines {
				p.Lines = append(p.Lines, g.faults[j].line(lang, zone))
				said++
			}
		}
	}
	if total > said {
		p.Rest = count(lang, "rest", total-said)
	}
	return p
}

func serious(level string) int {
	if level == health.Critical {
		return 1
	}
	return 0
}

// line is one fault: "gpu05: High GPU temperature, GPU 3 93 °C", and where and when.
func (f *Fault) line(lang string, zone *time.Location) line {
	i := model.Issue{Code: f.Code, Value: f.Value, Unit: f.Unit, Detail: f.Detail}
	what := f.Device + ": " + faultName(lang, f.Code)
	if more := strings.TrimSpace(f.Subject + " " + faultDetail(lang, &i)); more != "" {
		what += ", " + more
	}
	return line{Level: levelNames[lang][f.Level], What: what, Where: joined(place(f.Room, f.Rack), when(lang, f.OpenedAt, f.EndedAt, zone))}
}

// line is many faults of one kind: "SSH collection failed: 24 devices (cn001, cn002 and 22 more)".
func (g *group) line(lang string, zone *time.Location) line {
	const named = 6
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
		if f.EndedAt != nil && *f.EndedAt > *last {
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
	return line{Level: levelNames[lang][g.faults[0].Level], What: faultName(lang, g.faults[0].Code) + ": " + count(lang, "devices", int64(len(names))) + " (" + list + ")",
		Where: joined(where, when(lang, first, last, zone))}
}

func place(room, rack string) string { return strings.Trim(room+" / "+rack, " /") }

func joined(a, b string) string { return strings.Trim(a+", "+b, " ,") }

// when is since when a fault has been there, or from when to when it was.
func when(lang string, from model.Millis, to *model.Millis, zone *time.Location) string {
	clock := func(m model.Millis) string {
		t := m.Time().In(zone)
		if lang == "ko" {
			return t.Format("1월 2일 15:04")
		}
		return t.Format("Jan 2 15:04")
	}
	if to == nil {
		return say(lang, "since", "at", clock(from))
	}
	end := clock(*to)
	// The day is said once when it is the same one.
	if a, b := from.Time().In(zone), to.Time().In(zone); a.YearDay() == b.YearDay() && a.Year() == b.Year() {
		end = b.Format("15:04")
	}
	return say(lang, "lasted", "from", clock(from), "to", end)
}

// plainText is a message as text with nothing but line breaks, for mail and for a webhook's
// receiver that only wants something to show.
func (t *text) plainText() string {
	var b strings.Builder
	if t.Body != "" {
		b.WriteString(t.Body + "\n")
	}
	for i, p := range t.Parts {
		if i > 0 {
			b.WriteString("\n")
		}
		if p.Head != "" {
			b.WriteString(p.Head + "\n")
		}
		for _, l := range p.Lines {
			b.WriteString("[" + l.Level + "] " + l.What + "\n")
			if l.Where != "" {
				b.WriteString("    " + l.Where + "\n")
			}
		}
		if p.Rest != "" {
			b.WriteString(p.Rest + "\n")
		}
	}
	if t.Link != "" {
		b.WriteString("\n" + t.Link + "\n")
	}
	return b.String()
}
