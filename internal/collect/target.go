package collect

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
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
	// path is the way there, for the BMC's SSH side; the target itself has a Dialer.
	path Path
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
	// gateway is where the way begins, nil for here.
	gateway *Gateway
	// onlySNMP is said of the source SSH: see the function of that name.
	onlySNMP bool
}

// atOnce runs read with a reader all of whose answers are of the same moment, whatever is written
// meanwhile. All that read asks of the store goes through q: a second reader taken while holding
// this one could wait for good when every reader is taken by someone doing the same. Nothing slow
// belongs in it, such as the network. A secret that has to be read from a store first is therefore
// fetched when the reader is given back, and read is run once more.
func (m *Manager) atOnce(ctx context.Context, read func(q store.Querier) error) error {
	once := func() (missing []*model.Credential, err error) {
		tx, err := m.store.Read().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, err
		}
		// It wrote nothing, so there is nothing to keep.
		defer tx.Rollback()
		r := &reading{Querier: tx}
		err = read(r)
		return r.missing, err
	}
	// A device has a credential of its own and one for each host on the way: every round finds the next.
	for range 20 {
		missing, err := once()
		if err != nil || len(missing) == 0 || ctx.Err() != nil {
			return cmp.Or(err, ctx.Err())
		}
		for _, c := range missing {
			m.stores.Fetch(ctx, c)
		}
	}
	return Errorf(SecretStore, "the secret stores do not give what they were asked for")
}

// reading is what atOnce reads with. It notes the credentials whose secrets have to be fetched.
type reading struct {
	store.Querier
	missing []*model.Credential
}

// elsewhere is the secret of a credential that is in a store.
func (m *Manager) elsewhere(ctx context.Context, q store.Querier, c *model.Credential) (vault.Secret, error) {
	if m.stores == nil {
		return vault.Secret{}, Errorf(NotConfigured, "credential %s has its secret in a store, and this server reads none", c.Name)
	}
	sec, known, err := m.stores.Secret(ctx, q, c)
	if known || err != nil {
		return sec, err
	}
	if r, ok := q.(*reading); ok {
		r.missing = append(r.missing, c)
		return vault.Secret{}, errFetch
	}
	m.stores.Fetch(ctx, c)
	if sec, known, err = m.stores.Secret(ctx, q, c); err == nil && !known {
		err = Errorf(SecretStore, "the secret of the credential %s was not read", c.Name)
	}
	return sec, err
}

// errFetch ends a round of atOnce; nobody else sees it.
var errFetch = Errorf(SecretStore, "the secret is being read")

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
			if w.ssh, w.err = m.resolveSSH(ctx, q, w.d); w.err == nil {
				w.gateway = w.ssh.target.Gateway
			}
		case SourceSNMP:
			w.snmp, w.snmpCredential, w.err = m.resolveSNMP(ctx, q, w.d)
			w.gateway = w.snmp.Gateway
		default:
			if w.bmc, w.err = m.resolveBMC(ctx, q, w.d); w.err == nil {
				w.gateway = w.bmc.path.Gateway
			}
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
	var sec vault.Secret
	if c.StoreID != nil {
		if sec, err = m.elsewhere(ctx, q, c); err != nil {
			return nil, Auth{}, err
		}
	} else {
		sealed, err := m.store.CredentialSecret(ctx, q, id)
		if err != nil {
			return nil, Auth{}, &Error{Class: Internal, Detail: "reading a credential's secret", Err: err}
		}
		if sec, err = m.vault.OpenSecret(id, sealed); err != nil {
			// Sealed with another key (a database moved without its key file): nothing collection
			// can fix, and not the device's fault.
			return nil, Auth{}, &Error{Class: Internal, Detail: "credential " + c.Name + " cannot be opened", Err: err}
		}
	}
	a, err := authOf(c, sec)
	return c, a, err
}

// authOf is what signs in with a credential, out of it and its secret.
func authOf(c *model.Credential, sec vault.Secret) (Auth, error) {
	// A user of SNMP version 3 may be one that signs nothing.
	if sec.Secret == "" && (c.Kind != "snmp_v3" || c.AuthProtocol != "") {
		return Auth{}, Errorf(NotConfigured, "credential %s has no secret", c.Name)
	}
	if c.Kind == "snmp_v3" && c.PrivProtocol != "" && sec.Passphrase == "" {
		return Auth{}, Errorf(NotConfigured, "credential %s has no privacy password", c.Name)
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
	return a, nil
}

// Gateways gives the gateways that access paths begin at, and says which are there; the hub of the gateway package is
// one.
type Gateways interface {
	// Gateway is one as the start of a way. It is given also when it is not connected, and says so when it is dialed.
	Gateway(id int64, name string) *Gateway
	// Linked is whether one is connected, and of one that is, since when and how long it was away before.
	Linked(id int64) (linked bool, back time.Time, away time.Duration)
	// Since is since when connections go through the program that they go through now: another one with the same token, or
	// the same one started again, may go to other networks.
	Since(id int64) time.Time
	// Filling is whether one still has readings of a side of a device to hand over, which it made while it was cut off.
	Filling(id int64, of Side) bool
	// Did tells one that a side of a device was read now, which it goes on from when it is cut off.
	Did(id int64, side Side)
}

// SetGateways has the ways that begin at a gateway begin there. Call it before Start.
func (m *Manager) SetGateways(g Gateways) { m.gateways = g }

// accessPath reads an access path as it is on record, and the gateway it begins at.
func (m *Manager) accessPath(ctx context.Context, q store.Querier, id int64) (*model.AccessPath, *Gateway, error) {
	p, err := m.store.GetAccessPath(ctx, q, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, Errorf(NotConfigured, "access path %d does not exist", id)
	}
	if err != nil {
		return nil, nil, &Error{Class: Internal, Detail: "reading an access path", Err: err}
	}
	if p.GatewayID == nil {
		return p, nil, nil
	}
	if m.gateways == nil {
		return nil, &Gateway{ID: *p.GatewayID, Name: p.GatewayName}, Errorf(GatewayOffline, "the way begins at the gateway %s, and this server has no connection to it", p.GatewayName)
	}
	return p, m.gateways.Gateway(*p.GatewayID, p.GatewayName), nil
}

// path reads an access path with the credentials of its hosts, in their order.
func (m *Manager) path(ctx context.Context, q store.Querier, id int64) (Path, []int64, error) {
	p, gateway, err := m.accessPath(ctx, q, id)
	if err != nil {
		// Which one it is is told with the failure.
		return Path{Gateway: gateway}, nil, err
	}
	if len(p.Hops) == 0 && gateway == nil {
		return Path{}, nil, Errorf(NotConfigured, "access path %s has no hosts", p.Name)
	}
	hops := []Hop{}
	creds := []int64{}
	for i, h := range p.Hops {
		_, a, err := m.open(ctx, q, h.CredentialID, "ssh_password", "ssh_key")
		if err != nil {
			// Say which host of the path lacks what.
			var e *Error
			if errors.As(err, &e) {
				e.Detail = "access path " + p.Name + ", host " + h.Host + ": " + e.Detail
			}
			return Path{Gateway: gateway}, nil, &HopError{Hop: i, Address: h.Host, Err: err}
		}
		port := int(h.Port)
		if port == 0 {
			port = 22
		}
		hops = append(hops, Hop{Address: h.Host, Port: port, Auth: a})
		creds = append(creds, h.CredentialID)
	}
	return Path{Gateway: gateway, Hops: hops}, creds, nil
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
		p, creds, err := m.path(ctx, q, *d.AccessPathID)
		if err != nil {
			return nil, err
		}
		t.target.Gateway, t.target.Hops, t.hopCredentials = p.Gateway, p.Hops, creds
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
	t, err := m.snmpTarget(ctx, q, d)
	if err != nil {
		return t, 0, err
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
	t.as(c, a)
	if t.Definitions, t.Picked, err = m.store.SNMPDefinitionsFor(ctx, q, d.ID); err != nil {
		return t, 0, &Error{Class: Internal, Detail: "reading the definitions of devices", Err: err}
	}
	return t, rc.CredentialID, nil
}

// snmpTarget is where a device is asked over SNMP, before a credential.
func (m *Manager) snmpTarget(ctx context.Context, q store.Querier, d *model.Device) (SNMPTarget, error) {
	t := SNMPTarget{DeviceID: d.ID, Name: d.Name, Kind: d.Kind}
	address := snmpAddress(d)
	if !d.SNMPEnabled || address == "" {
		return t, Errorf(NotConfigured, "SNMP is not turned on for %s, or it has no address", d.Name).lacks(model.SwitchNoSNMP)
	}
	if d.AccessPathID != nil {
		p, gateway, err := m.accessPath(ctx, q, *d.AccessPathID)
		if err != nil {
			return t, err
		}
		// An address of its own is one that is reached without the jump hosts, from where the way begins: from the
		// gateway, or straight from this server. The host's is behind them, and they pass on no UDP.
		if own := d.SNMPAddress; len(p.Hops) > 0 && (own == nil || strings.TrimSpace(*own) == "") {
			return t, Errorf(NoUDP, "%s is reached through jump hosts, and SSH does not pass on UDP, which SNMP needs", d.Name)
		}
		t.Gateway = gateway
	}
	var ok bool
	if t.Address, t.Port, ok = store.SNMPEndpoint(address); !ok {
		return t, Errorf(NotConfigured, "the SNMP address of %s is not an address", d.Name).lacks(model.SwitchNoSNMP)
	}
	return t, nil
}

// as has a target asked with a credential.
func (t *SNMPTarget) as(c *model.Credential, a Auth) {
	if c.Kind == "snmp_v2c" {
		t.Community = a.Password
		return
	}
	t.User = &SNMPUser{Name: a.Username, AuthProtocol: c.AuthProtocol, AuthPassword: a.Password, PrivProtocol: c.PrivProtocol, PrivPassword: string(a.Passphrase)}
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
		p, creds, err := m.path(ctx, q, *d.BMCAccessPathID)
		if err != nil {
			return nil, err
		}
		if len(p.Hops) == 0 {
			t.target.Dial, t.target.Gateway = p.Gateway.Dial, p.Gateway
		} else {
			tun, ok := m.ssh.(Tunneler)
			if !ok {
				return nil, Errorf(NotConfigured, "%s's BMC is behind jump hosts, and this server has no SSH side to go through them", d.Name)
			}
			t.target.Dial = tun.Dialer(p, m.keys)
		}
		// The BMC's certificate is pinned for the BMC as reached this way.
		t.target.Pins = m.pins.Via(Chain(p))
		t.hopCredentials, t.path = creds, p
	}
	return t, nil
}
