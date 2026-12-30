-- The firmware on the parts of the devices, and the versions that are wanted.

-- One row for each part of a device that has firmware of its own, as it was read last. It is worked out from the facts in
-- the write that stores them, so that the list of versions reads no facts.
--   part          bios, bmc, system (a switch, a PDU or a UPS itself), nic, gpu, raid or disk.
--   slot          what the part is called in its device, as sda or mlx5_0; empty for one that a device has one of.
--   source        the way that told it.
--   manufacturer and model are those of the part. The firmware of a BIOS, a BMC and a system is made for the device they
--                 are in, so they have those of the device: as it is on record, and else as it calls itself.
--   mixed         1 where the device has another part of the same model with another version. Such a device is counted with
--                 two versions, and once in all.
CREATE TABLE device_firmware (
  device_id    INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  part         TEXT    NOT NULL CHECK (part IN ('bios', 'bmc', 'system', 'nic', 'gpu', 'raid', 'disk')),
  slot         TEXT    NOT NULL DEFAULT '',
  source       TEXT    NOT NULL CHECK (source IN ('ssh', 'bmc', 'snmp')),
  manufacturer TEXT    NOT NULL DEFAULT '',
  model        TEXT    NOT NULL DEFAULT '',
  version      TEXT    NOT NULL,
  mixed        INTEGER NOT NULL DEFAULT 0 CHECK (mixed IN (0, 1)),
  PRIMARY KEY (device_id, part, slot)
) WITHOUT ROWID, STRICT;
-- The versions of each model with their counts are read from this alone, in its order.
CREATE INDEX device_firmware_model ON device_firmware (part, manufacturer, model, version, device_id);
CREATE INDEX device_firmware_mixed ON device_firmware (part, device_id, manufacturer, model, version) WHERE mixed = 1;

-- The version that is wanted on every part of a model.
--   firmware  is the wanted version. version counts the changes of the row, as in every table.
--   rule      exact for this version alone, and least for it or a newer one.
--   url       where its maker has it.
--   tell      1 for an issue at every device that has another one.
CREATE TABLE firmware_wants (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  part         TEXT    NOT NULL CHECK (part IN ('bios', 'bmc', 'system', 'nic', 'gpu', 'raid', 'disk')),
  manufacturer TEXT    NOT NULL COLLATE NOCASE DEFAULT '',
  model        TEXT    NOT NULL COLLATE NOCASE,
  firmware     TEXT    NOT NULL,
  rule         TEXT    NOT NULL DEFAULT 'least' CHECK (rule IN ('exact', 'least')),
  note         TEXT    NOT NULL DEFAULT '',
  url          TEXT    NOT NULL DEFAULT '',
  tell         INTEGER NOT NULL DEFAULT 0 CHECK (tell IN (0, 1)),
  version      INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL,
  UNIQUE (part, manufacturer, model)
) STRICT;
