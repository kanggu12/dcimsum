package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// netboxWait is how long the command waits for the server's answer: the server gives a read of
// NetBox up to ten minutes, then takes in what it read.
const netboxWait = 15 * time.Minute

// importNetBoxCmd has the server read a NetBox once and take in what it has.
func importNetBoxCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum import-netbox", flag.ContinueOnError)
	fs.SetOutput(stderr)
	token := fs.String("token", "", "a NetBox API token of a user who can read DCIM and IPAM (NETBOX_TOKEN when not given)")
	update := fs.Bool("update", false, "also change what exists to what NetBox has")
	dry := fs.Bool("dry-run", false, "say what would happen and store nothing")
	missing := fs.Bool("create-missing", false, "make the sites, rooms, racks and roles things name that do not exist")
	insecure := fs.Bool("insecure", false, "read a NetBox whose TLS certificate cannot be verified, such as a self-signed one")
	skip := fs.Bool("skip-problems", false, "leave out what cannot be carried over and take in the rest")
	// The address may come before the flags, as the usage shows it, or after them.
	rest := args
	var address string
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		address, rest = rest[0], rest[1:]
	}
	if err := fs.Parse(rest); err != nil {
		return err
	}
	extra := fs.Args()
	if address == "" && len(extra) > 0 {
		address, extra = extra[0], extra[1:]
	}
	if address == "" || len(extra) > 0 {
		return errors.New("give the NetBox's address, once: dcimsum import-netbox https://netbox.example.net")
	}
	// From the environment, a token stays out of the shell's history and the process list.
	if *token == "" {
		*token = os.Getenv("NETBOX_TOKEN")
	}
	if *token == "" {
		return errors.New("give a NetBox API token with --token or in NETBOX_TOKEN; make one in NetBox under the user menu, API Tokens")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	c.http.Timeout = netboxWait
	mode := "create"
	if *update {
		mode = "update"
	}
	body := map[string]any{"url": address, "token": *token, "insecure_tls": *insecure, "mode": mode, "dry_run": *dry,
		"create_missing": *missing, "skip_problems": *skip}
	var out struct {
		Version string         `json:"netbox_version"`
		Read    map[string]int `json:"read"`
		LeftOut []struct {
			Key, Field, Message string
		} `json:"left_out"`
		Notes []struct {
			Key, Message string
		} `json:"notes"`
		Result importResult `json:"result"`
	}
	if _, err := c.do(http.MethodPost, "/import/netbox", body, &out); err != nil {
		return err
	}
	// What NetBox had, so that a count that looks wrong is seen before the rest is read.
	fmt.Fprintf(stderr, "NetBox %s: %d sites, %d locations, %d racks, %d devices, %d cables, %d prefixes, %d IP addresses\n", out.Version,
		out.Read["sites"], out.Read["locations"], out.Read["racks"], out.Read["devices"], out.Read["cables"], out.Read["prefixes"], out.Read["ip_addresses"])
	for _, n := range out.Notes {
		fmt.Fprintf(stdout, "note %s: %s\n", n.Key, n.Message)
	}
	for _, p := range out.LeftOut {
		fmt.Fprintf(stdout, "left out %s: %s\n", p.Key, p.Message)
	}
	return printImport(stdout, &out.Result, *dry)
}
