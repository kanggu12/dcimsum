# Contributing to dcimsum

dcimsum signs in to servers and BMCs with other people's passwords and can turn machines off, so a change comes with a
test showing what it does and what it still refuses. None of it needs a server room: the tests run on recorded answers,
made-up BMCs, switches and PDUs, and real OpenSSH servers in throwaway containers.

- [Ways to help](#ways-to-help)
- [How the pieces fit](#how-the-pieces-fit)
- [Build and try it](#build-and-try-it)
- [Run the tests](#run-the-tests)
- [Make a change](#make-a-change)
- [Release](#release)
- [Style](#style)
- [Report a problem](#report-a-problem)

## Ways to help

- **Try it on your equipment.** A server, BMC, switch or PDU that is read wrong or not at all is the most useful report
  there is, with [what the device answered](../docs/collection.md#when-a-device-is-read-wrong).
- **A fact it should know.** What a command or a BMC tells that dcimsum does not read yet ([a new
  fact](#make-a-change)).
- **Another sign-in.** An OpenID Connect or SAML provider or a directory that needs a setting the [guide](../docs/sign-in.md)
  does not have.
- **Docs.** If something made you stop and search, add what you were looking for.

## How the pieces fit

dcimsum is one Go binary, `cmd/dcimsum`: the server, the commands that work on its data folder or put it on a machine,
and a command line client of its API. [Architecture](../docs/architecture.md) says what the parts do and why they are
so. This is where they are.

| Folder | What it is |
|:---|:---|
| `internal/app` | Puts the server together and runs it: the database, the key, the settings, the jobs, HTTP. |
| `internal/config` | How the server is started: flags, `DCIMSUM_` variables, the default data folder. |
| `internal/service` | The systemd services of the server and of a gateway: the units, and the steps of `dcimsum service install`, `gateway install` and the removals. `servicetest` is a machine to try them on that is a folder. |
| `internal/shell` | Commands written so that they can be pasted into a shell. |
| `internal/store` | The database. `migrations/` brings one up to date, a numbered file at a time for each kind. The SQL is written once, for SQLite, and `dialect` puts it into the words of PostgreSQL and MySQL. `storetest` has the tests run on any of them. |
| `internal/model` | The things dcimsum keeps: sites, rooms, racks, devices, cables, credentials and the rest. |
| `internal/api` | The HTTP API. The web pages use it and nothing else, so everything they do is in it. `api/openapi.json` describes it. |
| `internal/mcp` | The same operations as tools for agents and editors, over the Model Context Protocol. Every tool is made of requests to the API. |
| `internal/auth` | Sign-in, sessions, API tokens and roles. |
| `internal/sso` | Sign-in with a directory (LDAP), an OpenID Connect or a SAML provider. `ssotest` has made-up ones for the tests. |
| `internal/outbound`, `internal/bound` | What is asked of addresses that people type in: which are refused, and how much of an answer is read. |
| `internal/vault` | Seals credentials with `secret.key`, which lives beside the database and not in it. |
| `internal/secretstore` | Reads the secrets that credentials have in a HashiCorp Vault or an OpenBao, and keeps them in memory. |
| `internal/collect` | Collection over SSH: `sshx` connects, through jump hosts too; `probe` is the script that runs on a device; `parse` turns its output into facts. Host keys and BMC certificates are trusted on first use. |
| `internal/gateway` | The connections of the gateways and what goes over them. `site` is the program in the other network: where it may go, the readings that it makes itself, and what it keeps while the line is cut. |
| `internal/hw` | Reading BMCs: `redfish`, `ipmi`, and what both share in `bmc`. |
| `internal/signs` | What the lines of a BMC's or a kernel's log are signs of: which part, and how bad. |
| `internal/snmp` | Reading switches, PDUs, UPSes, cooling units and room sensors over SNMP, by the makers' lists or by a definition, and switching PDU outlets. |
| `internal/catalog` | The models of many makers, their heights, weights and ports, and how the names that machines say are matched to them. |
| `internal/discover` | The look around a network for SSH servers and BMCs. |
| `internal/clusters` | What Kubernetes, Slurm and Prometheus say of the machines, put on the devices they are. |
| `internal/health`, `internal/alerts` | What is wrong with a device, and telling people of it: messengers, mail, webhooks, and tickets in a Jira or a ServiceNow. `internal/alerts/alertstest` has those two for tests. |
| `internal/ical` | Writes the maintenance windows and work orders as a calendar (RFC 5545). |
| `internal/metrics` | The readings kept over time, for the graphs and the CSV. |
| `internal/plandraw`, `internal/elevation`, `internal/picture` | The floor plan and the racks drawn as pictures, the background picture of a room, and the photos, with what is not the picture taken out. |
| `internal/console` | The consoles open on devices: who looks, who types, what was printed last, and when one ends. |
| `internal/kvm` | The graphical consoles: a BMC's screen passed on to the browser in VNC's protocol, which the server signs in to itself. |
| `internal/qr` | The QR code of a page, for a terminal and as a file. `web/src/lib/qr.ts` makes the same ones in the browser. |
| `internal/labels` | Labels to print for cables, racks and devices, drawn to a size in millimeters. |
| `internal/backup` | Copies of the database, daily and by hand, and putting one back. |
| `internal/facts` | The list of everything collection finds, with each fact's kind and meaning. |
| `internal/drift` | Where what people recorded and what collection saw disagree, devices unlike the others of their kind, and a few devices beside each other. |
| `internal/importer` | dcimsum's own JSON file in and out, tables, NetBox and openDCIM. |
| `internal/peers` | What several servers on one database have to do with each other: who leads, and what is passed on. |
| `internal/netboxes` | The NetBoxes that are followed: when each is read, and the job that takes in what changed. |
| `internal/jobs`, `internal/events` | Long work outside the request that asks for it, and telling open pages what changed. |
| `internal/example` | What the machines of the example say of themselves, made up from their names and the time. |
| `internal/settings` | What an admin can set for the whole installation. |
| `internal/pretend` | Machines that are not there, for the tests: SSH servers and BMCs that answer as they are told. |
| `internal/webui` | Serves the built pages, which `web/` makes. |
| `web` | The web app: React and TypeScript, built with Vite. Its API types are generated from `api/openapi.json`. |
| `cmd/dcimsum-demo`, `web/demo` | [The demo](../docs/architecture.md#the-demo): the server compiled for a browser, what carries the requests of the pages to it, and what puts the site together. What a browser has not is in the files ending in `_js.go`. |
| `examples` | The example installation a first run can start with. |
| `deploy` | The Helm chart, a Compose file with PostgreSQL, and the Grafana dashboard, one file that the chart has in it too. |
| `lab` | Pretend equipment in Docker (a jump host, Redfish and IPMI BMCs, a switch, PDUs, UPSes, cooling units and room sensors of many makers, a BMC's screen and a Slurm cluster) for tests and for trying dcimsum out. |
| `test` | Tests of the whole: the first run through the API, the installer, the systemd service, screenshots of the pages. |

## Build and try it

You need Docker, which brings Go and Node.js in its containers.

```sh
git clone https://github.com/kanggu12/dcimsum && cd dcimsum
docker build -t dcimsum:dev .                         # the web pages, the binary and the image
docker run --rm -p 127.0.0.1:8740:8740 dcimsum:dev    # a server that is gone with its data when it stops
```

The example data center of the first run fills every page. [The lab](../lab/README.md) has pretend equipment to collect
from.

## Run the tests

Every Go test and every run of the server goes through `scripts/throwaway.sh`, which runs a command on a copy of the
repository in a container that is gone after: the server writes in its data folder and the tests delete what they make,
and a fault in either then reaches nothing but the copy.

```sh
scripts/web.sh build                        # the web pages, which the tests in a browser need in the binary
scripts/throwaway.sh                        # every Go test, with the race detector
scripts/throwaway.sh go test ./internal/store/...
scripts/dbtest.sh postgres:18-alpine        # the Go tests with the data in PostgreSQL, MySQL or MariaDB
scripts/throwaway.sh sh test/smoke.sh       # a new server's first run, through the API
scripts/sshtest.sh                          # collection against real OpenSSH servers, through a jump host
scripts/ssotest.sh                          # sign-in against a real Keycloak, SimpleSAMLphp, OpenLDAP and Samba domain
scripts/vaulttest.sh                        # secrets read from a real HashiCorp Vault and a real OpenBao
scripts/messengertest.sh                    # alerts to a real ntfy and a real Mattermost
scripts/jiratest.sh                         # tickets in a real Jira Data Center, with a license for tests from Atlassian
scripts/clustertest.sh                      # the cluster readers against a real Slurm, Prometheus and Kubernetes (kind)
scripts/web.sh check                        # type-check, lint and test the web app
scripts/flows.sh out                        # what a person does on the pages, in a browser
scripts/e2e.sh out                          # the first run to a collection, in a browser, against the lab
scripts/shots.sh out                        # every page photographed and measured; WIDTHS=360,1280 takes only those widths
scripts/chart.sh                            # the Helm chart, with several versions of Helm
test/gateway.sh dcimsum:ci                  # a gateway from that image, with the commands of its guide
test/helm.sh dcimsum:ci                     # the chart on a kind cluster of yours that has this image loaded
test/operators.sh dcimsum:ci                # the same with CloudNativePG and the Gateway API
scripts/load.sh                             # bursts, a full disk and a crash, on a machine with 1 GiB
scripts/ha.sh postgres                      # three servers on three database servers, some of which end while changes are stored
scripts/scale.sh                            # how long every read takes with 20,000 servers in 800 racks
scripts/demo.sh site                        # the demo's site, into the folder site
scripts/demotest.sh site out                # every page of it in a browser, and what a visitor does there
```

The tests that need the lab, real SSH servers, a NetBox or an openDCIM are built with the tags `lab`, `ssh`, `netbox`
and `opendcim`; the first lines of each such test file say how to run it, and [lab/README.md](../lab/README.md) how to
start the lab.

`test/service.sh` installs and removes the services of the server and of a gateway on a real systemd. It changes the machine it runs on, so it is for
CI's runners and refuses to run anywhere else.

`make check` is the first job of CI: gofmt, `go mod tidy`, `go vet`, staticcheck, shellcheck, the Go tests and the web
app's. With Go, Node.js and shellcheck in a container of your own, `scripts/throwaway.sh` runs it there:

```sh
IMAGE=your-image-with-go-node-and-shellcheck scripts/throwaway.sh make check
```

`make build` puts the binary in `dist/`.

## Make a change

- **A change to the API** is followed by `scripts/gen-api.sh`, which writes `api/openapi.json` from what the server
  declares, and `scripts/web.sh build`, which makes the web app's types from it. A test fails while the file and the
  server differ.
- **A change to the database** is a new file in `internal/store/migrations` with the next number. A released file does
  not change: databases out there are already past it.
- **A new fact** goes into the list in `internal/facts`, and into the section of `internal/collect/parse` or the BMC
  reader that finds it, with the device output that shows it as a test case.
- **New device models** are added to the [device type library](https://github.com/netbox-community/devicetype-library)
  they come from. `scripts/devicetypes.sh`, with a newer commit of it, writes the list in the binary again.
- **Words on the pages** go into `web/src/i18n/areas`, in English and in Korean. A test checks that both have every
  word.
- **A new setting of the server** goes into `internal/config`, and into the table of
  [docs/running.md](../docs/running.md#settings).
- **A new dependency** has a license of the MIT, BSD, Apache-2.0, ISC or MPL-2.0 kind. `make notices` writes
  [docs/THIRD_PARTY_NOTICES.md](../docs/THIRD_PARTY_NOTICES.md) again, and CI fails while the file is out of date.

## Release

A release is a `## [X.Y.Z] - YYYY-MM-DD` section in `CHANGELOG.md` that opens with a sentence on what the release is,
`make badges`, which puts the release into the README's badge, the commands of the guides and the chart, a commit, and
an annotated `vX.Y.Z` tag on it once CI is green. The section is the release's notes: `.github/workflows/release.yml`
refuses a tag without one before it does anything else (`scripts/versions.sh vX.Y.Z` asks the same here). The workflow
builds the archives for x64 and arm64, the install script, the container image and the Helm chart, signs a record of
where each was built, puts the demo onto GitHub Pages, and then installs the release on x64 and on arm64 as people
would. `make snapshot` builds the same files in `dist/`. Versions follow [semantic versioning](https://semver.org/).

Where a part of it fails that has nothing to do with the release, `gh run rerun --failed RUN` goes on from there. What is
out by then is left as it is: the job that publishes puts out only what is missing, and the records, the chart and the
demo are jobs of their own. Those three can be started by hand as well, as long after as need be: `gh workflow run
records.yml --ref vX.Y.Z -f version=vX.Y.Z`, on the tag, as the record names the commit it runs on, and `gh workflow run
chart.yml -f version=vX.Y.Z` and `demo.yml`.

## Style

- Comment nearly every step, saying why it is there.
- Names of tests and cases are sentences about the behavior.
- Commits: a short subject in the imperative ("Keep a jump host's key per address"), then what was wrong, what changed
  and how it was checked.

By contributing you agree that your contribution is licensed under the [MIT License](../LICENSE), and to follow the
[code of conduct](CODE_OF_CONDUCT.md).

## Report a problem

- **A device that is read wrong, or something that does not work:** open an
  [issue](https://github.com/kanggu12/dcimsum/issues/new/choose); the forms ask for what helps to find it.
- **A larger change** (a new page, a new setting): open an issue first, so the behavior is agreed before the code.
- **A security problem:** report it privately, as [SECURITY.md](SECURITY.md) says.
