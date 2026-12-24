-- What the BMC of a machine and its operating system tell, each of its own.

-- What happened to a device and when, as its hardware and its system told it: entries of the BMC's log, errors
-- of the kernel, that it was turned on or off or started again. source is which side told it. at is when it
-- happened, by the clock of this server: a BMC whose clock is wrong is corrected by how wrong it is, and what
-- came without a time has that of seen_at, when it was read. kind and part are what it is of, worked out from
-- the words of it, and level how bad it is; fault is an error of the hardware itself, which a machine does not
-- get over by being cooler. message is the device's own words. Those of a kernel can name what
-- a machine is used for, so with private set only operators get them. ref tells entries of one side apart, so
-- that one that is read again is kept once.
CREATE TABLE device_events (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  source    TEXT    NOT NULL CHECK (source IN ('bmc', 'os')),
  ref       TEXT    NOT NULL,
  at        INTEGER NOT NULL,
  seen_at   INTEGER NOT NULL,
  kind      TEXT    NOT NULL,
  level     TEXT    NOT NULL CHECK (level IN ('info', 'warning', 'critical')),
  part      TEXT    NOT NULL DEFAULT '',
  message   TEXT    NOT NULL DEFAULT '',
  fault     INTEGER NOT NULL DEFAULT 0 CHECK (fault IN (0, 1)),
  private   INTEGER NOT NULL DEFAULT 0 CHECK (private IN (0, 1)),
  -- One that is there under another name: the same entry of a BMC's log, read in another way. It is in no list.
  twin      INTEGER NOT NULL DEFAULT 0 CHECK (twin IN (0, 1))
) STRICT;
CREATE UNIQUE INDEX device_events__ref ON device_events (device_id, source, ref);
CREATE INDEX device_events_device ON device_events (device_id, at);
CREATE INDEX device_events_at ON device_events (at, level, source, twin);
-- What is worth a look over all devices is a small part of them.
CREATE INDEX device_events_bad ON device_events (at) WHERE level <> 'info';

-- Where the watts of a device come from, bmc or ssh, and whether and when that side answered last: a machine
-- whose BMC gives none, or does not answer, may say itself what it draws.
ALTER TABLE device_now ADD COLUMN power_from TEXT NOT NULL DEFAULT '' CHECK (power_from IN ('', 'bmc', 'ssh'));
ALTER TABLE device_now ADD COLUMN power_ok INTEGER NOT NULL DEFAULT 0 CHECK (power_ok IN (0, 1));
ALTER TABLE device_now ADD COLUMN power_seen_at INTEGER;
UPDATE device_now SET power_from = 'bmc', power_ok = bmc_ok, power_seen_at = bmc_seen_at WHERE power_watts IS NOT NULL;
-- When the machine started last, as its system said, and the id that its kernel gave that start.
ALTER TABLE device_now ADD COLUMN booted_at INTEGER;
ALTER TABLE device_now ADD COLUMN boot_id TEXT NOT NULL DEFAULT '';
-- How much of the time, in percent, something on it waited for a processor, for memory and for a disk, and
-- what went through all its ports, in bytes a second.
ALTER TABLE device_now ADD COLUMN stall_cpu REAL;
ALTER TABLE device_now ADD COLUMN stall_memory REAL;
ALTER TABLE device_now ADD COLUMN stall_io REAL;
ALTER TABLE device_now ADD COLUMN net_rx REAL;
ALTER TABLE device_now ADD COLUMN net_tx REAL;

-- How the hardware of a machine is by its BMC, as the page of all BMCs shows it: added up from the tables of
-- its sensors and power supplies when they are read, as adding them up for every machine each time somebody looks
-- would read a hundred sensors of each. margin_c is how many degrees the sensor nearest to its limit has left to it,
-- and margin_sensor and margin_at are its name and what it read.
CREATE TABLE bmc_now (
  device_id     INTEGER PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
  psus          INTEGER NOT NULL DEFAULT 0,
  psus_ok       INTEGER NOT NULL DEFAULT 0,
  psu_watts     REAL,
  fans          INTEGER NOT NULL DEFAULT 0,
  fans_ok       INTEGER NOT NULL DEFAULT 0,
  margin_c      REAL,
  margin_sensor TEXT    NOT NULL DEFAULT '',
  margin_at     REAL
) STRICT;
