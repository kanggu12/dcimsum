package redfish

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/stmcginnis/gofish/schemas"
)

const (
	// maxEvents is how many of the newest log entries a full read keeps.
	maxEvents = 200
	// maxPages bounds the pages of a log read, against a BMC whose next page never ends.
	maxPages = 100
	// maxFetches bounds the entries read one by one, for BMCs that list only links.
	maxFetches = 2 * maxEvents
)

// selWord finds "SEL" as a word in a log service's id or name.
var selWord = regexp.MustCompile(`\bsel\b`)

// logEntry is the part of a LogEntry the reader uses. gofish's own model is not used for the
// pages of the log, which are read by hand to find the newest end.
type logEntry struct {
	ODataID        string   `json:"@odata.id"`
	ID             string   `json:"Id"`
	Name           string   `json:"Name"`
	Created        string   `json:"Created"`
	EventTimestamp string   `json:"EventTimestamp"`
	Severity       string   `json:"Severity"`
	Message        string   `json:"Message"`
	MessageID      string   `json:"MessageId"`
	MessageArgs    []string `json:"MessageArgs"`
	EntryCode      string   `json:"EntryCode"`
	SensorType     string   `json:"SensorType"`
	SensorNumber   *int     `json:"SensorNumber"`
}

// entryPage is one page of a log's entries.
type entryPage struct {
	Members []json.RawMessage `json:"Members"`
	Count   *int              `json:"Members@odata.count"`
	Next    string            `json:"Members@odata.nextLink"`
	// Some services put the next link at the top level, as OData does for collections.
	Next2 string `json:"@odata.nextLink"`
}

// events reads the newest entries of the hardware event log into bmc.sel.
func (rd *reading) events() error {
	uri, err := rd.pickLog()
	if err != nil {
		return err
	}
	if uri == "" {
		// No log service: the fact stays missing as unsupported.
		return nil
	}
	entries, err := rd.readEntries(uri, maxEvents)
	if err := rd.soft(err, "reading the event log", "bmc.sel"); err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, e.Row())
	}
	if entries != nil {
		// An empty log is a fact too: no events.
		rd.res.Facts["bmc.sel"] = rows
		rd.res.Events = bmc.Handed(entries, rd.ahead)
	}
	return nil
}

// pickLog is the entries URI of the log that holds hardware events. BMCs name it in many
// ways (SEL, EventLog, IML, Log1); the system's logs come before the BMC's own, which are
// often an audit trail of logins.
func (rd *reading) pickLog() (string, error) {
	best, bestScore := "", 0
	consider := func(list []*schemas.LogService, fromSystem bool) {
		for _, ls := range list {
			text := strings.ToLower(ls.ID + " " + ls.Name + " " + ls.Description)
			score := 1
			switch {
			case string(ls.LogEntryType) == "SEL" || selWord.MatchString(text):
				score = 4
			case strings.Contains(text, "event") || strings.Contains(text, "iml"):
				score = 3
			case fromSystem:
				score = 2
			}
			if score > bestScore {
				best, bestScore = entriesOf(ls), score
			}
		}
	}
	if rd.system != nil {
		list, err := safely(rd.system.LogServices)
		if err := rd.soft(err, "reading the system's logs", "bmc.sel"); err != nil {
			return "", err
		}
		consider(list, true)
	}
	if rd.manager != nil {
		list, err := safely(rd.manager.LogServices)
		if err := rd.soft(err, "reading the BMC's logs", "bmc.sel"); err != nil {
			return "", err
		}
		consider(list, false)
	}
	return best, nil
}

// entriesOf is the URI of a log service's entries.
func entriesOf(ls *schemas.LogService) string {
	var l struct {
		Entries link `json:"Entries"`
	}
	if json.Unmarshal(ls.RawData, &l) == nil && l.Entries.ID != "" {
		return l.Entries.ID
	}
	// The place the standard gives it.
	return strings.TrimSuffix(ls.ODataID, "/") + "/Entries"
}

// readEntries reads the newest most entries of a log, newest first. Logs are kept
// oldest first by some BMCs and newest first by others; where a long log is oldest first and
// the service can skip, the read jumps to its end instead of reading every page.
func (rd *reading) readEntries(uri string, most int) ([]bmc.Event, error) {
	var all []logEntry
	seenPage := map[string]bool{}
	seenEntry := map[string]bool{}
	fetches := 0
	next, first := uri, true
	for pages := 0; next != "" && pages < maxPages; pages++ {
		if seenPage[next] {
			// A next link that points back: some services (and the DMTF mockups) do this.
			break
		}
		seenPage[next] = true
		var page entryPage
		if err := rd.getJSON(next, &page); err != nil {
			if len(all) > 0 {
				// Keep what was read; the rest of the log is not worth failing the read.
				rd.res.Partial = true
				break
			}
			return nil, err
		}
		var got []logEntry
		for _, raw := range page.Members {
			var e logEntry
			if json.Unmarshal(raw, &e) != nil {
				continue
			}
			if e.ID == "" && e.ODataID != "" && fetches < maxFetches {
				// Only a link: read the entry itself.
				fetches++
				if err := rd.getJSON(e.ODataID, &e); err != nil {
					rd.res.Partial = true
					continue
				}
			}
			key := e.ODataID + "#" + e.ID
			if seenEntry[key] {
				continue
			}
			seenEntry[key] = true
			got = append(got, e)
		}
		all = append(all, got...)
		order := orderOf(got)
		if first {
			first = false
			if page.Count != nil && *page.Count > most && order >= 0 && rd.c.root.ProtocolFeaturesSupported.TopSkipQuery {
				// Oldest first and long: start again at the newest end.
				next = withQuery(uri, fmt.Sprintf("$skip=%d", *page.Count-most))
				all, seenEntry = nil, map[string]bool{}
				continue
			}
		}
		if order < 0 && len(all) >= most {
			// Newest first: the rest is older.
			break
		}
		next = page.Next
		if next == "" {
			next = page.Next2
		}
	}
	events := make([]bmc.Event, 0, len(all))
	for _, e := range all {
		events = append(events, e.event())
	}
	// Newest first; entries without a time keep their place after the dated ones.
	sort.SliceStable(events, func(i, j int) bool {
		return events[i].Time.After(events[j].Time)
	})
	if len(events) > most {
		events = events[:most]
	}
	return events, nil
}

// orderOf says whether entries run oldest first (1), newest first (-1) or cannot tell (0).
func orderOf(list []logEntry) int {
	var times []time.Time
	for _, e := range list {
		if t := e.when(); !t.IsZero() {
			times = append(times, t)
		}
	}
	if len(times) < 2 {
		return 0
	}
	switch {
	case times[0].Before(times[len(times)-1]):
		return 1
	case times[0].After(times[len(times)-1]):
		return -1
	}
	return 0
}

// withQuery adds a query option to a URI.
func withQuery(uri, q string) string {
	if strings.Contains(uri, "?") {
		return uri + "&" + q
	}
	return uri + "?" + q
}

// when is the time an entry was logged, zero when it has none that parses.
func (e logEntry) when() time.Time {
	for _, s := range []string{e.Created, e.EventTimestamp} {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// event is the entry as a row of bmc.sel.
func (e logEntry) event() bmc.Event {
	id := e.ID
	if id == "" {
		id = path.Base(e.ODataID)
	}
	msg := firstText(fill(e.Message, e.MessageArgs), e.EntryCode, e.MessageID, e.Name)
	sensor := e.SensorType
	if sensor != "" && e.SensorNumber != nil {
		sensor = fmt.Sprintf("%s #%d", sensor, *e.SensorNumber)
	}
	return bmc.Event{ID: id, Time: e.when(), Severity: severityOf(e.Severity), Message: msg, Sensor: sensor}
}

// severityOf maps a Redfish severity: OK is information.
func severityOf(s string) string {
	switch strings.ToLower(s) {
	case "warning":
		return bmc.Warning
	case "critical":
		return bmc.Critical
	}
	return "info"
}

// firstText is the first non-empty string.
func firstText(list ...string) string {
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

// argRef is a %1 to %9 place in a registry message.
var argRef = regexp.MustCompile(`%([1-9])`)

// fill puts a message's arguments into its places. Most BMCs send the message filled in;
// some send the registry's pattern with the arguments beside it.
func fill(msg string, args []string) string {
	if len(args) == 0 {
		return msg
	}
	return argRef.ReplaceAllStringFunc(msg, func(m string) string {
		i := int(m[1] - '1')
		if i < len(args) {
			return args[i]
		}
		// An argument the BMC did not send: keep the place as it was.
		return m
	})
}
