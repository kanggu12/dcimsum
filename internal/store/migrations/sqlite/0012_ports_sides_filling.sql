-- Where a BMC's command line is, and which side of the rack a device of no height stands along.

-- bmc_ssh_port is null for the usual port. stand_side is as seen from the rear, and auto where the name
-- of the device says it.
ALTER TABLE devices ADD COLUMN bmc_ssh_port INTEGER CHECK (bmc_ssh_port BETWEEN 1 AND 65535);
ALTER TABLE devices ADD COLUMN stand_side TEXT NOT NULL DEFAULT 'auto' CHECK (stand_side IN ('auto', 'left', 'right'));

-- A disk that will be full soon is a kind of issue of its own. As in 0011, a channel that told of every kind
-- does not begin to tell of it by itself.
UPDATE alert_channels SET match_except = json_set(match_except, '$.codes', json_insert(coalesce(json_extract(match_except, '$.codes'), '[]'), '$[#]', 'filesystem.filling'))
  WHERE codes = '[]' AND code_groups = '[]';

-- With serial_log what the serial port of a device prints is kept, as it came. Of each device there is an end to
-- it, in days and in size.
ALTER TABLE devices ADD COLUMN serial_log INTEGER NOT NULL DEFAULT 0 CHECK (serial_log IN (0, 1));
CREATE TABLE serial_log (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  at        INTEGER NOT NULL,
  data      BLOB    NOT NULL
) STRICT;
CREATE INDEX serial_log_device ON serial_log (device_id, id);
CREATE INDEX serial_log_at ON serial_log (at);
