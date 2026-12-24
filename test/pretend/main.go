// Command pretend runs made-up machines for the tests of the pages: SSH servers and BMCs that
// answer on the addresses they are given, as internal/pretend makes them, and places to sign in
// with, as internal/sso/ssotest makes them. It reads a JSON list of them from its input, says
// "ready" once all of them listen, with the addresses of the places after it, and ends when its
// input does, so that none outlives the test that started it. It is meant for a throwaway
// container.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/kanggu12/dcimsum/internal/pretend"
	"github.com/kanggu12/dcimsum/internal/sso/ssotest"
)

// machine is one of them. SSH and Redfish are an address with its port, IPMI too; what is left
// empty does not answer.
type machine struct {
	SSH     string `json:"ssh"`
	Redfish string `json:"redfish"`
	IPMI    string `json:"ipmi"`
	// The operating system's account and the BMC's.
	User        string `json:"user"`
	Password    string `json:"password"`
	BMCUser     string `json:"bmc_user"`
	BMCPassword string `json:"bmc_password"`

	Hostname     string `json:"hostname"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Serial       string `json:"serial"`
	UUID         string `json:"uuid"`
	MAC          string `json:"mac"`

	// Directory are the entries of an LDAP directory, and Person are the claims of who signs in
	// with an OpenID Connect provider, whose client is "dcimsum" with the secret "client-secret".
	// SAML is who signs in with a SAML provider; its metadata is at the address said, and it is called
	// localhost there, which for a browser is another site than 127.0.0.1.
	Directory []ssotest.Entry    `json:"directory"`
	Person    map[string]any     `json:"person"`
	SAML      *ssotest.Assertion `json:"saml"`
}

// place is what a made-up place to sign in with asks of its test, for this program.
type place struct{}

func (place) Helper()        {}
func (place) Cleanup(func()) {}
func (place) Fatal(args ...any) {
	fmt.Fprintln(os.Stderr, append([]any{"pretend:"}, args...)...)
	os.Exit(1)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pretend:", err)
		os.Exit(1)
	}
}

func run() error {
	in := json.NewDecoder(os.Stdin)
	var list []machine
	if err := in.Decode(&list); err != nil {
		return fmt.Errorf("the list of machines: %w", err)
	}
	var places []string
	for _, m := range list {
		if m.Directory != nil {
			places = append(places, ssotest.NewDirectory(place{}, m.Directory...).Address)
			continue
		}
		if m.Person != nil {
			p := ssotest.NewProvider(place{})
			p.Person(m.Person, nil)
			places = append(places, p.URL)
			continue
		}
		if m.SAML != nil {
			p := ssotest.NewSAMLProvider(place{})
			p.URL = strings.Replace(p.URL, "127.0.0.1", "localhost", 1)
			p.Person(*m.SAML)
			places = append(places, p.EntityID())
			continue
		}
		who := pretend.Machine{
			Hostname: m.Hostname, Manufacturer: m.Manufacturer, Model: m.Model, Serial: m.Serial, UUID: m.UUID, MAC: m.MAC,
			User: m.User, Password: m.Password,
		}
		if m.SSH != "" {
			if _, err := pretend.SSH(m.SSH, who); err != nil {
				return err
			}
		}
		// The BMC says the same of the machine, and has an account of its own.
		who.User, who.Password = m.BMCUser, m.BMCPassword
		if m.Redfish != "" {
			if _, err := pretend.Redfish(m.Redfish, who); err != nil {
				return err
			}
		}
		if m.IPMI != "" {
			if _, err := pretend.IPMI(m.IPMI); err != nil {
				return err
			}
		}
	}
	fmt.Println(strings.Join(append([]string{"ready"}, places...), " "))
	_, err := io.Copy(io.Discard, io.MultiReader(in.Buffered(), os.Stdin))
	return err
}
