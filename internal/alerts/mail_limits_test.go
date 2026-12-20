package alerts

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A mail server whose first line never ends is left after a little of it.
func TestMailServerThatNeverEndsItsLine(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	const most = 64 << 20
	sent := make(chan int, 1)
	go func() {
		n := 0
		defer func() { sent <- n }()
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		for b := bytes.Repeat([]byte("a"), 1<<20); n < most; {
			k, err := c.Write(b)
			if n += k; err != nil {
				return
			}
		}
	}()
	s := &Sender{ThisHost: true}
	out := s.Send(t.Context(), &Delivery{Channel: &model.AlertChannel{AlertChannelFields: model.AlertChannelFields{Kind: "email", Language: "en",
		MailHost: "127.0.0.1", MailPort: int64(l.Addr().(*net.TCPAddr).Port), MailSecurity: "starttls",
		MailFrom: "a@example.com", MailTo: model.Tags{"b@example.com"}}}, Key: "k", Zone: time.UTC})
	// What the system's buffers took in beside what was read counts as sent.
	if n := <-sent; n >= most || out.Error == "" {
		t.Errorf("%d MB were sent, outcome %+v", n>>20, out)
	}
}
