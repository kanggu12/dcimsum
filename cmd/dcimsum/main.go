// BMCs and domain controllers make certificates by themselves, some with a serial number below
// zero, which the library refuses to read before anyone can say whether to trust it.
//go:debug x509negativeserial=1

// Command dcimsum is a console for server rooms: where every device stands, what it really is,
// and how to reach it.
package main

import (
	"bufio"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/kanggu12/dcimsum"
	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/app"
	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/shell"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
	"github.com/kanggu12/dcimsum/internal/version"
)

const usage = `dcimsum is a console for server rooms.

Usage:
  dcimsum serve [flags]                 run the server (dcimsum serve -h for its flags)
  dcimsum service install [flags] | remove
                                        run it as a systemd service, started with the machine, or
                                        bring that one up to date; or take it off again
  dcimsum gateway --server URL --token-file FILE | install | remove
                                        run in another site or a management network, and let the
                                        server reach the devices there (dcimsum gateway -h)
  dcimsum status                        whether the server and the gateway that run here are well; it
                                        fails when one is not, or when there is none
  dcimsum setup [--name NAME] [--timezone ZONE] [--admin USER] [--example]
                                        the first run in a terminal, for a server that nobody opened
                                        in a browser yet (dcimsum setup -h says how in a script)
  dcimsum backup [--data DIR] [--out FILE] [--no-readings]
                                        write a copy of the database, also while the server runs;
                                        it is an SQLite file, whatever the database is
  dcimsum restore FILE [--data DIR]     put such a copy in the place of the database, with the
                                        server stopped; what was there is kept. It is also the way
                                        from one kind of database to another
  dcimsum admin reset-password USER [--data DIR]
                                        set a user's password; it is read from the terminal or stdin
  dcimsum admin reset-second-step USER [--data DIR]
                                        let a user sign in with their password alone, when their
                                        phone and their recovery codes are gone
  dcimsum admin change-key [--data DIR] [--new-key-file FILE]
                                        seal every stored secret with a new secret key, as when the
                                        one in use was seen by someone; with the server stopped
  dcimsum admin forget-secrets [--data DIR]
                                        empty every stored secret (of the credentials, the alert
                                        channels, the identity providers, the clusters, the
                                        NetBoxes and the openDCIMs), when the secret key they were
                                        sealed with is lost; with the server stopped
                                        These six take --database-url-file and --secret-key-file
                                        when the server does
  dcimsum openapi                       print the API description (OpenAPI 3.1)
  dcimsum version                       print the version
  dcimsum licenses                      print the license, and those of what dcimsum is built from

The rest talk to a server, from any machine that reaches it. A list takes --json for scripts.
  dcimsum login URL [--user NAME] [--days N] [--code CODE]
                                        sign in once; a token for this machine is saved
  dcimsum second-step on | codes | off  sign in with a code from your phone beside the password, or
                                        not any more (dcimsum second-step -h says more)
  dcimsum logout                        revoke the token and forget it

  dcimsum search TEXT [--kind K,K] [--limit N] [--json]
                                        find rooms, racks, devices, cables, circuits, panels, work
                                        orders, spare parts, reservations and teams by what is
                                        written on them

Devices and how they are doing:
  dcimsum devices [TEXT] [--health H] [--status S] [--kind K] [--room R] [--role R] [--team T] [--tag T]
                  [--cluster C] [--node STATE] [--gateway G] [--access-path P] [--warranty-within DAYS]
                  [--warranty-month YYYY-MM] [--warranty-ended] [--support-ended] [--view NAME] [--json]
                                        list devices, all of them, those that match TEXT, or those
                                        of a saved view; issues, racks and audit take --view too
  dcimsum devices answer NAME [--hide WORD] [--out FILE]
                                        what a device answered and what was read of it, in one text
                                        that can be shown to others: names, addresses, serial
                                        numbers and secrets are replaced, and every WORD given
  dcimsum views list | save NAME ADDRESS | set NAME | delete NAME
                                        the filters of a list under a name, for you or everybody
                                        (dcimsum views -h for how)
  dcimsum device NAME [--fact FACT] [--json]
                                        one device: its record, what differs from it, and the facts
                                        collection saw; --fact memory for those of one kind
  dcimsum compare NAME NAME... [--all] [--fact FACT] [--json]
                                        two to eight devices beside each other: what is not alike in
                                        their records and facts, or with --all every line
  dcimsum issues [TEXT] [--level critical|warning] [--group GROUP] [--team TEAM] [--closed]
                 [--since 12h] [--by-time] [--json]
                                        what is wrong, or was; --ack ID says one is
                                        known, and --by-time how many began and ended when
  dcimsum monitor os [--sort cpu|memory|disk|gpu|wait|traffic] [--limit N] [--room ROOM] [--json]
                                        how busy each machine is and what it waits for, as its
                                        operating system says
  dcimsum monitor bmc [--sort margin|inlet|power] [--limit N] [--room ROOM] [--json]
                                        how the hardware of each is, as its BMC says: supplies, fans
                                        and the sensor nearest to its limit
  dcimsum events [NAME] [--source bmc|os] [--kind KIND] [--bad] [--since 7d] [--json]
                                        what the logs of BMCs and of operating systems tell
  dcimsum metrics NAME [--hours N | --since T [--until T]] [--metric KEYS] [--csv]
                                        a device's load, temperatures, traffic and power over time
  dcimsum timeline NAME [--hours N | --since T [--until T]] [--json]
                                        when a device answered, when it failed and when it was off,
                                        and the issues it had
  dcimsum forecast NAME [--json]        when the file systems of a device are full, going on as they
                                        did over the last week
  dcimsum alerts list | test CHANNEL | log [CHANNEL] | resend ID
                                        where issues are told, a test message, and what was sent
  dcimsum alerts show CHANNEL | save FILE | try FILE | choices FILE | preview CHANNEL | ack LINK
                                        a channel as a file, what it would have told, and saying that
                                        what an alert told of is known
  dcimsum limits list | set | clear     limits of a room or a device in place of those of the settings
  dcimsum quiet list | add | end ID     times in which nothing is told of a device, a rack, a room
                                        or anything (dcimsum quiet -h for how to add one)
  dcimsum quiet calendar                your address at which a calendar program reads them and
                                        the work orders
  dcimsum work list | show ID | add | set ID | ticket ID | step ID ... | done ID N
                                        work orders: work at the racks in steps, each of which makes
                                        its change in the records when it is done (dcimsum work -h)
  dcimsum checks list | racks | show ID | start RACK | mark ID DEVICE ... | end ID | settle ID N ...
                                        checks of racks at the racks, and what they found
                                        (dcimsum checks -h)
  dcimsum clusters list | nodes [TEXT] | add | set | read | match | remove
                                        the Kubernetes, Slurm and Prometheus whose nodes are devices,
                                        and what they say of them (dcimsum clusters -h for the flags)
  dcimsum collect NAME... | --rack R | --all [--only ssh|bmc|snmp]
                                        collect from devices now
  dcimsum check NAME...                 try the connections to devices, without signing in
  dcimsum discover ADDRESSES... | --networks | --last [--ssh] [--bmc] [--credential NAME] [--via PATH]
                   [--add [--prefix P] [--role R] [--tag T]] [--fix-addresses] [--dry-run] [--json]
                                        look for machines at 192.0.2.0/24, 192.0.2.10-40 or names,
                                        or show what the last look found; --add records the new ones
  dcimsum power status|on|off|restart|force-off|force-restart NAME... | --rack RACK [--yes]
                                        ask BMCs for the power state, or turn devices on and off;
                                        off and restart ask the operating system, the forced ones
                                        do not; bmc-restart restarts the BMC alone
                [--drain [--drain-wait MIN]] [--put-back]
                                        take the nodes out of work in their clusters first, and put
                                        them back after; put-back NAME... does that alone
                [--outlets | --outlet N]
                                        on, force-off and force-restart through the PDU outlets of
                                        the devices' power cables, or one outlet of the PDU named
  dcimsum boot NAME none|network|disk|cd|bios [--always] [--yes]
                                        what a device starts from, the next time or every time
  dcimsum console NAME [--serial | --bmc] [--user NAME] [--take] [--force]
                                        a shell on a device in this terminal, its serial port
                                        through the BMC, or the BMC's own command line
  dcimsum console --list | --join ID    the consoles that are open, or look at one of them
  dcimsum console NAME --log [--find WORDS | --all]
                                        what its serial port printed, for a device whose output is
                                        kept (dcimsum set NAME --serial-log on)
  dcimsum screen NAME [--openbmc] [--port N] [--password] [--listen ADDR]
                                        a device's graphical console, for a VNC viewer on this
                                        machine; --list for the ones that are open
  dcimsum identify NAME on|off [--yes]  switch the light that tells a device from its neighbors
  dcimsum drift [--duplicates | --outliers] [--json]
                                        where records and what collection saw disagree; or the
                                        serials and hostnames that several devices have, or the
                                        devices unlike the others of their role and model

Rooms and racks:
  dcimsum rooms [--json]                list rooms, and who has the plan of each open
  dcimsum set-room ROOM [--name NAME] [--description TEXT]
                                        rename a room, or give it a line about it
  dcimsum room-picture ROOM [FILE] [--x MM] [--y MM] [--width MM] [--opacity N] [--remove] [--out FILE]
                                        put a PNG, JPEG or WebP file under a room's plan, or move,
                                        take away or save the one there
  dcimsum plan ROOM [--out FILE] [--paint P] [--lang en|ko] [--hide L,L]
                                        write a room's plan as an SVG picture
  dcimsum racks [TEXT] [--room ROOM] [--team TEAM] [--json]
                                        list racks: units, power, the warmest inlet, what needs a look
  dcimsum wall [--room ROOM] [--by health|busy|power|inlet] [--width N] [--json]
                                        every rack beside the others, a letter for each unit: what
                                        is wrong, or how busy, how much power, how hot
  dcimsum rack-metrics [RACK] [--room ROOM] [--measure inlet|power] [--hours N | --since T]
                       [--csv] [--json]
                                        the hottest inlet or the power of each rack over time, or
                                        of each device in the rack named
  dcimsum rack NAME [--json] [--image FILE.svg]
                                        one rack: its devices from the top down and its uplinks, or
                                        its drawing
  dcimsum qr NAME | --rack NAME [--room ROOM] [--out FILE.svg|FILE.png]
                                        the QR code of a device's or a rack's page, in the terminal
                                        or as a file
  dcimsum set-racks NAME... [--room ROOM] [--status S] [--row R] [--height U] [--budget W]
                            [--width MM] [--depth MM] [--tags T,T] [--lock]
                                        change racks of one room in one save; "A*" is every rack
                                        whose name starts with A
  dcimsum copy-rack NAME NEW [--devices]
                                        copy a rack to the next free place in its room
  dcimsum add-racks NAME --room R [--count N] [--height H]
                                        add racks beside the last one of a room
  dcimsum add NAME [--count N] [--rack R --u N] [--height H] [--bays N] [--host-ip IP] [--bmc IP]
                                        add devices; the names and the addresses count on from the
                                        first, and --bays puts that many side by side
  dcimsum space [NAME...] [--count N] [--height U] [--watts W] [--weight KG] [--model M]
                [--room ROOM] [--spread [--per-rack N]] [--two-feeds] [--cool] [--why] [--json]
                [--reserve NAME [--first NAME] [--until DAY]]
                                        find racks that take new devices, or those named, with the
                                        units they go into and what is left of the rack after them;
                                        --reserve keeps the units found first for them
  dcimsum reserve list | add | set | fill | end | export
                                        the units reserved for what is to come, and putting it in
                                        (dcimsum reserve -h for how)
  dcimsum move NAME... --rack R [--u N] [--bay 2/4] [--force] | --out
                                        move devices, all of them or none
  dcimsum delete NAME... [--with-cables] [--yes]
                                        delete devices, all of them or none, after asking
  dcimsum set NAME... | --rack R [--status S] [--role R] [--team T] [--tag T] [--untag T]
                    [--collect on|off] [--snmp on|off] [--serial-log on|off] [--bought DAY]
                    [--warranty DAY] [--contract TEXT] [--contract-number TEXT]
                    [--field KEY=VALUE]...
                                        change many devices at once
  dcimsum fields [add | set | order | remove]
                                        the custom fields of devices and racks, such as a cost
                                        center, and defining them (dcimsum fields -h for how);
                                        --field KEY=VALUE sets one with add, set and set-racks,
                                        and narrows devices, racks and what is made of them
  dcimsum warranty [TEXT] [--warranty-within DAYS] [--warranty-month YYYY-MM] [--warranty-ended]
                   [--support-ended] [--json]
                                        devices with the day they were bought, the end of their
                                        warranty, their support contract and their model's support
  dcimsum warranty --by-month [--json]  how many warranties end in each month of the year to come
  dcimsum models [TEXT] [--kind K] [--gaps] [--out FILE.csv|FILE.xlsx] [--json]
                                        the models devices are recorded with: height, weight, what
                                        one draws, how long it is supported, and what its devices
                                        lack; --library TEXT looks in the library of models instead
  dcimsum model MODEL [--maker M] [--json]
                                        all that is known of one model, with its ports
  dcimsum set-model MODEL [--maker M] [--height U] [--weight KG] [--watts W] [--inlets N]
                    [--end-of-sale DAY] [--end-of-support DAY] ...
                                        enter what a model is like, for all its devices at once
                                        (dcimsum set-model -h for all of it); none takes a value
                                        away, and --remove forgets the model
  dcimsum fill-model MODEL [--maker M] [--weight] [--other-weight] [--height] [--inlets] [--record]
                     [--dry-run] [--yes]
                                        put what is known of a model into the devices of it that
                                        lack it, after showing which
  dcimsum firmware [TEXT] [--part PART] [--differ] [--out FILE.csv|FILE.xlsx] [--json]
                                        the firmware versions there are of each model, how many
                                        devices have each, and the baseline
  dcimsum firmware devices | want | forget
                                        the devices with their versions, and setting the baseline of
                                        a model or taking it away (dcimsum firmware -h for how)
  dcimsum teams list | show | usage | add | set | give | delete
                                        the teams that racks and devices are of, what the devices of
                                        each drew over a month, and giving racks and devices to one
                                        (dcimsum teams -h for how)
  dcimsum energy [--month 2027-03 | --from M --to M] [--room R] [--json | --csv]
                                        the electricity of each month: what the devices drew, what
                                        the whole facility took, the PUE, the cost and the CO2; and
                                        typing in bills and choosing meters (dcimsum energy -h for
                                        how)
  dcimsum reliability [--month 2027-03 | --days N] [--room R | --team T] [--json | --csv]
                                        how dependable the devices were: availability against its
                                        target, MTTR, MTTA, MTBF and the longest outages; and the
                                        targets of places (dcimsum reliability -h for how)
  dcimsum rca list | suggest | add | show | sheet | set | cause | action | actions | done | analysis
                                        what went wrong, why, and what is done so that it does not
                                        come again: root cause analyses, each with a timeline that
                                        fills itself in (dcimsum rca -h for how)
  dcimsum spares list | add | set | take | put | moves | delete
                                        the spare parts kept in each room, and taking them out and
                                        putting them back (dcimsum spares -h for how)
  dcimsum rma list | parts | add | show | sheet | step | note | delete
                                        parts and devices that go back to their maker, from the
                                        statement to the day the old part has to be sent back
                                        (dcimsum rma -h for how)
  dcimsum disposals list | show | add | erase | finish | delete
                                        devices that leave, and what was done with their disks
                                        (dcimsum disposals -h for how)
  dcimsum pdu NAME [--json]             what is plugged into a PDU, against its rating and what it
                                        measures itself
  dcimsum power-chain [--room ROOM] [--rack RACK] [--json]
                                        the sources, panels, circuits and PDUs, what each carries
                                        against its rating and if another part fails, and what each
                                        rack has left of its budget
  dcimsum power-chain fail source|panel|circuit|pdu NAME | feeds DEVICE [--json]
                                        what goes dark when one part fails and the load that moves;
                                        or where a device's power comes from, cord by cord
  dcimsum power-chain units [--room ROOM] [--json]
                                        the UPSes, cooling units and room sensors with what each
                                        says: on battery, charge and minutes left, supply air, a
                                        leak, alarms, temperature, water, smoke
  dcimsum power-chain tie --room ROOM OBJECT DEVICE | OBJECT --none
                                        which device a UPS or cooling unit on the plan stands for
  dcimsum power-chain build --room ROOM --side A --side B --volts V --amps A [--dry-run]
                                        make a room's sources and panels, and a circuit and a PDU
                                        of each side for every rack, in one go
  dcimsum power-chain add | set | remove | plug
                                        record the sources, panels and circuits, and plug PDUs in
                                        (dcimsum power-chain add -h for how)
  dcimsum photos [TEXT] [--device NAME] [--rack NAME] [--room ROOM] [--out FOLDER] [--json]
                                        list the photos of racks and devices, the last one added
                                        first; --out saves them into a folder
  dcimsum add-photos FILE... --rack NAME [--room ROOM] | --device NAME [--caption TEXT]
                                        add PNG, JPEG or WebP files as photos of a rack or a device
  dcimsum set-photo ID --caption TEXT | --delete
                                        change the caption of a photo, or delete it
  dcimsum add-pictures FILE...          send PNG, JPEG or WebP files to put into a note or a report,
                                        and print the line of Markdown for each

Cables and addresses:
  dcimsum cables [TEXT] [--device NAME] [--rack NAME] [--room ROOM] [--open] [--json]
                                        list cables with both of their ends; --open those with one
                                        end on record
  dcimsum cable-map --room ROOM | --device NAME [--kind K] [--json]
                                        how many cables run between each switch and each rack
  dcimsum ports NAME [PORT] [--free] [--json]
                                        a device's ports: the cable on record beside what LLDP and
                                        the MAC tables of switches see, also for a switch nothing
                                        is collected from; with --free the empty ones too
  dcimsum macs NAME [TEXT] [--json]     the MAC addresses a switch has learned at its ports, and the
                                        devices that have them
  dcimsum trace NAME PORT | --cable CABLE [--json]
                                        follow a cable from a port through the patch panels to the
                                        port at its far end
  dcimsum labels [--cable C]... [--rack R]... [--device D]... [--template T]... [--size 50x25] [--qr]
                 [--copies N] [--lang en|ko]
                 --out FILE.html [--sheet] | --out FILE.zpl [--dpi N] [--font F] | --printer P
                                        labels to print for both ends of cables, racks and devices: on
                                        a page for a browser, in ZPL for a label printer, or on a
                                        printer of the server
  dcimsum label-templates [list|show|fields|save|delete] ...
                                        what stands on the labels (label-templates --help)
  dcimsum label-printers [list|save|delete] ...
                                        the label printers on the network (label-printers --help)
  dcimsum links [TEXT] [--device NAME] [--by lldp|mac] [--record [--kind K]] [--json]
                                        the links seen that have no cable on record, by LLDP or by
                                        the MAC tables of switches; --record records a cable for
                                        each, of the latter only with --by mac
  dcimsum networks [--json]             list the networks with how full each is
  dcimsum storage [--measure | --compact] [--json]
                                        what the data takes by kind, how fast it grows and what is
                                        left on the disk; --compact gives back what is free in the
                                        file of the database
  dcimsum servers [--json]              the servers of this installation, and which of them leads
  dcimsum addresses NETWORK [TEXT] [--conflicts] [--free] [--json]
                                        who has the addresses of a network; --free prints the
                                        first free one, outside the DHCP range

Access and changes:
  dcimsum credentials [--paused] [--release NAME [--device D]] [--json]
                                        list the credentials; --paused where the schedule stopped
                                        using one after refused sign-ins, --release uses it again
  dcimsum credentials uses NAME         the devices, rules and access paths that use one
  dcimsum credentials use NAME | --rules --for ssh|bmc|snmp|snmp_write --device D,D
                                        give devices a credential of their own, or have them follow
                                        the rules again
  dcimsum credentials try NAME --device D [--secret-file FILE]
                                        sign in to one device with it, or with another secret for it
  dcimsum credentials replace NAME --secret-file FILE [--device D]
                                        give it another secret; with --device only when that one
                                        takes it
  dcimsum stores list | add | set | read | remove
                                        the HashiCorp Vaults and OpenBaos that credentials have their
                                        secrets in (dcimsum stores -h for the flags)
  dcimsum gateways list | add | set | token | remove
                                        the programs in other networks that devices there are
                                        reached through, and the tokens they connect with
                                        (dcimsum gateways -h for the flags)
  dcimsum providers list | show | metadata
                                        the identity providers people sign in with, when their SAML
                                        certificates end, and dcimsum's own SAML metadata
  dcimsum snmp list | facts | walk | try | export | import | pick | unpick | remove
                                        say how to read an SNMP device that dcimsum has no list for,
                                        and look at what one answers (dcimsum snmp -h for the flags)
  dcimsum rules [RULE] [--json]         list the rules that give devices their credential, or the
                                        devices one matches and what each gets
  dcimsum audit [TEXT] [--user NAME] [--entity KIND] [--action WHAT] [--since 7d] [--limit N] [--json]
                                        what was changed and by whom, the newest first

Files in and out:
  dcimsum export [--room ROOM] [--no-pictures] [--out FILE]
                                        write the inventory, or one room, as a dcimsum file
  dcimsum export --format csv|xlsx|ssh-config|ansible [--room R] [--role R] [--tag T] [--out FILE]
                                        write the devices as a spreadsheet, or as hosts for ssh
                                        or Ansible
  dcimsum import FILE [--update] [--dry-run] [--create-missing] [--skip-problems]
                                        take in a dcimsum file, or a CSV or XLSX list of devices
                                        (with --sheet, --site, --room, --new-room-site and
                                        --map field=column; --skip-problems takes the rest when
                                        some rows cannot come over)
  dcimsum import-netbox URL [--token T] [--update] [--dry-run] [--create-missing] [--insecure]
                                        read a NetBox once and take in its sites, racks, devices,
                                        cables and addresses (NETBOX_TOKEN for the token;
                                        --skip-problems takes the rest when some cannot come over)
  dcimsum netbox list | add | set | preview | run | runs | report | remove
                                        follow a NetBox: read it again and again and take in what is
                                        new there (dcimsum netbox -h for the flags)
  dcimsum opendcim list | add | set | try | preview | import | remove
                                        take in an openDCIM's data centers, cabinets, devices and
                                        connections (dcimsum opendcim -h for the flags)
  dcimsum remove-example [--dry-run]    delete the example installation a first run started with

For other programs:
  dcimsum mcp [--read-only] [--tools PARTS] [--server URL]
                                        offer what dcimsum can do as tools to an MCP client, which
                                        starts this itself; --read-only only the tools that read,
                                        --tools only those about devices, racks, issues and
                                        so on (dcimsum mcp -h names the parts)

DCIMSUM_SERVER and DCIMSUM_TOKEN stand in for a saved sign-in. The token of a saved one is sent
only to the server it was made on.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is main with its inputs and outputs given, so that it can be tested.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, shell.Help(stderr, usage))
		return 2
	}
	var err error
	// What is printed goes where it may not fit, as into a file on a full disk: then the command failed, whatever it was.
	out := &printer{Writer: stdout}
	stdout = out
	switch args[0] {
	case "serve":
		err = serve(args[1:], stdout, stderr)
	case "service":
		err = serviceCmd(args[1:], stdout, stderr)
	case "gateway":
		err = gatewayCmd(args[1:], stdout, stderr)
	case "status":
		err = statusCmd(args[1:], stdout, stderr)
	case "setup":
		err = setupCmd(args[1:], stdin, stdout, stderr)
	case "backup":
		err = backupCmd(args[1:], stdout, stderr)
	case "restore":
		err = restoreCmd(args[1:], stdout, stderr)
	case "admin":
		err = adminCmd(args[1:], stdin, stdout, stderr)
	case "login":
		err = login(args[1:], stdin, stdout, stderr)
	case "second-step":
		err = secondCmd(args[1:], stdin, stdout, stderr)
	case "logout":
		err = logout(args[1:], stdout, stderr)
	case "devices":
		err = devicesCmd(args[1:], stdout, stderr)
	case "views":
		err = viewsCmd(args[1:], stdout, stderr)
	case "cable-map":
		err = cableMapCmd(args[1:], stdout, stderr)
	case "issues":
		err = issuesCmd(args[1:], stdout, stderr)
	case "metrics":
		err = metricsCmd(args[1:], stdout, stderr)
	case "monitor":
		err = monitorCmd(args[1:], stdout, stderr)
	case "events":
		err = eventsCmd(args[1:], stdout, stderr)
	case "timeline":
		err = timelineCmd(args[1:], stdout, stderr)
	case "forecast":
		err = forecastCmd(args[1:], stdout, stderr)
	case "check":
		err = checkCmd(args[1:], stdout, stderr)
	case "discover":
		err = discoverCmd(args[1:], stdout, stderr)
	case "alerts":
		err = alertsCmd(args[1:], stdin, stdout, stderr)
	case "limits":
		err = limitsCmd(args[1:], stdout, stderr)
	case "clusters":
		err = clustersCmd(args[1:], stdin, stdout, stderr)
	case "quiet":
		err = quietCmd(args[1:], stdout, stderr)
	case "checks":
		err = checksCmd(args[1:], stdout, stderr)
	case "work":
		err = workCmd(args[1:], stdout, stderr)
	case "ports":
		err = portsCmd(args[1:], stdout, stderr)
	case "macs":
		err = macsCmd(args[1:], stdout, stderr)
	case "links":
		err = linksCmd(args[1:], stdout, stderr)
	case "networks":
		err = networksCmd(args[1:], stdout, stderr)
	case "storage":
		err = storageCmd(args[1:], stdout, stderr)
	case "servers":
		err = serversCmd(args[1:], stdout, stderr)
	case "addresses":
		err = addressesCmd(args[1:], stdout, stderr)
	case "qr":
		err = qrCmd(args[1:], stdout, stderr)
	case "search":
		err = searchCmd(args[1:], stdout, stderr)
	case "compare":
		err = compareCmd(args[1:], stdout, stderr)
	case "device":
		err = deviceCmd(args[1:], stdout, stderr)
	case "drift":
		err = driftCmd(args[1:], stdout, stderr)
	case "credentials":
		err = credentialsCmd(args[1:], stdin, stdout, stderr)
	case "snmp":
		err = snmpCmd(args[1:], stdin, stdout, stderr)
	case "providers":
		err = providersCmd(args[1:], stdout, stderr)
	case "stores":
		err = storesCmd(args[1:], stdin, stdout, stderr)
	case "gateways":
		err = gatewaysCmd(args[1:], stdin, stdout, stderr)
	case "rules":
		err = rulesCmd(args[1:], stdout, stderr)
	case "audit":
		err = auditCmd(args[1:], stdout, stderr)
	case "collect":
		err = collectCmd(args[1:], stdout, stderr)
	case "rooms":
		err = roomsCmd(args[1:], stdout, stderr)
	case "set-room":
		err = setRoomCmd(args[1:], stdout, stderr)
	case "room-picture":
		err = roomPictureCmd(args[1:], stdout, stderr)
	case "plan":
		err = planCmd(args[1:], stdout, stderr)
	case "set-racks":
		err = setRacksCmd(args[1:], stdout, stderr)
	case "cables":
		err = cablesCmd(args[1:], stdout, stderr)
	case "trace":
		err = traceCmd(args[1:], stdout, stderr)
	case "labels":
		err = labelsCmd(args[1:], stdout, stderr)
	case "label-templates":
		err = labelTemplatesCmd(args[1:], stdout, stderr)
	case "label-printers":
		err = labelPrintersCmd(args[1:], stdout, stderr)
	case "photos":
		err = photosCmd(args[1:], stdout, stderr)
	case "add-photos":
		err = addPhotosCmd(args[1:], stdout, stderr)
	case "set-photo":
		err = setPhotoCmd(args[1:], stdout, stderr)
	case "add-pictures":
		err = addPicturesCmd(args[1:], stdout, stderr)
	case "wall":
		err = wallCmd(args[1:], stdout, stderr)
	case "rack-metrics":
		err = rackMetricsCmd(args[1:], stdout, stderr)
	case "racks":
		err = racksCmd(args[1:], stdout, stderr)
	case "rack":
		err = rackCmd(args[1:], stdout, stderr)
	case "add":
		err = addCmd(args[1:], stdout, stderr)
	case "move":
		err = moveCmd(args[1:], stdout, stderr)
	case "delete":
		err = deleteCmd(args[1:], stdin, stdout, stderr)
	case "set":
		err = setCmd(args[1:], stdout, stderr)
	case "warranty":
		err = warrantyCmd(args[1:], stdout, stderr)
	case "fields":
		err = fieldsCmd(args[1:], stdout, stderr)
	case "firmware":
		err = firmwareCmd(args[1:], stdout, stderr)
	case "models":
		err = modelsCmd(args[1:], stdout, stderr)
	case "model":
		err = modelCmd(args[1:], stdout, stderr)
	case "set-model":
		err = setModelCmd(args[1:], stdout, stderr)
	case "fill-model":
		err = fillModelCmd(args[1:], stdin, stdout, stderr)
	case "energy":
		err = energyCmd(args[1:], stdout, stderr)
	case "reliability":
		err = reliabilityCmd(args[1:], stdout, stderr)
	case "teams":
		err = teamsCmd(args[1:], stdout, stderr)
	case "spares":
		err = sparesCmd(args[1:], stdout, stderr)
	case "rca":
		err = rcaCmd(args[1:], stdout, stderr)
	case "rma":
		err = rmaCmd(args[1:], stdout, stderr)
	case "disposals":
		err = disposalsCmd(args[1:], stdin, stdout, stderr)
	case "space":
		err = spaceCmd(args[1:], stdout, stderr)
	case "reserve":
		err = reserveCmd(args[1:], stdout, stderr)
	case "add-racks":
		err = addRacksCmd(args[1:], stdout, stderr)
	case "copy-rack":
		err = copyRackCmd(args[1:], stdout, stderr)
	case "pdu":
		err = pduCmd(args[1:], stdout, stderr)
	case "power-chain":
		err = chainCmd(args[1:], stdout, stderr)
	case "power":
		err = powerCmd(args[1:], stdin, stdout, stderr)
	case "boot":
		err = bootCmd(args[1:], stdin, stdout, stderr)
	case "console":
		err = consoleCmd(args[1:], stdin, stdout, stderr)
	case "screen":
		err = screenCmd(args[1:], stdin, stdout, stderr)
	case "identify":
		err = identifyCmd(args[1:], stdin, stdout, stderr)
	case "export":
		err = exportCmd(args[1:], stdout, stderr)
	case "import":
		err = importCmd(args[1:], stdout, stderr)
	case "netbox":
		err = netboxCmd(args[1:], stdin, stdout, stderr)
	case "import-netbox":
		err = importNetBoxCmd(args[1:], stdout, stderr)
	case "opendcim":
		err = opendcimCmd(args[1:], stdin, stdout, stderr)
	case "remove-example":
		err = removeExampleCmd(args[1:], stdout, stderr)
	case "mcp":
		err = mcpCmd(args[1:], stdin, stdout, stderr)
	case "openapi":
		// A word after it is a mistake, not a part to print: say so rather than print it all.
		if err = noWords(args, stderr); err == nil {
			var b []byte
			if b, err = api.Describe(); err == nil {
				_, err = stdout.Write(b)
			}
		}
	case "version", "--version", "-v":
		if err = noWords(args, stderr); err == nil {
			fmt.Fprintln(stdout, "dcimsum", version.String())
		}
	case "licenses":
		// In the program itself: the install script and the container image bring nothing else along.
		if err = noWords(args, stderr); err == nil {
			_, err = io.WriteString(stdout, dcimsum.License+"\n"+dcimsum.Notices)
		}
	case "help", "-h", "--help":
		fmt.Fprint(stdout, shell.Help(stdout, usage))
	default:
		fmt.Fprintf(stderr, "dcimsum: there is no command %q\n\n%s", args[0], shell.Help(stderr, usage))
		return 2
	}
	if err == nil {
		err = out.err
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(stderr, "dcimsum:", err)
		return 1
	}
	return 0
}

// printer keeps the first error of what was printed.
type printer struct {
	io.Writer
	err error
}

func (p *printer) Write(b []byte) (int, error) {
	n, err := p.Writer.Write(b)
	if p.err == nil {
		p.err = err
	}
	return n, err
}

// To is where it writes, for what goes by whether that is a terminal (internal/shell).
func (p *printer) To() io.Writer { return p.Writer }

var _ interface{ To() io.Writer } = (*printer)(nil)

// fileOf is the file or the terminal that is printed to, nil when it is neither.
func fileOf(w io.Writer) *os.File {
	if p, ok := w.(*printer); ok {
		w = p.Writer
	}
	f, _ := w.(*os.File)
	return f
}

// serve runs the server until it gets SIGINT or SIGTERM.
func serve(args []string, stdout, stderr io.Writer) error {
	c, err := config.Parse(args, os.Environ(), stderr)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := app.Logger(c, stderr)
	// Also for what is said deeper in, where no logger is handed down.
	slog.SetDefault(log)
	return app.Run(ctx, c, log, stdout)
}

// home is where the server keeps what is its own, for the commands that work on it directly.
type home struct {
	c config.Config
}

// dataFlag reads --data for the commands other than serve, from the environment too.
func dataFlag(fs *flag.FlagSet, to *string) {
	data := config.DefaultData()
	if d := os.Getenv("DCIMSUM_DATA"); d != "" {
		data = d
	}
	fs.StringVar(to, "data", data, "the data folder")
}

// homeFlags reads --data, --database-url-file and --secret-key-file, as the server does.
func homeFlags(fs *flag.FlagSet) *home {
	h := &home{c: config.Config{DatabaseURL: os.Getenv("DCIMSUM_DATABASE_URL"), SecretKey: os.Getenv("DCIMSUM_SECRET_KEY")}}
	dataFlag(fs, &h.c.Data)
	fs.StringVar(&h.c.DatabaseURLFile, "database-url-file", os.Getenv("DCIMSUM_DATABASE_URL_FILE"), "file with the database's address, when the server has one")
	fs.StringVar(&h.c.SecretKeyFile, "secret-key-file", os.Getenv("DCIMSUM_SECRET_KEY_FILE"), "file with the secret key, when the server has it elsewhere than in the data folder")
	return h
}

// key is where the secret key is when nothing gives another one.
func (h *home) key() string { return filepath.Join(h.c.Data, "secret.key") }

// openStore opens the database, for a command that writes to it: these commands must not make a
// new empty one in the wrong place, and do not bring its schema up to date (the server does, when it
// starts), so they refuse a database of another schema.
func openStore(ctx context.Context, h *home) (*store.Store, error) {
	st, err := openAsIs(ctx, h)
	if err != nil {
		return nil, err
	}
	if err := st.CheckSchema(ctx); err != nil {
		st.Close()
		return nil, err
	}
	return st, nil
}

// openAsIs opens the database as it is: a backup copies a database of any schema and changes
// nothing in it.
func openAsIs(ctx context.Context, h *home) (*store.Store, error) {
	where, err := app.Database(&h.c)
	if err == nil {
		err = app.CheckDatabase(h.c.Data, where)
	}
	if err != nil {
		return nil, err
	}
	if store.KindOf(where) == store.SQLite && !exists(where) {
		return nil, fmt.Errorf("there is no dcimsum database in %s (give the data folder with --data, or the address of a database on a server with --database-url-file)", h.c.Data)
	}
	st, err := store.OpenAsIs(ctx, where)
	if err != nil {
		return nil, fmt.Errorf("the database at %s: %w", store.Shown(where), err)
	}
	if st.Kind() == store.SQLite {
		return st, nil
	}
	if v, err := st.SchemaVersion(ctx); err != nil || v == 0 {
		st.Close()
		return nil, cmp.Or(err, fmt.Errorf("the database at %s has nothing of dcimsum's in it; a server makes its tables when it starts", store.Shown(where)))
	}
	return st, nil
}

// alone takes the data folder, and a database on a server, for a command that must not run beside a
// server that uses them. The function it returns lets go; st is nil for the folder alone.
func alone(ctx context.Context, h *home, st *store.Store) (func(), error) {
	release, err := app.LockDataFolder(h.c.Data)
	if err != nil || st == nil || st.Kind() == store.SQLite {
		return release, err
	}
	let, err := st.Alone(ctx)
	if err != nil {
		release()
		return nil, running(err)
	}
	return func() { let(); release() }, nil
}

// running says that a server is at work, and which when the database knows.
func running(err error) error {
	if errors.Is(err, store.ErrHeld) && !errors.As(err, new(*store.HeldError)) {
		return app.ErrServerRunning
	}
	return err
}

// backupCmd writes a copy of the database.
func backupCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum backup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	h := homeFlags(fs)
	out := fs.String("out", "", "the file to write (default: backups/dcimsum-<time>.db in the data folder)")
	light := fs.Bool("no-readings", false, "leave out what the graphs are drawn of, which is nearly all of a large database")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	ctx := context.Background()
	st, err := openAsIs(ctx, h)
	if err != nil {
		return err
	}
	defer st.Close()
	dest := *out
	if dest != "" {
		var without []string
		if *light {
			without = store.Readings
		}
		err = st.Backup(ctx, dest, without...)
	} else {
		dest, err = backup.Make(ctx, st, h.c.Data, backup.Kind{Light: *light})
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, dest)
	// The stored secrets open only with the key, which is a file of its own: said here, where the
	// copy is made, and not on the day it is put back on a new server.
	_, where, _ := app.GivenKey(&h.c)
	fmt.Fprintf(stderr, "The credentials' secrets in it open with %s, which is not in the copy.\n", cmp.Or(where, h.key()))
	return nil
}

// restoreCmd puts a copy made by a backup in the place of the database, with the server stopped.
func restoreCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	h := homeFlags(fs)
	backupKey := fs.String("backup-key-file", "", "the `file` with the secret key that the backup's secrets are sealed with, when that is not the one in use now")
	toFile := fs.Bool("to-file", false, "into an SQLite file in the data folder, for a server that kept its data on a database server until now")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	switch {
	case len(names) == 0:
		return noFileToRestore(h.c.Data)
	case len(names) > 1:
		return fmt.Errorf("restore takes one file; %q is one more", names[1])
	}
	src := names[0]
	// The name alone does for one in the folder backups are kept in, as the page lists them: also in
	// a folder that this user cannot look into, as the home of who runs it as the service's user.
	if !exists(src) && filepath.Base(src) == src {
		if in := filepath.Join(h.c.Data, backup.Folder, src); exists(in) {
			src = in
		}
	}
	if !exists(src) {
		return fmt.Errorf("there is no file %s", src)
	}
	// A new server's folder may not be there yet.
	if err := app.MakeDataFolder(h.c.Data); err != nil {
		return fmt.Errorf("making the data folder: %w", err)
	}
	ctx := context.Background()
	release, err := alone(ctx, h, nil)
	if err != nil {
		return err
	}
	defer release()
	where, err := app.Database(&h.c)
	if err == nil && !*toFile {
		err = app.CheckDatabase(h.c.Data, where)
	}
	if err != nil {
		return err
	}
	if *toFile {
		if where = filepath.Join(h.c.Data, "dcimsum.db"); h.c.DatabaseURL != "" || h.c.DatabaseURLFile != "" {
			return errors.New("--to-file and the address of a database on a server both say where to: give one of them")
		}
	}
	done, err := backup.Restore(ctx, src, h.c.Data, where, "command line ("+currentUser()+")")
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", running(err))
	}
	fmt.Fprintf(stdout, "%s is the database now, with %s.\n", src, count(done.Devices, "device"))
	if done.Before != "" {
		fmt.Fprintf(stdout, "The one that was there is kept as %s.\n", done.Before)
	}
	fmt.Fprintln(stdout, "Everyone signs in again once the server is started. Users, passwords and API tokens are as they were when the copy was made: what was revoked since has to be revoked again.")
	// Said now and not by the server at its start: the old key is where the old server is.
	st, err := store.OpenAsIs(ctx, where)
	if err != nil {
		return err
	}
	defer st.Close()
	key, _, err := app.GivenKey(&h.c)
	opens := false
	if err == nil {
		opens, err = app.SecretsOpen(ctx, st, h.c.Data, key)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Whether the secret key opens its credentials could not be told: %v\n", err)
	} else if !opens && *backupKey != "" {
		n, err := app.OpenWith(ctx, st, &h.c, *backupKey)
		if err != nil {
			return fmt.Errorf("the backup is put back, and its secrets are not sealed with this server's key: %w", err)
		}
		fmt.Fprintf(stdout, "%s sealed with this server's key.\n", count(n, "secret"))
	} else if n, from := withOldKey(ctx, st, h, opens); from != "" {
		fmt.Fprintf(stdout, "%s opened with %s and sealed with this server's key.\n", count(n, "secret"), from)
	} else if !opens {
		fmt.Fprintf(stderr, "Its credentials were sealed with another secret key. Before you start the server, put the secret.key that was beside the\n"+
			"database at %s (or give it with --secret-key-file or DCIMSUM_SECRET_KEY), or restore again with it in --backup-key-file.\n"+
			"If that key is lost, run dcimsum admin forget-secrets.\n", h.key())
	}
	return nil
}

// withOldKey seals the secrets of a backup from before the key was changed with the one in use, when one of
// the keys that dcimsum kept opens them.
func withOldKey(ctx context.Context, st *store.Store, h *home, opens bool) (n int64, from string) {
	if opens {
		return 0, ""
	}
	for _, f := range app.OldKeys(h.c.Data) {
		if n, err := app.OpenWith(ctx, st, &h.c, f); err == nil {
			return n, f
		}
	}
	return 0, ""
}

// noFileToRestore is the answer to a restore without a file: the files there are to choose from.
func noFileToRestore(data string) error {
	files, err := backup.List(data)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("restore takes the file to put back; there is none in %s", filepath.Join(data, backup.Folder))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "restore takes the file to put back. In %s there are:", filepath.Join(data, backup.Folder))
	for _, f := range files {
		fmt.Fprintf(&b, "\n  %s  %s", f.Name, f.At.Local().Format("2006-01-02 15:04:05"))
	}
	return errors.New(b.String())
}

// exists tells whether there is something at a path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// count is a number of things in words.
func count(n int64, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// changeKey seals every stored secret with a new secret key.
func changeKey(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum admin change-key", flag.ContinueOnError)
	fs.SetOutput(stderr)
	h := homeFlags(fs)
	next := fs.String("new-key-file", "", "the `file` the new key goes into, or that has it already, for a key that is not the one in the data folder")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	ctx := context.Background()
	st, err := openStore(ctx, h)
	if err != nil {
		return err
	}
	defer st.Close()
	release, err := alone(ctx, h, st)
	if err != nil {
		return err
	}
	defer release()
	done, err := app.ChangeKey(ctx, st, &h.c, *next, "command line ("+currentUser()+")")
	if err != nil {
		return fmt.Errorf("the key is as it was: %w", err)
	}
	if done.Finished {
		fmt.Fprintf(stdout, "A change of the key that was cut off is finished now: the new key is in %s. No other was made.\n", done.Key)
	} else {
		fmt.Fprintf(stdout, "%s sealed with a new key, which is in %s.\n", count(done.Secrets, "secret"), done.Key)
	}
	if done.Old != "" {
		fmt.Fprintf(stdout, "The one before is in %s: a backup made until now needs it, and restore finds it there.\n", done.Old)
	} else {
		fmt.Fprintln(stdout, "Give it to every server in place of the one before, which a backup made until now needs (restore --backup-key-file).")
	}
	return nil
}

// forgetSecrets empties every credential's stored secret and keeps a check for the key there is
// now, so that a server whose secret key is lost starts again. The credentials stay, with their
// names, kinds and users, and each needs its secret typed in again.
func forgetSecrets(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum admin forget-secrets", flag.ContinueOnError)
	fs.SetOutput(stderr)
	h := homeFlags(fs)
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	ctx := context.Background()
	st, err := openStore(ctx, h)
	if err != nil {
		return err
	}
	defer st.Close()
	// Not beside a running server: it keeps the key it started with, would seal the secrets
	// given again with that key and not the one written here, and they would be lost at its
	// next start.
	release, err := alone(ctx, h, st)
	if err != nil {
		return err
	}
	defer release()
	// The key the server will start with: the one in the environment, or the file, made new
	// when it is gone.
	key, _, err := app.GivenKey(&h.c)
	if err != nil {
		return err
	}
	v, err := vault.Load(h.key(), key)
	if err != nil {
		return err
	}
	// Made by root for a server that runs as another user, it has to be that user's.
	backup.LikeOwner(h.key(), h.c.Data)
	var n store.Forgotten
	err = st.Write(ctx, func(tx *sql.Tx) (err error) {
		if n, err = st.ForgetSecrets(ctx, tx); err != nil {
			return err
		}
		if err := app.SaveKeyCheck(ctx, st, v, tx); err != nil {
			return err
		}
		return st.AddAudit(ctx, tx, &model.AuditEntry{Action: "credential.forget_secrets", Entity: "credential",
			Summary: fmt.Sprintf("%d secrets emptied", n.All()), Actor: "command line (" + currentUser() + ")"})
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%d credentials have no secret now; give each its secret again on the access page.\n", n.Credentials)
	if n.Channels > 0 {
		fmt.Fprintf(stdout, "%d alert channels have no address or secret now; give each its own again on the alerts page.\n", n.Channels)
	}
	if n.Providers > 0 {
		fmt.Fprintf(stdout, "%d identity providers have no secret now; give each its own again on the users page.\n", n.Providers)
	}
	if n.Clusters > 0 {
		fmt.Fprintf(stdout, "%d clusters have no token or password now; give each its own again on the clusters page.\n", n.Clusters)
	}
	if n.NetBoxes > 0 {
		fmt.Fprintf(stdout, "%d NetBoxes have no token now; give each its own again on the import and export page.\n", n.NetBoxes)
	}
	if n.OpenDCIMs > 0 {
		fmt.Fprintf(stdout, "%d openDCIMs have no key or password now; give each its own again on the import and export page.\n", n.OpenDCIMs)
	}
	if n.Stores > 0 {
		fmt.Fprintf(stdout, "%d secret stores have no token now; give each its own again on the access page.\n", n.Stores)
	}
	if n.SecondSteps > 0 {
		fmt.Fprintf(stdout, "%d users sign in with their password alone now; each can turn the second step on again on their account page.\n", n.SecondSteps)
	}
	return nil
}

// noWords is nil when a command that takes nothing, like version, was given nothing after it.
// -h is the help, which for these is a line of the usage.
func noWords(args []string, stderr io.Writer) error {
	if len(args) < 2 {
		return nil
	}
	switch args[1] {
	case "-h", "-help", "--help":
		fmt.Fprintf(stderr, "Usage: dcimsum %s\n", args[0])
		return flag.ErrHelp
	}
	return fmt.Errorf("%s takes nothing after it; %q is one more word (dcimsum help lists the commands)", args[0], args[1])
}

// adminUsage is the part of the usage on admin, for "dcimsum admin -h".
const adminUsage = `Usage:
  dcimsum admin reset-password USER [--data DIR]
                                        set a user's password; it is read from the terminal or stdin
  dcimsum admin reset-second-step USER [--data DIR]
                                        let a user sign in with their password alone, when their
                                        phone and their recovery codes are gone
  dcimsum admin change-key [--data DIR] [--new-key-file FILE]
                                        seal every stored secret with a new secret key, as when the
                                        one in use was seen by someone; with the server stopped
  dcimsum admin forget-secrets [--data DIR]
                                        empty every stored secret (of the credentials, the alert
                                        channels, the identity providers, the clusters, the
                                        NetBoxes and the openDCIMs), when the secret key they were
                                        sealed with is lost; with the server stopped
`

// adminCmd is the admin commands that work on the data folder directly, for when nobody can
// sign in.
func adminCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "forget-secrets" {
		return forgetSecrets(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "change-key" {
		return changeKey(args[1:], stdout, stderr)
	}
	// Help asked for is the help, as "dcimsum -h" is, not a mistake.
	if len(args) > 0 && (args[0] == "-h" || args[0] == "-help" || args[0] == "--help" || args[0] == "help") {
		fmt.Fprint(stdout, adminUsage)
		return nil
	}
	if len(args) > 0 && args[0] == "reset-second-step" {
		return resetSecond(args[1:], stdout, stderr)
	}
	if len(args) == 0 || args[0] != "reset-password" {
		return errors.New("admin takes: reset-password USER, reset-second-step USER, change-key or forget-secrets (dcimsum admin -h says more)")
	}
	fs := flag.NewFlagSet("dcimsum admin reset-password", flag.ContinueOnError)
	fs.SetOutput(stderr)
	h := homeFlags(fs)
	// The user's name may come before or after the flags.
	names, err := parseFlags(fs, args[1:])
	if err != nil {
		return err
	}
	switch {
	case len(names) == 0:
		return errors.New("reset-password takes the user's name")
	case len(names) > 1:
		return fmt.Errorf("reset-password takes one user's name; %q is one more", names[1])
	}
	name := names[0]
	pw, err := readPassword(stdin, stderr)
	if err != nil {
		return err
	}
	if err := auth.CheckPassword(pw); err != nil {
		return err
	}
	hash, err := auth.HashPassword("", pw)
	if err != nil {
		return err
	}
	ctx := context.Background()
	st, err := openStore(ctx, h)
	if err != nil {
		return err
	}
	defer st.Close()
	u, err := st.UserByName(ctx, st.Read(), name)
	if err != nil {
		return fmt.Errorf("there is no user %q", name)
	}
	if u.ProviderID != nil {
		return fmt.Errorf("%s signs in with an identity provider and has no password here", u.Username)
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		// Every session of the user ends and every token of theirs is revoked: whoever had the
		// old password is out, with any token they made with it.
		if err := st.SetPassword(ctx, tx, u.ID, hash, ""); err != nil {
			return err
		}
		return st.AddAudit(ctx, tx, auditEntry(u.ID, u.Username))
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "The password of %s is set; their sign-ins have ended and their API tokens are revoked.\n", u.Username)
	if on, err := hasSecond(ctx, st, u.ID); err == nil && on {
		fmt.Fprintf(stdout, "Signing in takes a code from their phone too; dcimsum admin reset-second-step %s takes that away.\n", u.Username)
	}
	return nil
}

// hasSecond is whether a user has a second step that is on.
func hasSecond(ctx context.Context, st *store.Store, user int64) (bool, error) {
	row, err := st.GetSecondStep(ctx, st.Read(), user)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil && row.OnSince != nil, err
}

// resetSecond takes a user's second step away, for whoever has neither their phone nor a recovery code. It needs no
// secret key and no server.
func resetSecond(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum admin reset-second-step", flag.ContinueOnError)
	fs.SetOutput(stderr)
	h := homeFlags(fs)
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("reset-second-step takes one user's name")
	}
	ctx := context.Background()
	st, err := openStore(ctx, h)
	if err != nil {
		return err
	}
	defer st.Close()
	u, err := st.UserByName(ctx, st.Read(), names[0])
	if err != nil {
		return fmt.Errorf("there is no user %q", names[0])
	}
	on := false
	err = st.Write(ctx, func(tx *sql.Tx) (err error) {
		if on, err = st.EndSecondStep(ctx, tx, u.ID); err != nil || !on {
			return err
		}
		// Whoever has the phone may be signed in with it.
		if err := st.EndSessions(ctx, tx, u.ID, ""); err != nil {
			return err
		}
		return st.AddAudit(ctx, tx, &model.AuditEntry{Action: "user.second_step_reset", Entity: "user", EntityID: &u.ID, Summary: u.Username,
			Actor: "command line (" + currentUser() + ")"})
	})
	if err != nil {
		return err
	}
	if !on {
		return fmt.Errorf("%s has no second step", u.Username)
	}
	fmt.Fprintf(stdout, "%s signs in with the password alone now; their sign-ins have ended.\n", u.Username)
	return nil
}

// readPassword reads a new password: twice without echo from a terminal, or one line from a
// pipe for scripts.
func readPassword(stdin io.Reader, stderr io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(stderr, "New password: ")
		a, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		fmt.Fprint(stderr, "Again: ")
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		if string(a) != string(b) {
			return "", errors.New("the two passwords differ")
		}
		return string(a), nil
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// auditEntry records a password set from the command line.
func auditEntry(userID int64, name string) *model.AuditEntry {
	return &model.AuditEntry{Action: "user.password", Entity: "user", EntityID: &userID, Summary: name,
		Actor: "command line (" + currentUser() + ")"}
}

// currentUser is the system user running the command, for the audit log.
func currentUser() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return "unknown"
}
