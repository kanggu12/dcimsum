package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The identity providers, which the page Users shows. They are looked at from here; who can sign in is
// changed on a signed-in page alone, as the API has it.

const providersUsage = `Usage:
  dcimsum providers list [--json]       the identity providers: whether people can sign in with
                                        them, how many have, and when a SAML one's certificate ends
  dcimsum providers show NAME [--json]  how one is set up
  dcimsum providers metadata [--out FILE]
                                        dcimsum's own SAML metadata, to register it at a provider
They are added and changed on the page Users of the web interface.
`

var providerKinds = map[string]string{"oidc": "OpenID Connect", "saml": "SAML 2.0", "ldap": "LDAP"}

// providersCmd shows the providers.
func providersCmd(args []string, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("providers", providersUsage, args, stdout)
	if err != nil {
		return err
	}
	switch what {
	case "list":
		return providersList(newLook("providers list", stdout, stderr), rest)
	case "show":
		return providersShow(newLook("providers show", stdout, stderr), rest)
	case "metadata":
		fs := flag.NewFlagSet("dcimsum providers metadata", flag.ContinueOnError)
		fs.SetOutput(stderr)
		return providersMetadata(fs, rest, stdout)
	}
	return fmt.Errorf("providers has no %q\n\n%s", what, strings.TrimRight(providersUsage, "\n"))
}

// lastCertificate is the certificate of a SAML provider that is good the longest.
func lastCertificate(p *model.IdentityProvider) *model.SAMLCertificate {
	var last *model.SAMLCertificate
	if p.SAML == nil {
		return nil
	}
	for i := range p.SAML.Certificates {
		if c := &p.SAML.Certificates[i]; last == nil || c.NotAfter > last.NotAfter {
			last = c
		}
	}
	return last
}

// ends is when a certificate ends, or that it has.
func ends(c *model.SAMLCertificate) string {
	day := c.NotAfter.Time().Format(time.DateOnly)
	if c.NotAfter <= model.Now() {
		return "ended " + day
	}
	return "until " + day
}

// providerAt is where a provider is: the servers of a directory, and the issuer of the others.
func providerAt(p *model.IdentityProvider) string {
	if p.Kind == "ldap" {
		return strings.Join(p.Servers, ", ")
	}
	return p.Issuer
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func providersList(l *look, args []string) error {
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[model.IdentityProvider](c, "/identity-providers")
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for i := range list {
		p := &list[i]
		end := ""
		if c := lastCertificate(p); c != nil {
			end = ends(c)
		}
		rows = append(rows, []string{p.Name, providerKinds[p.Kind], onOff(p.Enabled), strconv.FormatInt(p.Users, 10), providerAt(p), end})
	}
	if err := l.table([]string{"PROVIDER", "TYPE", "SIGN-IN", "USERS", "ADDRESS", "CERTIFICATE"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "identity provider", "identity providers")
	return nil
}

func providersShow(l *look, args []string) error {
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fmt.Errorf("providers show takes the name of one identity provider (dcimsum providers list shows them)")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[model.IdentityProvider](c, "/identity-providers")
	if err != nil {
		return err
	}
	for i := range list {
		p := &list[i]
		if !strings.EqualFold(p.Name, strings.TrimSpace(names[0])) {
			continue
		}
		if *l.asJSON {
			return l.json(raw[i])
		}
		return l.table([]string{p.Name, providerKinds[p.Kind]}, aboutProvider(p))
	}
	return fmt.Errorf("there is no identity provider %q (dcimsum providers list shows them)", names[0])
}

// aboutProvider is what is set of a provider, without what is empty.
func aboutProvider(p *model.IdentityProvider) [][]string {
	var rows [][]string
	say := func(what, value string) {
		if value != "" {
			rows = append(rows, []string{what, value})
		}
	}
	say("sign-in", onOff(p.Enabled))
	say("users", strconv.FormatInt(p.Users, 10))
	if p.Kind == "saml" {
		say("entity ID", p.Issuer)
		say("sign-in address", p.SignInURL)
		say("metadata", p.MetadataURL)
		if p.MetadataAt != nil {
			say("last read", p.MetadataAt.Time().Local().Format("2006-01-02 15:04"))
		}
		say("reading failed", p.MetadataError)
		for i := range p.SAML.Certificates {
			c := &p.SAML.Certificates[i]
			say("certificate", c.Subject+", "+ends(c))
			say("  SHA-256", c.SHA256)
		}
		// What is looked for first where nothing is set.
		or := func(set, usual string) string {
			if set != "" {
				return set
			}
			return usual
		}
		say("user name", or(p.UsernameClaim, p.SAML.Names.Username))
		say("display name", or(p.NameClaim, p.SAML.Names.Name))
		say("email", or(p.EmailClaim, p.SAML.Names.Email))
		say("groups", or(p.GroupsClaim, p.SAML.Names.Groups))
		if p.AllowUnsolicited {
			say("begun there", "yes")
		}
	} else {
		say("address", providerAt(p))
		say("client ID", p.ClientID)
		say("base DN", p.BaseDN)
	}
	say("admins", strings.Join(p.AdminGroups, ", "))
	say("operators", strings.Join(p.OperatorGroups, ", "))
	say("viewers", strings.Join(p.ViewerGroups, ", "))
	if p.DefaultRole == "none" {
		say("everyone else", "cannot sign in")
	} else {
		say("everyone else", p.DefaultRole)
	}
	return rows
}

// providersMetadata writes dcimsum's metadata, which anyone can read.
func providersMetadata(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	out := fs.String("out", "", "the file to write it to; without it, it goes to standard output")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var b bytes.Buffer
	if _, err := c.do(http.MethodGet, "/auth/saml/metadata", nil, &b); err != nil {
		return err
	}
	if *out == "" {
		_, err = io.WriteString(stdout, visibleText(b.String()))
		return err
	}
	if err := os.WriteFile(*out, b.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Wrote %s.\n", *out)
	return nil
}
