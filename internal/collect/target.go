package collect

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// sshTarget is a device's SSH target and the credentials it uses: the device's own, then one
// per hop of its access path.
type sshTarget struct {
	target SSHTarget
	// credential is the device's SSH credential; hopCredentials are the hops', in order.
	credential     int64
	hopCredentials []int64
}

// bmcTarget is a device's BMC target and its credential.
type bmcTarget struct {
	target         BMCTarget
	credential     int64
	hopCredentials []int64
	// hops are the hosts to go through, for the BMC's SSH side; the target itself has a Dialer.
	hops []Hop
}

// way is a device and how one of its sources reaches it, all as it was at one moment.
type way struct {
	d *model.Device
	// ssh, bmc, or snmp with its credential is set, whichever the source is, unless err says why
	// the device cannot be reached that way.
	ssh            *sshTarget
	bmc            *bmcTarget
	snmp           SNMPTarget
	snmpCredential int64
	err            error
	// onlySNMP is said of the source SSH: see the function of that name.
	onlySNMP bool
}

// atOnce runs read with a reader all of whose answers are of the same moment, whatever is written
// meanwhile. All that read asks of the store goes through q: a second reader taken while holding
// this one could wait for good when every reader is taken by someone doing the same. Nothing slow
// belongs in it, such as the network.
func (m *Manager) atOnce(ctx context.Context, read func(q store.Querier) error) error {
	tx, err := m.store.Read().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	// It wrote nothing, so there is nothing to keep.
	defer tx.Rollback()
	return read(tx)
}

// wayTo reads a device, whether its reach is confirmed, and the target and credential of a source,
// at one moment. Read one after the other, a device that was given another address and another
// credential in between had the new credential sent to the old address.
func (m *Manager) wayTo(ctx context.Context, id int64, source string) (*way, error) {
	w := &way{}
	err := m.atOnce(ctx, func(q store.Querier) (err error) {
		if w.d, err = m.store.GetDevice(ctx, q, id); err != nil {
			return err
		}
		w.onlySNMP = source == SourceSSH && m.onlySNMP(ctx, q, w.d)
		if w.d.ReachUnconfirmed {
			// No credential is opened for an address that no admin has confirmed.
			w.err = unconfirmed(w.d)
			return nil
		}
		switch source {
		case SourceSSH:
			w.ssh, w.err = m.resolveSSH(ctx, q, w.d)
		case SourceSNMP:
			w.snmp, w.snmpCredential, w.err = m.resolveSNMP(ctx, q, w.d)
		default:
			w.bmc, w.err = m.resolveBMC(ctx, q, w.d)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return w, nil
}

// open reads a credential and its secret for a purpose. A credential of the wrong kind, without
// a username or without a secret is a gap in the configuration, said in words a page can show.
func (m *Manager) open(ctx context.Context, q store.Querier, id int64, kinds ...string) (*model.Credential, Auth, error) {
	c, err := m.store.GetCredential(ctx, q, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, Auth{}, Errorf(NotConfigured, "credential %d does not exist", id)
	}
	if err != nil {
		return nil, Auth{}, &Error{Class: Internal, Detail: "reading a credential", Err: err}
	}
	ok := false
	for _, k := range kinds {
		ok = ok || c.Kind == k
	}
	if !ok {
		return nil, Auth{}, Errorf(NotConfigured, "credential %s is a %s credential, not %s", c.Name, c.Kind, strings.Join(kinds, " or "))
	}
	if c.Username == "" && c.Kind != "snmp_v2c" {
		return nil, Auth{}, Errorf(NotConfigured, "credential %s has no username", c.Name)
	}
	sealed, err := m.store.CredentialSecret(ctx, q, id)
	if err != nil {
		return nil, Auth{}, &Error{Class: Internal, Detail: "reading a credential's secret", Err: err}
	}
	sec, err := m.vault.OpenSecret(id, sealed)
	if err != nil {
		// Sealed with another key (a database moved without its key file): nothing collection
		// can fix, and not the device's fault.
		return nil, Auth{}, &Error{Class: Internal, Detail: "credential " + c.Name + " cannot be opened", Err: err}
	}
	// A user of SNMP version 3 may be one that signs nothing.
	if sec.Secret == "" && (c.Kind != "snmp_v3" || c.AuthProtocol != "") {
		return nil, Auth{}, Errorf(NotConfigured, "credential %s has no secret", c.Name)
	}
	if c.Kind == "snmp_v3" && c.PrivProtocol != "" && sec.Passphrase == "" {
		return nil, Auth{}, Errorf(NotConfigured, "credential %s has no privacy password", c.Name)
	}
	a := Auth{Username: c.Username}
	if c.Kind == "ssh_key" {
		a.PrivateKey = []byte(sec.Secret)
		if sec.Passphrase != "" {
			a.Passphrase = []byte(sec.Passphrase)
		}
	} else {
		a.Password = sec.Secret
		// Version 3's second password, the one that encrypts.
		if c.Kind == "snmp_v3" && sec.Passphrase != "" {
			a.Passphrase = []byte(sec.Passphrase)
		}
	}
	return c, a, nil
}

// hops reads an access path's hosts with their credentials.
func (m *Manager) hops(ctx context.Context, q store.Querier, pathID int64) ([]Hop, []int64, error) {
	p, err := m.store.GetAccessPath(ctx, q, pathID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, Errorf(NotConfigured, "access path %d does not exist", pathID)
	}
	if err != nil {
		return nil, nil, &Error{Class: Internal, Detail: "reading an access path", Err: err}
	}
	if len(p.Hops) == 0 {
		return nil, nil, Errorf(NotConfigured, "access path %s has no hosts", p.Name)
	}
	var hops []Hop
	var creds []int64
	for i, h := range p.Hops {
		_, a, err := m.open(ctx, q, h.CredentialID, "ssh_password", "ssh_key")
		if err != nil {
			// Say which host of the path lacks what.
			var e *Error
			if errors.As(err, &e) {
				e.Detail = "access path " + p.Name + ", host " + h.Host + ": " + e.Detail
			}
			return nil, nil, &HopError{Hop: i, Address: h.Host, Err: err}
		}
		port := int(h.Port)
		if port == 0 {
			port = 22
		}
		hops = append(hops, Hop{Address: h.Host, Port: port, Auth: a})
		creds = append(creds, h.CredentialID)
	}
	return hops, creds, nil
}

// resolveSSH works out how to reach a device over SSH: its address and port, the hosts to go
// through, and the credential with its sudo mode.
func (m *Manager) resolveSSH(ctx context.Context, q store.Querier, d *model.Device) (*sshTarget, error) {
	if d.HostIP == nil || strings.TrimSpace(*d.HostIP) == "" {
		return nil, Errorf(NotConfigured, "%s has no host_ip to connect to", d.Name)
	}
	creds, err := m.store.ResolveCredentials(ctx, q, d.ID)
	if err != nil {
		return nil, &Error{Class: Internal, Detail: "resolving credentials", Err: err}
	}
	rc, ok := creds["ssh"]
	if !ok {
		return nil, Errorf(NotConfigured, "%s has no SSH credential: give it one, or add a rule that matches it", d.Name)
	}
	c, a, err := m.open(ctx, q, rc.CredentialID, "ssh_password", "ssh_key")
	if err != nil {
		return nil, err
	}
	return m.sshWith(ctx, q, d, rc.CredentialID, a, c.Sudo)
}

// sshWith is the target of a device that has a host address, with an account to sign in to it.
func (m *Manager) sshWith(ctx context.Context, q store.Querier, d *model.Device, credential int64, a Auth, sudo string) (t *sshTarget, err error) {
	port := int(d.SSHPort)
	if port == 0 {
		port = 22
	}
	t = &sshTarget{credential: credential}
	t.target = SSHTarget{DeviceID: d.ID, Name: d.Name, Address: strings.TrimSpace(*d.HostIP), Port: port, Auth: a, Sudo: sudo}
	if t.target.Sudo == "" {
		t.target.Sudo = "none"
	}
	if d.AccessPathID != nil {
		t.target.Hops, t.hopCredentials, err = m.hops(ctx, q, *d.AccessPathID)
		if err != nil {
			return nil, err
		}
	}
	return t, nil
}

// snmpAddress is where a device answers SNMP: an address of its own, or the host's. Empty when it
// has neither.
func snmpAddress(d *model.Device) string {
	for _, a := range []*string{d.SNMPAddress, d.HostIP} {
		if a != nil && strings.TrimSpace(*a) != "" {
			return strings.TrimSpace(*a)
		}
	}
	return ""
}

// PurposeSNMPWrite is the purpose of a credential that switches a PDU's outlets: an SNMP community
// or user that may set, apart from the one that reads.
const PurposeSNMPWrite = "snmp_write"

// resolveSNMP works out how to read a device over SNMP, and the credential it uses.
func (m *Manager) resolveSNMP(ctx context.Context, q store.Querier, d *model.Device) (SNMPTarget, int64, error) {
	return m.resolveSNMPAs(ctx, q, d, SourceSNMP)
}

// resolveSNMPAs is resolveSNMP with the credential of a purpose: snmp to read, snmp_write to set.
func (m *Manager) resolveSNMPAs(ctx context.Context, q store.Querier, d *model.Device, purpose string) (SNMPTarget, int64, error) {
	t := SNMPTarget{DeviceID: d.ID, Name: d.Name, Kind: d.Kind}
	address := snmpAddress(d)
	if !d.SNMPEnabled || address == "" {
		return t, 0, Errorf(NotConfigured, "SNMP is not turned on for %s, or it has no address", d.Name).lacks(model.SwitchNoSNMP)
	}
	// An address of its own is one this server reaches straight. The host's is behind the jump
	// hosts on record, and they pass on no UDP.
	if own := d.SNMPAddress; d.AccessPathID != nil && (own == nil || strings.TrimSpace(*own) == "") {
		return t, 0, Errorf(NoUDP, "%s is reached through jump hosts, and SSH does not pass on UDP, which SNMP needs", d.Name)
	}
	var ok bool
	if t.Address, t.Port, ok = store.SNMPEndpoint(address); !ok {
		return t, 0, Errorf(NotConfigured, "the SNMP address of %s is not an address", d.Name).lacks(model.SwitchNoSNMP)
	}
	creds, err := m.store.ResolveCredentials(ctx, q, d.ID)
	if err != nil {
		return t, 0, &Error{Class: Internal, Detail: "resolving credentials", Err: err}
	}
	rc, ok := creds[purpose]
	if !ok && purpose == PurposeSNMPWrite {
		return t, 0, Errorf(NotConfigured, "%s has no SNMP credential for switching outlets (snmp_write): give it one, or add a rule that matches it", d.Name).lacks(model.SwitchNoWriteCredential)
	}
	if !ok {
		return t, 0, Errorf(NotConfigured, "%s has no SNMP credential: give it one, or add a rule that matches it", d.Name).lacks(model.SwitchNoCredential)
	}
	c, a, err := m.open(ctx, q, rc.CredentialID, "snmp_v2c", "snmp_v3")
	if err != nil {
		return t, 0, err
	}
	if c.Kind == "snmp_v2c" {
		t.Community = a.Password
	} else {
		t.User = &SNMPUser{Name: a.Username, AuthProtocol: c.AuthProtocol, AuthPassword: a.Password, PrivProtocol: c.PrivProtocol, PrivPassword: string(a.Passphrase)}
	}
	return t, rc.CredentialID, nil
}

// resolveBMC works out how to reach a device's BMC.
func (m *Manager) resolveBMC(ctx context.Context, q store.Querier, d *model.Device) (*bmcTarget, error) {
	if d.BMCAddress == nil || strings.TrimSpace(*d.BMCAddress) == "" {
		return nil, Errorf(NotConfigured, "%s has no bmc_address", d.Name)
	}
	creds, err := m.store.ResolveCredentials(ctx, q, d.ID)
	if err != nil {
		return nil, &Error{Class: Internal, Detail: "resolving credentials", Err: err}
	}
	rc, ok := creds["bmc"]
	if !ok {
		return nil, Errorf(NotConfigured, "%s has no BMC credential: give it one, or add a rule that matches it", d.Name)
	}
	_, a, err := m.open(ctx, q, rc.CredentialID, "bmc")
	if err != nil {
		return nil, err
	}
	return m.bmcWith(ctx, q, d, rc.CredentialID, a)
}

// bmcWith is the target of a device that has a BMC address, with an account to sign in to it.
func (m *Manager) bmcWith(ctx context.Context, q store.Querier, d *model.Device, credential int64, a Auth) (*bmcTarget, error) {
	protocol := d.BMCProtocol
	if protocol == "" {
		protocol = "auto"
	}
	tls := d.BMCTLS
	if tls == "" {
		tls = "pin"
	}
	t := &bmcTarget{credential: credential}
	t.target = BMCTarget{DeviceID: d.ID, Name: d.Name, Address: strings.TrimSpace(*d.BMCAddress), Protocol: protocol, TLS: tls,
		Username: a.Username, Password: a.Password, Pins: m.pins}
	if d.BMCAccessPathID != nil {
		hops, creds, err := m.hops(ctx, q, *d.BMCAccessPathID)
		if err != nil {
			return nil, err
		}
		tun, ok := m.ssh.(Tunneler)
		if !ok {
			return nil, Errorf(NotConfigured, "%s's BMC is behind jump hosts, and this server has no SSH side to go through them", d.Name)
		}
		t.target.Dial = tun.Dialer(hops, m.keys)
		// The BMC's certificate is pinned for the BMC as reached through these hosts.
		t.target.Pins = m.pins.Via(Chain(hops))
		t.hopCredentials, t.hops = creds, hops
	}
	return t, nil
}
