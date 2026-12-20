package api

import (
	"net/http"
	"sync"

	"github.com/danielgtaylor/huma/v2"
)

// How many event streams are open at most. A page holds one while somebody looks at it and lets go
// a few seconds after its tab is hidden, so a person with many tabs has a few; a hundred leaves room
// for an account that is signed in on every screen of a control room. Each costs the server about
// 60 KB and every change is sent to all of them: two thousand are some 120 MB, which a machine with
// 1 GiB has.
const (
	maxStreamsEach = 100
	maxStreams     = 2000
)

// streams counts the open streams of a kind: those of events, and those that show a console. Without
// an end to them, one script that opens them and
// never closes any takes the memory and the files of the whole server.
type streams struct {
	// of is what they are, for the words of a refusal.
	of string
	// each and all are the most of one person and of everyone; tests make them smaller.
	each, all int
	mu        sync.Mutex
	// open is how many each person has, by user: their pages and their tokens together.
	open  map[int64]int
	total int
}

// enter takes a place for a user's stream, or says why there is none.
func (s *streams) enter(user int64) *Problem {
	s.mu.Lock()
	defer s.mu.Unlock()
	var p *Problem
	switch {
	case s.open[user] >= s.each:
		p = problem(http.StatusTooManyRequests, "too_many_streams", "You have "+itoa(s.each)+" "+s.of+" open, which is the most for one person. Close a page or a program that has one, and try again.")
	case s.total >= s.all:
		p = problem(http.StatusServiceUnavailable, "too_many_streams", "The server has "+itoa(s.all)+" "+s.of+" open, which is the most it takes. Try again in a moment.")
	default:
		s.open[user]++
		s.total++
		return nil
	}
	// As often as a page asks again by itself once it has been refused a few times.
	p.retryAfter = 30
	return p
}

// leave gives a user's place back.
func (s *streams) leave(user int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.total--
	// A user with none is forgotten, so that the map holds only those who listen.
	if s.open[user]--; s.open[user] <= 0 {
		delete(s.open, user)
	}
}

// openStream lets an event stream through while there is a place for it, and begins to listen for
// it. It stands before the operation because the operation's answer begins with a 200 that is sent
// at once: after it nothing can be refused, and the page counts on hearing every change from then
// on, so one between the 200 and the listening would be lost.
func (s *Server) openStream(ctx huma.Context, next func(huma.Context)) {
	user := principal(ctx.Context()).UserID
	if p := s.streams.enter(user); p != nil {
		writeProblem(s.api, ctx, p)
		return
	}
	defer s.streams.leave(user)
	ch, stop := s.events.Subscribe()
	defer stop()
	next(huma.WithValue(ctx, eventsKey, ch))
}
