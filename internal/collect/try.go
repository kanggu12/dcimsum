package collect

import (
	"context"
	"errors"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Tried is how signing in to a device with a credential went.
type Tried struct {
	OK bool `json:"ok"`
	// Error and Detail are set when it did not work.
	Error  string `json:"error,omitempty" doc:"Why it did not work, as a run's error_class: auth, unreachable, timeout and others."`
	Detail string `json:"detail,omitempty"`
	Source string `json:"source" doc:"What was signed in to: ssh, redfish, ipmi or snmp."`
	// Sudo is of an account that is to use it.
	Sudo   string `json:"sudo,omitempty" enum:"ok,refused" doc:"Whether sudo took the account, for one that is set to use it."`
	TookMS int64  `json:"took_ms"`
}

// TryCredential signs in to a device once with a credential that may not be stored, as before a new password
// is saved for hundreds of them. The device's address and way there are those of collection, and nothing goes
// to one that waits for an admin to confirm them. No run is kept of it. A refusal is not counted against the
// credential: only the hosts on the way have their own at stake. The error is for a device that cannot be
// tried at all; how the sign-in went is in Tried.
func (m *Manager) TryCredential(ctx context.Context, device int64, c *model.Credential, sec vault.Secret) (*Tried, error) {
	var d *model.Device
	var ssh *sshTarget
	var bmc *bmcTarget
	var snmp SNMPTarget
	var reach error
	err := m.atOnce(ctx, func(q store.Querier) (err error) {
		if d, err = m.store.GetDevice(ctx, q, device); err != nil {
			return err
		}
		if d.ReachUnconfirmed || m.standin != nil && m.standin.Covers(ctx, d) {
			return nil
		}
		reach = nil
		if c.StoreID != nil {
			if sec, reach = m.elsewhere(ctx, q, c); reach != nil {
				return nil
			}
		}
		var a Auth
		if a, reach = authOf(c, sec); reach != nil {
			return nil
		}
		switch c.Kind {
		case "bmc":
			bmc, reach = m.resolveBMCAs(ctx, q, d, &a)
		case "snmp_v2c", "snmp_v3":
			if snmp, reach = m.snmpTarget(ctx, q, d); reach == nil {
				snmp.as(c, a)
			}
		default:
			if ssh, reach = m.resolveSSHAs(ctx, q, d, &a); reach == nil {
				ssh.target.Sudo = c.Sudo
			}
		}
		return nil
	})
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
			err = &Error{Class: Internal, Detail: "reading the device", Err: err}
		}
		return nil, err
	}
	out := &Tried{Source: SourceSSH}
	switch c.Kind {
	case "bmc":
		if out.Source = "redfish"; d.BMCProtocol == "ipmi" {
			out.Source = "ipmi"
		}
	case "snmp_v2c", "snmp_v3":
		out.Source = SourceSNMP
	}
	if d.ReachUnconfirmed {
		return nil, unconfirmed(d)
	}
	if c.Kind == "bmc" && d.BMCProtocol == "none" {
		return nil, Errorf(NotConfigured, "%s is set to have no BMC", d.Name)
	}
	if m.standin != nil && m.standin.Covers(ctx, d) {
		// The example's machines take any account.
		out.OK = true
		return out, nil
	}
	var hops []int64
	start := time.Now()
	if err = reach; err == nil {
		rctx, cancel := m.budget(ctx)
		defer cancel()
		err = m.guard(d.ID, func() (err error) {
			switch {
			case ssh != nil:
				hops = ssh.hopCredentials
				t := ssh.target
				t.Scope = Status
				var res *Result
				if res, err = m.ssh.Collect(rctx, t, m.keys); res != nil && (t.Sudo == "nopasswd" || t.Sudo == "password") {
					if out.Sudo = "ok"; res.Facts["ssh.sudo"] == "refused" {
						out.Sudo = "refused"
					}
				}
			case bmc != nil:
				hops = bmc.hopCredentials
				var source string
				if source, _, err = m.bmc.Read(rctx, bmc.target, Who); source != "" {
					out.Source = source
				}
			case m.snmp == nil:
				err = Errorf(Unsupported, "this server cannot ask over SNMP")
			default:
				err = m.snmp.Knock(rctx, snmp)
			}
			return err
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var he *HopError
		if len(hops) > 0 && errors.As(err, &he) {
			m.countAuth(d.ID, err, false, hops[0], hops)
		}
	}
	out.TookMS = time.Since(start).Milliseconds()
	if out.Sudo == "refused" && ClassOf(err) == Permission {
		// It signed in, which is what was asked; that sudo refused it is said beside.
		err = nil
	}
	if out.OK = err == nil; !out.OK {
		out.Error, out.Detail = ClassOf(err), err.Error()
	}
	return out, nil
}
