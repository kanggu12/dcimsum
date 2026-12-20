// Package clusters asks clusters how their nodes are: a Kubernetes through its API, a Slurm through
// one of its machines, and a Prometheus or Alertmanager for the alerts that fire for a machine. The
// store puts what they say beside the devices that the nodes are.
//
// Nothing is changed in a cluster: every request reads.
package clusters

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
)

// Limits of one reading. A cluster past them is refused and said to be too large: one that sends
// without end must not fill the memory.
const (
	// readTime is the longest a reading takes; they are a minute apart.
	readTime = 45 * time.Second
	// requestTime is the longest one request takes.
	requestTime = 20 * time.Second
	// maxPage is the most read of one answer, and maxItems the most objects and values in it, which
	// are counted before anything is made of them.
	maxPage  = 48 << 20
	maxItems = 2_000_000
	// maxNodes is the most nodes of a cluster.
	maxNodes = 20_000
	// maxText is the most kept of a reason or another text that a cluster sends, and maxName of a
	// name.
	maxText = 500
	maxName = 255
)

// tooLarge is why a reading past the limits is refused.
func tooLarge(what string) error {
	return collect.Errorf(collect.Protocol, "the answer is larger than dcimsum reads: %s", what)
}

// Source is a cluster to read, with what opens it.
type Source struct {
	Fields *model.ClusterFields
	// Secret is the bearer token, or the password of the user in Fields.
	Secret string
	// ThisHost lets the address be this server's own.
	ThisHost bool
	// Run runs a script on the device of a Slurm and gives what it printed.
	Run func(ctx context.Context, script string) ([]byte, error)
	// Kept is what one reading leaves for the next, nil the first time and for a try.
	Kept *Kept
	// Now is the time of the reading.
	Now time.Time
}

// Kept is what is not asked for at every reading.
type Kept struct {
	// pods are how many pods each node of a Kubernetes had at podsAt, and version what it runs.
	pods    map[string]int64
	podsAt  time.Time
	version string
	// alertmanager is whether the address is one of an Alertmanager; known once it answered.
	alertmanager, known bool
}

// Read asks a cluster once. The error is a *collect.Error, with the classes collection has.
func Read(ctx context.Context, src Source) (*model.ClusterReading, error) {
	ctx, cancel := context.WithTimeout(ctx, readTime)
	defer cancel()
	if src.Kept == nil {
		src.Kept = &Kept{}
	}
	var r *model.ClusterReading
	var err error
	switch src.Fields.Kind {
	case "kubernetes":
		r, err = kubernetes(ctx, &src)
	case "slurm":
		r, err = slurm(ctx, &src)
	case "prometheus":
		r, err = prometheus(ctx, &src)
	default:
		return nil, collect.Errorf(collect.Unsupported, "there is no way to read a cluster of the kind %q", src.Fields.Kind)
	}
	if err != nil {
		return nil, err
	}
	if len(r.Nodes) > maxNodes {
		return nil, tooLarge(fmt.Sprintf("%d nodes", len(r.Nodes)))
	}
	tidy(r)
	return r, nil
}

// tidy holds what came from outside to what is stored: texts of a length, without characters that
// do not show, and each name once.
func tidy(r *model.ClusterReading) {
	seen := map[string]bool{}
	out := r.Nodes[:0]
	for _, n := range r.Nodes {
		n.Name = short(n.Name, maxName)
		if n.Name == "" || seen[n.Name] {
			continue
		}
		seen[n.Name] = true
		n.Hostname, n.Says, n.Reason, n.SetBy = short(n.Hostname, maxName), short(n.Says, maxName), short(n.Reason, maxText), short(n.SetBy, maxName)
		if n.Addresses == nil {
			n.Addresses = model.Tags{}
		}
		n.About.Version, n.About.GRES = short(n.About.Version, maxName), short(n.About.GRES, maxText)
		for _, list := range []*[]string{&n.About.Roles, &n.About.Partitions, &n.About.Taints, &n.About.Pressure} {
			// A node with hundreds of taints or partitions is told by the first ones.
			*list = (*list)[:min(len(*list), 50)]
			for i := range *list {
				(*list)[i] = short((*list)[i], maxName)
			}
		}
		out = append(out, n)
	}
	r.Nodes, r.Software = out, short(r.Software, maxName)
	slices.SortFunc(r.Nodes, func(a, b model.NodeFields) int { return strings.Compare(a.Name, b.Name) })
}

// short is a text on one line and no longer than most bytes.
func short(s string, most int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		// Control characters, and those that turn the direction of writing.
		case r < ' ' || r == 0x7f || r == utf8.RuneError || r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s))
	if len(s) <= most {
		return s
	}
	cut := most - 3
	// Not in the middle of a letter.
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

// CheckURL says what is wrong with a cluster's address as far as can be told without it, and gives
// it without what follows its path.
func CheckURL(address string, thisHost bool) (string, error) {
	u, err := outbound.CheckURL(strings.TrimSpace(address), thisHost)
	if err != nil {
		if closed, ok := outbound.Refused(err); ok && u != nil && outbound.CheckHost(u.Hostname(), true) == nil {
			return "", errors.New(closed.Error() + " unless it is started with --allow-this-host")
		}
		return "", err
	}
	if u.User != nil {
		return "", errors.New("the user and password have fields of their own, and do not go in the address")
	}
	u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
	return strings.TrimRight(u.String(), "/"), nil
}

// CheckCA says what is wrong with the certificate of an authority as it was given.
func CheckCA(ca string) error {
	_, err := outbound.Trust(outbound.PEM(ca), "the address")
	return err
}

// client asks one address. The secret goes there and nowhere else: a redirect is not followed.
type client struct {
	base *url.URL
	src  *Source
	http *http.Client
}

func newClient(src *Source) (*client, error) {
	f := src.Fields
	if f.URL == "" {
		return nil, collect.Errorf(collect.NotConfigured, "the cluster has no address")
	}
	address, err := CheckURL(f.URL, src.ThisHost)
	if err != nil {
		return nil, collect.Errorf(collect.NotConfigured, "%v", err)
	}
	u, err := url.Parse(address)
	if err != nil {
		return nil, collect.Errorf(collect.NotConfigured, "%v", err)
	}
	ca := outbound.PEM(f.CA)
	conf, err := outbound.Trust(ca, u.Hostname())
	if err != nil {
		return nil, collect.Errorf(collect.NotConfigured, "%v", err)
	}
	if ca != "" {
		// What is trusted may be the server's own certificate, made by itself.
		conf = outbound.Pinned(conf, ca, u.Hostname())
	}
	tr := outbound.Transport(conf, src.ThisHost)
	// The pages of one reading go over one connection.
	tr.DisableKeepAlives, tr.IdleConnTimeout = false, 10*time.Second
	return &client{base: u, src: src, http: &http.Client{Transport: tr, Timeout: requestTime,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (c *client) close() { c.http.CloseIdleConnections() }

// answer is what one request got.
type answer struct {
	status int
	body   []byte
}

// get asks for a path under the address. Anything but an answer that was read whole is an error;
// the status is for the caller to judge, and refusal turns it into the usual error.
func (c *client) get(ctx context.Context, path string, query url.Values, accept string) (*answer, error) {
	u := c.base.JoinPath(path)
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, collect.Errorf(collect.NotConfigured, "%v", err)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "dcimsum")
	switch f := c.src.Fields; {
	case f.Username != "":
		req.SetBasicAuth(f.Username, c.src.Secret)
	case c.src.Secret != "":
		req.Header.Set("Authorization", "Bearer "+c.src.Secret)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, c.classify(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		where := res.Header.Get("Location")
		if to, err := u.Parse(where); err == nil {
			// Only where it leads, without what may be in its query.
			where = to.Scheme + "://" + to.Host + to.Path
		}
		return nil, collect.Errorf(collect.Protocol, "it leads on to %s, which is not followed with the token; give the address it ends at", c.hide(short(where, maxText)))
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxPage+1))
	if err != nil {
		return nil, c.classify(err)
	}
	if len(body) > maxPage {
		return nil, tooLarge(fmt.Sprintf("one page has more than %d MiB", maxPage>>20))
	}
	return &answer{res.StatusCode, body}, nil
}

// refusal is the error of an answer that is not what was asked for, nil for one that is. what names
// what was read, for the message.
func (c *client) refusal(a *answer, what string) error {
	if a.status >= 200 && a.status < 300 {
		return nil
	}
	says := a.says()
	if says != "" {
		says = ": " + c.hide(says)
	}
	switch a.status {
	case http.StatusUnauthorized:
		return collect.Errorf(collect.AuthFailed, "reading %s was answered with %d%s", what, a.status, says)
	case http.StatusForbidden:
		return collect.Errorf(collect.Permission, "reading %s was answered with %d%s", what, a.status, says)
	case http.StatusNotFound:
		return collect.Errorf(collect.Protocol, "the address has no %s (404)%s", what, says)
	}
	return collect.Errorf(collect.Protocol, "reading %s was answered with %d%s", what, a.status, says)
}

// says is the reason in an error's answer, empty when it has none of the forms known.
func (a *answer) says() string {
	var v struct {
		// Kubernetes has a message, Prometheus an error.
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(a.body, &v) != nil {
		// A page of a proxy, which is not for reading here; a short plain text is.
		if t := strings.TrimSpace(string(a.body)); len(t) < 200 && !strings.Contains(t, "<") {
			return short(t, maxText)
		}
		return ""
	}
	return short(v.Message+v.Error, maxText)
}

// decode reads an answer into v.
func (c *client) decode(a *answer, what string, v any) error {
	if bound.Items(a.body, maxItems+1) > maxItems {
		return tooLarge(what + " has more values than can be read")
	}
	if err := json.Unmarshal(a.body, v); err != nil {
		return collect.Errorf(collect.Protocol, "what the address gives for %s is not what it should be: %s", what, c.hide(short(err.Error(), maxText)))
	}
	return nil
}

// hide takes the secret out of a text that came from outside: an error can repeat what was sent.
func (c *client) hide(s string) string {
	for _, v := range []string{c.src.Secret, base64.StdEncoding.EncodeToString([]byte(c.src.Fields.Username + ":" + c.src.Secret))} {
		if len(v) >= 4 && c.src.Secret != "" {
			s = strings.ReplaceAll(s, v, "[hidden]")
		}
	}
	return s
}

// classify is the class of a request that got no answer.
func (c *client) classify(err error) error {
	// The address comes before the reason, and is on the page already.
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var ne net.Error
	class := collect.Unreachable
	if closed, ok := outbound.Refused(err); ok {
		return collect.Errorf(collect.NotConfigured, "%s", closed.Error())
	}
	switch {
	case errors.As(err, &unknown), errors.As(err, &host), errors.As(err, &invalid), errors.As(err, &verify):
		class = collect.Certificate
	case errors.As(err, &record), errors.Is(err, http.ErrSchemeMismatch), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		class = collect.Protocol
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		class = collect.Timeout
	}
	return collect.Errorf(class, "%s", c.hide(short(err.Error(), maxText)))
}
