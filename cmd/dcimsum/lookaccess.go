package main

// The commands of the Access page: the credentials with where they are paused, and the rules with
// the devices each matches.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// when writes a time the API sent in this machine's zone, to the minute; nothing for none.
func when(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

// pausedOn is a credential the schedule stopped using on a device.
type pausedOn struct {
	CredentialID int64  `json:"credential_id"`
	Name         string `json:"name"`
	DeviceID     int64  `json:"device_id"`
	DeviceName   string `json:"device_name"`
	Failures     int64  `json:"failures"`
	LastAt       string `json:"last_at"`
}

// credentialsCmd lists the credentials, or where they are paused, or releases one.
func credentialsCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 {
		what := args[0]
		switch what {
		case "uses":
			return credentialUses(newLook("credentials uses", stdout, stderr), args[1:])
		case "use":
			fs := flag.NewFlagSet("dcimsum credentials use", flag.ContinueOnError)
			fs.SetOutput(stderr)
			return credentialUse(fs, args[1:], stdout)
		case "try", "replace":
			fs := flag.NewFlagSet("dcimsum credentials "+what, flag.ContinueOnError)
			fs.SetOutput(stderr)
			return credentialSecret(fs, what == "replace", args[1:], stdin, stdout)
		}
	}
	l := newLook("credentials", stdout, stderr)
	onlyPaused := l.Bool("paused", false, "list where the schedule stopped using a credential after refused sign-ins")
	release := l.String("release", "", "let the schedule use this credential again wherever it is paused")
	dev := l.String("device", "", "with --release, only on this device")
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	if *dev != "" && *release == "" {
		return errors.New("--device goes with --release")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var all page
	if _, err := c.do(http.MethodGet, "/credentials", nil, &all); err != nil {
		return err
	}
	list, err := readAs[credential](all.Items)
	if err != nil {
		return err
	}
	if *release != "" {
		body := map[string]any{}
		if *dev != "" {
			id, err := findDevice(c, *dev)
			if err != nil {
				return err
			}
			body["device_ids"] = []int64{id}
		}
		for _, x := range list {
			if !strings.EqualFold(x.Name, *release) {
				continue
			}
			var done struct {
				Released int64 `json:"released"`
			}
			if _, err := c.do(http.MethodPost, "/credentials/"+strconv.FormatInt(x.ID, 10)+"/release", body, &done); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%s is used again on %s.\n", visible(x.Name), count(done.Released, "device"))
			return nil
		}
		return fmt.Errorf("there is no credential %q (dcimsum credentials lists them)", *release)
	}
	var stopped page
	if _, err := c.do(http.MethodGet, "/credentials/paused", nil, &stopped); err != nil {
		return err
	}
	paused, err := readAs[pausedOn](stopped.Items)
	if err != nil {
		return err
	}
	if *onlyPaused {
		if *l.asJSON {
			return l.json(stopped.Items)
		}
		rows := make([][]string, 0, len(paused))
		for _, p := range paused {
			rows = append(rows, []string{p.Name, p.DeviceName, strconv.FormatInt(p.Failures, 10), when(p.LastAt)})
		}
		if err := l.table([]string{"CREDENTIAL", "DEVICE", "REFUSED", "LAST"}, rows); err != nil {
			return err
		}
		l.counted(len(rows), "pause", "pauses")
		return nil
	}
	if *l.asJSON {
		return l.json(all.Items)
	}
	on := map[int64]int64{}
	for _, p := range paused {
		on[p.CredentialID]++
	}
	rows := make([][]string, 0, len(list))
	for _, x := range list {
		notes := []string{}
		if !x.HasSecret {
			notes = append(notes, "no secret")
		}
		if x.StoreID != nil {
			notes = append(notes, "in "+x.StoreName+" at "+x.Path)
		}
		if x.Old {
			notes = append(notes, "old")
		}
		if n := on[x.ID]; n > 0 {
			notes = append(notes, "paused on "+count(n, "device"))
		}
		rows = append(rows, []string{x.Name, x.Kind, x.Username, strconv.FormatInt(x.UsedBy, 10), when(x.LastUsed), when(x.SecretAt), strings.Join(notes, ", ")})
	}
	if err := l.table([]string{"NAME", "KIND", "USER", "USED BY", "LAST USED", "CHANGED", "NOTES"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "credential", "credentials")
	return nil
}

// rule is the part of a credential rule the command shows.
type rule struct {
	ID             int64  `json:"id"`
	Purpose        string `json:"purpose"`
	Match          string `json:"match"`
	Value          string `json:"value"`
	Priority       int64  `json:"priority"`
	CredentialName string `json:"credential_name"`
}

// rulesCmd lists the rules in the order they are tried, or the devices one of them matches with
// the credential each really gets.
func rulesCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("rules", stdout, stderr)
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(words) > 1 {
		return fmt.Errorf("rules takes one rule's number; %q is one more word", words[1])
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var p page
	if _, err := c.do(http.MethodGet, "/credential-rules", nil, &p); err != nil {
		return err
	}
	list, err := readAs[rule](p.Items)
	if err != nil {
		return err
	}
	if len(words) == 1 {
		for _, r := range list {
			if strconv.FormatInt(r.ID, 10) == words[0] {
				return ruleDevices(l, c, r)
			}
		}
		return fmt.Errorf("there is no rule %q (dcimsum rules lists them by number)", words[0])
	}
	if *l.asJSON {
		return l.json(p.Items)
	}
	names, err := placeNames(c, list)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(list))
	for _, r := range list {
		rows = append(rows, []string{strconv.FormatInt(r.ID, 10), r.Purpose, r.Match, names(r), strconv.FormatInt(r.Priority, 10), r.CredentialName})
	}
	if err := l.table([]string{"RULE", "FOR", "MATCH", "VALUE", "PRIORITY", "CREDENTIAL"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "rule", "rules")
	return nil
}

// placeNames gives a rule's value in words: a role or a room, which a rule keeps by its id, by name.
func placeNames(c *apiClient, rules []rule) (func(rule) string, error) {
	names := map[string]string{}
	for match, path := range map[string]string{"role": "/roles", "room": "/rooms"} {
		asked := false
		for _, r := range rules {
			asked = asked || r.Match == match
		}
		if !asked {
			continue
		}
		var list struct {
			Items []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"items"`
		}
		if _, err := c.do(http.MethodGet, path, nil, &list); err != nil {
			return nil, err
		}
		for _, x := range list.Items {
			names[match+" "+strconv.FormatInt(x.ID, 10)] = x.Name
		}
	}
	return func(r rule) string {
		if n := names[r.Match+" "+r.Value]; n != "" {
			return n
		}
		return r.Value
	}, nil
}

// ruleDevices prints the devices a stored rule matches, as the preview in its form shows them.
func ruleDevices(l *look, c *apiClient, r rule) error {
	var got struct {
		Matched int64 `json:"matched"`
		Used    int64 `json:"used"`
		Devices []struct {
			Name           string `json:"name"`
			Address        string `json:"address"`
			Via            string `json:"via"`
			CredentialName string `json:"credential_name"`
		} `json:"devices"`
	}
	q := url.Values{"limit": {"1000"}}
	body := map[string]any{"id": r.ID, "purpose": r.Purpose, "match": r.Match, "value": r.Value, "priority": r.Priority}
	if *l.asJSON {
		var all any
		if _, err := c.do(http.MethodPost, "/credential-rules/preview?"+q.Encode(), body, &all); err != nil {
			return err
		}
		return l.json(all)
	}
	if _, err := c.do(http.MethodPost, "/credential-rules/preview?"+q.Encode(), body, &got); err != nil {
		return err
	}
	rows := make([][]string, 0, len(got.Devices))
	for _, d := range got.Devices {
		cred, why := d.CredentialName, map[string]string{"this": "this rule", "device": "chosen for the device", "rule": "a rule before this one"}[d.Via]
		if d.Via == "this" {
			cred = r.CredentialName
		}
		rows = append(rows, []string{d.Name, d.Address, cred, why})
	}
	if err := l.table([]string{"DEVICE", "ADDRESS", "CREDENTIAL", "FROM"}, rows); err != nil {
		return err
	}
	fmt.Fprintf(l.stderr, "%s matched, %d get the credential from this rule\n", count(got.Matched, "device"), got.Used)
	return nil
}
