package ical

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var day = time.Date(2026, 12, 21, 9, 0, 0, 0, time.FixedZone("KST", 9*3600))

// unfold takes the line breaks out again, as RFC 5545 says a reader does.
func unfold(b []byte) []string {
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(b), "\r\n ", ""), "\r\n"), "\r\n")
}

func has(t *testing.T, lines []string, want ...string) {
	t.Helper()
	for _, w := range want {
		found := false
		for _, l := range lines {
			found = found || l == w
		}
		if !found {
			t.Errorf("no line %q in\n%s", w, strings.Join(lines, "\n"))
		}
	}
}

func TestEvent(t *testing.T) {
	c := Calendar{Name: "Example; maintenance", Every: 15 * time.Minute, Events: []Event{{
		UID: "maintenance-7@example", Sequence: 2, Created: day.Add(-time.Hour), Changed: day, Start: day.Add(time.Hour), End: day.Add(3*time.Hour + time.Millisecond),
		Summary: `Rack A01, "left"; a\b`, Description: "First line\r\nsecond\nthird", Location: "Seoul / Hall 1", URL: "https://dcim.example.com/racks/1",
	}}}
	lines := unfold(c.Bytes())
	has(t, lines, "VERSION:2.0", `NAME:Example\; maintenance`, `X-WR-CALNAME:Example\; maintenance`, "REFRESH-INTERVAL;VALUE=DURATION:PT15M",
		"UID:maintenance-7@example", "SEQUENCE:2", "DTSTAMP:20261221T000000Z", "LAST-MODIFIED:20261221T000000Z", "CREATED:20261220T230000Z",
		"DTSTART:20261221T010000Z", "DTEND:20261221T030001Z",
		`SUMMARY:Rack A01\, "left"\; a\\b`, `DESCRIPTION:First line\nsecond\nthird`, "LOCATION:Seoul / Hall 1", "URL:https://dcim.example.com/racks/1")
	if lines[0] != "BEGIN:VCALENDAR" || lines[len(lines)-1] != "END:VCALENDAR" {
		t.Errorf("%q", lines)
	}
}

// An end within the second of its start is the next one: an event of no length is not valid.
func TestShortEvent(t *testing.T) {
	c := Calendar{Events: []Event{{Start: day.Add(100 * time.Millisecond), End: day.Add(200 * time.Millisecond)}, {Start: day, End: day.Add(time.Second)}}}
	lines := unfold(c.Bytes())
	var ends []string
	for _, l := range lines {
		if strings.HasPrefix(l, "DTEND:") {
			ends = append(ends, l)
		}
	}
	if len(ends) != 2 || ends[0] != "DTEND:20261221T000001Z" || ends[1] != "DTEND:20261221T000001Z" {
		t.Errorf("%q", ends)
	}
}

// Lines are 75 bytes at most, letters stay whole, and a reader gets the text back.
func TestFold(t *testing.T) {
	for _, s := range []string{strings.Repeat("a", 66), strings.Repeat("a", 67), strings.Repeat("a", 68), strings.Repeat("랙 교체 ", 60), strings.Repeat("\U0001F527", 50), "x" + strings.Repeat("가", 80)} {
		b := Calendar{Events: []Event{{Summary: s}}}.Bytes()
		for _, l := range strings.Split(string(b), "\r\n") {
			if len(l) > 75 || !utf8.ValidString(l) {
				t.Errorf("a line of %d bytes: %q", len(l), l)
			}
		}
		has(t, unfold(b), "SUMMARY:"+s)
	}
}

// A name cannot end its line and begin another property.
func TestNoPropertyOfItsOwn(t *testing.T) {
	b := Calendar{Name: "x\r\nBEGIN:VALARM", Events: []Event{{UID: "a\nb", Summary: "bell\x07 \xff\x00\x7f", URL: "https://x.example/\r\nATTACH:y"}}}.Bytes()
	lines := unfold(b)
	has(t, lines, `NAME:x\nBEGIN:VALARM`, `UID:a\nb`, "SUMMARY:bell ", "URL:https://x.example/ATTACH:y")
	if strings.Contains(strings.ReplaceAll(string(b), "\r\n", ""), "\n") {
		t.Errorf("a line break of its own: %q", b)
	}
}

// A calendar with nothing in it is still a valid one.
func TestEmpty(t *testing.T) {
	has(t, unfold(Calendar{Name: "Example"}.Bytes()), "BEGIN:VTIMEZONE", "TZID:UTC", "END:VTIMEZONE")
	if b := (Calendar{Events: []Event{{}}}).Bytes(); strings.Contains(string(b), "VTIMEZONE") {
		t.Errorf("%s", b)
	}
}
