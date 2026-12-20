package sso

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
)

func init() {
	// The reader of LDAP makes room for as much as an answer says it has before any of it came.
	ber.MaxPacketLengthBytes = maxAnswer
}

// Directory signs people in with an LDAP directory.
type Directory struct {
	Fields *model.IdentityProviderFields
	// Password is that of the account that looks people up.
	Password string
	// ThisHost lets the directory be on this host itself.
	ThisHost bool
}

// SignIn looks up who username is, with their groups, and checks their password by signing in to
// the directory with it. The error is ErrWrong for a name or password that is wrong.
func (d *Directory) SignIn(ctx context.Context, username, password string) (*Identity, error) {
	// A directory takes an empty password for a sign-in as nobody and says yes.
	if username == "" || password == "" {
		return nil, ErrWrong
	}
	c, err := d.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	dn, who, err := d.find(c, username)
	if err != nil {
		return nil, err
	}
	if err := c.Bind(dn, password); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return nil, ErrWrong
		}
		return nil, fmt.Errorf("signing in to the directory as the person: %w", err)
	}
	return who, nil
}

// Look is SignIn without a password, for an admin who tries the settings out: whom username
// finds. With no username it is only whether the directory can be read.
func (d *Directory) Look(ctx context.Context, username string) (*Identity, error) {
	c, err := d.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if username != "" {
		_, who, err := d.find(c, username)
		return who, err
	}
	_, err = c.Search(ldap.NewSearchRequest(d.Fields.BaseDN, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, int(answerTime.Seconds()), false,
		"(objectClass=*)", []string{"1.1"}, nil))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", d.Fields.BaseDN, err)
	}
	return nil, nil
}

// connect signs in to the first server that answers, as the account that looks people up.
func (d *Directory) connect(ctx context.Context) (*ldap.Conn, error) {
	if len(d.Fields.Servers) == 0 {
		return nil, errors.New("no server is set")
	}
	var tried []error
	for _, server := range d.Fields.Servers {
		c, err := d.dial(ctx, server)
		if err != nil {
			tried = append(tried, fmt.Errorf("%s: %w", server, err))
			continue
		}
		// With no account it goes on as nobody, which some directories let look people up.
		if d.Fields.BindDN != "" {
			if err := c.Bind(d.Fields.BindDN, d.Password); err != nil {
				c.Close()
				// Another server of the same directory would say the same.
				return nil, fmt.Errorf("signing in as %s: %w", d.Fields.BindDN, err)
			}
		}
		return c, nil
	}
	return nil, errors.Join(tried...)
}

// Server splits a server as it is written down into its host and port, with the usual port of the
// encryption when there is none.
func Server(server, security string) (host, port string, err error) {
	port = "389"
	if security == "tls" {
		port = "636"
	}
	server = strings.TrimSpace(server)
	if host, p, err := net.SplitHostPort(server); err == nil {
		server, port = host, p
	}
	server = strings.Trim(server, "[]")
	// With colons left in it, it is an IPv6 address.
	_, notIP := netip.ParseAddr(server)
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 || server == "" || strings.ContainsAny(server, ":/ ") && notIP != nil {
		return "", "", errors.New("a server is written as host or host:port")
	}
	return server, port, nil
}

// dial connects to one server, encrypted as the settings say.
func (d *Directory) dial(ctx context.Context, server string) (*ldap.Conn, error) {
	host, port, err := Server(server, d.Fields.Security)
	if err != nil {
		return nil, err
	}
	conf, err := outbound.Trust(d.Fields.CA, host)
	if err != nil {
		return nil, err
	}
	conf = outbound.Pinned(conf, d.Fields.CA, host)
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	raw, err := outbound.Dialer(d.ThisHost).DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, err
	}
	// The whole of it, all servers' questions and answers, has an end in time and in size.
	raw.SetDeadline(time.Now().Add(2 * answerTime))
	raw = bound.Conn(raw, maxAnswer)
	if d.Fields.Security == "tls" {
		t := tls.Client(raw, conf)
		if err := t.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, err
		}
		raw = t
	}
	c := ldap.NewConn(raw, d.Fields.Security == "tls")
	c.SetTimeout(answerTime)
	c.Start()
	if d.Fields.Security == "starttls" {
		if err := c.StartTLS(conf); err != nil {
			c.Close()
			return nil, err
		}
	}
	return c, nil
}

// The attributes asked for beside the user name: what stays when someone is renamed (objectGUID of
// Active Directory, entryUUID of the others, nsUniqueId of 389 and ipaUniqueID of FreeIPA), the
// name for people, and the groups.
var attributes = []string{"objectGUID", "entryUUID", "nsUniqueId", "ipaUniqueID", "displayName", "cn", "memberOf"}

// find looks a person up by the name they typed, and their groups.
func (d *Directory) find(c *ldap.Conn, username string) (dn string, who *Identity, err error) {
	attr := d.Fields.UsernameAttr
	if attr == "" {
		attr = "uid"
	}
	filter := d.Fields.UserFilter
	if filter == "" {
		filter = "(" + attr + "={username})"
	}
	res, err := c.Search(ldap.NewSearchRequest(d.Fields.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, int(answerTime.Seconds()), false,
		fill(filter, username, ""), append([]string{attr}, attributes...), nil))
	// More than the two asked for is an error that comes with them.
	if err != nil && !(ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) && res != nil) {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
			return "", nil, fmt.Errorf("%s does not exist in the directory: %w", d.Fields.BaseDN, err)
		}
		return "", nil, fmt.Errorf("looking the person up: %w", err)
	}
	switch {
	case len(res.Entries) == 0:
		return "", nil, ErrWrong
	case len(res.Entries) > 1:
		return "", nil, fmt.Errorf("more than one person in the directory is found by this name")
	}
	e := res.Entries[0]
	// A sign-in with an empty name is one as nobody, whatever the password.
	if e.DN == "" {
		return "", nil, ErrNoName
	}
	who = &Identity{Username: e.GetEqualFoldAttributeValue(attr), Name: short(e.GetEqualFoldAttributeValue("displayName")), Groups: e.GetEqualFoldAttributeValues("memberOf")}
	if who.Name == "" {
		who.Name = short(e.GetEqualFoldAttributeValue("cn"))
	}
	if !usable(who.Username) {
		return "", nil, ErrNoName
	}
	who.Subject = "dn:" + strings.ToLower(e.DN)
	for _, a := range attributes[:4] {
		if b := e.GetEqualFoldRawAttributeValue(a); len(b) > 0 && len(b) <= 100 {
			// Active Directory's is 16 bytes and not text.
			who.Subject = strings.ToLower(a) + ":" + hex.EncodeToString(b)
			break
		}
	}
	if d.Fields.GroupBaseDN != "" {
		more, err := d.groups(c, e.DN, who.Username)
		if err != nil {
			return "", nil, err
		}
		who.Groups = append(who.Groups, more...)
	}
	slices.Sort(who.Groups)
	who.Groups = slices.Compact(who.Groups)
	if len(who.Groups) > maxGroups {
		who.Groups = who.Groups[:maxGroups]
	}
	return e.DN, who, nil
}

// groups looks up the groups that have a person as a member.
func (d *Directory) groups(c *ldap.Conn, dn, username string) ([]string, error) {
	filter := d.Fields.GroupFilter
	if filter == "" {
		filter = "(member={dn})"
	}
	res, err := c.Search(ldap.NewSearchRequest(d.Fields.GroupBaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, int(answerTime.Seconds()), false,
		fill(filter, username, dn), []string{"1.1"}, nil))
	if err != nil {
		return nil, fmt.Errorf("looking the person's groups up: %w", err)
	}
	out := make([]string, 0, len(res.Entries))
	for _, e := range res.Entries {
		out = append(out, e.DN)
	}
	return out, nil
}

// fill puts a person into a filter. What they typed is escaped, so that it is only ever a value
// in the filter and never a part of it.
func fill(filter, username, dn string) string {
	return strings.NewReplacer("{username}", ldap.EscapeFilter(username), "{dn}", ldap.EscapeFilter(dn)).Replace(filter)
}

// CheckFilter says what is wrong with a filter as it is written down; empty is fine.
func CheckFilter(filter, has string) error {
	if filter == "" {
		return nil
	}
	if has != "" && !strings.Contains(filter, has) {
		return fmt.Errorf("the filter does not have %s", has)
	}
	if _, err := ldap.CompileFilter(fill(filter, "x", "cn=x")); err != nil {
		return errors.New("this is not an LDAP filter")
	}
	return nil
}

// CheckDN says what is wrong with a name in a directory; empty is fine.
func CheckDN(dn string) error {
	if _, err := ldap.ParseDN(dn); err != nil {
		return errors.New("this is not a name in a directory, as dc=example,dc=com is")
	}
	return nil
}
