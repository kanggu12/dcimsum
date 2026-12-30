package main

// The second step of a sign-in on the command line: the code that login asks for, and turning the step on and off
// without a browser.

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/kanggu12/dcimsum/internal/qr"
)

const secondUsage = `Usage:
  dcimsum second-step on [--user NAME] [--server URL]
                                        sign in with a code from your phone beside the password from
                                        now on: shows the picture for the app on the phone, and the
                                        recovery codes for when the phone is gone
  dcimsum second-step codes [--user NAME] [--server URL]
                                        make new recovery codes; the ones before stop working
  dcimsum second-step off [--user NAME] [--server URL]
                                        sign in with the password alone again

Each asks for your password, as the token saved by dcimsum login does not reach how you sign in.
Somebody who has neither the phone nor a recovery code asks an admin, or whoever runs the server:
dcimsum admin reset-second-step NAME.
`

// openSession is what a sign-in gives, for a command that needs more than the token.
type openSession struct {
	CSRF       string `json:"csrf"`
	Role       string `json:"role"`
	SecondStep struct {
		On     bool `json:"on"`
		Needed bool `json:"needed"`
	} `json:"second_step"`
}

// signIn signs a client in for as long as the command runs, and asks for the code of the second step where the user has
// one and gave none.
func signIn(c *apiClient, in *bufio.Reader, username, password, code string, stderr io.Writer) (*openSession, error) {
	for {
		var me openSession
		_, err := c.do(http.MethodPost, "/auth/login", map[string]string{"username": username, "password": password, "code": code}, &me)
		var p *apiError
		if !errors.As(err, &p) || p.Code != "code_needed" || code != "" {
			c.csrf = me.CSRF
			return &me, err
		}
		if code, err = askCode(in, "Code from your phone, or a recovery code: ", stderr); err != nil {
			return nil, err
		}
	}
}

// askCode reads a code. It is shown as it is typed: it is no use a minute later, and typed blind it is often wrong.
func askCode(in *bufio.Reader, prompt string, stderr io.Writer) (string, error) {
	fmt.Fprint(stderr, prompt)
	line, err := in.ReadString('\n')
	if line = strings.TrimSpace(line); line == "" {
		if err != nil {
			fmt.Fprintln(stderr)
		}
		return "", errors.New("no code given")
	}
	return line, nil
}

// secondCmd turns the second step of whoever types their password here on and off.
func secondCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 || asksHelp(args) {
		fmt.Fprint(stdout, secondUsage)
		return nil
	}
	do := args[0]
	if do != "on" && do != "off" && do != "codes" {
		return fmt.Errorf("second-step takes on, codes or off, and not %q (dcimsum second-step -h says more)", do)
	}
	fs := flag.NewFlagSet("dcimsum second-step "+do, flag.ContinueOnError)
	fs.SetOutput(stderr)
	username := fs.String("user", "", "your username (asked when not given)")
	server := fs.String("server", "", "the server's address (that of dcimsum login when not given)")
	if err := parseOnlyFlags(fs, args[1:]); err != nil {
		return err
	}
	address, err := savedServer(*server)
	if err != nil {
		return err
	}
	c, err := newAPIClient(address, "")
	if err != nil {
		return err
	}
	in := bufio.NewReader(stdin)
	if *username == "" {
		if *username, err = askName(in, stderr); err != nil {
			return err
		}
	}
	password, err := readSignInPassword(stdin, in, stderr)
	if err != nil {
		return err
	}
	me, err := signIn(c, in, *username, password, "", stderr)
	if err != nil {
		return err
	}
	// The session was only for this.
	defer c.do(http.MethodPost, "/auth/logout", nil, nil)
	if do == "on" {
		if me.SecondStep.On {
			return errors.New("the second step is on already; dcimsum second-step off turns it off, to set it up on another phone")
		}
		return setUpSecond(c, in, stdout, stderr)
	}
	if !me.SecondStep.On {
		return errors.New("the second step is not on")
	}
	// The one that signed in is used up.
	code, err := askCode(in, "The next code from your phone, or a recovery code: ", stderr)
	if err != nil {
		return err
	}
	body := map[string]string{"code": code}
	if do == "off" {
		if _, err := c.do(http.MethodPost, "/auth/second-step/off", body, nil); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "The second step is off: the password alone signs in.")
		return nil
	}
	var made struct {
		Codes []string `json:"codes"`
	}
	if _, err := c.do(http.MethodPost, "/auth/second-step/codes", body, &made); err != nil {
		return err
	}
	printRecovery(stdout, made.Codes)
	return nil
}

// setUpSecond shows the picture for the app, takes a first code and shows the recovery codes.
func setUpSecond(c *apiClient, in *bufio.Reader, stdout, stderr io.Writer) error {
	var begun struct {
		Address string `json:"address"`
		Secret  string `json:"secret"`
	}
	if _, err := c.do(http.MethodPost, "/auth/second-step", map[string]string{}, &begun); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Read this with an app on your phone that makes codes (an authenticator):")
	code, err := qr.Encode(begun.Address)
	if err == nil {
		err = printCode(code, stdout)
	}
	if err != nil {
		// A window that is too narrow for the picture: the secret can be typed.
		fmt.Fprintln(stdout, "  ("+err.Error()+")")
	}
	fmt.Fprintf(stdout, "Or type this into it:  %s\n", visible(begun.Secret))
	for {
		typed, err := askCode(in, "The code it shows: ", stderr)
		if err != nil {
			return err
		}
		var made struct {
			Codes []string `json:"codes"`
		}
		_, err = c.do(http.MethodPut, "/auth/second-step", map[string]string{"code": typed}, &made)
		var p *apiError
		if errors.As(err, &p) && p.Status == http.StatusUnprocessableEntity {
			// Mistyped, or the clock is off: the same picture is good for another try.
			fmt.Fprintln(stderr, visible(p.Detail))
			continue
		}
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, "The second step is on.")
		printRecovery(stdout, made.Codes)
		return nil
	}
}

// printRecovery shows new recovery codes, two in a line.
func printRecovery(stdout io.Writer, codes []string) {
	fmt.Fprintln(stdout, "Recovery codes, to sign in without the phone. Each works once; they are not shown again:")
	for i := 0; i < len(codes); i += 2 {
		fmt.Fprintln(stdout, "  "+strings.Join(codes[i:min(i+2, len(codes))], "   "))
	}
}

// savedServer is the address of a server named on the command line, or in DCIMSUM_SERVER, or that was signed in to last.
func savedServer(named string) (string, error) {
	if named != "" {
		return named, nil
	}
	if env := os.Getenv("DCIMSUM_SERVER"); env != "" {
		return env, nil
	}
	c, err := savedClient()
	if err == nil && c.Server == "" {
		err = errors.New("name the server: --server https://dcim.example.net")
	}
	return c.Server, err
}

// askName asks for a username.
func askName(in *bufio.Reader, stderr io.Writer) (string, error) {
	fmt.Fprint(stderr, "Username: ")
	line, err := in.ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no username given")
	}
	return strings.TrimSpace(line), nil
}
