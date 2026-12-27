package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// The secret stores, which the Access page shows: the Vaults and OpenBaos that credentials may have their
// secrets in. And what is done with one credential: what uses it, a try on one device, another secret.

const storesUsage = `Usage:
  dcimsum stores list [--json]          the secret stores, and how their last reading went
  dcimsum stores add NAME --address URL --secret-file FILE [--ca-file FILE] [--namespace NAME]
                                        a HashiCorp Vault or an OpenBao, signed in to with the token
                                        in the file
  dcimsum stores add NAME --address URL --role-id ID --secret-file FILE [--mount approle]
                                        the same with an AppRole, whose secret id is in the file
  dcimsum stores set NAME [--name NEW] and the flags of add
  dcimsum stores read NAME              read what credentials have in one now and say how it went
  dcimsum stores remove NAME [--yes]    delete one that no credential is in
add and set take --dry-run, which signs in with these settings and stores nothing.
`

// secretStore is the part of a store the command line shows and sends back changed.
type secretStore struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
	storeIn
	UsedBy     int64  `json:"used_by"`
	AnsweredAt string `json:"answered_at"`
	Error      string `json:"error"`
	Detail     string `json:"detail"`
}

// storeIn is a store as it is sent.
type storeIn struct {
	Name        string  `json:"name"`
	URL         string  `json:"url"`
	CA          string  `json:"ca,omitempty"`
	Namespace   string  `json:"namespace,omitempty"`
	Auth        string  `json:"auth"`
	AuthMount   string  `json:"auth_mount,omitempty"`
	RoleID      string  `json:"role_id,omitempty"`
	Description string  `json:"description,omitempty"`
	Secret      *string `json:"secret,omitempty"`
}

// storesCmd lists the stores, and adds, changes, reads and removes them.
func storesCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("stores", storesUsage, args, stdout)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("dcimsum stores "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list":
		return storesList(newLook("stores list", stdout, stderr), rest)
	case "add", "set":
		return storesPut(fs, what == "add", rest, stdin, stdout)
	case "read":
		c, one, err := storeOf(fs, rest)
		if err != nil {
			return err
		}
		return c.readStore(one, stdout)
	case "remove":
		yes := fs.Bool("yes", false, "do not ask")
		c, one, err := storeOf(fs, rest)
		if err != nil {
			return err
		}
		if !*yes {
			fmt.Fprintf(stderr, "Delete the secret store %s? [y/N] ", visible(one.Name))
			line, err := bufio.NewReader(stdin).ReadString('\n')
			if line = strings.TrimSpace(line); err != nil && line == "" {
				fmt.Fprintln(stderr)
				return errors.New("nobody answered, so nothing was done (--yes goes on without asking)")
			}
			if !strings.EqualFold(line, "y") && !strings.EqualFold(line, "yes") {
				return errors.New("nothing was done")
			}
		}
		if _, err := c.ask(http.MethodDelete, "/secret-stores/"+strconv.FormatInt(one.ID, 10), one.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted %s.\n", visible(one.Name))
		return nil
	}
	return fmt.Errorf("stores has no %q\n\n%s", what, strings.TrimRight(storesUsage, "\n"))
}

func (c *apiClient) storeNamed(name string) (*secretStore, error) {
	list, _, err := listOf[secretStore](c, "/secret-stores")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Name, strings.TrimSpace(name)) {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("there is no secret store %q (dcimsum stores list shows them)", name)
}

// storeOf is the server and the one store that a command names.
func storeOf(fs *flag.FlagSet, args []string) (*apiClient, *secretStore, error) {
	names, err := parseFlags(fs, args)
	if err != nil {
		return nil, nil, err
	}
	if len(names) != 1 {
		return nil, nil, fmt.Errorf("%s takes the name of one secret store (dcimsum stores list shows them)", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	c, err := loadClient()
	if err != nil {
		return nil, nil, err
	}
	one, err := c.storeNamed(names[0])
	return c, one, err
}

func storesList(l *look, args []string) error {
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[secretStore](c, "/secret-stores")
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, x := range list {
		rows = append(rows, []string{x.Name, x.URL, x.Auth, strconv.FormatInt(x.UsedBy, 10), when(x.AnsweredAt), why(nil, x.Error, x.Detail)})
	}
	if err := l.table([]string{"STORE", "ADDRESS", "SIGN-IN", "SECRETS", "ANSWERED", "WRONG"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "secret store", "secret stores")
	return nil
}

// storesPut adds a store or changes one. Only the flags that are given change anything.
func storesPut(fs *flag.FlagSet, adding bool, args []string, stdin io.Reader, stdout io.Writer) error {
	name := new(string)
	if !adding {
		name = fs.String("name", "", "another name for it")
	}
	address := fs.String("address", "", "the address of the Vault or the OpenBao, as https://vault.example.com:8200")
	ca := fs.String("ca-file", "", "a file with the certificate of the authority that signed the address's; - is standard input, and an empty name takes it away")
	secret := fs.String("secret-file", "", "a file with the token, or with the secret id of --role-id; - is standard input")
	namespace := fs.String("namespace", "", "the namespace that everything is in")
	role := fs.String("role-id", "", "sign in with the AppRole of this id; an empty one goes back to a token")
	mount := fs.String("mount", "", "where the AppRole method is mounted, when that is not approle")
	text := fs.String("description", "", "a line about it")
	dry := fs.Bool("dry-run", false, "only sign in with these settings, and store nothing")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fmt.Errorf("%s takes one name", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	if *ca == "-" && *secret == "-" {
		return errors.New("standard input holds one of the two: give the other as a file")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	in, was := storeIn{Name: names[0], Auth: "token"}, &secretStore{}
	path := "/secret-stores"
	if !adding {
		if was, err = c.storeNamed(names[0]); err != nil {
			return err
		}
		path, in = path+"/"+strconv.FormatInt(was.ID, 10), was.storeIn
	}
	var wrong error
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "name":
			in.Name = *name
		case "address":
			in.URL = *address
		case "namespace":
			in.Namespace = *namespace
		case "role-id":
			if in.RoleID, in.Auth = *role, "approle"; *role == "" {
				in.Auth, in.AuthMount = "token", ""
			}
		case "mount":
			in.AuthMount = *mount
		case "description":
			in.Description = *text
		case "ca-file":
			in.CA, err = fileText(*ca, stdin)
			wrong = errors.Join(wrong, err)
		case "secret-file":
			s, err := fileText(*secret, stdin)
			in.Secret, wrong = &s, errors.Join(wrong, err)
		}
	})
	if wrong != nil {
		return wrong
	}
	if *dry {
		var got struct {
			OK            bool
			Error, Detail string
		}
		body := struct {
			storeIn
			ID int64 `json:"id,omitempty"`
		}{in, was.ID}
		if _, err := c.do(http.MethodPost, "/secret-stores/test", body, &got); err != nil {
			return err
		}
		if !got.OK {
			return errors.New(why(nil, got.Error, got.Detail))
		}
		fmt.Fprintln(stdout, "Signed in. Nothing was stored.")
		return nil
	}
	method, did := http.MethodPost, "Added"
	if !adding {
		method, did = http.MethodPut, "Changed"
	}
	var got secretStore
	if _, err := c.ask(method, path, was.Version, in, &got); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s %s.\n", did, visible(got.Name))
	// Whether it can be read is what one wants to know next. A server that reads none has said nothing
	// wrong of the change.
	err = c.readStore(&got, stdout)
	var refused *apiError
	if errors.As(err, &refused) && refused.Status == http.StatusConflict {
		return nil
	}
	return err
}

// readStore has a store read now, and says how it went.
func (c *apiClient) readStore(one *secretStore, stdout io.Writer) error {
	var got secretStore
	if _, err := c.do(http.MethodPost, "/secret-stores/"+strconv.FormatInt(one.ID, 10)+"/read", nil, &got); err != nil {
		return err
	}
	if got.Error != "" {
		return fmt.Errorf("%s does not give what it is asked for: %s", visible(got.Name), why(nil, got.Error, got.Detail))
	}
	fmt.Fprintf(stdout, "%s gave the secrets of %s.\n", visible(got.Name), count(got.UsedBy, "credential"))
	return nil
}

// credential is a stored one, with all that a change of it sends back.
type credential struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
	credentialIn
	HasSecret bool   `json:"has_secret"`
	UsedBy    int64  `json:"used_by"`
	LastUsed  string `json:"last_used_at"`
	SecretAt  string `json:"secret_at"`
	StoreName string `json:"store_name"`
	Old       bool   `json:"old"`
}

type credentialIn struct {
	Name            string `json:"name"`
	Kind            string `json:"kind"`
	Username        string `json:"username,omitempty"`
	Sudo            string `json:"sudo,omitempty"`
	AuthProtocol    string `json:"auth_protocol,omitempty"`
	PrivProtocol    string `json:"priv_protocol,omitempty"`
	Description     string `json:"description,omitempty"`
	StoreID         *int64 `json:"store_id,omitempty"`
	Path            string `json:"store_path,omitempty"`
	Field           string `json:"store_field,omitempty"`
	PassphraseField string `json:"store_passphrase_field,omitempty"`
	Secret          string `json:"secret,omitempty"`
	Passphrase      string `json:"passphrase,omitempty"`
}

func (c *apiClient) credentialNamed(name string) (*credential, error) {
	list, _, err := listOf[credential](c, "/credentials")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Name, strings.TrimSpace(name)) {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("there is no credential %q (dcimsum credentials lists them)", name)
}

// purposeOf is what a credential is for, by its kind.
func purposeOf(kind string) string {
	purpose, _, _ := strings.Cut(kind, "_")
	return purpose
}

// credentialUse gives devices a credential of their own, or has them follow the rules again.
func credentialUse(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	devices := fs.String("device", "", "the devices, with commas between")
	rules := fs.Bool("rules", false, "in place of a credential: have them follow the rules again")
	purpose := fs.String("for", "", "ssh, bmc, snmp or snmp_write; what the credential is for when left out")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	switch {
	case *rules && len(names) > 0:
		return errors.New("credentials use takes the name of a credential, or --rules, and not both")
	case !*rules && len(names) != 1:
		return errors.New("credentials use takes the name of one credential, or --rules for those that the rules give")
	case *rules && *purpose == "":
		return errors.New("--rules goes with --for: ssh, bmc, snmp or snmp_write")
	case strings.TrimSpace(*devices) == "":
		return errors.New("name the devices: --device NAME, with commas between several")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	body := struct {
		Devices    []int64 `json:"device_ids"`
		Purpose    string  `json:"purpose"`
		Credential int64   `json:"credential_id"`
	}{Purpose: *purpose}
	said := func(n, purpose string) string {
		return "The rules give a credential for " + purpose + " again to " + n + "."
	}
	if !*rules {
		one, err := c.credentialNamed(names[0])
		if err != nil {
			return err
		}
		body.Credential = one.ID
		said = func(n, purpose string) string {
			return visible(one.Name) + " is used for " + purpose + " on " + n + " that had another."
		}
		if body.Purpose == "" {
			body.Purpose = purposeOf(one.Kind)
		}
		if purposeOf(body.Purpose) != purposeOf(one.Kind) {
			return fmt.Errorf("%s is a credential for %s, and not for %s", visible(one.Name), purposeOf(one.Kind), body.Purpose)
		}
	}
	for _, name := range strings.Split(*devices, ",") {
		id, err := findDevice(c, name)
		if err != nil {
			return err
		}
		body.Devices = append(body.Devices, id)
	}
	var got struct {
		Changed int64 `json:"changed"`
	}
	if _, err := c.do(http.MethodPost, "/devices/credentials", body, &got); err != nil {
		return err
	}
	fmt.Fprintln(stdout, said(count(got.Changed, "device"), body.Purpose))
	return nil
}

// credentialUses says what a credential is used for.
func credentialUses(l *look, args []string) error {
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("credentials uses takes the name of one credential")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	one, err := c.credentialNamed(names[0])
	if err != nil {
		return err
	}
	type named struct{ Name string }
	var got struct {
		Devices []struct {
			Name     string   `json:"name"`
			Purposes []string `json:"purposes"`
			Via      string   `json:"via"`
		} `json:"devices"`
		Total int64   `json:"total"`
		Rules []named `json:"rules"`
		Paths []named `json:"paths"`
	}
	if _, err := c.do(http.MethodGet, "/credentials/"+strconv.FormatInt(one.ID, 10)+"/uses?limit=1000", nil, &got); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(got)
	}
	var rows [][]string
	for _, d := range got.Devices {
		rows = append(rows, []string{"device", d.Name, strings.Join(d.Purposes, ", "), d.Via})
	}
	for _, r := range got.Rules {
		rows = append(rows, []string{"rule", r.Name, "", ""})
	}
	for _, p := range got.Paths {
		rows = append(rows, []string{"access path", p.Name, "", ""})
	}
	if err := l.table([]string{"WHAT", "NAME", "FOR", "BY"}, rows); err != nil {
		return err
	}
	if left := got.Total - int64(len(got.Devices)); left > 0 {
		fmt.Fprintf(l.stderr, "%s more use it.\n", count(left, "device"))
	}
	l.counted(int(got.Total), "device", "devices")
	return nil
}

// credentialSecret tries a credential on a device, and with replace stores another secret for it after that.
func credentialSecret(fs *flag.FlagSet, replace bool, args []string, stdin io.Reader, stdout io.Writer) error {
	on := fs.String("device", "", "the device to sign in to")
	secret := fs.String("secret-file", "", "a file with the new password, key or community; - is standard input")
	phrase := fs.String("passphrase-file", "", "a file with what opens the key, or with the privacy password of SNMP version 3")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fmt.Errorf("%s takes the name of one credential", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	if !replace && *on == "" {
		return errors.New("say on which device to try it: --device NAME")
	}
	if replace && *secret == "" {
		return errors.New("say which file has the new secret: --secret-file FILE")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	one, err := c.credentialNamed(names[0])
	if err != nil {
		return err
	}
	in := one.credentialIn
	if *secret != "" {
		if one.StoreID != nil {
			return fmt.Errorf("the secret of %s is in %s: change it there", visible(one.Name), visible(one.StoreName))
		}
		if in.Secret, err = fileText(*secret, stdin); err != nil {
			return err
		}
		if in.Kind == "ssh_key" {
			// The end of the last line is part of a key's file.
			in.Secret += "\n"
		}
	}
	if *phrase != "" {
		if in.Passphrase, err = fileText(*phrase, stdin); err != nil {
			return err
		}
	}
	if *on != "" {
		device, err := findDevice(c, *on)
		if err != nil {
			return err
		}
		var got struct {
			OK     bool   `json:"ok"`
			Error  string `json:"error"`
			Detail string `json:"detail"`
			Sudo   string `json:"sudo"`
		}
		body := struct {
			credentialIn
			ID       int64 `json:"id"`
			DeviceID int64 `json:"device_id"`
		}{in, one.ID, device}
		if _, err := c.do(http.MethodPost, "/credentials/test", body, &got); err != nil {
			return err
		}
		if !got.OK {
			end := ""
			if replace {
				end = " Nothing was stored."
			}
			return fmt.Errorf("%s did not take it: %s.%s", *on, strings.TrimSuffix(why(nil, got.Error, got.Detail), "."), end)
		}
		fmt.Fprintf(stdout, "Signed in to %s.\n", visible(*on))
		if got.Sudo == "refused" {
			fmt.Fprintln(stdout, "sudo was refused.")
		}
	}
	if !replace {
		return nil
	}
	if _, err := c.ask(http.MethodPut, "/credentials/"+strconv.FormatInt(one.ID, 10), one.Version, in, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s has the new secret.\n", visible(one.Name))
	return nil
}
