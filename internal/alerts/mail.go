package alerts

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/outbound"
)

// MailPorts are the usual ports of each way of securing the connection.
var MailPorts = map[string]int64{"starttls": 587, "tls": 465, "none": 25}

// CheckMail says which of a mail channel's addresses is not one, by the field it is in.
func CheckMail(host, from string, to []string, thisHost bool) (field string, err error) {
	if err := outbound.CheckHost(strings.Trim(host, "[]"), thisHost); err != nil {
		return "mail_host", err
	}
	if strings.ContainsAny(host, "/ \t\r\n@") {
		return "mail_host", errors.New("this is not the name of a server")
	}
	if _, err := mail.ParseAddress(from); err != nil {
		return "mail_from", errors.New("this is not an email address")
	}
	for _, a := range to {
		if _, err := mail.ParseAddress(a); err != nil {
			return "mail_to", fmt.Errorf("%q is not an email address", a)
		}
	}
	return "", nil
}

// maxMailAnswers is the most a mail server may say in one delivery, its certificates included.
const maxMailAnswers = 1 << 20

// mail sends a message over SMTP.
func (s *Sender) mail(ctx context.Context, d *Delivery) outcome {
	c := d.Channel
	if field, err := CheckMail(c.MailHost, c.MailFrom, c.MailTo, s.ThisHost); err != nil {
		return outcome{Error: "address", Detail: field + ": " + err.Error()}
	}
	host := strings.Trim(c.MailHost, "[]")
	port := c.MailPort
	if port == 0 {
		port = MailPorts[c.MailSecurity]
	}
	conn, err := outbound.Dialer(s.ThisHost).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.FormatInt(port, 10)))
	if err != nil {
		return failed(err, d.Secret)
	}
	defer conn.Close()
	// A mail server's answers are a few lines; one whose line never ended took 2.7 GB in 3 seconds.
	conn = bound.Conn(conn, maxMailAnswers)
	// Every step after this one ends with the try's own time: net/smtp knows no context.
	if at, ok := ctx.Deadline(); ok {
		conn.SetDeadline(at)
	}
	if c.MailSecurity == "tls" {
		t := tls.Client(conn, s.tls(host))
		if err := t.HandshakeContext(ctx); err != nil {
			return failed(err, d.Secret)
		}
		conn = t
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return answered(err, d)
	}
	defer client.Close()
	// A host that may have no name says its address, as RFC 5321 has it.
	if ip, _, err := net.SplitHostPort(conn.LocalAddr().String()); err == nil {
		name := "[" + ip + "]"
		if strings.Contains(ip, ":") {
			name = "[IPv6:" + ip + "]"
		}
		if err := client.Hello(name); err != nil {
			return answered(err, d)
		}
	}
	if c.MailSecurity == "starttls" {
		// A server that stops offering TLS may be someone in between: never go on without it.
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return outcome{Error: "no_tls", Detail: "the mail server does not offer STARTTLS on this port"}
		}
		if err := client.StartTLS(s.tls(host)); err != nil {
			return answered(err, d)
		}
	}
	if c.MailUser != "" {
		auth, err := signIn(client, c.MailUser, d.Secret.Secret, host)
		if err != nil {
			return outcome{Error: "auth", Detail: err.Error()}
		}
		if err := client.Auth(auth); err != nil {
			out := answered(err, d)
			if out.Status >= 500 {
				out.Error = "auth"
			}
			return out
		}
	}
	from, _ := mail.ParseAddress(c.MailFrom)
	if err := client.Mail(from.Address); err != nil {
		return answered(err, d)
	}
	// Someone who has left does not keep the others from being told.
	var out outcome
	taken, turned := 0, []string{}
	for _, a := range c.MailTo {
		to, _ := mail.ParseAddress(a)
		if err := client.Rcpt(to.Address); err != nil {
			if out = answered(err, d); out.Status == 0 {
				// Not refused: the connection is gone.
				return out
			}
			turned = append(turned, to.Address)
			continue
		}
		taken++
	}
	if taken == 0 {
		out.Error = "recipient"
		return out
	}
	w, err := client.Data()
	if err != nil {
		return answered(err, d)
	}
	if _, err := w.Write(letter(d, from)); err != nil {
		return answered(err, d)
	}
	if err := w.Close(); err != nil {
		return answered(err, d)
	}
	// The server has the message. What goes wrong with the goodbye changes nothing.
	client.Quit()
	out = outcome{Status: 250}
	if len(turned) > 0 {
		out.Detail = "refused: " + strings.Join(turned, ", ")
	}
	return out
}

// answered is a try that a mail server ended: with a code, which says whether it is for good (5xx)
// or for now (4xx), or by no longer answering.
func answered(err error, d *Delivery) outcome {
	var te *textproto.Error
	if errors.As(err, &te) {
		return outcome{Error: "status", Status: te.Code, Detail: hide(plain(te.Msg), d.Secret), Again: te.Code < 500}
	}
	return failed(err, d.Secret)
}

// signIn picks a way to sign in that the server takes. PLAIN and LOGIN give the password as it is,
// which is why there is none without TLS (the API refuses it); net/smtp refuses it again.
func signIn(c *smtp.Client, user, password, host string) (smtp.Auth, error) {
	ok, list := c.Extension("AUTH")
	ways := strings.Fields(strings.ToUpper(list))
	has := func(w string) bool {
		for _, v := range ways {
			if v == w {
				return true
			}
		}
		return false
	}
	switch {
	case !ok:
		return nil, errors.New("the mail server takes no sign-in here")
	case has("PLAIN"):
		return smtp.PlainAuth("", user, password, host), nil
	case has("LOGIN"):
		return &loginAuth{user: user, password: password}, nil
	case has("CRAM-MD5"):
		return smtp.CRAMMD5Auth(user, password), nil
	}
	return nil, errors.New("the mail server takes only ways to sign in that dcimsum does not have: " + plain(list))
}

// loginAuth is AUTH LOGIN, which net/smtp does not have and some servers have alone.
type loginAuth struct{ user, password string }

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("no password without TLS")
	}
	return "LOGIN", nil, nil
}

// Next answers the two questions by what they ask; the servers word them differently.
func (a *loginAuth) Next(from []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	if strings.Contains(strings.ToLower(string(from)), "pass") {
		return []byte(a.password), nil
	}
	return []byte(a.user), nil
}

// letter is the message as mail: as text and as HTML, for the reader to pick from. A mail about faults that an
// earlier one told of answers that one, which puts them together in a mailbox.
func letter(d *Delivery, from *mail.Address) []byte {
	t := d.words()
	_, domain, _ := strings.Cut(from.Address, "@")
	to := make([]string, 0, len(d.Channel.MailTo))
	for _, a := range d.Channel.MailTo {
		if p, err := mail.ParseAddress(a); err == nil {
			to = append(to, p.String())
		}
	}
	id := func(key string) string { return "<" + key + "@" + domain + ">" }
	// No line of a mail of the server's own is this one: the key is random.
	border := "dcimsum-" + d.Key
	headers := [][2]string{
		{"From", from.String()},
		// Folded: fifty addresses on one line are longer than a line of mail may be.
		{"To", strings.Join(to, ",\r\n ")},
		{"Subject", mime.BEncoding.Encode("utf-8", plain("["+t.Site+"] "+t.Title))},
		{"Date", time.Now().In(d.Zone).Format(time.RFC1123Z)},
		// The same for every try, by which mail servers and readers drop a second copy.
		{"Message-ID", id(d.Key)},
	}
	var refs []string
	for _, key := range d.Message.Refs {
		if key != d.Key {
			refs = append(refs, id(key))
		}
	}
	if len(refs) > 0 {
		headers = append(headers, [2]string{"In-Reply-To", refs[0]}, [2]string{"References", strings.Join(refs, "\r\n ")})
	}
	if t.Tone == "critical" {
		headers = append(headers, [2]string{"Importance", "high"})
	}
	headers = append(headers, [][2]string{
		// Keeps out-of-office answers from coming back.
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", `multipart/alternative; boundary="` + border + `"`},
	}...)
	var b strings.Builder
	for _, h := range headers {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	for _, part := range [][2]string{{"text/plain", t.Title + "\n\n" + t.plainText()}, {"text/html", t.html()}} {
		b.WriteString("--" + border + "\r\nContent-Type: " + part[0] + "; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
		body := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(part[1], "\n", "\r\n")))
		for len(body) > 76 {
			b.WriteString(body[:76] + "\r\n")
			body = body[76:]
		}
		b.WriteString(body + "\r\n")
	}
	b.WriteString("--" + border + "--\r\n")
	return []byte(b.String())
}

// mailTones are the colours of the strip beside a line in a mail, dark enough on white and light enough on black.
var mailTones = map[string]string{"critical": "#d64545", "warning": "#c98a1b", "good": "#3d9a5f", "plain": "#8a8f98"}

// The start and the end of a message in HTML as mail programs read it: tables, and every style with its element.
// It loads nothing.
const (
	mailStart = `<!DOCTYPE html>
<html><head><meta charset="utf-8"><meta name="color-scheme" content="light dark"></head>
<body style="margin:0;padding:16px;font-family:-apple-system,'Segoe UI','Apple SD Gothic Neo','Malgun Gothic',Arial,sans-serif;font-size:14px;line-height:20px">
<table role="presentation" cellpadding="0" cellspacing="0" style="width:100%;max-width:680px;border-collapse:collapse">
`
	mailEnd = `</table></body></html>
`
)

// html is the message as a page. It is put together here and not by html/template: that one calls methods by their
// names, for which the linker keeps every method of every type, and the binary was 12 MB larger with it.
func (t *MessageText) html() string {
	var b strings.Builder
	row := func(style, inner string) {
		b.WriteString(`<tr><td style="` + style + `">` + inner + "</td></tr>\n")
	}
	b.WriteString(mailStart)
	row("padding:0 0 4px;color:#8a8f98", html.EscapeString(t.Site))
	row("padding:0 0 12px;font-size:18px;line-height:26px;font-weight:600", html.EscapeString(t.Title))
	if t.Body != "" {
		row("padding:0 0 12px", html.EscapeString(t.Body))
	}
	for _, p := range t.Parts {
		if p.Head != "" {
			row("padding:12px 0 6px;font-weight:600", html.EscapeString(p.Head))
		}
		for _, l := range p.Lines {
			row("padding:0 0 8px", l.html())
		}
		if p.Rest != "" {
			row("padding:0 0 8px;color:#8a8f98", html.EscapeString(p.Rest))
		}
	}
	if t.Link != "" {
		var links string
		if t.Ack != "" {
			links = anchor(t.Ack, "display:inline-block;padding:7px 14px;border:1px solid #8a8f98;border-radius:2px;color:inherit;text-decoration:none;font-weight:600", t.AckText) + "&nbsp;&nbsp;"
		}
		row("padding:8px 0 0", links+anchor(t.Link, "display:inline-block;padding:7px 0;color:inherit", t.LinkText))
	}
	b.WriteString(mailEnd)
	return b.String()
}

// html is a line with the strip of its tone beside it.
func (l *MessageLine) html() string {
	tone := mailTones[l.Tone]
	s := `<table role="presentation" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse"><tr><td style="padding:2px 0 2px 12px;border-left:4px solid ` + tone + `">`
	if l.Level != "" {
		s += `<b style="color:` + tone + `">` + html.EscapeString(l.Level) + "</b> "
	}
	if l.URL != "" {
		s += anchor(l.URL, "color:inherit;text-decoration:underline", l.What)
	} else {
		s += html.EscapeString(l.What)
	}
	if l.Where != "" {
		s += `<br><span style="color:#8a8f98">` + html.EscapeString(l.Where) + "</span>"
	}
	return s + "</td></tr></table>"
}

// anchor is a link, or its words alone where the address is not one of a page.
func anchor(to, style, words string) string {
	u, err := url.Parse(to)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return html.EscapeString(words)
	}
	return `<a href="` + html.EscapeString(u.String()) + `" style="` + style + `">` + html.EscapeString(words) + "</a>"
}
