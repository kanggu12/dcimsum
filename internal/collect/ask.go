package collect

import (
	"context"
	"errors"

	"github.com/kanggu12/dcimsum/internal/store"
)

// maxAsked is the most that a script may print.
const maxAsked = 48 << 20

// Ask runs a script of dcimsum's own on a device over SSH and gives what it printed. The way there,
// the credential and the rules about them are those of collection: nothing is sent to a device that
// waits for an admin to confirm how it is reached, a credential that was refused again and again is
// not tried, and the number of connections at once is the same. No run is kept of it. The error is an
// *Error.
func (m *Manager) Ask(ctx context.Context, device int64, script string) ([]byte, error) {
	leave, err := m.sshLimit.acquire(ctx, asked, func() int { return m.setting(SettingSSHConcurrency, DefaultSSHConcurrency) })
	if err != nil {
		return nil, Errorf(Busy, "every connection was in use")
	}
	defer leave()
	w, err := m.wayTo(ctx, device, SourceSSH)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, Errorf(NotConfigured, "the device is not there any more")
		}
		return nil, &Error{Class: Internal, Detail: "reading the device", Err: err}
	}
	if w.err != nil {
		return nil, w.err
	}
	// The machines of the example lead nowhere; what they would say is for whoever asks.
	if m.standin != nil && m.standin.Covers(ctx, w.d) {
		return nil, Errorf(Unreachable, "%s is a device of the example and does not exist", w.d.Name)
	}
	t := w.ssh
	if m.isPaused(device, t.credential, t.hopCredentials) {
		return nil, Errorf(AuthFailed, "the credential of %s was refused again and again and is not tried until it is changed or a collection by hand signs in", w.d.Name)
	}
	runner, ok := m.ssh.(ScriptRunner)
	if !ok {
		return nil, Errorf(Unsupported, "this server cannot ask a device over SSH")
	}
	rctx, cancel := m.budget(ctx)
	defer cancel()
	var out []byte
	err = m.guard(device, func() (err error) {
		out, err = runner.Run(rctx, t.target, m.keys, script, maxAsked)
		return err
	})
	m.countAuth(device, err, err == nil, t.credential, t.hopCredentials)
	if err != nil {
		var e *Error
		if !errors.As(err, &e) {
			err = &Error{Class: Internal, Err: err}
		}
		return nil, err
	}
	return out, nil
}
