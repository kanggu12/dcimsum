// Package ssotest has an LDAP directory and an OpenID Connect provider for tests, each as much of
// one as signing in needs.
package ssotest

import (
	"net"
	"strings"
	"sync"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"
)

// Entry is an entry of the directory, with its password when it can sign in.
type Entry struct {
	DN       string
	Password string
	Attrs    map[string][]string
}

// Directory is an LDAP directory that answers simple filters: one attribute and its value, also
// several of them in an or.
type Directory struct {
	Address string
	Entries []Entry
	mu      sync.Mutex
	// Filters are the filters it was asked with.
	filters []string
}

// Filters are the filters it was asked with so far.
func (d *Directory) Filters() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string{}, d.filters...)
}

// TB is what the two ask of a test, so that a program for the tests of the pages can have them too.
type TB interface {
	Helper()
	Cleanup(func())
	Fatal(args ...any)
}

// NewDirectory starts a directory on this host, ended with the test.
func NewDirectory(t TB, entries ...Entry) *Directory {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	d := &Directory{Address: l.Addr().String(), Entries: entries}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go d.serve(c)
		}
	}()
	return d
}

func (d *Directory) serve(c net.Conn) {
	defer c.Close()
	as := ""
	for {
		p, err := ber.ReadPacket(c)
		if err != nil || len(p.Children) < 2 {
			return
		}
		id, req := p.Children[0].Value.(int64), p.Children[1]
		switch req.Tag {
		case ldap.ApplicationBindRequest:
			dn, pw := req.Children[1].Value.(string), req.Children[2].Data.String()
			code := ldap.LDAPResultInvalidCredentials
			if pw == "" {
				// As real ones do: no password is a sign-in as nobody.
				code, as = ldap.LDAPResultSuccess, ""
			}
			for _, e := range d.Entries {
				if pw != "" && e.Password == pw && strings.EqualFold(e.DN, dn) {
					code, as = ldap.LDAPResultSuccess, dn
				}
			}
			c.Write(answer(id, result(ldap.ApplicationBindResponse, code)))
		case ldap.ApplicationSearchRequest:
			base, filter := req.Children[0].Value.(string), req.Children[6]
			text, _ := ldap.DecompileFilter(filter)
			d.mu.Lock()
			d.filters = append(d.filters, text)
			d.mu.Unlock()
			if as == "" {
				c.Write(answer(id, result(ldap.ApplicationSearchResultDone, ldap.LDAPResultInsufficientAccessRights)))
				continue
			}
			for _, e := range d.Entries {
				if strings.HasSuffix(strings.ToLower(e.DN), strings.ToLower(base)) && matches(text, e) {
					c.Write(answer(id, found(e)))
				}
			}
			c.Write(answer(id, result(ldap.ApplicationSearchResultDone, ldap.LDAPResultSuccess)))
		default:
			return
		}
	}
}

// matches is whether one of the filter's parts is an attribute of the entry with its value.
func matches(filter string, e Entry) bool {
	if filter == "(objectClass=*)" || filter == "(objectclass=*)" {
		return true
	}
	for part := range strings.FieldsFuncSeq(filter, func(r rune) bool { return r == '(' || r == ')' || r == '|' }) {
		name, value, _ := strings.Cut(part, "=")
		for _, v := range e.Attrs[name] {
			if strings.EqualFold(v, value) {
				return true
			}
		}
	}
	return false
}

func answer(id int64, body *ber.Packet) []byte {
	p := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
	p.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, id, ""))
	p.AppendChild(body)
	return p.Bytes()
}

func result(tag ber.Tag, code int) *ber.Packet {
	p := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tag, nil, "")
	p.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, int64(code), ""))
	for range 2 {
		p.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", ""))
	}
	return p
}

func found(e Entry) *ber.Packet {
	p := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldap.ApplicationSearchResultEntry, nil, "")
	p.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, e.DN, ""))
	list := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
	for name, values := range e.Attrs {
		a := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
		a.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, name, ""))
		set := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "")
		for _, v := range values {
			set.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, v, ""))
		}
		a.AppendChild(set)
		list.AppendChild(a)
	}
	p.AppendChild(list)
	return p
}
