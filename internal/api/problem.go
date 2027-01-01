package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Problem is every error the API sends: RFC 9457 problem details, plus a code for programs. A
// client decides what to do by the status and the code, never by the words of the detail: the
// earlier tool's pages matched error text and broke when a message was reworded.
type Problem struct {
	Status int    `json:"status" doc:"The HTTP status."`
	Title  string `json:"title" doc:"The HTTP status in words."`
	Detail string `json:"detail" doc:"What went wrong, in English, for people."`
	// Code is an enum in the API description, so that a client can know every code it may meet
	// and have words for each; a test reads the code that makes problems and fails when this
	// list leaves one out or names one nothing sends.
	Code string `json:"code" enum:"bad_request,invalid,unauthorized,forbidden,csrf,not_found,conflict,version_conflict,precondition_required,unsupported_media_type,taken,in_use,overlap,out_of_rack,too_short,limits_crossed,not_a_picture,picture_too_large,too_many_photos,no_place,reserved,last_admin,self,setup_done,setup_code,bad_login,wrong,weak,code_needed,bad_code,code_used,second_step_needed,second_step_on,second_step_off,second_step_not_begun,needed,used,clock,required,too_high,offer_changed,not_changed,too_many_attempts,too_many_streams,too_large,busy,locked,power_busy,disk_full,database_gone,maintenance,leader_away,leader_unreachable,server_away,not_running,no_address,reach_unconfirmed,waiting,channel_off,stopping,gone,internal,outside,bad_target,too_many_addresses,too_many,unusable,scan_running,running,not_moved,other_key,from_provider,provider_failed,provider_refused,no_role,disabled,name_taken,no_name,sign_in_expired,no_public_url,consoles_off,snmp_busy,snmp_failed,console_busy,console_failed,too_many_consoles,console_shown,other_origin,secret_store,records_changed,closed,unmarked,changed_since,cannot_undo,not_done,step_first,has_ticket,ticket_refused,printer_unreachable,printer_stopped,closed_address,other_server,other_place,no_place_of_yours,all_places,duplicate,out_of_range,future,changed,nested,no_power,demo" doc:"What went wrong, for programs. A problem about one field has the same code as that field's entry in fields."`
	// Fields says which fields of the request were wrong and how.
	Fields []FieldProblem `json:"fields,omitempty"`
	// Current is the thing as it is stored now, sent with a version_conflict so that a page can
	// show what changed without asking again.
	Current any `json:"current,omitempty"`
	// Blockers are the things in the way: what uses a thing that cannot be deleted, or what
	// already sits where a device was to be placed.
	Blockers []store.Ref `json:"blockers,omitempty"`
	// Class says why a device was not reached or did not let dcimsum in, as the error class of a
	// collection run does, with a console_failed and an snmp_failed.
	Class string `json:"class,omitempty" doc:"With console_failed and snmp_failed: why, as the error_class of a collection run."`
	// By is who has the serial port, with a console_busy.
	By string `json:"by,omitempty" doc:"With console_busy: the address of the program that has the serial port, when the BMC says it."`
	// Server is the one that does what was asked for, or has it, with a leader_unreachable or a
	// server_away.
	Server *ProblemServer `json:"server,omitempty" doc:"With leader_unreachable: the server that does this, which the one that was asked cannot connect to. With server_away: the server that has this and does not answer."`
	// retryAfter is sent as the Retry-After header of a 429 or a 503.
	retryAfter int
}

// ProblemServer is a server of the installation that a problem is about.
type ProblemServer struct {
	Name    string `json:"name"`
	Address string `json:"address" doc:"Where the others are to reach it"`
}

// FieldProblem is one wrong field.
type FieldProblem struct {
	// Field is the field's path in the request body, like "a.port"; a query or header problem
	// is named as "query.limit" or "header.If-Match".
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Waiting is the answer of a server that waits for a command to be done with the database.
func Waiting() *Problem {
	return problem(http.StatusServiceUnavailable, "maintenance", "This server waits: a command is at work on its database.")
}

// Error is the detail, for logs.
func (p *Problem) Error() string { return p.Detail }

// GetStatus is the HTTP status, for huma.
func (p *Problem) GetStatus() int { return p.Status }

// ContentType makes a JSON problem application/problem+json, as RFC 9457 says.
func (p *Problem) ContentType(ct string) string {
	if ct == "application/json" {
		return "application/problem+json"
	}
	return ct
}

// GetHeaders sends Retry-After with a 429 or a 503.
func (p *Problem) GetHeaders() http.Header {
	if p.retryAfter <= 0 {
		return nil
	}
	return http.Header{"Retry-After": []string{itoa(p.retryAfter)}}
}

// codeOf is the code an error of a status has when nothing more is known.
func codeOf(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "bad_request"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusGone:
		return "gone"
	case http.StatusPreconditionFailed:
		return "version_conflict"
	case http.StatusPreconditionRequired:
		return "precondition_required"
	case http.StatusRequestEntityTooLarge:
		// A body over an operation's limit (a spreadsheet or a dcimsum file too large to take in):
		// its own code, so that a page says the file is too large rather than "reload the page".
		return "too_large"
	case http.StatusUnsupportedMediaType:
		return "unsupported_media_type"
	case http.StatusUnprocessableEntity:
		return "invalid"
	case http.StatusTooManyRequests:
		return "too_many_attempts"
	case http.StatusServiceUnavailable:
		return "stopping"
	}
	if status >= 500 {
		return "internal"
	}
	return "bad_request"
}

// problem makes a Problem.
func problem(status int, code, detail string) *Problem {
	if code == "" {
		code = codeOf(status)
	}
	return &Problem{Status: status, Title: http.StatusText(status), Detail: detail, Code: code}
}

// internalProblem is a fault of dcimsum itself.
func internalProblem() *Problem {
	return problem(http.StatusInternalServerError, "internal", "Something went wrong inside dcimsum; the server log has the details.")
}

// NotInDemo answers what needs a file or a network, which the demo has not.
func NotInDemo() *Problem {
	return problem(http.StatusNotImplemented, "demo", "This is not in the demo, which runs in your browser and connects to nothing outside it.")
}

// init puts Problem in place of huma's own error model, so that huma's own errors (a body that
// does not validate, an unknown route parameter) have the same form and a code too.
func init() {
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		// A Problem passed in is what to send, as it is, code and all.
		for _, err := range errs {
			var given *Problem
			if errors.As(err, &given) {
				return given
			}
		}
		p := problem(status, "", msg)
		for _, err := range errs {
			if err == nil {
				continue
			}
			var d *huma.ErrorDetail
			if errors.As(err, &d) {
				p.Fields = append(p.Fields, FieldProblem{Field: fieldName(d.Location), Code: "invalid", Message: d.Message})
				continue
			}
			p.Fields = append(p.Fields, FieldProblem{Code: "invalid", Message: err.Error()})
		}
		// huma reports a body that does not validate as 422; a page treats every 422 the same
		// way, by showing the fields.
		if len(p.Fields) > 0 && status == http.StatusUnprocessableEntity {
			p.Code = "invalid"
		}
		return p
	}
}

// fieldName turns huma's location ("body.a.port", "query.limit") into the name a page uses for
// a body field ("a.port"), keeping the place for anything that is not in the body.
func fieldName(loc string) string {
	return strings.TrimPrefix(loc, "body.")
}

// fail turns an error from the store or elsewhere into the problem the API sends. An error it
// does not know is a 500 whose detail says nothing of the inside; the log has the real one.
func (s *Server) fail(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var p *Problem
	if errors.As(err, &p) {
		return p
	}
	var se huma.StatusError
	if errors.As(err, &se) {
		return se
	}
	if errors.Is(err, store.ErrNotFound) {
		return problem(http.StatusNotFound, "not_found", "There is no such thing; it may have been deleted.")
	}
	if errors.Is(err, auth.ErrBusy) {
		return busy()
	}
	if s.cfg.Demo && errors.Is(err, errors.ErrUnsupported) {
		// Whatever needed a file or a way out. Nothing keeps a list of those: what is asked for finds out by itself.
		return NotInDemo()
	}
	if store.DiskFull(err) {
		s.log.Error("the disk of the data folder is full", "error", err)
		return problem(http.StatusInsufficientStorage, "disk_full", "The disk the database is on is full, so nothing was saved. Writes work again once there is space on it.")
	}
	if errors.Is(err, store.ErrLowSpace) {
		// Refused before anything was written, with the sizes in the words.
		s.log.Warn("a copy of the database does not fit", "error", err)
		return problem(http.StatusInsufficientStorage, "disk_full", "Nothing was written: "+err.Error()+".")
	}
	if store.Locked(err) {
		s.log.Error("the database is held by another program", "error", err)
		p := problem(http.StatusServiceUnavailable, "locked", "The database is held by another program, so nothing was saved. Try again in a moment.")
		p.retryAfter = 5
		return p
	}
	if errors.Is(err, store.ErrLost) || errors.Is(err, jobs.ErrStopping) {
		// Between two leaders.
		p := problem(http.StatusServiceUnavailable, "leader_away", "Another server is just taking this over, so nothing was started. Try again in a moment.")
		p.retryAfter = 5
		return p
	}
	if store.Gone(err) {
		// Said now and then while it is so: every request finds it out anew.
		if now, last := time.Now().UnixNano(), s.saidGone.Load(); now-last >= int64(10*time.Second) && s.saidGone.CompareAndSwap(last, now) {
			s.log.Error("the database does not answer", "error", err)
		}
		p := problem(http.StatusServiceUnavailable, "database_gone", "The database does not answer, so nothing was read or saved. dcimsum goes on by itself once it does.")
		p.retryAfter = 5
		return p
	}
	var pe *store.PlaceError
	if errors.As(err, &pe) {
		if pe.Homeless {
			return problem(http.StatusForbidden, "no_place_of_yours", pe.Detail)
		}
		return problem(http.StatusForbidden, "other_place", pe.Detail)
	}
	var ve *store.VersionError
	if errors.As(err, &ve) {
		p := problem(http.StatusConflict, "version_conflict", "Someone else changed this in the meantime. Nothing was saved.")
		p.Current = ve.Current
		if u, ok := ve.Current.(*model.User); ok {
			// With what they are given, which stands in other tables.
			whole, err := s.user(store.Everything(ctx), s.store.Read(), u.ID)
			if err != nil {
				return s.fail(ctx, err)
			}
			p.Current = whole
		}
		return p
	}
	var fe *store.FieldError
	if errors.As(err, &fe) {
		// A clash with something else that is stored is a conflict; a value that can never be
		// right is a request to fix.
		status := http.StatusUnprocessableEntity
		switch fe.Code {
		case "taken", "overlap", "reserved", "offer_changed", "waiting", "channel_off", "other_server":
			status = http.StatusConflict
		}
		p := problem(status, fe.Code, fe.Detail)
		p.Fields = []FieldProblem{{Field: fe.Field, Code: fe.Code, Message: fe.Detail}}
		p.Blockers = fe.Blockers
		return p
	}
	var ie *store.InUseError
	if errors.As(err, &ie) {
		p := problem(http.StatusConflict, "in_use", ie.Detail)
		p.Blockers = ie.Blockers
		return p
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return problem(http.StatusServiceUnavailable, "stopping", "The request was cut short.")
	}
	s.log.ErrorContext(ctx, "request failed", "error", err)
	return internalProblem()
}
