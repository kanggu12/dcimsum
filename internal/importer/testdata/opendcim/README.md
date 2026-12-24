# Recorded openDCIM answers

`answers.json` holds the answers openDCIM 26.01 gave to the requests the openDCIM reader makes,
keyed by the path and the query (the query sorted). `refusals.json` holds what it answered to
requests it did not let in or did not know: a wrong password and none (the web server's sign-in), a
wrong API key and none (openDCIM's own sign-in), a web server that asks for no sign-in, and a path
the API does not have. One answer was changed by hand after the recording: the reader came to ask
for the power panels' `MapDataCenterID`, `MapX1`, `MapX2`, `MapY1` and `MapY2` as well, and the
answer to `/powerpanel` has them as 0 for each panel, as `fill.sh` made the panels (off every
drawing) and as openDCIM keeps them, numbers like `ParentPanelID`. Nothing else was changed.

The openDCIM ran in throwaway containers made from this folder, on a Docker network of their own,
with nothing published on the machine that ran them:

- `Dockerfile`: php:8.3-apache with the PHP extensions openDCIM needs and the release tarball of the
  tag, checked against its SHA-256. Apache asks for a user name and password (`site.conf`, users
  `dcim`, the first administrator, and `reader`, who may only read).
- `compose.yaml`: the project `dcimsum-opendcim`. MariaDB 11.8; openDCIM 23.04 (`old`), whose
  installer makes the database; openDCIM 26.01 three times on that database: `web` with the web
  server's sign-in, `keys` with openDCIM's own (LDAP, so that the API takes API keys), and `open`
  with a web server that asks for nothing.
- `fill.sh`: installs and fills openDCIM through its own pages and API, as a person and a script
  would.

`attributes.json` is the answer to the list of devices with five custom attributes asked for by their
labels beside the fields the reader always asks for, and one more label that openDCIM does not have. The
attributes (Cost Center, a string; Leased, a checkbox; Installed, a date that all devices have; Grade, a
set; Rent, a number) and their values were written into openDCIM's tables `fac_DeviceCustomAttribute`
and `fac_DeviceCustomValue`, in the forms its pages take. But for them it is the answer in
`answers.json`.

openDCIM 26.01's installer cannot make a new database: its `create.sql` has
`PRIMARY KEY (ConnectorIDid)` for `fac_MediaConnectors`, which MariaDB refuses. The database is
therefore made by 23.04's installer and upgraded by 26.01's, which is how an openDCIM gets to 26.01.

The data is made up: two data centers, DC-North with the zones Hall A and Hall B (one row each,
cabinets A01 to A03 and B01 on the drawing, A03 numbered from the top, B01 facing the other way)
and DC-South with no zones (S01, S02, off the drawing); manufacturers and templates; servers, a
switch, a chassis with two blades, two patch panels, a storage array, three PDUs on three power
panels (breakers of 3, 1 and 2 poles), a device in the storage room and two devices of the same
name; network connections (one through the rear ports of both patch panels) and power connections.
The addresses are from 10.0.0.0/8.

To make the answers again (each step a command of its own):

```sh
cd internal/importer/testdata/opendcim
docker compose build old web
docker compose run --rm fill
KEY=$(docker compose exec db mariadb -udcim -pdcim-db-2601 dcim -N -e "select APIKey from fac_People where UserID='reader'")
cd ../../../..
NET=dcimsum-opendcim scripts/throwaway.sh sh -c "mkdir /tmp/rec && env OPENDCIM_RECORD=/tmp/rec OPENDCIM_KEY=$KEY \
  go test -tags opendcim -count=1 -run Live -v ./internal/importer/ >&2 && tar -c -C /tmp/rec ." \
  | tar -x -C internal/importer/testdata/opendcim
cd internal/importer/testdata/opendcim && docker compose down -v
```

The live test (`opendcim_live_test.go`) also reads the same openDCIM with the API key and with the
password and checks that both read the same, checks each refusal, and takes what it read into an
empty dcimsum.

The same steps with 26.02 (`OPENDCIM=26.02` in the Dockerfile, with the sum of its tarball) gave the same answers but for one
thing: the outlets of a PDU no longer say which device is plugged into them. The device says it, and the reader takes the
cable from there. `TestOpenDCIMPowerFromOneEnd` has that.
