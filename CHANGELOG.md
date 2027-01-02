# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
versions follow [semantic versioning](https://semver.org/): a release that adds something raises the minor number, one
that only fixes raises the patch number. Each release's section here is its release notes, and its heading gets the
date when the release is tagged.

## [0.20.2] - 2027-01-02

### Added

- In the display mode the room stands in the middle of the screen in 3D and turns all the way round, with a sign over each
  rack that something is wrong in. When a critical issue comes in, the view goes up to its rack, sees through what is in
  the way, says what it is, and goes back. Beside the room are how long something has been critical or nothing was, the
  power, the warmest inlet, the devices that answer and the issues of the last 24 hours, and under it what has just begun
  or is over.
- How much the display mode shows goes by the size of the screen: less on a small one, more on a 4K one, two or three
  rooms beside each other on a very wide one, and one pane under the other on one that stands upright. Its letters can be
  made smaller or larger, which is kept in the address (`letters=large`).
- How dependable the devices were has a page of its own, **Reliability**: availability against a target, how much of the
  downtime that it allows is left, MTTR, MTTA and MTBF, month by month and for each room and team, with the longest
  outages and the devices, models and kinds of issue that had most. It is of the last 30 or 90 days, twelve months or one
  month, and goes on one sheet of paper or into a workbook.
- Its targets and what counts are on one sheet: the target of everything, of a site, a room or a team, with how long a
  device may be down by it; what a device is down by; all hours or those of work; and whether maintenance is left out.
- The same on the command line (`dcimsum reliability`), in the API (`/reliability`), as two MCP tools, and as metrics for
  Prometheus (`dcimsum_availability_ratio`, `dcimsum_mttr_seconds` and others). It begins with the issues that are on
  record when dcimsum is updated, and is kept for 1,130 days.
- **Root cause analysis (RCA).** A report of what went wrong is begun from one issue or from several, and has the times, the
  devices and a timeline out of the histories at once: issues, lines of the logs, what changed in the week before, orders
  to the power, work and maintenance. People add the summary, the impact, the causes with one "why" after the other, and
  what is done about it, each with an owner and a day. Issues that began at about the same time are offered with it, and
  similar reports are listed beside it.
- All actions of the reports are on one list, can be made into work orders, and are on the dashboard once their day has
  passed. The analysis has the reports by month, severity and cause, and what came more than once. A report is printed in
  English or Korean, copied as text, and saved as XLSX or CSV.
- The same on the command line (`dcimsum rca`), in the API (`/rcas`) and as nine MCP tools.
- **An editor for every text.** Notes, descriptions, the steps of a work order and the parts of a report are written with
  headings, lists, checklists, tables, code, quotes, callouts, links and pictures, as they will look. `/` lists what can be
  put in, `@` finds a device, a rack or a page and links it, and a picture is pasted or dropped where it belongs. A long
  text can have a large window of its own. The boxes of a checklist are ticked where the text is read, without the form,
  also in the steps of a work order and in the causes, actions and timeline of a report.
- The notes of a rack and of a site are on their pages. They could be read in their forms alone.
- The texts are stored as Markdown, so what was written before reads as it did, and the API, the command line, exports and
  tools for agents get plain words. `dcimsum add-pictures` and `POST /pictures` send pictures for texts, and the MCP tool
  `show_picture` shows one. A text can have 10,000 characters.
- The words of a step of a work order can be changed and nothing else of it, with `dcimsum work text`,
  `PUT /work-orders/{id}/steps/{step}/text` and the MCP tool `write_work_step`.
- **Templates for labels.** What stands on a label is designed beside a picture of it that is drawn with every letter:
  lines with fields in them, such as `{serial}`, `{place}` or a field of one's own, each in its size; a QR code of the
  page or of the asset tag, a barcode (Code 128), a logo, and a text that repeats around a cable. Nine templates come with
  dcimsum, shown as cards with their labels, and can be copied. One of each kind can be the standard.
- **Label printers.** Labels go straight to a label printer on the network that reads ZPL, such as those of Zebra, or into
  a ZPL file for one. They are drawn in the printer's own dots, so Hangul and logos print as they look.
- The same on the command line (`dcimsum labels`, `label-templates`, `label-printers`), in the API (`/labels`,
  `/labels/export`, `/label-templates`, `/label-printers`) and as three MCP tools.

### Changed

- What matters stands out on every page, in the same few ways. The head of a list says in flags how many are critical and
  how many have a warning, and each narrows the list to them or leads to them; the numbers beside them stand out from their
  words. The pane to be seen first has a light in its corner: red for what is wrong, blue for what is to be done now. A
  row that needs somebody has one where it begins, the next step of a work order and of a return is filled, and of "22 /
  42 U" the part stands out and the whole steps back.
- Labels of racks and of devices that are printed together can have a size each, and each is a page of its own size.
- The racks of all rooms are a view of the display mode of their own (`show=racks`). The view of each room in turn
  (`show=rooms`) is part of the first one.

### Fixed

- After New Year the times of a log had their year and ran into the column beside them, and those of the SSH keys pushed the
  button that removes one past the edge of the table.
- From the tenth job on, its number in the list ran under the sign of its state.
- A device that was held for a move on the drawing of a rack lay over the bar of the page when that was scrolled.
- On a narrow window the two marks of a temperature scale on the dashboard touched each other.
- In the dark, yellow words were hard to read on rows that are chosen.

## [0.19.1] - 2027-01-01

A new coat for all of the pages, and a finer logo.

### Changed

- The panes are acrylic: more of the desk behind them comes through, softened and lifted, with a fine grain and a cut
  edge. Menus, sheets, the bar and notices are of the same material. Where the system asks for less transparency they
  are closed.
- The logo and the name are drawn anew: the lid has two facets, everything stands on one grid, and there is a drawing
  of its own for small sizes and one for the browser's tab.
- The parts of a long page are a strip whose marker slides to the part that is shown. "Show all" stands apart, and the
  words keep their place when the page is scrolled.
- "Needs attention" on the dashboard has its signs, words and numbers in columns.
- The two panes of the energy page are of one height.

### Fixed

- With the example data set, the graphs of power and air could lack a day or more on a slow machine: what was added up
  while the example was still being stored had only its first devices, and stayed so. The data of real devices was not
  touched by it. An installation that shows such a gap has it filled when the example is deleted and loaded again.
- In the first minutes of an hour the power of a site seemed to drop, as only a few devices had been read in that hour
  yet. The hour has a place in the graphs once as many were read as in the one before, or after ten minutes.

## [0.18.2] - 2026-12-31

### Fixed

- A PUE was at times shown 0.01 too high, as 1.36 for 1.3549, on the page Energy, on its printed sheet and by
  `dcimsum energy`. The API and the exported files give it with six decimals now.

## [0.18.1] - 2026-12-31

Equipment is followed to its end: which firmware it is to run, what goes back to its maker, and what leaves for good.
The energy of a month has its own page, and signing in can take a second step.

### Added

- **RMA**: parts and devices that go back to their maker, begun from an issue with the part and its serial number filled
  in, through the steps of a replacement, a repair, a visit or a credit. The statement for the vendor is printed, saved
  as a PDF, copied as text or exported. An old part that is due back within three days is an issue of its device.
- **Disposals**: devices that leave for good, with what was done to the data on each of their disks, a certificate to
  print for each, and lists by year as XLSX or CSV. The record stays after the device is deleted.
- **Firmware**, a tab of the page Models: which versions there are of every model of server, BMC, switch, InfiniBand
  card, GPU, RAID controller and disk, and how many devices have each. Two presses make one of them the baseline. The
  devices off it are listed, marked on their own page and, if wanted, given an issue. It is filled from what was read
  before the update.
- **Energy**, a tab of the page Power: what the IT equipment and the whole facility took in each month, the PUE, the
  cost and the CO2, for everything, each site and each server room. A month is printed on one sheet, and all of them are
  saved as CSV or XLSX. What a facility took comes from meters that are read, a UPS by its input, a PDU or a power
  meter, or from the bills, of which a year can be pasted from a spreadsheet.
- **Two-step sign-in**: whoever types their password at dcimsum, with an account of its own or of a directory, can add a
  code from an authenticator app, with recovery codes for when the phone is gone. An admin can ask it of admins or of
  everyone, and reset it for a user. `dcimsum admin reset-second-step` lets in an admin who has lost both.
- **Masked file** on the Raw output tab: all that a device answered as one text that can be shown to anybody. Names,
  addresses, serial numbers and secrets are replaced, and what was read of it still is. It is what a report about a
  device that is read wrong needs.
- All of them are in the API, on the command line (`dcimsum rma`, `disposals`, `firmware`, `energy`, `second-step` and
  `devices answer`) and, but for the second step, among the MCP tools. The search finds RMAs and disposals by serial
  number.

### Fixed

- An open list of issues did not follow a change of the setting for how often a rack is to be checked, until it was
  opened again.
- With the example data, a restart of the server opened two issues again that were over: a BMC and a machine that did
  not answer for a while days ago.
- On a machine with much to do, the floor plan moved the other way for a moment as it went back to the whole room.
- An Escape that was pressed in the moment in which a dialog came did not close it.

## [0.17.3] - 2026-12-30

### Fixed

- In Safari on a phone the search field of most lists had no upper line, and that of a rack's page no lower one. So had
  buttons that are off.
- Where a list began at the foot of the window, its page numbers lay over the names of its columns.

## [0.17.2] - 2026-12-30

A large room is set up on PostgreSQL, MySQL and MariaDB as fast as it is on SQLite, and what was found by opening
dcimsum in Safari itself and by a gateway on a slow line is fixed.

### Changed

- The power of a room is written in one go. On PostgreSQL 1,000 racks took 22 seconds and take less than one, as every
  circuit, PDU and plug was a round trip to the database of its own.
- Devices found in the network are recorded a hundred with each write. On PostgreSQL 500 of them took five seconds and
  take less than two. One that is refused still leaves the others.

### Fixed

- In Safari the names of the columns were cut off, or lay over one another, on the Power, IP addresses and Teams pages.
- In a Safari that was just started, the first setup showed a piece of hatching on the floor of the room it drew.
- A gateway on a slow line was taken for gone while a long answer of a device was coming over it.
- When the line to a gateway broke, an answer that was on its way was taken for whole.
- When the line to a gateway broke while it handed over what it had read, its devices could be read again a few seconds
  before all of that was stored.
- In the display mode on a phone, the number of a part ran into the words after it.
- In the demo, the note that its server is still loading lay over the keys at the foot of the floor plan.

## [0.17.1] - 2026-12-29

The first setup goes all the way: from the room to its power, the devices in the network and their first collection.
There is no 0.17.0: it was tagged and not published, as its setup could add a server and its BMC as two devices.

### Added

- The setup has a step for the power of the racks: two sides or one, each with a source and a panel, and a circuit with
  a PDU for every rack, drawn over the room as they are typed.
- The setup has a step that looks for the devices in the network with the accounts given before, and records and reads
  them with one press. A BMC that nobody signed in to is left out, as it may be of a server that is on the list.
- Every step of the setup can be gone back to from the list at the left, which says what was given in each. The room's
  first rack can be named, and the others count on from it.
- **Set up a room's power** on the Power page, for a room or one of its rows, with `POST /power/build`, `dcimsum
  power-chain build` and the tool `build_power_chain`. What feeds a rack stays, and PDUs that are plugged in nowhere are
  used first.
- **Discover devices** offers the networks the server stands in, beside those on record. `GET /scan/networks` and
  `dcimsum discover --networks` list them.
- **Getting started** on the dashboard goes on after the first collection, to places in the racks for the devices, their
  cables and their power. A step can be skipped.

### Changed

- The setup draws the room like the floor plan, with its walls and lengths, and uses the width of the window.
- Planned devices and those without a way to be read, such as PDUs without an address, no longer count as never
  collected on the dashboard.

### Fixed

- The unit typed for a new device could be put back to the first free one while the rack was still being read, and the
  device was saved there. A unit that is filled in where the keyboard is gives way to what is typed.
- A setup whose answer was lost on the way, as behind a proxy that gave up, stood at a step that was done already.
- A server room whose setup was cut short is gone on with after the page was read again. Its site was refused as in use,
  and a room that had no racks yet could only be passed over.
- Under an address with a path, as `https://example.com/dcim`, the end of the setup led to an empty page.
- A session that ended during the setup left no way to sign in again.
- With one of two accounts refused in the setup, a correction to the other was dropped.
- The ring of the keyboard round the last button of the plan's legend was cut at the edge of the legend.

## [0.16.1] - 2026-12-29

The floor plan is dimensioned like a building's drawing, and the grays and yellows of the app are silver and gold.
There is no 0.16.0: it was tagged and not published, as the words of an alarm hid the sides of a cooling unit on the
plan.

### Added

- Dimensions on the floor plan, in millimeters: the room from wall to wall, and nearer to the wall the rows of racks and
  the aisles between them. A cooling unit that stands in a row counts as part of it. With a rack or anything else
  selected they say where that stands and how large it is, also while it is dragged. They are there while the plan is
  edited, turned or seen in 3D, and are switched off under Show. A length that is pointed at is shown on the floor.
- While the plan is edited, a distance to what stands beside the selection can be clicked and typed.
- An exported or printed plan is a sheet with a frame, the same dimensions and a title block with the room, its site, its
  size, a scale bar and the date. `GET /rooms/{id}/plan.svg` leaves the dimensions out with `hide=dims`.

### Changed

- Walls on the plan are hatched between their faces and end at a door, doors have a leaf with a thickness and a sill, and
  the edge of the room has a mark at each joint of the tiles, on the page and in the exported plan.
- Distances on the plan, and the place of the pointer, are in millimeters throughout, as the fields beside it are:
  `1,800 mm` where it said `1.8 m`. How far the walls are is said by the dimensions alone.
- The flat grays of the app are a cool silver, and its yellows gold: power in the charts, warnings, and the spare role
  of the example. The backgrounds, the terminal, the 3D view and the mails have the same colors.
- What is filled of a bar ends between two of its slats, where it lit a sliver of one, and the small bars on the
  dashboard have slats of one width, no longer hairs on a phone. The small plans in the list of rooms have walls and
  doors like the large one.
- What has not been read yet is said in words on the dashboard, where it showed a dash as large as a figure, and on the
  BMC tab of a device in line with the sections under it.

### Fixed

- The button of a page that is not there said "Go to the overview", a name the dashboard no longer has.
- The headings over the power of the racks and over the end of support of the models stood 14 px beside their columns.
- The used addresses of a network were drawn with lines of uneven width.
- The words of a sensor in a narrow aisle lay over the names of the racks beside it.
- With a long room name the last tool over the plan went to a line of its own.
- In 3D the name of a door lay on the arc of its swing.
- On a phone the lines of what needs attention are high enough for a finger, and the shade of an open menu's button no
  longer nearly touches the edges of the bar.

## [0.15.3] - 2026-12-28

Rows over one another are columns too, and a serial console opens with letters that can be read.
There is no 0.15.2: it was tagged and not published, as a test of it asked too early on a slow machine.

### Changed

- The account menu's theme, motion and language stand in three columns of one width, and the language has the system's
  as its first choice there too, as the account page did. That choice is called "System" everywhere now.
- What was out of line in the same way is in columns: the choices that stand over one another on the account page and in
  the forms of devices, users, alert channels, maintenance, work orders and openDCIM; the buttons of a device's remote
  control; its memory modules, GPUs and drives; the marks of what the BMC says in the hardware tab; the ports in the
  list of cables; the devices and times of refused credentials; and the types in the API reference.
- A serial console opens as high as its 25 lines need with letters of the usual size, up to three fifths of the window.
  It opened at two fifths, with letters of 10 pixels in a window of 900. A height that you drew stays.
- The machines of the example know `sudo`, `reboot` and `poweroff`: started anew from its serial console, one is seen to
  go down and come up.

### Fixed

- Who went back to the browser's language kept the one picked before.
- On a phone a button of a sheet that opened under the finger had a frame, as if it were pointed at.

## [0.15.1] - 2026-12-28

The drives of some more servers are in the list.

### Fixed

- A drive whose speed the BMC gives as text was left out of the drives of its device.

## [0.15.0] - 2026-12-28

A sheet of devices can make its rooms in the site you choose, an agent can set the credential of devices, and the pages
come with a quarter of the font files.

### Added

- A sheet that names rooms which are not there yet and has no column for their site is asked for one, on the page, with
  `--new-room-site` of `dcimsum import` and as `new_room_site` in the API. With several sites such a sheet could not
  make its rooms.
- The MCP tool `set_credential` chooses the saved credential that devices are signed in to with, or lets the rules pick
  again.

### Changed

- The words of the pages come in one font file. The first visit takes 3 files and 166 KB for its letters in place of 12
  to 14 files and up to 367 KB, and the letters no longer change their look on the way to another page.
- How to call the API and how to connect an MCP client stand over the API tokens, and the list of the API has its page
  to itself.
- In a low window, such as 1366 by 650, the software of a device and the clusters are seen at once.
- Somebody who sees some of the rooms finds devices by a word that many of them have in about half the time.
- On a phone the pages, the fields of a sheet and the bars at the foot of the window have more room around their
  buttons.

### Fixed

- A column "Mounted on" with dates or places in it was taken for the face a device is mounted on.
- On a phone 360 pixels wide the last letter in the search of the devices was still cut in English, as were the words
  in the search of the models, and the number of photos lay under a button.
- On a display that stands upright "Highest" was cut in English.
- While devices were picked in a long list, a line of the list showed between the two bars under it.
- In a window 1280 pixels wide what is said while a plan is edited lay on the button **Done** and those beside it.

## [0.14.2] - 2026-12-28

Three small repairs of the lists on a phone.

### Fixed

- In the list of credentials a mark such as "No password stored" lay over the type of the credential.
- The button that turns a reservation into devices was cut at the right.
- The words in the search of the devices and of the spare parts were cut.

## [0.14.1] - 2026-12-28

The dashboard goes into the window of a small laptop too, and the display mode finds its way back to the view it is to
show.

### Changed

- In a low window, such as 1366 by 650, what needs a look is one line under the racks and the issues, so that all of the
  dashboard is seen at once. The last day of power and air is then under **Breakdown**.
- On a display the 3D view of a room names its racks, in red or yellow where something is wrong with them.
- In the list of devices a collection that failed says why, without the word "Failed" before it, for which the reason
  was cut.

### Fixed

- A display that stays with one view stayed with everything at a glance when that view was away for a while just as an
  issue came, as when the network of the machines fails.
- An issue that was critical, then a warning, and became critical again was not told of a second time on a display.
- A display said for some seconds that a room had no open issues, until they had come.
- On a display that stands upright the names of the installation and of the view were cut in English.
- The dashboard was a few pixels higher than the window, which put a scroll bar beside it.
- A part of a page that somebody was using went away when it grew, such as the serial output once its first lines came.
- A page of a list begins where the one before ended. Where the rows are not all as high as each other, as under Drift,
  a device could be on two pages.
- When a session ends on a display, the sign-in says that the screen goes on after it, and not that there is something
  to save.
- On a display that is moved to a larger screen the racks of more rooms are shown, as many as go in.
- In the audit log the search has a row of its own up to 1180 px, where its words were cut.

## [0.14.0] - 2026-12-27

Most pages are seen at once: a list has as many rows as the window has room for, and a long page shows as many of its
parts. The overview is now a dashboard as high as the window, and has a display mode for a screen on the wall.

### Added

- **Display mode**, for a large screen that nobody sits at. It takes all of the screen, in figures that are read from
  the other end of the room, and shows everything at a glance, each room in 3D, the operating systems or the power, one
  after the other or the one that was picked. A new critical issue comes up over all of it, with a sound if you want
  one, and when the server cannot be reached it says since when. What it shows is in its address, so that the machine
  at a screen can start with it: see [Put it on a screen](docs/guide.md#put-it-on-a-screen).
- Under each list you choose how long a page is: as the window has room, which it is now from the start, or 25, 50 or
  100 rows.
- Monitoring has a tab for the logs of the kernels and of the BMCs, read a page at a time.
- In Labels one press picks every cable, rack or device that the search leaves, up to 500.
- Commands have colors: the program, its options and what you fill in are told apart on the pages, and also in a
  terminal, where `NO_COLOR` turns that off.

### Changed

- **The overview is the dashboard.** How everything is doing now goes into one window, and on a small laptop nearly so:
  the figures, the racks, the open issues, the last day of power and air, and what else needs a look. What it is made of, by status,
  type, rack and kind of issue, and the power and air over any time, are under **Breakdown**. How many issues began in
  each hour is on the Issues page.
- The page of a device or a rack begins at the part you pick, with as many of the next ones as the window has room for,
  and the next machine of the rack begins at the same one. **Show all** has all of them under each other, as before.
- The jobs, the audit log, the history of alerts and the API reference are read a page at a time, and no longer grow
  downward.
- A circuit and the one PDU on it are one row on the Power page.
- What stands at the foot of the window, such as the actions for selected rows, the consoles and the shortcuts of a
  plan, keeps clear of the window's edges.
- In the list of devices the usual values are quiet, so that the others stand out, and the type is a sign before the
  name.

### Fixed

- An issue of a rack that somebody acknowledged went from the issues that others had open only when they loaded the page
  again.

## [0.13.0] - 2026-12-27

Each list shows what it is about: a cable lies between its two ends, a model has its front, the power chain its wires.
What was far down a page is seen from its top, or is a tab. Two people can change the same device at once, a session that ended is signed in to again over the form that was open,
and one press picks every device that the filters leave.

### Added

- A device may have a credential of its own instead of what the rules give it, chosen on its page, for many devices at
  once under **Change**, or with `dcimsum credentials use NAME --device cn01,cn02`; `--rules --for ssh` in place of the
  name has them follow the rules again.
- When the session ends while something is open, the sign-in comes over it, and what was typed is still there.
- A selection in the list of devices holds over its pages, and one press selects all that the filters leave, up to 5,000
  for one change.
- The sheet that moves a device says what the rack would have left of its units, power and weight, and finds the racks
  that take it.
- The search finds a cable by a device and its port, such as `leaf-a02 Ethernet5`, also in `dcimsum search` and over
  MCP.
- A page longer than the window has its parts in a line under the header, with a mark at each where something is wrong:
  the GPUs of a server are one press away and no longer six screens. On a phone they are the choices of a field.
- An MCP client may ask for the tools about some things alone, with `/mcp?tools=devices,issues` or `dcimsum mcp
  --tools`: all 122 are more than some clients take.
- Where the SSH console of a device does not open, the ways through its BMC are offered: the serial port and the screen.
- An import says how much goes in and how much is skipped, and is not offered when nothing would.

### Changed

- **What a list is about is drawn in it.** A cable is a wire in the color of its kind between two plugs, dashed while it
  is planned. A model shows its front at its true height, and the form of a model draws it as it is typed. A spare part
  has a tray with a slot for each piece and an empty one for each that is missing. The power chain is drawn as a
  one-line diagram, an access path as its stops, the steps of a work order as stops on a line. A host key or a
  certificate has its fingerprint drawn, so that another one is seen before it is read. A user has a plate with their
  letters that says by its face what they may do.
- **Nothing stands under a list that grows.** What each rack draws against its budget is a tab of **Power**, with the
  number of those over it. The certificates of BMCs have a place beside the host keys, the racks that do not take new
  devices beside those that do, and reserved addresses of no network a tab.
- A credential of another kind than what it is chosen for is refused at once, also over the API and MCP. It came out at the
  next collection.
- An MCP tool that is called with the wrong arguments says which it takes, and the server says where to begin.
- The audit log, the job history and the history of alerts are divided by days.
- In drift, only the part of a collected value that is unlike the recorded one stands out.
- An empty list has a picture of what belongs in it, and the menus have the signs of their pages.
- A warning is a triangle and what is critical a diamond wherever they are shown, not only in some lists.
- Two people who change different things of a device, a rack or an account at the same time are both saved. Only where
  both changed the same is it asked whose stays.
- Outgoing traffic is drawn in silver, so that it is told from incoming at a glance.
- On a phone the bar shows what the page is of once its title has scrolled away.
- The monitoring of operating systems stays quick with 20,000 devices, a change to 500 devices takes a third of the time
  on PostgreSQL, and the overview and the racks are worked out once for all who ask at the same time.
- An address or a name that is in use says which device has it.
- A spreadsheet whose columns are named as in the form of a device is read without mapping them by hand.
- Racks show their draw against their budget also without a power chain on record.
- People are shown by the name of their account, with the user name on hover, and the list of backups shows the name of
  each file.
- An address that is no page, or that is closed to your account, says so instead of opening the overview.

### Fixed

- A reading that is no number, or a graph asked for over an impossible span, could end the server or leave a page that
  did not open. Such values are left out, and a fault while an answer is worked out ends that answer alone.
- The use of teams asked for at the end of all time took the memory of the server until it ended.
- With several servers on one MySQL or MariaDB whose clock goes by a place with summer time, another server took the
  lead on the night it ends, and open consoles were cut.
- The preview of an alert channel left out a day on which the clocks go forward in the hour that its schedule begins
  with.
- A command whose output had nowhere to go, as on a full disk, reported success.
- **Save and add another** gave the next device the SNMP address of the last one, and the size and weight of a model
  that it is not.
- A UPS, a cooling unit or a sensor that was deleted on the plan, saved and brought back stands for its device again.
- Another name for a server room leaves its size as it is.
- The page of a team that was deleted could not be displayed.
- Import and export did not open while the server could not say whether the example data is there.
- Signing out says so when the server could not be reached.
- Language and theme picked one after the other on the account page are both kept.
- Changing many devices, filling in weights, adding found devices and connecting to openDCIM ask before what was typed
  is lost.
- Graphs that cannot be read say so in their place.
- A long table of a device that is folded again leaves its button under the pointer. The page went on to somewhere else.

## [0.12.0] - 2026-12-27

What dcimsum is delivered in: Docker is told whether the server in a container is well, and the Helm chart runs gateways
too. With it comes what was left of 0.11.0: a list of many racks by pages, pages that are light also without a graphics
card, and what went wrong in Safari as its window was made narrower.

### Added

- `dcimsum status` says whether the server or the gateway that runs on a machine or in a container is well, and fails when it
  is not. The image has Docker ask it, so that `docker ps` says `healthy`, and `docker compose up --wait` comes back once
  the server answers.
- The tag `X.Y` of the image, as `0.12`: the newest fix of that release.
- The Helm chart runs a [gateway](docs/kubernetes.md#a-gateway-in-a-cluster) too: `gateway.enabled`, with the address of
  dcimsum, the networks and the token. Its pod is ready once it is connected.
- `networkPolicy.enabled` in the chart lets others come to port 8740 of the pods alone, and `networkPolicy.from` says who.
- The page of the image in the registry says what it is, and the chart where its documentation and the demo are and which
  image it runs, for Artifact Hub.

### Changed

- The list of racks has pages of a hundred. A hall of 800 was drawn whole, and took frames from the scrolling.
- What moves by itself does so less often where a frame takes long to draw, as on a machine without a graphics card or over
  a remote desktop.
- What is lit in the list of a field and in the search goes to its edge, under the scroll bar.
- The box at the head of the list of racks picks those of the page, as in the other lists, and a button beside their number
  picks all.
- In the demo the next pages of a list are there from the first moment.

### Fixed

- In Safari what a page draws by the width of its window stayed as it was when the window was made narrower or wider, on a
  page longer than the window: a rack kept the drawing of a wide one.
- The card of a rack on the plan did not come where something lay over the plan for a moment as the pointer came to rest
  on it.

## [0.11.0] - 2026-12-26

The pages show that the room is at work: machines light up as they are read, their lights blink by the load they have,
figures and graphs go on by themselves. Every page has one scroll, the window's, and a foot. The menus, the scroll bars
and the sheets were put right as well.

### Added

- A device lights up where it is drawn the moment it is read: on the wall of racks of the overview, in its rack, on the
  plan and in monitoring. The heads of the overview and of monitoring say which one was read last and how many were in
  the last minute.
- The lights on the front of a server blink in the drawings of its rack, faster under load, and those of a switch at the
  ports with a link. A machine that is off or does not answer is dark.
- What is critical and nobody has acknowledged breathes, on the overview, in the racks, on the plan and in the list of
  issues.
- A foot on every page with the version, the license, the documentation, where to report a bug and the repository. The
  account's menu ends in the same, with what is new in the version.
- **Motion** in the account's menu: as the system asks for it, on, or off, for this browser.
- `GET /monitoring/reads` says how many devices were read in the last minute, `GET /monitoring/activity` how much goes
  through those of a rack and which ports of its switches have a link, and the stream of events says of a device that it
  was read (`read`), and where nothing but its readings is another than before (`same`).

### Changed

- **One scroll on every page**: the window's. Lists, the racks of the power page, the labels and all else that scrolled in
  itself are as long as they are, and a long list in a pane among others shows its first few until all of it is asked
  for. The head of a list goes along under the bar, and what turns its pages stands at the foot of the window until the
  list ends. A page shorter than the window ends at its foot.
- The pages of a list are named by their numbers, with a field to type any other one into, and a line over them says how
  far down the list the open one is. What brings more of a list is its last row, and all of that can be pressed.
- Another filter, order or page of a list goes to its head, and back goes to where the window was, also after the page was
  read again.
- The devices are read one after another over the round, each at a time of its own. They were all read in the same minute
  every five minutes, which came as a burst to the network and to the hosts on the way, and left the pages without
  anything new in between.
- Graphs are drawn, bars grow and figures turn into place as they are first seen, also further down the page. A graph
  goes on to its next reading and does not jump.
- A list of issues, jobs, consoles, devices or racks makes room for a row that comes, closes up where one goes, and
  lights up a cell that changed.
- How long ago something was goes on by itself.
- A sheet gives way to the console that is opened from it, which has the keyboard at once.
- The menus of the bar and of buttons stand clear of what opens them, and one is open at a time.
- Scroll bars are drawn as the rest of the app is.
- The mark of the demo says that it is one, how far its server is, and how to install dcimsum.
- An issue is called 이슈 in Korean.
- The edge of a pane is brighter near the pointer, and a line goes along with the row under it.

### Fixed

- The tables of what a machine is made of fit a window of 1024 pixels: their words take a second line before the table is
  pushed sideways.
- On Windows the line of tabs over a list had a small scroll bar of its own at its end.
- A list that hangs from a field closes as the field goes under the bar, the head of a list or the foot of a sheet, where
  it hung from nothing.

## [0.10.1] - 2026-12-26

Gateways: dcimsum runs in another site or a management network as well, connects out from there, and reads, opens
consoles and controls power as if the server stood in it. A long line does not slow the readings down, and one that is
cut leaves no gap in the graphs. The pages pass into one another without a break, and the menu and the panes arrange
themselves for any width of a window.

### Added

- **Gateways**: `dcimsum gateway` runs in another site or a management network and connects out to the server, which
  then reaches the devices there from where it stands, over SSH, Redfish, IPMI and SNMP, with their consoles, screens
  and power and the search for new ones. No firewall has to let anything in. One is added under **Access**,
  **Gateways**, which gives the command to start it with, for Docker or as a service, and says when it is connected
  ([Gateways](docs/gateways.md)).
- A gateway reads SNMP and IPMI itself, so that a long line costs one round trip and not hundreds: a PDU took 0.3
  seconds and not 11.7 with 100 ms there and back.
- While its line is cut a gateway goes on reading, for a day and up to 64 MiB, and hands over what it read, each at its
  own time. SSH and Redfish are read on too where that is turned on for the gateway.
- One issue for a gateway that is not connected, and none for the devices behind it, which say on their pages why they
  are not read.
- `dcimsum gateways` adds, lists, changes and deletes them; the MCP tools are `list_gateways`, `save_gateway` and
  `delete_gateway`.
- A gateway runs in a Kubernetes cluster as well: [the manifest](docs/kubernetes.md#a-gateway-in-a-cluster).
- An access path and a BMC access path are given to several devices at once, under **Change** in the list of devices.
- `dcimsum licenses` prints dcimsum's license and those of what it is built from, which the container image has in
  `/usr/share/doc/dcimsum` too. Only the archives had them.
- The list of devices by access path or by gateway, which the counts under **Access** lead to: `access_path` and
  `gateway` of `GET /devices`.

### Changed

- An access path can begin at a gateway, and has no jump hosts then or those that are reached from there.
- `dcimsum service install` says so when the newer dcimsum is the one in your `~/.local/bin`, where the install script puts
  it when it is not run with `sudo sh`. It installed the old one once more and said that all was well.
- The install script says how to bring a gateway up to date too, and offers no server on a machine that is there for its
  gateway.
- The install script tries a download again when a server is busy, gives up after a minute when none answers, and says
  how a proxy gets past `sudo`.
- Compose says of a release that there is not that it is not there. It looked for a Dockerfile to build it from; a build
  from the source takes `deploy/compose/build.yaml` as well.
- A switch, PDU, UPS, cooling unit or room sensor with SNMP on is read over SSH as well only with an SSH credential of
  its own, a rule that names it, or when it answered over SSH before. With a rule for every device a PDU was a critical
  fault from its first reading on.
- What the network scan signed in with is given to a device that is added, also where a rule has another one.
- The list of users has a search and a filter by role, and says where somebody may do more than their role.
- A form is saved only when something in it was changed.
- A page comes in over the one before it, and the bar over them stands still. The one before it was gone at once, and the
  next came out of a bare desk. The back button goes to where the page and its list were scrolled to, and another
  page begins at its top. It does so after the page was read again too.
- The tab of the browser is named after the page that is open, a device's by the device, and a screen reader is told of it.
- The blocks that stand for what a page waits for are seen only when that takes longer than a moment, and come softly.
- What a page of the menu begins with is asked for while the pointer rests on its word, so that it is whole as it comes. A
  page that is opened again within half an hour is there at once, and is read anew behind that; it was five minutes.
- The menu of what is managed is in four parts, and a page under another begins with the way back to that one.
- A window is used at any width. The menu gives up its words one at a time, into a list beside **Manage**, and the page
  that is open stays in it; one button for all of it is there only on a phone. Figures, panes and filters stand in as
  many columns as leave none alone in the last line, and a pane that is pushed down or up glides there.
- A window wider than 1680 pixels is filled, up to 3200: the four panes of the overview stand in one row, monitoring has
  its log and a rack its power and its links beside the drawings, and the list of devices has the BMC address, the
  serial number and the operating system.
- The plan and its 3D view are zoomed, turned and fitted to the window softly. Each notch of the wheel was a leap of a
  sixth, and one with Ctrl held made the room almost three times as large at once.
- A plan on a phone that lies on its side has the height of the window, beside its tools.
- Each problem of an imported sheet names its row, `row` in the API.
- Labels on A4 sheets say how many sheets they take.
- The sources of power are listed in a seventh of the time for people who see some rooms alone, in a large installation:
  50 ms and not 350 with 20,000 devices in SQLite, 0.2 seconds and not 0.5 in MySQL.
- With 20,000 devices the BMCs under **Monitoring** are there after 1.0 second and not 2.8.
- A plan on which 200 racks were moved is saved in 0.7 seconds and not 4.6, and 500 devices are changed at once in 1.7
  seconds and not 2.2 in SQLite, in 8 and not 30 in MySQL and in 8 and not 12 in PostgreSQL. Whoever else saves
  something meanwhile waits no longer than that.

### Fixed

- Two servers that were added while the network scan was still to sign in to them became four devices, each named by an
  address.
- What was typed right after a press on **SSH console** pressed it again. That opened several consoles, and one with a
  wrong password put the device's credential out of use at once.
- A form that is being filled in is asked about before the page is read again, its tab closed, or somebody signs in anew
  after their session ended.
- Of a cable whose other end has a device, the form says that its port is needed.
- Two admins who change the values of one custom field at the same time no longer take back what the other did.
- An access path that devices use is not asked about before it is refused, and leads to them.
- A page opened for the first time while the server is away comes by itself once the server is back.
- A page that is open hears at once when its user is given other rooms. It could take 30 seconds.
- A connection test gives how long each answer took, which was always 0 ms.
- A device is read as soon as an admin has confirmed how it is reached. It waited for the next full reading, hours
  later.
- The number of devices on an access path counted a server twice whose BMC is reached on the same one.
- An issue of a gateway, a credential, NetBox or a channel took people who do not have those pages to the overview.
- A key typed into a serial port over IPMI could be lost between two reads.
- An answer to an agent's `api_call` could be cut in the middle of a row.
- A time of another year is written with its year: an API token that ends in a year read as one that ends today.
- One long name in a list of users, credentials, paths, stores, keys, gateways or tokens took the columns beside it, and
  the button that trusts a new key, out of sight.
- On a phone a notice covered the menu and the search for as long as it stood, the time of a work order was cut, and some
  fields were smaller than the others, into which a phone zooms.
- A time picked alone for something to come could be that of today, already over.
- Spare parts and teams with numbers in their names come in the order a person counts.
- Who signed in where the session of another person had ended saw the lists that person had open, with rooms and devices
  they may not see, until those were read anew. Signing out did not leave them there.
- A form or a plan that was being changed went without a question when the session ended by itself or in another tab.
- Two presses on a word of the menu were two pages to go back through.
- In a window made narrower than 1024 pixels the overview stayed as wide as it had been and ran out of it, and the cells
  of a device were cut on a phone that was turned.
- A menu that was open while the window got narrower, or a phone was turned, hung beside the window over a page out of
  focus.
- On a tablet the buttons of a device stood between its name and its place in English, a long name was cut after eight
  letters, and the last button of the power chain was outside its table.
- The tile of the example data came to the import after the others, and moved them.
- On a phone the button that saves a sheet was under the keys of the screen, and bars at the foot under its own line.
- A graphical console whose page was read again in Firefox over a slow line said that it had ended.
- The racks of the first room could not be told from its floor in the dark theme.
- In the demo a console said that the line to its server was lost, again and again, while a slow browser made up the
  weeks before.

## [0.9.3] - 2026-12-25

A fix for the pages in Chrome 150 and later, and in the browsers built on it.

### Fixed

- Closing a sheet took the page with it: "This page could not be displayed", with "TypeError: l is not a function" under
  it. The same came of leaving a rack check, a work order taken step by step, and a device's page at one of its values.
  A read of the page again brought it back.

## [0.9.2] - 2026-12-25

Fixes for circuits that are added one after the other, and for commands that need the database for themselves.

### Fixed

- Of circuits added one after the other with **Save and add another**, what was typed for the next one was gone when the
  list of circuits came late, as on a slow line or a busy server. A step of a work order took the cursor away then.
- A command that needs the database for itself, as a restore, could say that another dcimsum is at work when the last
  server had just been gone long enough.

## [0.9.1] - 2026-12-25

Teams, and people who see some rooms alone; custom fields for devices and racks; tickets in Jira and ServiceNow and six
more services for alerts; sign-in with SAML; and a demo that runs in the browser. Days and times are picked in a
calendar of dcimsum's own, and several devices are changed in one dialog. There is no 0.9.0: it was tagged and not
published, as the checks of its release took longer than they were given.

### Added

- **[A demo in the browser](https://kanggu12.github.io/dcimsum/)**: dcimsum itself with its example data center, and
  nothing to install. The server runs in the page, so everything works that needs no network, consoles too, and changes
  are gone with a reload.
- **Sign-in with SAML 2.0**, for organizations whose identity provider has no OpenID Connect or whose security team
  hands out SAML. An admin gives the address or the file of the provider's metadata, and sees its entity ID, its sign-in
  address and its certificates with their ends. Groups decide the role as with the other providers. It was run against
  Keycloak and SimpleSAMLphp; [Sign-in](docs/sign-in.md#saml-20) has their steps, and those of Entra ID, Okta and AD FS
  after their documentation.
- **Try a sign-in** shows what a SAML provider sends, who the person would be here and with which role, or why the
  answer would be refused, before anybody uses the provider. Nobody is signed in by it.
- A SAML provider's new certificate is taken over by itself from metadata at an `https://` address, and the list of
  providers says when the last certificate of one is about to end.
- `dcimsum providers` lists the identity providers and how each is set, and writes dcimsum's SAML metadata to a file.
- **Tickets in Jira and ServiceNow.** An alert channel to a Jira Cloud, a Jira Data Center or a ServiceNow opens one
  ticket for each issue, or one for what fails together in a rack, with the project, type, priority by level, assignee
  or group and labels that are picked from what the service has. An issue that comes and goes stays the same ticket. The
  ticket gets a comment when the issue gets worse, is acknowledged or is over, or its device is deleted, and is moved to
  a state that is picked. One that takes nothing more, as an archived one, is named in the list of channels and holds up
  no other. The issue has its ticket with a link and its state in the list of issues and on the page of its device, and
  in `dcimsum issues`, the API and MCP. The overview has the number of the ticket, and the list of devices a mark that
  leads to it.
- A work order can have a ticket opened for it, on its page, with `dcimsum work ticket` or by the MCP tool
  `open_work_ticket`, or be linked to one by its key, and shows its state.
- Alerts to Discord, Google Chat, Mattermost, Telegram, PagerDuty and ntfy, each in its own form and within its limits.
  PagerDuty has an alert for each issue that is acknowledged and resolved with it. The form of a Telegram channel finds
  the chat that the bot was added to.
- `dcimsum alerts choices` and `POST /alert-channels/choices` say what the fields of a channel can be, as its service
  has them.
- **People who see a part of it.** An account, or a group of the identity provider, sees everything as before, or only
  the sites and server rooms it is given, in each as a viewer or an operator. The rest is left out for them everywhere:
  lists and their numbers, search, plan, issues, exports, calendar, live updates, the API, the command line and MCP. An
  account that sees everything can be an operator in some places.
- **Teams**, the owners of racks and devices. A device is of its rack's team unless it has its own. The people of a team
  see what is of it, and the units of others in the same rack as taken. The lists are narrowed and sorted by team, racks
  and devices are given to one many at a time, the plan is painted by it, and an alert channel can tell of one team's.
- The page **Teams** has the people, racks, devices, units, power and health of each team, and for each month the
  energy, the average and peak power and the units, with an export to CSV and XLSX.
- `dcimsum teams` lists the teams, changes them, gives them racks and devices and writes what they drew in a month;
  `--team` narrows the lists. The MCP tools are `list_teams`, `save_team` and `give_to_team`.
- Teams are in dcimsum files, in the column `team` of a CSV or XLSX file, and in the example data. The tenants of a
  NetBox come in as teams and follow it.
- **Fields of your own for devices and racks**: a cost center, a contract, a security level, or whatever else is kept
  that had no field here. An admin defines them under **Manage**, **Custom fields**, as text, a number with its
  unit, a date, a choice from a list, yes or no, or a link. They are in the forms, on the pages, in the search, in the
  history and beside each other when devices are compared, and can be set for many devices or racks at once. The lists
  show any of them as columns, sort by them and are narrowed by them, and a saved view keeps that.
- Custom fields go with the record everywhere: as columns `field.KEY` of a CSV or XLSX file, in dcimsum files, as the
  object `fields` of devices and racks in the API, with `--field` on the command line, and to agents over MCP. An alert
  channel can pick devices by them. A name given to a choice later goes to everything that has it.
- The custom fields of a NetBox come in with its devices and racks and follow it, and the custom attributes of an
  openDCIM that are named by their labels.
- `dcimsum fields` lists the custom fields, and adds, changes, orders and removes them; the MCP tools are `list_fields`,
  `save_field` and `delete_field`.
- The example data has an alert channel of each kind, with what each was told and the tickets that were opened. Nothing
  is sent for any of them.

### Changed

- Days and times are picked in a calendar of dcimsum's own and not in the browser's: a day, a day with its time for a
  maintenance window, and a stretch of days for the graphs and the issues. A press on the month's name shows the twelve
  of the year, the arrow keys go from day to day, and typing works as before.
- The time of the graphs can be today, this or last week and this or last month by one press.
- A list that takes several, such as the rooms of a maintenance window or of an alert channel, has a box in each row and
  stays open while they are ticked.
- **Change** in the bar of picked devices gives them a role, a team, a warranty, tags and custom fields in one dialog,
  in the list of devices as in a rack.
- A maintenance window can be changed, and what it is for is asked.
- A power cable of a work order whose outlet was left open asks for it when its step is done, at the rack on a phone
  too.
- Devices that are added where **Find a place** put them get their addresses with their names, counted on from the
  first.
- A step that moves a device passes over the units that somebody reserved, and says whose they are.
- The days of an alert channel and the terms of a reservation are filled when they are on, a field that takes nothing
  looks so, and boxes, switches and choices take a finger on a phone. The arrow keys go along a row of choices.
- What a sign or a cut word says under the pointer comes sooner and in a small pane of dcimsum's own.
- The overview fills its width with the racks of the largest room, and goes on in a second line between two rows of the
  room.
- With the floor plan turned, the words of a sensor stand where no rack is, and the fans of a cooling unit leave free
  what it reads.
- The documents have new pictures, and [Architecture](docs/architecture.md) has twelve drawings: how a reading comes in,
  what is stored for how long, who sees what, and what happens when a server or a database ends.

### Fixed

- In Safari, a page whose script had not come once, as on a line that was gone for a moment, could not be opened until
  the browser was closed, however often it was read again.
- The setting for how long the logs of BMCs and kernels are kept was shown by its key.
- A credential without a password, as after an import, was told of as none that applies.
- The sign of a line that folds out in the form of an alert channel did not turn.

## [0.8.0] - 2026-12-24

Monitoring of all machines at once, by their operating systems and by their BMCs; racks found and reserved for what is
to come; PDUs, UPSes, cooling units and room sensors of many more makers; and a library of 5,796 device models. A
machine is read with half the work and one sign-in an hour.

### Added

- **Monitoring**, a page for all machines at once, with a tab for each of the two that watch them. The operating
  systems: how the machines are spread over the use of processors, memory, disks and GPUs and over the time that work
  waited, every machine in its rack in the shade of it, and the ten with the most or the least. The BMCs: the power, the
  distance of the sensors from the limits of their makers, the air in front, the power supplies and fans that failed,
  and which firmware the machines of each model run. The same is at `/monitoring/systems` and `/monitoring/bmcs`, with
  `dcimsum monitor os` and `dcimsum monitor bmc`, and as the MCP tools `monitor_systems` and `monitor_bmcs`.
- What a BMC and a kernel write is kept for a year and read for what it means: memory errors by module, disks, GPUs,
  PCI, power supplies, temperatures, starts. An error in either is an issue of its part and leads to those entries. They
  are at `/device-events`, with `dcimsum events`, and as the MCP tool `list_events`.
- From the operating system: how long work waited for a processor, for memory and for a disk, memory errors by module,
  PCI errors and links that are slower than both ends can, slowdowns for heat, and programs ended for lack of memory,
  all with their graphs. A command that hangs is named and not started again.
- A file system whose server does not answer is an issue that names the mount and the server.
- From the BMC: memory modules and GPUs with their health, part number and serial, and how far off its clock is.
- An issue for a BMC that belongs to another machine than the one it is recorded for, by serial number, UUID and MAC.
- A machine whose BMC cannot be reached over the network says who and where its BMC is from inside, its last log entries
  and the power it draws.
- `/metrics` has what each operating system waits for, its network traffic and when it started, and of each BMC the
  power state, the power supplies and fans by whether they work, the margin of the nearest sensor and the versions of
  the firmware. The Grafana dashboard has a row of them.
- An openDCIM 26.02 can be imported, as a 26.01 can.
- The setting `collect.ssh_keep_min`: how long an SSH connection is used again.
- **Find a place** on the racks page: type how many devices come, how high they are and what each draws and weighs, and
  see which racks take them, best first, with the units they would take and what is left of the units, the power, the
  weight and each circuit when one side fails. In one rack or over several, and the racks that do not take them say why.
  For a model that is here already the height, the weight and the highest draw of the last 30 days are filled in. The
  way in is also in the form of a device and, for devices that are in no rack yet, in the list of devices.
- Units of a rack can be reserved for what is to come, with what for, for whom and until when. They are hatched in the
  rack, in its row and on the plan, count toward what is left of the rack, and are listed beside the racks. The devices
  go in with one step when they come and end the reservation. Someone else's device is refused there with whose the
  units are, and can go in all the same.
- A new kind of issue, `space.reservation_over`: a reservation whose day has passed.
- `GET /space`, `GET /device-models/draw` and `/rack-reservations` in the API, `dcimsum space` and `dcimsum reserve` on
  the command line, and four MCP tools: `list_reservations`, `reserve_units`, `update_reservation` and
  `end_reservations`. `find_free_space` finds racks in the same way now. Reservations are in dcimsum's own file and go
  out as CSV, XLSX or JSON.
- The picture of a rack and the plan as SVG have the reserved units hatched, and `/metrics` has
  `dcimsum_rack_units_reserved`, which the Grafana dashboard takes off the free units.
- PDUs of Vertiv (Geist and Liebert), Eaton, Server Technology, CyberPower, Panduit, Enlogic, Tripp Lite and Rittal are
  read by their makers' own lists, as those of APC and Raritan were: watts and amps, each outlet with its name, state
  and draw, and switching where the PDU allows it.
- What each phase and breaker of a PDU carries of its rating, with its graph. Past 80% it is an issue of its own, and
  past 100% a critical one; the limits are in the settings, or a device's own.
- UPSes of APC, Eaton, Vertiv and CyberPower say when their battery is to be replaced, how warm they are and how their
  last self-test went. Cooling units of Vertiv, Stulz and Rittal are read as those of APC were.
- Room sensors are a kind of device: APC NetBotz, AKCP, Vertiv Geist and Rittal CMC III give temperature, humidity,
  water, smoke and doors. A sensor on the floor plan stands for one, or for a probe of a PDU, a UPS or a cooling unit,
  and shows what it reads. Smoke is an issue of its own.
- A PDU, a UPS, a cooling unit or a sensor of any other maker is read by a definition: on the Access page, with `dcimsum
  snmp` or over MCP, one looks at what the device answers, says what each value is and tries it before it is saved. A
  definition can be exported and imported as a small file.
- 5,796 device models of 300 makers are known to dcimsum, from the device type library of the NetBox community. A few
  letters in the form of a device find one, the models in use here first, and picking it fills in the kind, height,
  depth, weight, power inlets, outlets or paired ports. A numbered row of new devices, a sheet and the machines added
  from a network scan get the same, and say where it came from.
- The page Models, under Manage: every model in use with how many devices are of it, its height, weight and maximum
  power, the highest that was measured here in the last 30 days, the end of its sale and support, and what its devices
  lack. What is entered there wins over the library, for all devices of the model at once, and models of your own are
  added there with their ports.
- Devices without a weight or a number of power inlets, or with another height or weight than their model, are filled in
  together, after a look at the list of them.
- A switch, a PDU or a patch panel that nothing is read from has the ports of its model, so that cables are recorded at
  them by name.
- A device has a number of power inlets, in its form, in a sheet (`power_inlets`) and in the API.
- `dcimsum models`, `model`, `set-model` and `fill-model` on the command line, more operations under `/device-models` in
  the API, and the MCP tools `get_model` and `fill_model_devices`; `list_models` and `update_model` have all of it too.

### Changed

- An alert channel that tells of every kind of issue now also tells of the new ones that say that something is broken:
  `bmc.log`, `kernel.hardware`, `dimm`, `gpu_fault`, `pci_link`, `bmc.other_machine`, `filesystem.hung` and
  `tool.stuck`. It does not tell of `snmp.battery_replace`, `snmp.self_test` and `space.reservation_over` until they are
  taken in under "What" of the channel.
- The BMC tab of a device draws its sensors by kind: temperatures on one scale with their limits, fans side by side,
  power supplies by their load, voltages in their band, and memory modules, GPUs and drives as the slots they sit in.
  The table with every limit is one press away. The Software tab starts with what the system waited for and with its
  kernel's log.
- Reading asks less of the machines. The short read of a server takes half the processor time and starts half as many
  processes, runs at the lowest priority, and is one sign-in an hour and not one every five minutes. A BMC is asked for
  new log entries only. A machine or a BMC that is slow is read less often by itself.
- When one side of a machine goes silent or reports a fault, the other is read at once and not at its next turn.
- Machines that do not answer no longer hold up the others. With 1,000 of 2,000 dark, a machine that is well was read
  again after up to 23 minutes; now after 6 at the most. What a person asks for goes before everything on the schedule.
- The racks in the API have `reserved_u`, `reserved_w`, `reserved_kg`, their `reservations`, and `own_issues`, the kinds
  of the issues that are open on the rack itself. A rack with units that are reserved cannot be deleted before they are
  released.
- Racks with free units, in the list of racks and on the command line, are those with units that are not reserved.
- PDUs, UPSes, cooling units and sensors are asked far less: the reading every few minutes takes 2 to 5 questions as a
  rule in place of 20 to 60, the device has a rest after each answer, and one that loses answers gets no burst of
  questions.
- The phases of a PDU and the sensors plugged into it are tables of their own, `pdu.loads` and `env.sensors`. They were
  in `snmp.sensors`.
- The end of sale and support of a model are entered with everything else of it: on the page Models, or by the name of
  the model on the page of a device.
- dcimsum's own file has all that was entered of a model, and the device types of a NetBox that are in use come in as
  models with their height, weight and ports.
- `dcimsum add` takes the height, weight and power inlets of a known model where they are not given.

### Fixed

- One dead NFS server left all disks of a machine without a reading. Its own disks are read on without it.
- A rack over its power budget or its weight limit was listed as one whose check is due.
- With thousands of machines waiting for their turn to be read, most of the server's own processor time went into the
  queue: 100 seconds for 20,000 of them, and half a second now.
- A request that the browser broke off, as when one goes on to the next page, was a warning in the server's log.

## [0.7.4] - 2026-12-24

Fixes from a cluster of seven virtual machines, each with a BMC of its own, that ran a real Slurm and a real Kubernetes
beside the firmware of an OpenBMC, and from the pages in Firefox and in the engine of Safari. What people save outlives a
power cut of the server, and commands on the pages can be copied.

### Changed

- Commands on the pages stand in a block of code with a button that copies them, as under the sign-in form, for a backup
  that is put back and for the API. Names of files, options and settings are set as code within the text.
- An order that fails because a node could not be taken out of work has a reason of its own, `not_drained`, in the API as
  well.
- A machine that was turned on or restarted from here is asked once a minute until it answers. One that was up after
  twenty seconds was said not to answer until its turn, up to five minutes later.
- How far off a machine's clock is, where chrony keeps it, is read every five minutes and not only every six hours.
- The example goes into a database across the network with a tenth of the statements. Over a line of a few milliseconds
  it held all other saves for minutes.

### Fixed

- When the server itself lost its power, what people had saved in the last half a minute could be gone, though the page
  had said that it was saved. It is on the disk now before the page says so. This was of the database in a file; one on a
  server was not concerned.
- A node of a Slurm could not be taken out of work by an account set up as the guide said: Slurm asks for the admin level
  `admin` for that, and the guide said `operator`.
- An OpenBMC was not known as one by what its own firmware says of itself. Its serial port could not be opened through a
  jump host, and its screen was asked for as VNC.
- A device that is off, or a node that is down, was reported as resolved as soon as it was told to start, and as a new
  issue ten minutes later when it had not started. It stays an issue until it is on or answers.
- An order whose node could not be taken out of work said that the BMC account had no permission.
- The containers of a Kubernetes node had the ids of their images in place of their names.
- The outside connections of a rack gave the hardware address of a far port where the host had sent its name as well.
- A sensor that could not be read had limits of 0, a board without a UUID had one that said "Not Settable", and a failed
  service without a description was named twice.
- What is dragged on the floor plan and let go quickly was stored short of where it had been put, on a busy machine: the
  last steps of the pointer were not counted. So it was with units swept in a rack and with a stretch of time in a graph.
- Deleting a photo could close it as one that somebody else had deleted, in place of going on to the next.
- In Firefox and Safari a file that is too large to upload was said to be a server that does not respond. Its size is looked
  at before it is sent now, in every browser.
- In Firefox a person who closed or reloaded a floor plan stayed on it for the others for up to 90 seconds.
- In Safari the keys above the phone's console, such as Ctrl and Tab, did nothing.
- On a phone the name of a long field ran over the choice beside it where the columns of a spreadsheet are matched.
- On a tablet the figures of a device's BMC stood 20 px off one line.
- In a window narrower than 1280 px the button that stops a job could be past the side of the list.

## [0.7.3] - 2026-12-23

Fixes from a review of all of it: imports in which devices change places, work orders whose steps could not be done, forms
that two people have open, and pages on a slow line. An import of racks no longer holds up what everybody else saves.
There is no 0.7.2: it was tagged and not published, as its last test found the fault of the serial console below.

### Changed

- The first page comes sooner: in about 12 requests in place of 80, with the words of one language. Over 1.6 Mbit/s with
  a delay of 150 ms the overview is there after 3.9 seconds in place of 4.9.
- What others change is on an open page within a second or two over a slow line as well. The delay of the line was taken
  for work of the server, and the page waited up to 14 seconds before it asked again.
- The search answers in half the time in an installation of 20,000 devices.
- The sheet of warning and critical limits has a warning beside its critical one, in two columns.
- A check at the rack says the bay of each node of a chassis.
- The setup wizard goes back from the first room to how to begin, and the example can still be taken there.
- The note of a cable just added leads to it.
- After the days of `health.disk_full_days` are changed, all devices are looked at within a minute or so.
- On the power page the budgets of all racks stand at one mark, and the bars take the width that was left empty: of two
  racks past their budgets, the one that is farther past has the longer bar.

### Fixed

- An import that updated racks held all other saves for as long as it took: 100 seconds for 800 racks and 20,000 devices,
  now 12, and 25 seconds for 200 racks, now one.
- A sheet or a file in which devices change places, or a column of them moves up by one, was refused as a whole though
  its end was right. So were addresses and cable ends that change places. Where something does stand in the way, it is
  named.
- Of two devices that change places by two steps of a work order, the first could not be done on the page. It asks now
  whether the device goes there all the same.
- A step into a port or with a name that something else has by now offered to be done as planned, which was always
  refused. It leads to the step's form now.
- A step was said to be undoable with another device in the place it would go back to, and a move over another device
  could not be taken back at all.
- A work order stayed under way after its last open step was deleted, and after all of its steps were taken back.
- "Keep my changes" in the settings put back what the other person had changed. The limits of a room or a device had no
  such question, and the later save took the earlier one away.
- The first server room could not be made once a try had failed: its site was there by then, and the form went on to make
  it again.
- The graphical console of an OpenBMC was opened as VNC when it was opened before the page knew who made the BMC.
- On a busy server a serial console whose BMC stopped answering could say that the last keys were lost when they had
  arrived.
- A quiet time for several racks or devices that were all deleted stayed in the list without a name, and came again each
  week.
- An object of the floor plan whose device was changed twice in a row over a slow line said that somebody else had
  changed it.
- UPSes, cooling units and panels that stand on each other are marked on the floor plan, as racks are.
- The field for the side of a vertical PDU had no name in the import of a spreadsheet.
- On a phone the output of a serial port has its times, and the newest value of a graph no longer covers the end of its
  line. In a rack drawn beside a form the names of the devices are whole.

## [0.7.1] - 2026-12-23

What a machine prints on its serial port can be kept while nobody looks, a disk that will be full within days is an issue
before it is, and each outlet of a PDU has its power over time. There is no 0.7.0: it was tagged and not published, as
its last test found the fault of the floor plan below.

### Added

- The output of a serial port, kept with the time of each line: on the BMC tab with a search and a file, with `dcimsum
  console NAME --log`, over the API and for MCP clients. It is turned on for each device, kept for 30 days and at most
  16 MiB of each, and a console opened there is the same one ([What the data
  takes](https://github.com/kanggu12/dcimsum/blob/v0.7.1/docs/running.md#what-the-data-takes)).
- An issue for a disk that will be full within 7 days, going on as over the last week, for every device in the list of
  issues and in alerts. The setting `health.disk_full_days` has the days. A channel from before that tells of every kind
  leaves it out until it is taken in.
- The power of each outlet over time, for PDUs that measure them, with the device in it.
- The port of a BMC's SSH, for each device whose BMC has it elsewhere than at 22, or at 2200 for the serial port of
  OpenBMC. An admin confirms it like the other ways to a device.
- Which side of the rack a vertical PDU stands on. Without it its name says it, as before.
- Imports, exports, `dcimsum set` and MCP clients take the new fields of a device.

### Changed

- In a wide window the addresses of a network go on beside each other, in two or three columns.

### Fixed

- On a slow line the floor plan could take neither the wheel nor two fingers on a trackpad, until the window had another
  size.
- In English the list of devices was wider than its pane at most widths, and the list of racks at 1024 px. Their last
  columns were seen only by who moved them sideways.
- The history of a device named a change of the BMC's access path as one of the device's own.
- A serial console that was open when the BMC's address of its device was changed was given to who opened one after
  that: it was the port of the machine at the old address. It ends now, and says why.
- A BMC behind a jump host that refused to open its serial port left the console at the BMC's own prompt. It says now
  what the BMC said.

## [0.6.1] - 2026-12-23

A fix for the form of a new spare part on a slow line.

### Fixed

- A new spare part had no room chosen when the form was opened before the rooms had come, though there was only one: the
  button to create it stayed off until the room was picked by hand.

## [0.6.0] - 2026-12-23

Passwords can stay in a Vault, alerts take conditions, graphs go back to any time, and the floor plan, the racks and the
consoles are quicker to work with. What dcimsum itself keeps has an end, and the Settings page shows what it takes.

### Added

- Passwords, keys and tokens can stay in a HashiCorp Vault or an OpenBao: a credential names a place in it, which is
  read every minute and not written down here. Clusters, NetBoxes, openDCIMs, identity providers and alert channels can
  have theirs there too ([Secret
  stores](https://github.com/kanggu12/dcimsum/blob/v0.6.0/docs/connections.md#secret-stores)).
- A credential is tried on one device before it is saved for all of them, lists what uses it, and says when its secret
  was last changed; one older than a year stands out.
- `dcimsum admin change-key` seals every stored secret with a new key, and a backup from before still opens ([Another
  secret key](https://github.com/kanggu12/dcimsum/blob/v0.6.0/docs/running.md#another-secret-key)).
- Alert channels pick and leave out by group and kind of issue, room, rack, role, tag, type of device and name, have
  hours of the week, repeat, pass on what nobody acknowledges, say who acknowledged and send a heartbeat. The form shows
  what the channel would have told in the last week and how a message reads
  ([Alerts](https://github.com/kanggu12/dcimsum/blob/v0.6.0/docs/connections.md#alerts)).
- Issues of racks, rooms and dcimsum itself: a rack over its power budget or weight, a PDU, a circuit or a UPS over its
  rating, spare parts that run low, clusters, NetBoxes and secret stores that do not answer, backups that fail, a disk
  that fills. A channel from before tells of what it did until these kinds are taken in.
- Limits of a room or a device in place of those of the settings, and maintenance windows for several things at once and
  for every week.
- `/metrics` has what the database takes and how full the disk with the data is.
- Graphs of any time: a stretch dragged out is what the page shows, steps back and forward, and the week before as a
  thin line. UPSes, cooling units, rooms, a device's answers over time, GPU clocks with what holds them down, port
  errors and the hours in which issues began have graphs, and a disk that fills up says in how many days.
- On the floor plan: the search goes to a rack where it stands, rows are set out facing each other, the plan turns by
  quarters, and two fingers move it on a trackpad. Racks of any rows stand beside each other, and vertical PDUs are
  drawn along the rear.
- Consoles: buttons for F1 to F12 and Del, two beside each other, a page of those that are open, and ten seconds to take
  back a tab that was closed. The serial port of an iDRAC, iLO 5, XClarity or OpenBMC behind a jump host opens over the
  BMC's SSH, as their makers' guides have it; that was not tried on real ones.
- What the data takes, by kind, on the Settings page: how fast it grows, how full the disk is and when it is full. Daily
  backups can leave the readings out ([What the data
  takes](https://github.com/kanggu12/dcimsum/blob/v0.6.0/docs/running.md#what-the-data-takes)).
- On the command line: `stores`, `storage`, `limits`, `credentials uses`, `try` and `replace`, and conditions of
  `alerts`. MCP clients have tools for the same.

### Changed

- The floor plan draws only what changes: a step of zooming in a room of 200 racks takes a fifth of the time.
- A serial console stands in 80 by 25 characters, or 100 by 31, or as large as the window, so that the pages of firmware
  are whole. It waits five minutes for a BMC that stops answering, and keeps what was printed.
- A rack whose PDUs are all metered draws what they measure, on every page and in the graphs. Its devices without a BMC
  counted as nothing.
- Graphs of rooms and of everything are added up once an hour: half a year of 20,000 devices took most of a minute.
- Histories past their time are deleted a little at a time. In one write that kept everyone who saved something waiting
  for half a minute at 20,000 devices. An SQLite file gives back to the disk what is free in it.
- Words, signs, figures and fields that stand beside each other are on one line on every page, panes have the same gaps,
  and words come in fewer sizes.
- What waits behind a dialog, a menu or the search goes out of focus, and power is drawn in a pale gold that is not
  taken for the amber of a warning.
- The Compose files limit the log that Docker keeps to 100 MB.

### Fixed

- A device that did not answer once over SSH was critical as soon as its BMC was read.
- A PDU, a circuit or a UPS over its rating was an issue no more when one reading was missed, and a new one with the
  next.
- A reading at its limit opened and closed an issue every few minutes. It is over only when it is 2 °C or 2 percentage
  points back under it.
- What a message told of that its receiver refused was never told again, and after a maintenance window everything was.
- A serial port that another program took was taken back as soon as somebody typed.
- A console whose line broke without a word showed nothing, and what was typed was lost or was carried out later.
- After a power order beside a console the keyboard was not in it any more.

## [0.5.0] - 2026-12-23

Several servers work on one database at once: each answers and stores, and the others go on when one is gone. The
database behind them can be kept on several machines too, with all of them in its address.

### Added

- Every server on a PostgreSQL, a MySQL or a MariaDB answers its pages and stores what they send. One of them leads: it
  also collects, sends the alerts, makes the backups and holds the consoles, and any other passes on to it what only it
  can do. Before, one worked and the others answered nothing until it was gone ([Several
  servers](https://github.com/kanggu12/dcimsum/blob/v0.5.0/docs/running.md#several-servers)).
- A page open at one server shows within a second what was changed at another.
- An address with several database servers in it, as `postgres://dcimsum:…@db1,db2,db3/dcimsum`, also for MySQL and
  MariaDB. dcimsum works with the one that takes writes, and finds the next one when that changes. MariaDB and Percona
  XtraDB Cluster work with Galera, where each node takes writes.
- The backups of all servers in one list, which says where each one is.
- The servers with who leads and who cannot be reached, on the Settings page, with `dcimsum servers`, `GET /servers`,
  MCP's `list_servers`, and as `dcimsum_servers` and `dcimsum_leader` for Prometheus. The chart's rules alert when one
  is missing.
- `--peer-url`, for a server that the others do not reach at the address it finds for itself.
- `/metrics?each=1`, for a Prometheus that reads each of several servers by itself: the leader alone tells of the
  devices.
- `scripts/ha.sh` runs three servers on three database servers, ends some of them while changes are stored, and says for
  how long anything was in the way and whether anything was lost. What it measured is in
  [Availability](https://github.com/kanggu12/dcimsum/blob/v0.5.0/docs/architecture.md#availability): a leader that is
  killed is followed after about 10 seconds, the others mostly go on storing meanwhile, and no change that was confirmed
  was lost.

### Changed

- With the chart, the Service leads to every pod, and `replicas: 3` is three servers at work. The label
  `dcimsum-at-work` and the role for it are gone. A PostgreSQL of three instances or more that the chart has made keeps
  every change on two of them before it is confirmed. The pages are away for some seconds while 0.4.0 is replaced.
- `/api/v1/health` answers 200 at every server that works, and 503 while a command such as `restore` is at work on the
  database. `?standby=ok` at `/api/v1/info` has no meaning any more.
- A page that hears nothing from the server for a minute connects again, as when a server stands still or a notebook was
  asleep. `GET /events` says `ping` every 25 seconds for it.
- A server ends when a newer version has brought its database up to date, and says so. The database is brought up to
  date by the first server of the new version, also while older ones are at work.
- `restore` and the other commands that no server may work beside say which servers are at work, and wait for one that
  ended without a word.

### Fixed

- On a MySQL with Group Replication nothing that was read by SSH was stored, as one table had no key.
- A server that was gone in the middle of a write held up the next one for up to a minute.
- A write that had to wait for longer than half a minute for another one was refused.
- The log said for every request that the database does not answer.

## [0.4.0] - 2026-12-22

Quicker with large installations, new servers planned many at a time, a search that finds cables and circuits, a guide
for the first days, and some seventy faults fixed that turned up when 0.3.0 was walked through from end to end.

### Added

- Work orders plan several new servers in one go, their names and units counting on. A cable can go to a server that the
  same work order puts in, and a move to another rack shows the cables of its device and plans the steps that disconnect
  and connect them.
- The search finds cables by their label, power circuits and panels, work orders by their title and devices, and spare
  parts, also as `GET /search` and with MCP's `search`.
- Circuits of a panel are added several at a time, on the page, with `--count` and through the API, and a PDU is made
  and plugged into its circuit without leaving the Power page.
- A spreadsheet can leave out the rows that cannot be taken in and take the rest. It reads units written as 14-15 or
  U14~15, and says which columns are not taken.
- Where a spare part went and when is shown with the part and on the device it went into (`GET /spares/moves`).
- Labels for the devices that a work order puts in, or that are selected in the device list.
- What a check of the rack found stands on the page of the device.
- A page for a patch panel: its pairs from the first day on, and no fields for collecting from it.
- Documents: [the first days](https://github.com/kanggu12/dcimsum/blob/v0.4.0/docs/guide.md), [how to prepare machines
  and what a failed collection means](https://github.com/kanggu12/dcimsum/blob/v0.4.0/docs/collection.md), and the guide
  to installing in four parts.

### Changed

- **Work orders** are in the bar of every page, and what was **Jobs** there is **Job history** in the menu Manage.
- A device that a work order puts in is active unless something else is picked. It was planned, and was then not
  collected from and missing from the power it draws.
- A power cable into a power supply that has failed counts as giving no power: in what a failure takes down, in the
  devices that are not redundant, and in the load of the PDU.
- A cable written without its kind is a power cable when an end is in an outlet of a PDU or a UPS.
- The Power page folds the panels of a large installation, says "-" where nothing was read instead of 0 kW, and has a
  heading over what happens if a part fails.
- The job history names what an order was and which device it was for.
- `dcimsum device` prints the value of each fact last.
- With 20,000 servers and 80,000 cables: a file with all of it is taken in within 35 seconds and took 108, the Power
  page opens in 0.1 seconds and took 1.4, and what a device's page asks about its power takes 11 ms and took 630.
  `scripts/scale.sh` measures it.

### Fixed

- A work order lost its time when the maintenance window it was planned in was canceled or cleaned up after 90 days.
- Someone who chose to keep their own change of a work order or a step put back the old values of everything another
  person had changed, also of one that had been called off.
- A fault of a cooling unit or a UPS that stands on the floor, a leak among them, was of no room: a channel for that
  room was not told, a maintenance window of the room did not cover it, and `/metrics` gave it no room.
- What a person was about to mark changed under their thumb when someone else marked it, in a check of a rack and in the
  steps of a work order. A double tap on Done marked two steps, and the sheet for a difference could not be saved after
  a conflict.
- The only step of a work order, taken back, left it done and out of the list.
- A PDU or a UPS made another kind stayed in its circuit and on the plan, and the file of such an installation was
  refused by a new one.
- A copied rack had patch panels without their pairs.
- Every look of an admin at the overview worked out in a write what removing the example would do: four seconds with
  PostgreSQL, in which nothing was stored.
- The forms of the power chain left out a number with a decimal point or below 0 without a word, and so did the commands
  for spare parts and weights with one below 0.
- A power order through PDU outlets that nothing can switch was taken and then failed.
- A place for a rack in a room of a kilometer took 6 GB of memory.
- What an openDCIM or a NetBox carries over with a change is told in the language of the page.
- Lists of checks and work orders on the command line stopped at 500 and 1,000.

## [0.3.0] - 2026-12-22

The power from the UPS to each plug, cooling units and leaks, patch panels and labels, warranties and spare parts, work
at the racks planned in steps, racks checked from a phone, the screen of a BMC in the browser, power through PDU
outlets, cluster nodes taken out of work before a power order, and openDCIM to import from.

### Added

- The power chain: the UPSes and utility feeds, the panels they feed, the circuits of each panel and the circuit each PDU
  is plugged into. The Power page shows each part's load against its rating, what each rack has left of its budget, and
  what goes dark or loses its second feed when a source, a panel, a circuit or a PDU fails. A device whose power cables
  all go through one part, and a part that would be over its rating if the other side failed, are issues.
- UPSes and cooling units as kinds of device, read over SNMP (UPS-MIB and APC InRow), and leak detectors read over
  Redfish. An object of the floor plan tied to one shows what it reads, in 2D, in 3D and in its side panel, and the Power
  page shows each UPS on mains or on battery with the minutes left. A leak, a UPS on battery, a UPS battery low and a
  cooling unit's alarm are issues and alerts.
- Warranties and support: a device's purchase day, the last day of its warranty and its support contract, and a model's
  end of sale and end of support, entered once for the model. A warranty that ends within 90 days (the setting
  `health.warranty_days`) and a model out of support are issues. The device list filters and sorts by both days, and
  shows the warranties that end in each month of the coming year, each month a link to its devices (`warranty_month`).
- Spare parts on their own page: what each room keeps, put in and taken out, with the parts below their minimum marked.
- Patch panels with paired ports: front port N is wired to rear port N, written F3 and R3, and a cable plugs into either.
  A cable is followed from a device's port through the panels to the port at its far end, on the device's network tab,
  the cables page and the cable map, with the API, `dcimsum trace` and the MCP tool `follow_cable`. A way that stops at a
  panel or comes back on itself says so. LLDP is held against the device at the far end, so a cable through a panel is
  no longer drift.
- Labels to print for cables (one for each end, with both ends' rack, unit, device and port), racks and devices, with a
  QR code of the page if wanted, in the usual sizes or any size in millimeters, one to a page or on A4 sheets, from the
  Labels page, the API and `dcimsum labels`.
- Work orders: a move, an install or a removal planned in steps (move a device, install a new one, remove one, connect
  or disconnect a cable, a note), with an assignee, a time and a link to the ticket. Each step changes the records when
  it is marked done, with an entry in the audit log, and first says what changed since it was planned. A device a step
  installs with an address, or moves to where another credential fits it, waits for an admin to confirm how it is
  reached, whoever marks the step done. A move or a connection marked done by mistake is taken back from its toast or
  the step's menu while the records are as it left them, also with `dcimsum work undo` and the MCP tool
  `undo_work_step`; an install or a disconnection asks first, naming the change. The racks are drawn as the work will
  leave them, a move step draws its rack to pick the units from, and a phone goes through the steps one at a time. Work
  orders with a time are in the calendar feed.
- Rack checks: a rack opened on a phone from its QR code is checked from the top unit down, each device marked as
  recorded, missing or different, with the serial on its label, a note and a photo, and a device that is not on record
  added. Two people can check one rack together. What was found goes to the drift page, where the serial is taken into
  the record, the device found is added, or it is left as it is. A check ended early leaves the devices nobody looked at
  unmarked and counts as partial. The racks say when each was last fully checked, and a rack with devices that was not
  checked within the days of the setting `health.rack_check_days` is a warning of the rack (off by default).
- Power through PDU outlets: a device without a BMC is turned on, off and off and on again through the outlets its power
  cables go to, over SNMP with a write credential of its own (APC rPDU2 and the older rPDU, Raritan PDU2), with the same
  dialog, roles, audit log and confirmation as orders to a BMC. Every PDU of the device is reached and read before any
  outlet is switched, an order is refused while another device's cable is in one of its outlets, and each outlet is
  read back before the order is done. A PDU's page turns one outlet on or off, with the cluster nodes, the drain and
  the other power cables of the device on it.
- Before a server is shut down, turned off or restarted, the power dialog shows what its Slurm and Kubernetes clusters
  run on it. Where a cluster allows it and the order asks for it, as the power dialog does by default, dcimsum drains or
  cordons the node first, waits until it is empty, and puts it back into work once the server was seen to start again,
  or at once when nothing was switched. It uncordons only a node it cordoned itself. Every step is in the job and the
  audit log.
- A device's screen in the browser: dcimsum signs in to the BMC's KVM (plain VNC, or OpenBMC's KVM) through the same
  access path, roles, audit log and idle limit as the other consoles. `dcimsum screen NAME` passes it to a VNC viewer on
  your own machine, with a password that holds for that run.
- Import from openDCIM 26.01: data centers, zones, cabinets, devices with their slots and warranties, network and power
  connections, power panels with the circuits their PDUs are on, and patch panels with their paired ports, from the
  Import and export page, the API, `dcimsum opendcim` and MCP. The openDCIM is kept with its password or API key
  encrypted, and what cannot be carried over is listed by its openDCIM name and id.
- Patch panels with their paired ports come in from sheets, which have a column for them both ways, and from NetBox,
  where a panel whose front ports each go to one rear port becomes one with as many pairs, and its cables take the F and
  R names.
- Commands, API operations and MCP tools for all of it: 90 tools now.

### Changed

- A new CA certificate for a cluster or a followed NetBox, or a change to whether NetBox's certificate is checked, asks
  for its token or password again, as a new address does.

### Upgrading

- The first start of 0.3.0 brings the database from schema 4 to schema 9. A version before it does not open the database
  after that, so make a [backup](https://github.com/kanggu12/dcimsum/blob/v0.3.0/docs/install.md#backup-and-restore)
  first if you may want to go back.

## [0.2.1] - 2026-12-21

A fix release: moves taken back by the keys on a rack's page, an IPMI console that could stand still, the audit log on
MariaDB 13.1, and four pages where a button was out of sight, or a pane out of line, at some window widths.

### Fixed

- On a rack's page and in its row, Ctrl+Z pressed twice at once took one move back, and pressed as a device was put down
  it took none. Each now waits for the one before.
- An IPMI serial console could stand still for good when the network lost the BMC's packets for a few seconds while the
  machine printed: once their numbers had gone more than half way round, the BMC and dcimsum sent one packet back and
  forth thousands of times a second, with nothing shown. The console now opens the port again, says that some output is
  missing, and goes on.
- On MariaDB 13.1 the audit log, narrowed to a kind of thing and what was done to it, could be empty: the server's filter
  of row ids gave no rows when they were read newest first. dcimsum leaves that filter off on MariaDB.
- In the list of jobs, Stop was past the side of the table at 744 and 1024 px. Below 1280 px the end of a job is left to
  its start and duration, and below 768 px the count of what waits is left to the bar.
- In the ports of a switch, Edit cable was past the side of the table at 744 and 1024 px. A cable's state goes under its
  device when the row has no room for it beside.
- At the top of the API reference, the token's name broke in two at 1024 px, and the two boxes stood out of line when
  one description was longer. Copy stands under the command now.
- On the overview, the pane of what needs attention was farther from its foot than from its top when its head had a
  button, and the tone under the pointer on the last open issue stopped short of its pane's edge.

## [0.2.0] - 2026-12-21

Consoles in the browser, the state of the clusters the machines work in, photos, weights, and a NetBox that is followed.

### Added

- Consoles: a device's shell over SSH, its serial port through the BMC, and the BMC's own command line, in the browser
  and with `dcimsum console`. They go on when the page is closed, others can watch and take over, and the text can be
  searched and saved. The setting `console.role` says who has them: admins, operators too, or nobody.
- Clusters: what Kubernetes, Slurm and Prometheus say of each machine, on its page, in the list, on the plan, in the
  overview and as issues, read every minute.
- Following a NetBox: what is new there comes in every hour, every day or every week. A value that someone changed here
  stays and is named, unless NetBox is set to win, and nothing is deleted.
- The maintenance windows in everyone's own calendar program, which subscribes to an address that opens nothing else.
- Photos of racks and devices, from a file or straight from the camera of a phone. Where they were taken is removed from
  them.
- The weight of devices and the weight limit of racks, on the plan, in the lists and in `/metrics`, with a word when a
  device would put its rack over it.
- A rack's whole row side by side, from the front or the rear, where a device is dragged from rack to rack.
- Two to eight devices compared line by line, recorded and collected, with what differs marked.
- The filters, search and order of a list saved under a name, for yourself or for everyone.
- More read over SSH: who is signed in, the partitions, LVM, RAID and file systems of every disk, hardware RAID
  controllers with storcli, perccli and ssacli, the CUDA version, and the switch port each InfiniBand port is plugged
  into. A degraded array, a failed disk behind a controller and a failed cache battery are issues.
- `dcimsum qr` prints the QR code of a device's or a rack's page in the terminal, or writes it as SVG or PNG.
- Commands and operations of the API for all of it, and MCP tools for most: `dcimsum clusters`, `netbox`, `photos`,
  `compare`, `views` and more.
- dcimsum can be served under a path of an address that others share, such as `https://example.com/dcim`.

### Changed

- Lists and menus hang from the field or button that opened them, their words under each other, and stay in the window
  of a phone. Rows are taller under a finger.
- The power dialog says how many people are signed in before a machine is shut down or restarted.
- Viewers can select devices in the list of a rack, to compare them.
- nginx in front of dcimsum needs a `map` block and two more lines to pass consoles on: see [behind a reverse
  proxy](https://github.com/kanggu12/dcimsum/blob/main/docs/running.md#behind-a-reverse-proxy).
- What the server says of a problem stands folded under the page's own words, which are in the page's language.
- Every secret field has a button that shows what was typed.
- A link at the top of every page skips the menus for the keyboard.
- A table, or a row of racks, that is wider than its place fades at the side where there is more.

### Fixed

- Fans that the BMC reports in percent were shown as RPM. They are `fan.duty` now.
- A failed or refused SSH collection was called no answer.
- The overview read the hottest inlet from racks only, and missed devices outside them.
- Placing many racks with the keyboard filled the aisles, and a row begun near a wall was not drawn.
- A user that already exists was said twice in its form.

## [0.1.0] - 2026-12-21

The first release of dcimsum: a console for server rooms in one binary, which keeps where every device stands and
reads from the devices themselves what each one is. [What dcimsum
does](https://github.com/kanggu12/dcimsum/blob/v0.1.0/docs/features.md) goes through it part by part.

### Added

- Floor plans drawn to scale with tools for rows of racks, walls, doors and cooling, seen from above or in 3D, over a
  picture of the building, and saved as SVG or PNG or printed.
- Racks with their front and back, where devices are dragged to other units and bays, added, copied and moved many at
  once, with undo.
- Collection from servers over SSH without an agent, from BMCs over Redfish or IPMI, and from switches and PDUs over
  SNMP, with jump hosts for SSH and Redfish. Host keys and certificates are pinned on first use.
- A scan of a network for servers and BMCs that are not recorded yet.
- Drift: what is recorded beside what was collected, with the collected value taken into the record for one device or
  many, and the devices unlike the others of their role and model.
- Cables recorded from LLDP and the MAC tables of switches, or by hand, with a diagram of them by switch and rack.
- Readings of load, memory, disks, GPUs, network, power and temperatures for up to 180 days, and `/metrics` for
  Prometheus, with the units and the power limit of every rack.
- Issues found in what was collected, sent to webhooks, Slack, Microsoft Teams and mail, with maintenance windows.
- Power control through the BMC, for one device or many: on, shut down, restart, force off, force restart, the next
  boot device and the identify light. Each order says what the BMC showed afterwards.
- IP networks with their free addresses.
- Import from CSV, XLSX, NetBox and dcimsum files; export to CSV, XLSX, an ssh_config, an Ansible inventory and a
  dcimsum file.
- Users with the roles viewer, operator and admin, API tokens, an audit log, the history of every collected value, and a
  backup of the database every day.
- The data in SQLite with nothing to set up, or in PostgreSQL, MySQL or MariaDB, where further servers can stand by and
  take over when the one at work is gone. A backup of one database goes into any other.
- Sign-in with an OpenID Connect provider such as Keycloak, or with a directory such as Active Directory or OpenLDAP,
  with the role decided by the groups there.
- An HTTP API described by OpenAPI 3.1, and a command line that works with it.
- An MCP server, at `/mcp` and as `dcimsum mcp`, with 49 tools for agents and editors, each within the role of its
  token.
- A setup in the browser or the terminal, pages in English and Korean that need no internet access, and an example data
  center to try.
- Archives for Linux on x64 and arm64, an install script that can be followed by `dcimsum service install` for systemd, a
  container image, Docker Compose files and a Grafana dashboard. Archives, image and chart have signed build records,
  which `gh attestation verify` checks.
- A Helm chart with several servers on one database, an Ingress or an HTTPRoute of the Gateway API, a PostgreSQL made by
  the CloudNativePG operator, and a ServiceMonitor, alert rules and the dashboard for Prometheus and Grafana.
