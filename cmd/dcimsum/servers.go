package main

import (
	"fmt"
	"io"
	"net/http"
)

// oneServer is a server of the installation as the command line uses it.
type oneServer struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	Version   string `json:"version"`
	StartedAt string `json:"started_at"`
	SeenAt    string `json:"seen_at"`
	Alive     bool   `json:"alive"`
	Leads     bool   `json:"leads"`
	// Unreachable is whether the server that was asked cannot connect to it.
	Unreachable bool `json:"unreachable"`
}

// serversCmd lists the servers that work on the installation's database.
func serversCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("servers", stdout, stderr)
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var p page
	if _, err := c.do(http.MethodGet, "/servers", nil, &p); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(p.Items)
	}
	list, err := readAs[oneServer](p.Items)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(stdout, "The data is in a file, which one server works on.")
		return nil
	}
	rows := make([][]string, 0, len(list))
	for _, s := range list {
		state := "at work"
		switch {
		case !s.Alive:
			state = "gone since " + when(s.SeenAt)
		case s.Leads:
			state = "leads"
		}
		if s.Unreachable {
			state += ", cannot be reached"
		}
		rows = append(rows, []string{s.Name, state, s.Address, s.Version, when(s.StartedAt)})
	}
	if err := l.table([]string{"SERVER", "STATE", "ADDRESS", "VERSION", "STARTED"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "server", "servers")
	return nil
}
