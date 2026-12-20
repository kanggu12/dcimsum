// Package ical writes calendars in the iCalendar format (RFC 5545), for calendar programs that
// subscribe to an address.
package ical

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Type is the media type of a calendar.
const Type = "text/calendar; charset=utf-8"

// Calendar is a calendar with its events.
type Calendar struct {
	// Name is what a program calls it until its user gives it another name.
	Name string
	// Every is how often a program is asked to read it again. Programs take that as a hint at most.
	Every  time.Duration
	Events []Event
}

// Event is one entry of a calendar.
type Event struct {
	// UID is the event's for good: a program that reads the calendar again knows an event by it, and
	// one with another UID is another event beside the first.
	UID string
	// Sequence goes up each time the event is changed, from 0.
	Sequence         int64
	Created, Changed time.Time
	Start, End       time.Time
	Summary          string
	Description      string
	Location         string
	// URL is a page about it; left out when empty.
	URL string
}

// Bytes is the calendar as it goes to a program.
func (c Calendar) Bytes() []byte {
	var w writer
	w.line("BEGIN", "VCALENDAR")
	w.line("VERSION", "2.0")
	w.line("PRODID", "-//dcimsum//Maintenance windows//EN")
	w.line("CALSCALE", "GREGORIAN")
	// NAME and REFRESH-INTERVAL are RFC 7986's, and the X- ones what programs read before it.
	w.line("NAME", text(c.Name))
	w.line("X-WR-CALNAME", text(c.Name))
	if c.Every > 0 {
		every := fmt.Sprintf("PT%dM", int(c.Every.Minutes()))
		w.line("REFRESH-INTERVAL;VALUE=DURATION", every)
		w.line("X-PUBLISHED-TTL", every)
	}
	for _, e := range c.Events {
		e.write(&w)
	}
	if len(c.Events) == 0 {
		// A calendar has to have at least one component, and some programs refuse one that has none.
		// A time zone is one, and shows nowhere.
		for _, l := range [][2]string{{"BEGIN", "VTIMEZONE"}, {"TZID", "UTC"}, {"BEGIN", "STANDARD"}, {"DTSTART", "19700101T000000"},
			{"TZOFFSETFROM", "+0000"}, {"TZOFFSETTO", "+0000"}, {"TZNAME", "UTC"}, {"END", "STANDARD"}, {"END", "VTIMEZONE"}} {
			w.line(l[0], l[1])
		}
	}
	w.line("END", "VCALENDAR")
	return []byte(w.String())
}

func (e Event) write(w *writer) {
	w.line("BEGIN", "VEVENT")
	w.line("UID", text(e.UID))
	// In a calendar without a METHOD, DTSTAMP is when the event was last changed, as LAST-MODIFIED is.
	w.line("DTSTAMP", at(e.Changed))
	w.line("CREATED", at(e.Created))
	w.line("LAST-MODIFIED", at(e.Changed))
	w.line("SEQUENCE", fmt.Sprint(e.Sequence))
	w.line("DTSTART", at(e.Start))
	// Times have no parts of a second here, and an event has to end after it starts: the end goes up to
	// the next whole second.
	w.line("DTEND", at(e.End.Add(time.Second-1)))
	w.line("SUMMARY", text(e.Summary))
	if e.Description != "" {
		w.line("DESCRIPTION", text(e.Description))
	}
	if e.Location != "" {
		w.line("LOCATION", text(e.Location))
	}
	if e.URL != "" {
		w.line("URL", clean(e.URL))
	}
	// Work on a rack does not make the owner of the calendar busy.
	w.line("TRANSP", "TRANSPARENT")
	w.line("END", "VEVENT")
}

// at is a time in UTC.
func at(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

// escapes are the characters that mean something in a value of text.
var escapes = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)

// text is s as a value of text.
func text(s string) string { return clean(escapes.Replace(s)) }

// clean leaves out what no value may have: control characters, with which a name could also end its line
// and begin a property of its own, and bytes that are no UTF-8.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
}

// writer writes lines.
type writer struct{ strings.Builder }

// maxLine is how many bytes a line has at most, without its end.
const maxLine = 75

// line writes a property. A line that is too long goes on in the next, which begins with a space; a
// letter of several bytes stays whole.
func (w *writer) line(name, value string) {
	s := name + ":" + value
	// What is left of this line: the space at the start of those that follow counts.
	for room := maxLine; len(s) > room; room = maxLine - 1 {
		cut := room
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
		w.WriteString(s[:cut])
		w.WriteString("\r\n ")
		s = s[cut:]
	}
	w.WriteString(s)
	w.WriteString("\r\n")
}
