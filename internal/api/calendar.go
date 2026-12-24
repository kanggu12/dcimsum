package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/ical"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The maintenance windows and the work orders as a calendar. A calendar program subscribes to an address
// and cannot sign in, so the address itself has a key in it. Each user makes their own, which ends with the
// account and opens these and nothing else.

// calendarPath is where the addresses begin, after which comes the key.
const calendarPath = "/calendar/"

// calendarEvery is how often a calendar program is asked to look again.
const calendarEvery = 15 * time.Minute

// calendars is what the server knows of the keys it was shown.
type calendars struct {
	// limiter counts wrong keys by the place they come from.
	limiter *auth.Limiter
	mu      sync.Mutex
	// seen are the keys that were looked up, by hash, right or wrong. The wait that wrong keys bring is for
	// who tries one key after another: the program of someone whose address was replaced asks with the same
	// old one for as long as it runs, from the one address of an office that the programs of everyone else
	// there have too.
	seen map[string]bool
	// read is when each user's was last noted as read.
	read map[int64]time.Time
}

// mostSeen is how many keys are remembered at most; past it all are forgotten.
const mostSeen = 10000

func newCalendars(l *auth.Limiter) *calendars {
	return &calendars{limiter: l, seen: map[string]bool{}, read: map[int64]time.Time{}}
}

// known is whether a key was looked up before.
func (c *calendars) known(hash string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seen[hash]
}

// know remembers a key that was looked up, or was just made.
func (c *calendars) know(hash string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.seen) >= mostSeen {
		clear(c.seen)
	}
	c.seen[hash] = true
}

// due is whether a read is to be noted: once a minute for each user.
func (c *calendars) due(user int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.read[user]) < time.Minute {
		return false
	}
	c.read[user] = time.Now()
	return true
}

// LogPath is a request's path as it goes into the log, where the key of a calendar address is left out.
func LogPath(path string) string {
	at := strings.Index(path, calendarPath)
	if at < 0 {
		return path
	}
	key, rest, more := strings.Cut(path[at+len(calendarPath):], "/")
	if key == "" {
		return path
	}
	if more {
		rest = "/" + rest
	}
	return path[:at] + calendarPath + "..." + rest
}

// CalendarAddress is a new calendar address, which is shown this once.
type CalendarAddress struct {
	model.Calendar
	URL string `json:"url" doc:"The address for a calendar program to subscribe to. It is not shown again."`
}

// registerCalendar declares the calendar and the address a user has for it.
func (s *Server) registerCalendar(api huma.API) {
	const tag = "Alerts"
	huma.Register(api, op("getCalendar", http.MethodGet, "/calendar", viewer, "When your calendar address was made and last read", tag),
		func(ctx context.Context, _ *struct{}) (*struct{ Body model.Calendar }, error) {
			v, err := s.store.Calendar(ctx, s.store.Read(), principal(ctx).UserID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body model.Calendar }{Body: v}, nil
		})

	type MakeInput struct {
		Body struct {
			Locale string `json:"locale,omitempty" enum:"en,ko" doc:"The language of the calendar for a user who has not chosen one; English when left out."`
		}
	}
	mk := op("createCalendar", http.MethodPost, "/calendar", viewer, "Make your calendar address for the maintenance windows and work orders", tag)
	mk.DefaultStatus = http.StatusCreated
	mk.Description += " Whoever has the address can read the maintenance windows and the work orders that have a time with it, with their titles, notes and racks, and nothing else. A user has one: the one before stops working. It also ends with the account and with a change of the password."
	huma.Register(api, mk, func(ctx context.Context, in *MakeInput) (*struct{ Body CalendarAddress }, error) {
		// A token makes one as well, for the command line: what the address opens is less than what any
		// token does.
		p := principal(ctx)
		key := auth.Random(32)
		hash := auth.HashToken(key)
		var out CalendarAddress
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.Calendar(ctx, store.Seen(tx), p.UserID)
			if err != nil {
				return nil, err
			}
			if err := s.store.SetCalendarKey(ctx, tx, p.UserID, hash, in.Body.Locale, auth.Random(12)); err != nil {
				return nil, err
			}
			if out.Calendar, err = s.store.Calendar(ctx, store.Seen(tx), p.UserID); err != nil {
				return nil, err
			}
			e := &edit{Action: "create", Entity: "calendar", ID: p.UserID, Summary: p.Username}
			if before.CreatedAt != nil {
				e.Action = "replace"
			}
			return e, nil
		})
		if err != nil {
			return nil, err
		}
		s.calendars.know(hash)
		out.URL = s.origin(ctx) + "/api/v1" + calendarPath + key + "/maintenance.ics"
		return &struct{ Body CalendarAddress }{Body: out}, nil
	})

	rm := op("deleteCalendar", http.MethodDelete, "/calendar", viewer, "End your calendar address", tag)
	rm.DefaultStatus = http.StatusNoContent
	huma.Register(api, rm, func(ctx context.Context, _ *struct{}) (*Empty, error) {
		p := principal(ctx)
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.Calendar(ctx, store.Seen(tx), p.UserID)
			if err != nil {
				return nil, err
			}
			if before.CreatedAt == nil {
				return nil, store.ErrNotFound
			}
			return &edit{Action: "delete", Entity: "calendar", ID: p.UserID, Summary: p.Username}, s.store.DropCalendarKey(ctx, tx, p.UserID)
		})
		return nil, err
	})

	type ReadInput struct {
		Key string `path:"key" maxLength:"200" doc:"The key in the address, as createCalendar gave it."`
	}
	type ReadOutput struct {
		ContentType        string `header:"Content-Type"`
		ContentDisposition string `header:"Content-Disposition"`
		Body               []byte
	}
	rd := op("readCalendar", http.MethodGet, calendarPath+"{key}/maintenance.ics", public, "The maintenance windows and work orders as a calendar, for a program that has the address", tag)
	rd.Description = "Needs no sign-in: the key in the address stands for one. As iCalendar (RFC 5545): the windows that run, those to come and those that are kept of the past, 1000 at most; and the work orders that have a time and are not called off, 1000 at most."
	rd.Responses = map[string]*huma.Response{"200": {Description: "The calendar.",
		Content: map[string]*huma.MediaType{"text/calendar": {Schema: &huma.Schema{Type: huma.TypeString}}}}}
	huma.Register(api, rd, func(ctx context.Context, in *ReadInput) (*ReadOutput, error) {
		u, err := s.calendarUser(ctx, auth.HashToken(in.Key))
		if err != nil {
			return nil, err
		}
		// What its owner sees, and by what they see now: the address is as old as it is.
		a, _, err := s.accessOf(ctx, s.store.Read(), u, admin)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		c, err := s.calendarOf(store.WithAccess(ctx, a), u)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &ReadOutput{ContentType: ical.Type, ContentDisposition: `inline; filename="maintenance.ics"`, Body: c.Bytes()}, nil
	})
}

// calendarUser is whose calendar address has the key with this hash. After some wrong keys from one place
// the next new one has to wait, twice as long each time, and is not looked up before.
func (s *Server) calendarUser(ctx context.Context, hash string) (*model.User, error) {
	// The limiter counts by a name and a place; here there is no name.
	const name = "calendar"
	// Not a 401, at which calendar programs ask for a password.
	none := problem(http.StatusNotFound, "not_found", "There is no calendar at this address; it may have been replaced.")
	ip, seen := request(ctx).IP, s.calendars.known(hash)
	undo := func() {}
	if !seen {
		wait, back := s.calendars.limiter.Try(name, ip)
		if wait > 0 {
			p := tooMany(wait)
			p.Detail = "Too many wrong calendar addresses; try again in " + itoa(p.retryAfter) + " seconds."
			return nil, p
		}
		undo = back
	}
	u, err := s.store.CalendarUser(ctx, s.store.Read(), hash)
	if errors.Is(err, store.ErrNotFound) {
		if !seen {
			s.calendars.limiter.Fail(name, ip)
		}
		s.calendars.know(hash)
		return nil, none
	}
	undo()
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	s.calendars.know(hash)
	if s.calendars.due(u.ID) {
		// That it was read is only for its owner to see. A database that is full or away does not keep
		// the calendar from being read.
		if err := s.store.Write(ctx, func(tx *sql.Tx) error { return s.store.TouchCalendar(ctx, tx, u.ID) }); err != nil && ctx.Err() == nil {
			s.log.Warn("noting that a calendar was read", "error", err)
		}
	}
	return u, nil
}

// calendarWords are what the calendar says, by language.
var calendarWords = map[string]struct{ calendar, window, all, room, rack, work string }{
	"en": {"%s maintenance", "Maintenance: %s", "everything", "room %s", "rack %s", "Work order: %s"},
	"ko": {"%s 점검 시간", "점검: %s", "전체", "서버룸 %s", "랙 %s", "현장 작업: %s"},
}

// workEvents are the work orders that have a time, as events: those called off are not done at
// that time. One without an end takes an hour, as a calendar has to draw it somewhere.
func (s *Server) workEvents(ctx context.Context, w string, here, origin string) ([]ical.Event, error) {
	list, _, err := s.store.ListWorkOrders(ctx, s.store.Read(), store.WorkFilter{States: []string{"draft", "planned", "under_way", "done"}, Limit: store.MaxPage})
	if err != nil {
		return nil, err
	}
	var out []ical.Event
	for _, v := range list {
		if v.From == nil {
			continue
		}
		end := v.From.Time().Add(time.Hour)
		if v.To != nil {
			end = v.To.Time()
		}
		racks := make([]string, len(v.Racks))
		for i, r := range v.Racks {
			racks[i] = r.Name
		}
		e := ical.Event{
			// With when it was made, as for the windows: a restore gives new work orders the numbers
			// of those made since the backup.
			UID: "work-" + strconv.FormatInt(v.ID, 10) + "-" + strconv.FormatInt(int64(v.CreatedAt), 10) + "@" + here, Sequence: v.Version - 1,
			Created: v.CreatedAt.Time(), Changed: v.UpdatedAt.Time(), Start: v.From.Time(), End: end,
			Summary: strings.ReplaceAll(w, "%s", v.Title), Description: v.Notes, Location: strings.Join(racks, ", "),
		}
		if at, err := url.Parse(origin + "/work/" + strconv.FormatInt(v.ID, 10)); err == nil {
			e.URL = at.String()
		}
		out = append(out, e)
	}
	return out, nil
}

// weeksAhead is how far ahead the windows that come every week are in the calendar.
const weeksAhead = 8 * 7 * 24 * time.Hour

// calendarOf is the calendar as a user reads it.
func (s *Server) calendarOf(ctx context.Context, u *model.User) (*ical.Calendar, error) {
	q := s.store.Read()
	list, err := s.store.ListQuietTimes(ctx, q, store.QuietFilter{Past: true, Limit: store.MaxPage})
	if err != nil {
		return nil, err
	}
	here, err := s.store.Installation(ctx, q)
	if err != nil {
		return nil, err
	}
	w, ok := calendarWords[u.Locale]
	if !ok {
		w = calendarWords["en"]
	}
	say := func(form, name string) string { return strings.ReplaceAll(form, "%s", name) }
	zone, err := time.LoadLocation(s.settings.String("install.timezone"))
	if err != nil {
		zone = time.UTC
	}
	c := &ical.Calendar{Name: say(w.calendar, s.settings.String("install.name")), Every: calendarEvery}
	origin := s.origin(ctx)
	for _, v := range list {
		e := ical.Event{
			// With when it was made: a restore gives the numbers of the windows made since the backup
			// to new ones, which calendar programs would take for those.
			UID: "maintenance-" + strconv.FormatInt(v.ID, 10) + "-" + strconv.FormatInt(int64(v.CreatedAt), 10) + "@" + here, Sequence: v.Version - 1,
			Created: v.CreatedAt.Time(), Changed: v.UpdatedAt.Time(), Start: v.StartsAt.Time(), End: v.EndsAt.Time(),
			Description: v.Reason, Location: v.Place,
		}
		what, page := w.all, "/issues"
		switch {
		case v.Scope == "many":
			what = v.Name
		case v.RoomID != nil:
			what, page = say(w.room, v.Name), "/plan/"+strconv.FormatInt(*v.RoomID, 10)
		case v.RackID != nil:
			what, page = say(w.rack, v.Name), "/racks/"+strconv.FormatInt(*v.RackID, 10)
		case v.DeviceID != nil:
			what, page = v.Name, "/devices/"+strconv.FormatInt(*v.DeviceID, 10)
		}
		e.Summary = say(w.window, what)
		// What it is put together from comes from settings or the request, which the calendar only repeats
		// to who asked.
		if at, err := url.Parse(origin + page); err == nil {
			e.URL = at.String()
		}
		c.Events = append(c.Events, e)
		// The next weeks of one that comes every week, each an event of its own: a rule would be an hour off after the
		// clocks change, as the times of the calendar are UTC's.
		for _, at := range store.QuietAhead(&v, zone, model.Now()+model.Millis(weeksAhead.Milliseconds())) {
			again := e
			again.UID = "maintenance-" + strconv.FormatInt(int64(at[0]), 10) + "-" + e.UID
			again.Start, again.End = at[0].Time(), at[1].Time()
			c.Events = append(c.Events, again)
		}
	}
	work, err := s.workEvents(ctx, w.work, here, origin)
	if err != nil {
		return nil, err
	}
	c.Events = append(c.Events, work...)
	return c, nil
}
