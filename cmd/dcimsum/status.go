package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/service"
)

// How long a server has to answer. It is less than the image gives this command, so that what is
// wrong is said and not only that it took too long.
const statusWithin = 8 * time.Second

// statusCmd says whether the server and the gateway that run here are well, and fails when one is not or
// when there is none. The image has Docker ask it.
func statusCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	return statusOf(machine(stdout), stdout)
}

func statusOf(s *service.System, stdout io.Writer) error {
	list, err := s.Programs()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errors.New("no dcimsum server and no gateway runs here")
	}
	var bad []error
	for _, p := range list {
		var said string
		if p.Kind == "gateway" {
			said, err = gatewayStatus(p)
		} else {
			said, err = serverStatus(p)
		}
		if err != nil {
			bad = append(bad, err)
			continue
		}
		fmt.Fprintln(stdout, said)
	}
	return errors.Join(bad...)
}

func serverStatus(p service.Program) (string, error) {
	c, err := config.Parse(p.Args, p.Env, io.Discard)
	if err != nil {
		return "", fmt.Errorf("the settings of the server: %w", err)
	}
	at, err := service.Reads(c, statusWithin)
	if err != nil {
		return "", fmt.Errorf("the server does not answer: %w", err)
	}
	return "The server answers at " + at + ".", nil
}

func gatewayStatus(p service.Program) (string, error) {
	fs, g := gatewaySet()
	fs.SetOutput(io.Discard)
	err := fs.Parse(p.Args)
	if err == nil {
		err = g.env(fs, p.Env)
	}
	if err != nil {
		return "", fmt.Errorf("the settings of the gateway: %w", err)
	}
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == "data" })
	if !given {
		g.data = config.DataFor(p.Root, p.Env)
	}
	// As the gateway reads it, from the folder that it was started in.
	if g.data != "" && !filepath.IsAbs(g.data) {
		g.data = filepath.Join(p.Dir, g.data)
	}
	if g.data == "" {
		return "The gateway runs. Without a data folder it does not say here whether it is connected.", nil
	}
	// The gateway has no port to be asked at: it writes down where it is connected to for as long as it is.
	b, err := os.ReadFile(g.kept(connectedFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("the gateway is not connected to a server; its log says why")
	} else if err != nil {
		return "", err
	}
	return "The gateway is connected to " + strings.TrimSpace(string(b)) + ".", nil
}
