package main

import (
	"flag"
	"fmt"
	"strings"

	"github.com/kanggu12/dcimsum/internal/shell"
)

// parseFlags parses the flags of fs wherever they stand among args, and gives back the other
// arguments in their order. The usage writes flags after the names, as in "dcimsum devices cn
// --status planned", and Go's flag package stops at the first argument that is not a flag: the
// flags after it were taken as names, or dropped, and a list came back empty with no error.
// After "--" everything is an argument, as with flag.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		// "-" on its own is an argument to flag too (standard input, by custom). One with room behind it begins a list, as in
		// "- [x] Label both ends": no flag has that.
		if len(a) < 2 || a[0] != '-' || a[1] == ' ' {
			rest = append(rest, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		// --name=value carries its value; a flag fs does not know is left to Parse to refuse.
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil || isBoolFlag(f) {
			continue
		}
		// A flag with a value takes the next argument, whatever it looks like, as flag does:
		// "--user -x" signs in as "-x". With nothing after it, Parse says the value is missing.
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	// The help of the command names its words as well as its flags. NewFlagSet sets a Usage of
	// its own, so there is no unset one to tell apart: a command that has more to say about its parts
	// says it before it gets here (asksHelp).
	fs.Usage = func() { printUsage(fs) }
	if err := fs.Parse(flags); err != nil {
		return nil, err
	}
	return rest, nil
}

// asksHelp is whether a command with parts of its own was asked for its help without naming one: that help
// has all of its parts, and one of them only its own flags.
func asksHelp(args []string) bool {
	return len(args) > 0 && (args[0] == "-h" || args[0] == "-help" || args[0] == "--help")
}

// synopsis is the words each command takes besides its flags, as the usage writes them; flag
// prints only the flags, and "Usage of dcimsum import:" did not say that it takes a file.
var synopsis = map[string]string{
	"dcimsum service install":        "",
	"dcimsum service remove":         "",
	"dcimsum setup":                  "",
	"dcimsum login":                  "URL",
	"dcimsum logout":                 "",
	"dcimsum devices":                "[TEXT]",
	"dcimsum discover":               "ADDRESSES... | --networks | --last",
	"dcimsum views list":             "",
	"dcimsum views save":             "NAME ADDRESS",
	"dcimsum views set":              "NAME",
	"dcimsum views delete":           "NAME",
	"dcimsum rooms":                  "",
	"dcimsum set-room":               "ROOM",
	"dcimsum room-picture":           "ROOM [FILE]",
	"dcimsum plan":                   "ROOM",
	"dcimsum set-racks":              "NAME...",
	"dcimsum racks":                  "[TEXT]",
	"dcimsum rack-metrics":           "[RACK]",
	"dcimsum timeline":               "NAME",
	"dcimsum forecast":               "NAME",
	"dcimsum rack":                   "NAME",
	"dcimsum device":                 "NAME",
	"dcimsum compare":                "NAME NAME...",
	"dcimsum qr":                     "NAME | --rack NAME",
	"dcimsum add":                    "NAME",
	"dcimsum add-racks":              "NAME --room R",
	"dcimsum move":                   "NAME... --rack R | --out",
	"dcimsum delete":                 "NAME...",
	"dcimsum set":                    "NAME... | --rack R",
	"dcimsum copy-rack":              "NAME NEW",
	"dcimsum pdu":                    "NAME",
	"dcimsum power-chain show":       "",
	"dcimsum power-chain fail":       "source|panel|circuit|pdu NAME",
	"dcimsum power-chain feeds":      "DEVICE",
	"dcimsum power-chain add":        "source|panel|circuit NAME",
	"dcimsum power-chain set":        "source|panel|circuit NAME",
	"dcimsum power-chain build":      "--room ROOM --side A --side B --volts V --amps A",
	"dcimsum power-chain remove":     "source|panel|circuit NAME",
	"dcimsum power-chain plug":       "PDU CIRCUIT | PDU --out",
	"dcimsum power-chain units":      "",
	"dcimsum power-chain tie":        "OBJECT DEVICE | OBJECT --none",
	"dcimsum alerts test":            "CHANNEL",
	"dcimsum alerts log":             "[CHANNEL]",
	"dcimsum alerts resend":          "ID",
	"dcimsum quiet end":              "ID",
	"dcimsum clusters nodes":         "[TEXT]",
	"dcimsum clusters add":           "NAME --kind KIND",
	"dcimsum clusters set":           "NAME",
	"dcimsum clusters read":          "NAME",
	"dcimsum clusters match":         "NODE --device NAME | --none | --auto",
	"dcimsum clusters remove":        "NAME",
	"dcimsum photos":                 "[TEXT]",
	"dcimsum add-photos":             "FILE... --rack NAME | --device NAME",
	"dcimsum set-photo":              "ID --caption TEXT | --delete",
	"dcimsum add-pictures":           "FILE...",
	"dcimsum cables":                 "[TEXT]",
	"dcimsum cable-map":              "--room ROOM | --device NAME",
	"dcimsum ports":                  "NAME [PORT]",
	"dcimsum macs":                   "NAME [TEXT]",
	"dcimsum links":                  "[TEXT]",
	"dcimsum networks":               "",
	"dcimsum addresses":              "NETWORK [TEXT]",
	"dcimsum drift":                  "",
	"dcimsum credentials":            "",
	"dcimsum storage":                "",
	"dcimsum credentials uses":       "NAME",
	"dcimsum credentials try":        "NAME --device NAME",
	"dcimsum credentials replace":    "NAME --secret-file FILE",
	"dcimsum providers show":         "NAME",
	"dcimsum providers metadata":     "",
	"dcimsum gateways add":           "NAME",
	"dcimsum gateways set":           "NAME",
	"dcimsum gateways token":         "NAME",
	"dcimsum gateways remove":        "NAME",
	"dcimsum stores add":             "NAME --address URL --secret-file FILE",
	"dcimsum stores set":             "NAME",
	"dcimsum stores read":            "NAME",
	"dcimsum stores remove":          "NAME",
	"dcimsum rules":                  "[RULE]",
	"dcimsum audit":                  "[TEXT]",
	"dcimsum collect":                "NAME... | --rack R | --all",
	"dcimsum power":                  "status|on|off|restart|force-off|force-restart|bmc-restart NAME...",
	"dcimsum boot":                   "NAME none|network|disk|cd|bios",
	"dcimsum identify":               "NAME on|off",
	"dcimsum export":                 "",
	"dcimsum import":                 "FILE",
	"dcimsum import-netbox":          "URL",
	"dcimsum remove-example":         "",
	"dcimsum mcp":                    "",
	"dcimsum backup":                 "",
	"dcimsum restore":                "FILE",
	"dcimsum check":                  "NAME...",
	"dcimsum console":                "NAME | --list | --join ID",
	"dcimsum events":                 "[NAME]",
	"dcimsum fill-model":             "MODEL",
	"dcimsum issues":                 "[TEXT]",
	"dcimsum metrics":                "NAME",
	"dcimsum model":                  "MODEL",
	"dcimsum models":                 "[TEXT]",
	"dcimsum firmware":               "[TEXT]",
	"dcimsum firmware devices":       "[TEXT]",
	"dcimsum firmware want":          "MODEL VERSION --part PART",
	"dcimsum firmware forget":        "MODEL --part PART",
	"dcimsum label-templates list":   "",
	"dcimsum label-templates fields": "",
	"dcimsum label-templates show":   "NAME",
	"dcimsum label-templates save":   "NAME",
	"dcimsum label-templates delete": "NAME",
	"dcimsum label-printers list":    "",
	"dcimsum label-printers save":    "NAME",
	"dcimsum label-printers delete":  "NAME",
	"dcimsum fields":                 "",
	"dcimsum fields add":             "KEY",
	"dcimsum fields set":             "KEY",
	"dcimsum fields order":           "KEY...",
	"dcimsum fields remove":          "KEY",
	"dcimsum monitor":                "os | bmc",
	"dcimsum reserve add":            "NAME --rack RACK --u N",
	"dcimsum reserve end":            "NAME|ID...",
	"dcimsum reserve export":         "[TEXT] --out FILE",
	"dcimsum reserve fill":           "NAME|ID",
	"dcimsum reserve list":           "[TEXT]",
	"dcimsum reserve set":            "NAME|ID",
	"dcimsum screen":                 "NAME | --list",
	"dcimsum search":                 "TEXT",
	"dcimsum set-model":              "MODEL",
	"dcimsum space":                  "[NAME...]",
	"dcimsum spares add":             "NAME --room ROOM --quantity N",
	"dcimsum spares delete":          "NAME",
	"dcimsum spares list":            "[TEXT]",
	"dcimsum spares moves":           "[NAME]",
	"dcimsum spares put":             "NAME",
	"dcimsum spares set":             "NAME",
	"dcimsum spares take":            "NAME",
	"dcimsum trace":                  "NAME PORT | --cable CABLE",
	"dcimsum warranty":               "[TEXT]",
	"dcimsum admin reset-password":   "USER",
	"dcimsum admin change-key":       "",
	"dcimsum admin forget-secrets":   "",

	"dcimsum admin reset-second-step": "USER",
	"dcimsum disposals add":           "DEVICE...",
	"dcimsum disposals delete":        "NAME",
	"dcimsum disposals erase":         "NAME --how HOW",
	"dcimsum disposals finish":        "NAME...",
	"dcimsum disposals list":          "[TEXT]",
	"dcimsum disposals show":          "NAME",
	"dcimsum rma add":                 "DEVICE --vendor WHO",
	"dcimsum rma delete":              "RMA",
	"dcimsum rma list":                "[TEXT]",
	"dcimsum rma note":                "RMA TEXT",
	"dcimsum rma parts":               "DEVICE",
	"dcimsum rma sheet":               "RMA",
	"dcimsum rma show":                "RMA",
	"dcimsum rma step":                "RMA STEP",
	"dcimsum second-step on":          "",
	"dcimsum second-step off":         "",
	"dcimsum second-step codes":       "",
}

// about is what a command's help says between its first line and its flags, for those whose flags
// do not say all there is to it.
var about = map[string]string{
	"dcimsum service install": `Copies this program to /usr/local/bin, makes the system user dcimsum and a systemd service
that runs it with its data in /var/lib/dcimsum, and starts it. The flags are the settings of
the service. Run again, it takes over what is new: this program after an update, and the
flags given now. The settings not named stay as they are, and one given empty, as in
--public-url "", goes back to its default.`,
	"dcimsum admin change-key": `Makes a new key and seals the secrets of the credentials, the alert channels, the identity
providers, the clusters, the NetBoxes and the openDCIMs with it, all or none of them. The key in the
data folder changes in its place, and the one before stays beside it as secret.key.old-TIME for the
backups made until then. A key that is given with --secret-key-file or DCIMSUM_SECRET_KEY goes into the file
that --new-key-file names, for every server to be started with.`,
	"dcimsum service remove": `Stops the service and takes it out of systemd. The data, the user and the program stay.`,
	"dcimsum power-chain add": `A panel is NAME, or ROOM/NAME where two rooms have one of that name; a circuit is added as
PANEL/NAME. Each flag is for the parts it names:

  dcimsum power-chain add source UPS-A --side A --rated 120000
  dcimsum power-chain add panel PP-A1 --room "Hall A" --source UPS-A --volts 400 --amps 160
  dcimsum power-chain add circuit PP-A1/A1-01 --breaker 1 --volts 230 --amps 32
  dcimsum power-chain add circuit PP-A1/A1-02 --breaker 2 --count 11

The last line adds A1-02 to A1-12 on the breakers 2 to 12, with the voltage and the amps of the panel's last circuit.`,
	"dcimsum power-chain build": `Makes a room's chain in one go, all of it or none: a source and a panel for each side, and for
every rack a circuit of each side with a PDU on it. What is there already is used and stays, so that
it can be run again when racks have come to the room.

  dcimsum power-chain build --room "Hall A" --side A --side B --volts 230 --amps 32 --dry-run
  dcimsum power-chain build --room "Hall A" --side A=UPS-1/PP-1 --side B=UPS-2/PP-2 --volts 230 --amps 32

A circuit is called as its rack is, and a new PDU as the rack and the side: A01-PDU-B.`,
	"dcimsum power-chain set": `Changes only what a flag is given for. A circuit is PANEL/NAME, or NAME alone when no other has it.`,
	"dcimsum setup": `Sets a new server up: the name of the installation, its time zone, the first admin, and
whether it starts with the example data center. On a terminal it asks for what no flag says.
In a script it takes the password from standard input and asks nothing:

  printf '%s\n' "$PASSWORD" | dcimsum setup --password-stdin --name "Server room"`,
}

// printUsage writes "Usage: dcimsum import FILE [flags]" and the flags under it, where flag
// writes its help: standard error.
func printUsage(fs *flag.FlagSet) {
	line := fs.Name()
	// A command missing from the table still gets its name and flags.
	if words := synopsis[fs.Name()]; words != "" {
		line += " " + words
	}
	fmt.Fprint(fs.Output(), shell.Help(fs.Output(), "Usage: "+line+" [flags]\n\n"))
	if text := about[fs.Name()]; text != "" {
		fmt.Fprintln(fs.Output(), shell.Help(fs.Output(), text)+"\n")
	}
	fmt.Fprintln(fs.Output(), "Flags:")
	fs.PrintDefaults()
}

// isBoolFlag is whether f stands alone, like --json, rather than taking the next argument.
func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// parseOnlyFlags is parseFlags for a command that takes flags and nothing else: a word left
// over is a mistake, and passing over it would also pass over the flags after it.
func parseOnlyFlags(fs *flag.FlagSet, args []string) error {
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("%s takes no %q (%s -h lists its flags)", strings.TrimPrefix(fs.Name(), "dcimsum "), rest[0], fs.Name())
	}
	return nil
}
