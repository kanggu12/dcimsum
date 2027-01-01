package main

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

func TestLabelLine(t *testing.T) {
	for text, want := range map[string]model.LabelLine{
		"{name}":                  {Text: "{name}", Size: "normal"},
		"large bold: {name}":      {Text: "{name}", Size: "large", Bold: true},
		"Bold: S/N: {serial}":     {Text: "S/N: {serial}", Size: "normal", Bold: true},
		"IP: {host_ip}":           {Text: "IP: {host_ip}", Size: "normal"},
		"large and round: {name}": {Text: "large and round: {name}", Size: "normal"},
		"small:{place}":           {Text: "{place}", Size: "small"},
	} {
		got := labelLine(text)
		if got != want {
			t.Errorf("%q: %+v", text, got)
		}
		if again := labelLine(labelLineText(got)); again != got {
			t.Errorf("%q written and read again: %+v", text, again)
		}
	}
}

// Templates are made, shown and used from the command line, and labels go to a file or to a printer.
func TestLabelCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverWith(t, &fakeCollector{})); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	ok := func(args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: exit %d: %s", args, code, errs)
		}
		return out
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, want) {
			t.Fatalf("%q: exit %d, %q, %q", args, code, out, errs)
		}
	}

	out := ok("label-templates")
	for _, want := range []string{"device-asset", "62x29", "rack-sign", "cable-wrap"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if out := ok("label-templates", "fields", "--for", "rack"); !strings.Contains(out, "{height}") || strings.Contains(out, "{serial}") {
		t.Errorf("what a rack's label can name:\n%s", out)
	}
	ok("label-templates", "save", "Our racks", "--for", "rack", "--size", "70x37", "--line", "huge bold: {name}", "--line", "{room}", "--qr", "{page}", "--standard")
	if out := ok("label-templates", "save", "our racks", "--qr", "none", "--border"); !strings.Contains(out, "Our racks is changed.") {
		t.Errorf("changed: %s", out)
	}
	if out := ok("label-templates", "show", "Our racks"); !strings.Contains(out, "70x37 mm") || !strings.Contains(out, "huge bold: {name}") || !strings.Contains(out, "border") || strings.Contains(out, "qr code") || !strings.Contains(out, "standard") {
		t.Errorf("shown:\n%s", out)
	}
	ok("label-templates", "save", "Serial", "--like", "device-asset", "--barcode", "{serial}")
	refused("there is no template", "label-templates", "show", "nothing")
	refused("one of dcimsum's own", "label-templates", "delete", "rack-sign")
	refused("Two templates for a device", "labels", "--device", "leaf-a01", "--template", "device-name", "--template", "serial", "--json")
	refused("has no field {nmae}", "label-templates", "save", "Wrong", "--line", "{nmae}")

	// For a label printer: each label as it takes it, the rack's by the standard.
	file := filepath.Join(t.TempDir(), "labels.zpl")
	ok("labels", "--rack", "A01", "--device", "leaf-a01", "--template", "serial", "--copies", "2", "--dpi", "300", "--out", file)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Count(s, "^XA") != 2 || !strings.Contains(s, "^PW827") || !strings.Contains(s, "^PW732") || strings.Count(s, "^PQ2") != 2 || !strings.Contains(s, "leaf-a01") {
		t.Errorf("the file:\n%s", s)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	came := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		b, _ := io.ReadAll(c)
		_ = c.Close()
		came <- string(b)
	}()
	refused("needs its --address", "label-printers", "save", "Hall")
	ok("label-printers", "save", "Hall", "--address", l.Addr().String())
	ok("label-printers", "save", "hall", "--dpi", "300", "--name", "Hall A")
	if out := ok("label-printers"); !strings.Contains(out, "Hall A") || !strings.Contains(out, "300") {
		t.Errorf("the printers:\n%s", out)
	}
	if out := ok("labels", "--rack", "A01", "--printer", "hall a"); !strings.Contains(out, "1 label sent to Hall A.") {
		t.Errorf("printed: %s", out)
	}
	select {
	case s := <-came:
		if !strings.Contains(s, "^PW827") || !strings.Contains(s, "A01") {
			t.Errorf("what came:\n%s", s)
		}
	case <-time.After(20 * time.Second):
		t.Error("nothing came to the printer")
	}
	ok("label-printers", "delete", "Hall A")
	ok("label-templates", "delete", "Serial")
}
