package main

// The QR code of a rack's or a device's page, for a phone in front of the rack.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/kanggu12/dcimsum/internal/qr"
)

// modulePixels is how wide a module is in a PNG: a code of an address is then 500 to 700 pixels
// wide, sharp on a label of a few centimeters.
const modulePixels = 16

// qrCmd prints the code, or writes it to a file.
func qrCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("qr", stdout, stderr)
	rack := l.String("rack", "", "the page of this rack, in place of a device's")
	room := l.String("room", "", "the rack's room, when racks of two rooms have the name")
	out := l.String("out", "", "write the code to this file, which ends in .svg or .png")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) > 1 || (len(names) == 1) == (*rack != "") {
		return errors.New("give one device, or one rack: dcimsum qr NAME | --rack NAME")
	}
	if *room != "" && *rack == "" {
		return errors.New("--room goes with --rack")
	}
	kind := strings.ToLower(filepath.Ext(*out))
	if *out != "" && kind != ".svg" && kind != ".png" {
		return errors.New("--out takes a file that ends in .svg or .png")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var name, path string
	if *rack != "" {
		r, err := c.rackNamed(*rack, *room)
		if err != nil {
			return err
		}
		name, path = r.Name, "/racks/"+strconv.FormatInt(r.ID, 10)
	} else {
		id, err := findDevice(c, names[0])
		if err != nil {
			return err
		}
		name, path = strings.TrimSpace(names[0]), "/devices/"+strconv.FormatInt(id, 10)
	}
	page, nearby, err := pageAddress(c, path)
	if err != nil {
		return err
	}
	code, err := qr.Encode(page)
	if err != nil {
		return fmt.Errorf("the address %s: %w", visible(page), err)
	}
	if *out != "" {
		if err := writeCode(code, *out, kind, name+" "+page); err != nil {
			return err
		}
	}
	if *l.asJSON {
		said := map[string]string{"name": name, "url": page}
		if *out != "" {
			said["file"] = *out
		}
		return l.json(said)
	}
	switch {
	case *out != "":
		fmt.Fprintf(stdout, "The QR code of %s is in %s.\n", visible(name), *out)
	default:
		if err := printCode(code, stdout); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s  %s\n", visible(name), visible(page))
	}
	if nearby {
		fmt.Fprintf(stderr, "%s answers on this machine only. The server's --public-url is the address for other machines.\n", visible(page))
	}
	return nil
}

// pageAddress is where a page of the installation opens: under the address it is told it has, else
// under the one this machine is signed in at. nearby is true when that is an address of this
// machine alone, which no phone gets to.
func pageAddress(c *apiClient, path string) (address string, nearby bool, err error) {
	var info struct {
		PublicURL string `json:"public_url"`
	}
	if _, err := c.do(http.MethodGet, "/info", nil, &info); err != nil {
		return "", false, err
	}
	base := info.PublicURL
	if base == "" {
		base = strings.TrimSuffix(c.base, "/api/v1")
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", false, err
	}
	a, err := netip.ParseAddr(u.Hostname())
	return strings.TrimRight(base, "/") + path, u.Hostname() == "localhost" || (err == nil && a.IsLoopback()), nil
}

// printCode draws a code. Its black and white go along also where the output is no terminal, as over
// ssh without one, and with NO_COLOR set: they are what makes it a code on any screen. In characters
// alone it was not read, as fonts leave lines between them.
func printCode(code qr.Code, stdout io.Writer) error {
	// Cut or folded at the edge of the window, it is no code any more.
	if f, ok := stdout.(*os.File); ok {
		if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 0 && w < code.Side() {
			return fmt.Errorf("the code is %d characters wide and the terminal %d: --out writes it to a file", code.Side(), w)
		}
	}
	return code.Terminal(stdout)
}

// writeCode writes a code to a file, and leaves none behind that is only half there.
func writeCode(code qr.Code, path, kind, title string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if kind == ".svg" {
		err = code.SVG(f, title)
	} else {
		err = code.PNG(f, modulePixels)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}
