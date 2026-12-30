package main

// The command that writes what a device answered into a file for others to look at.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/masking"
)

// replacedWords are what each kind of what was replaced is called, one of it and several.
var replacedWords = map[masking.Kind][2]string{
	masking.Name: {"name", "names"}, masking.Address: {"address", "addresses"}, masking.MAC: {"MAC address", "MAC addresses"}, masking.Serial: {"serial number", "serial numbers"},
	masking.ID: {"identifier", "identifiers"}, masking.Contact: {"contact", "contacts"}, masking.Secret: {"secret", "secrets"}, masking.Comment: {"comment", "comments"}, masking.Word: {"word of yours", "words of yours"},
}

// deviceAnswerCmd writes the file of one device, to where --out says or to standard output.
func deviceAnswerCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum devices answer", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var hide wordsFlag
	fs.Var(&hide, "hide", "one more word to replace, wherever it stands and in any case; may be given more than once")
	out := fs.String("out", "", "the file to write; standard output when not given")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("give the name of one device")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	id, err := findDevice(c, names[0])
	if err != nil {
		return err
	}
	var f struct {
		Text   string          `json:"text"`
		Counts []masking.Count `json:"counts"`
	}
	q := url.Values{"format": {"json"}, "hide": []string(hide)}
	if _, err := c.do(http.MethodGet, "/devices/"+strconv.FormatInt(id, 10)+"/answer?"+q.Encode(), nil, &f); err != nil {
		return err
	}
	if *out == "" {
		_, err = io.WriteString(stdout, visibleText(f.Text))
	} else {
		err = saveTo(*out, stderr, func(w io.Writer) error {
			_, err := io.WriteString(w, f.Text)
			return err
		})
	}
	if err != nil {
		return err
	}
	var said []string
	for _, n := range f.Counts {
		w, ok := replacedWords[n.Kind]
		if !ok {
			// A server that is newer than this program has kinds of its own.
			w = [2]string{string(n.Kind), string(n.Kind)}
		}
		if n.Values == 1 {
			said = append(said, "1 "+visible(w[0]))
		} else {
			said = append(said, fmt.Sprintf("%d %s", n.Values, visible(w[1])))
		}
	}
	if len(said) == 0 {
		fmt.Fprintln(stderr, "Nothing in it had to be replaced")
		return nil
	}
	fmt.Fprintln(stderr, "Replaced", strings.Join(said, ", "))
	return nil
}
