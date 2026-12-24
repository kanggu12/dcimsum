package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// presenceLife is how long a page counts as open after it last said so. A page says so every 30
// seconds, and a browser lets a tab that is not looked at do it once a minute.
const presenceLife = 90 * time.Second

// tabsOfUser is how many pages of one person are kept at a time: more are a script's, and the
// list is not to grow with what a script sends.
const tabsOfUser = 40

// Present is a person who has a room's plan open now.
type Present struct {
	RoomID  int64        `json:"room_id"`
	UserID  int64        `json:"user_id"`
	Name    string       `json:"name" doc:"The person's display name, or else the username."`
	Editing bool         `json:"editing" doc:"Whether one of the person's pages edits the plan."`
	Since   model.Millis `json:"since" doc:"Since when the plan is open, or since when it is edited."`
}

// tab is one page of one person; its name is the page's own.
type tab struct {
	user int64
	name string
}

// seen is what a page last said.
type seen struct {
	room    int64
	who     string
	editing bool
	since   time.Time
	at      time.Time
}

// presence is who looks at which plan, in memory alone: it is of now, and a server that starts
// again hears it from the open pages within half a minute.
type presence struct {
	mu   sync.Mutex
	tabs map[tab]seen
	// now is the clock, for the tests.
	now func() time.Time
}

// say notes that a page has a room open, and tells whether that is news to the others.
func (p *presence) say(k tab, room int64, who string, editing bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep()
	now := p.now()
	was, there := p.tabs[k]
	news := !there || was.room != room || was.editing != editing || was.who != who
	s := seen{room: room, who: who, editing: editing, since: was.since, at: now}
	if news {
		s.since = now
	}
	if !there {
		p.makeRoom(k.user)
	}
	p.tabs[k] = s
	return news
}

// makeRoom lets go of the page heard of longest ago when a person has as many as are kept.
func (p *presence) makeRoom(user int64) {
	var oldest tab
	var at time.Time
	n := 0
	for k, s := range p.tabs {
		if k.user != user {
			continue
		}
		n++
		if at.IsZero() || s.at.Before(at) {
			oldest, at = k, s.at
		}
	}
	if n >= tabsOfUser {
		delete(p.tabs, oldest)
	}
}

// leave forgets a page, and gives the room it had open; 0 when it had none.
func (p *presence) leave(k tab) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	room := p.tabs[k].room
	delete(p.tabs, k)
	return room
}

// sweep forgets the pages not heard of for a while: closed by a crash, or on a machine asleep.
func (p *presence) sweep() {
	for k, s := range p.tabs {
		if p.now().Sub(s.at) > presenceLife {
			delete(p.tabs, k)
		}
	}
}

// list is who is there, one line for a person and room, those who edit first. room 0 is every
// room, and but is a page left out: the one that asks.
func (p *presence) list(room int64, but tab) []Present {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep()
	type key struct{ room, user int64 }
	of := map[key]Present{}
	for k, s := range p.tabs {
		if k == but || room != 0 && s.room != room {
			continue
		}
		at := key{s.room, k.user}
		one := Present{RoomID: s.room, UserID: k.user, Name: s.who, Editing: s.editing, Since: model.Millis(s.since.UnixMilli())}
		// Of several pages the one that edits says what the person does, and of those alike the
		// one open longest.
		if was, ok := of[at]; !ok || one.Editing && !was.Editing || one.Editing == was.Editing && one.Since < was.Since {
			of[at] = one
		}
	}
	out := make([]Present, 0, len(of))
	for _, v := range of {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b Present) int {
		if a.Editing != b.Editing {
			if a.Editing {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.RoomID, b.RoomID), cmp.Compare(a.Name, b.Name), cmp.Compare(a.UserID, b.UserID))
	})
	return out
}

// others leaves out of who is where the rooms that the person does not see whole, and the people that they do not
// know of.
func (s *Server) others(ctx context.Context, list []Present) ([]Present, error) {
	if a := store.AccessOf(ctx); !a.Narrow() {
		return list, nil
	}
	rooms, users := make([]int64, len(list)), make([]int64, len(list))
	for i, p := range list {
		rooms[i], users[i] = p.RoomID, p.UserID
	}
	seen, err := s.store.VisibleIDs(store.Wholly(ctx), s.store.Read(), "rooms", rooms)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	known, err := s.store.VisibleIDs(ctx, s.store.Read(), "users", users)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return slices.DeleteFunc(list, func(p Present) bool { return !seen[p.RoomID] || !known[p.UserID] }), nil
}

// registerPresence declares who has a plan open: a page says that it has, and hears who else does.
// Nothing of it is stored or written in the audit log.
func (s *Server) registerPresence(api huma.API) {
	type ListOutput struct {
		Body struct {
			Items []Present `json:"items" nullable:"false"`
		}
	}
	type ListInput struct {
		RoomID int64 `query:"room_id" minimum:"1" doc:"Of one room."`
	}
	list := op("listPresence", http.MethodGet, "/presence", viewer, "Who has the plan of a room open now", "Places")
	huma.Register(api, list, func(ctx context.Context, in *ListInput) (*ListOutput, error) {
		out := &ListOutput{}
		var err error
		out.Body.Items, err = s.others(ctx, s.present.list(in.RoomID, tab{}))
		return out, err
	})

	type SayInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Tab     string `json:"tab" minLength:"8" maxLength:"64" doc:"A name the page gives itself, the same each time it says this."`
			Editing bool   `json:"editing,omitempty" doc:"Whether the plan is being edited there."`
		}
	}
	say := op("putPresence", http.MethodPut, "/rooms/{id}/presence", viewer, "Say that a page has the room's plan open, and hear who else does", "Places")
	say.Description += " A page says so again every 30 seconds; not heard of for 90, it counts as closed."
	huma.Register(api, say, func(ctx context.Context, in *SayInput) (*ListOutput, error) {
		if _, err := s.store.GetRoom(ctx, s.store.Read(), in.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		p := principal(ctx)
		u, err := s.store.GetUser(ctx, s.store.Read(), p.UserID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		k := tab{p.UserID, in.Body.Tab}
		// Only who may edit is told as editing.
		if s.present.say(k, in.ID, cmp.Or(u.DisplayName, u.Username), in.Body.Editing && p.Can(operator)) {
			s.events.Changed("presence", in.ID)
		}
		out := &ListOutput{}
		out.Body.Items, err = s.others(ctx, s.present.list(in.ID, k))
		return out, err
	})

	type LeaveInput struct {
		ID  int64  `path:"id" minimum:"1"`
		Tab string `query:"tab" required:"true" minLength:"8" maxLength:"64"`
	}
	leave := op("deletePresence", http.MethodDelete, "/rooms/{id}/presence", viewer, "Say that a page has left the room's plan", "Places")
	leave.DefaultStatus = http.StatusNoContent
	huma.Register(api, leave, func(ctx context.Context, in *LeaveInput) (*Empty, error) {
		if room := s.present.leave(tab{principal(ctx).UserID, in.Tab}); room != 0 {
			s.events.Changed("presence", room)
		}
		return &Empty{}, nil
	})
}
