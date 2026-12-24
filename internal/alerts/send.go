package alerts

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// sendWait is how long one try may take in all.
const sendWait = 20 * time.Second

// eachWait is the same for a kind that takes several requests.
const eachWait = 45 * time.Second

// Sender sends one message to one channel.
type Sender struct {
	// Version is dcimsum's, for the User-Agent.
	Version string
	// ThisHost lets alerts go to this host's own addresses.
	ThisHost bool
	// Roots are the authorities a receiver's certificate is checked against; nil is the system's.
	Roots *x509.CertPool
}

// outcome is how a try went.
type outcome struct {
	// Error is one of model.AlertErrors, empty when the message arrived.
	Error, Detail string
	Status        int
	// Again says that trying later may help, and After how long the receiver asked to wait.
	Again bool
	After time.Duration
	// Step is how much of the message has been taken, and More that the rest goes on at once: nothing went wrong.
	Step int64
	More bool
	// Ticket is what was said of the ticket that the message is about.
	Ticket *store.TicketNow
}

// Delivery is a message on its way: what to send, under which key, and how.
type Delivery struct {
	Channel *model.AlertChannel
	Secret  vault.ChannelSecret
	Key     string
	Message Message
	Zone    *time.Location
	// Install names the installation, so that two that share a service keep their issues apart.
	Install string
	// Ticket is the ticket it opens or adds to, for the kinds that have one, and Step how much of the message was
	// taken before. Tried is whether it was tried before: then what it opens may be there already.
	Ticket *model.Ticket
	Step   int64
	Tried  bool
	// Last is for a ticket that is not tried again soon whatever its service says, and Said what the tries before had to
	// say of this message.
	Last bool
	Said string
	// Made is for a channel of the example: nothing leaves this server.
	Made bool
}

// Send makes one try.
func (s *Sender) Send(ctx context.Context, d *Delivery) (out outcome) {
	wait := sendWait
	if model.OfEach(d.Channel.Kind) {
		// These take a request for each thing they say.
		wait = eachWait
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	// A message that cannot be written is one message, and not the end of the server, which would only come upon
	// it again when it is started.
	defer func() {
		if r := recover(); r != nil {
			slog.Error("writing an alert", "channel", d.Channel.ID, "panic", r, "stack", string(debug.Stack()))
			out = outcome{Error: "protocol", Detail: "the message could not be written"}
		}
	}()
	if d.Made && !model.OpensTickets(d.Channel.Kind) {
		return outcome{Status: http.StatusOK}
	}
	switch d.Channel.Kind {
	case "email":
		return s.mail(ctx, d)
	case "discord", "googlechat", "mattermost":
		return s.hook(ctx, d)
	case "telegram":
		return s.telegram(ctx, d)
	case "ntfy":
		return s.ntfy(ctx, d)
	case "pagerduty":
		return s.pagerduty(ctx, d)
	case "jira", "servicenow":
		return s.ticket(ctx, d)
	}
	return s.post(ctx, d)
}

// tls is the settings for a receiver named host; http fills the name in by itself.
func (s *Sender) tls(host string) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: s.Roots, ServerName: host}
}

// post sends a message to a webhook.
func (s *Sender) post(ctx context.Context, d *Delivery) outcome {
	if d.Secret.Address == "" {
		return outcome{Error: "address", Detail: "the channel has no address"}
	}
	body, err := json.Marshal(payload(d))
	if err != nil {
		return outcome{Error: "protocol", Detail: err.Error()}
	}
	// The same key for every try at this message, so that a receiver that has it already can tell.
	header := map[string]string{"Idempotency-Key": d.Key}
	if d.Channel.Kind == "webhook" {
		header["X-Dcimsum-Event"] = d.Message.Event
		if d.Secret.Secret != "" {
			// The time is signed with the body, so that a message caught on its way cannot be
			// sent again later as a new one.
			at := strconv.FormatInt(time.Now().Unix(), 10)
			header["X-Dcimsum-Timestamp"] = at
			header["X-Dcimsum-Signature"] = "sha256=" + Sign(d.Secret.Secret, at, body)
		}
	}
	a := s.ask(ctx, d.Secret, http.MethodPost, d.Secret.Address, header, body, 4<<10)
	if a.out.Error == "status" {
		a.out.Detail = hide(plain(strings.TrimSpace(string(a.said))), d.Secret)
	}
	return a.out
}

// answer is what came back of one request.
type answer struct {
	out    outcome
	header http.Header
	said   []byte
}

// ask makes one request with a JSON body, or with none, and reads at most so much of what is answered. Whatever is
// answered with a status from 200 to 299 went well.
func (s *Sender) ask(ctx context.Context, secret vault.ChannelSecret, method, address string, header map[string]string, body []byte, most int64) answer {
	if _, err := outbound.CheckURL(address, s.ThisHost); err != nil {
		return answer{out: outcome{Error: "address", Detail: err.Error()}}
	}
	var send io.Reader
	if body != nil {
		send = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, send)
	if err != nil {
		return answer{out: outcome{Error: "address", Detail: "this is not an address"}}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "dcimsum/"+s.Version)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	client := &http.Client{Transport: outbound.Transport(s.tls(""), s.ThisHost), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return answer{out: failed(err, secret)}
	}
	defer res.Body.Close()
	a := answer{out: outcome{Status: res.StatusCode}, header: res.Header}
	// What breaks off after the status was taken all the same: whoever needs the rest finds that it is not whole.
	a.said, _ = io.ReadAll(io.LimitReader(res.Body, most))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return a
	case res.StatusCode >= 300 && res.StatusCode < 400:
		// A webhook does not move; what answers this way is a sign-in page or http turned to
		// https, and the address is to be put right.
		a.out.Error, a.out.Detail = "redirect", "the address sends on to another one"
		return a
	}
	a.out.Error = "status"
	// What the receiver says of the message itself stays as it is, however often it is asked.
	// Busy, broken and "too many" pass.
	switch {
	case res.StatusCode >= 500, res.StatusCode == http.StatusRequestTimeout, res.StatusCode == http.StatusTooEarly, res.StatusCode == http.StatusTooManyRequests:
		a.out.Again, a.out.After = true, retryAfter(res.Header.Get("Retry-After"))
	}
	return a
}

// Sign is the signature of a webhook's message: the HMAC-SHA256, in hex, of the timestamp, a dot
// and the body, with the channel's secret as the key.
func Sign(secret, timestamp string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(timestamp + "."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// retryAfter reads the header of that name, which is seconds or a date. A receiver cannot put a
// message off for more than an hour.
func retryAfter(h string) time.Duration {
	var d time.Duration
	if n, err := strconv.Atoi(strings.TrimSpace(h)); err == nil {
		// Held to the hour before it is turned into a duration, which a large number overflows.
		d = time.Duration(min(n, 3600)) * time.Second
	} else if at, err := http.ParseTime(h); err == nil {
		d = time.Until(at)
	}
	return min(max(d, 0), time.Hour)
}

// failed is a try that got no answer.
func failed(err error, secret vault.ChannelSecret) outcome {
	// What the error wraps says what happened; the wrapping repeats the address, which is secret.
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	out := outcome{Error: "unreachable", Again: true, Detail: hide(plain(err.Error()), secret)}
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var record tls.RecordHeaderError
	var verify *tls.CertificateVerificationError
	var alert tls.AlertError
	var ne net.Error
	if closed, ok := outbound.Refused(err); ok {
		// Nothing was sent, and nothing would be the next time.
		return outcome{Error: "address", Detail: closed.Error()}
	}
	switch {
	case errors.As(err, &unknown), errors.As(err, &host), errors.As(err, &invalid), errors.As(err, &record), errors.As(err, &verify), errors.As(err, &alert), errors.Is(err, http.ErrSchemeMismatch):
		out.Error = "tls"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		out.Error = "timeout"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		out.Error = "protocol"
	}
	return out
}

// hide takes the secret parts of the address, and the secret itself, out of a text that a
// receiver or the network made: many servers answer an unknown path by repeating it.
func hide(s string, secret vault.ChannelSecret) string {
	var parts []string
	if u, err := url.Parse(secret.Address); err == nil && secret.Address != "" {
		parts = append(parts, secret.Address, u.RequestURI(), u.Path, u.RawQuery)
		// The server's own name is no secret, and neither is a word like "services" or "hook".
		for _, p := range strings.FieldsFunc(u.RequestURI(), func(r rune) bool { return strings.ContainsRune("/?&=", r) }) {
			if len(p) >= 8 && p != "services" {
				parts = append(parts, p)
				if raw, err := url.PathUnescape(p); err == nil {
					parts = append(parts, raw)
				}
			}
		}
		if p, ok := u.User.Password(); ok {
			parts = append(parts, p)
		}
	}
	parts = append(parts, secret.Secret)
	// The longest first: a part taken out of the middle would leave the rest of the whole.
	slices.SortFunc(parts, func(a, b string) int { return len(b) - len(a) })
	for _, p := range parts {
		if len(p) >= 4 {
			s = strings.ReplaceAll(s, p, "…")
		}
	}
	return s
}

// Hint is what may be shown of a webhook's address: the server, and the last few characters when
// enough stays hidden before them.
func Hint(address string) string {
	u, err := url.Parse(address)
	if err != nil || address == "" {
		return ""
	}
	out := u.Scheme + "://" + u.Host
	rest := strings.TrimPrefix(u.RequestURI(), "/")
	if rest == "" {
		return out
	}
	out += "/…"
	if r := []rune(rest); len(r) >= 16 {
		out += string(r[len(r)-4:])
	}
	return out
}
