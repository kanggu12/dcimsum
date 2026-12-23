-- Where a BMC's command line is, and which side of the rack a device of no height stands along.

-- bmc_ssh_port is null for the usual port. stand_side is as seen from the rear, and auto where the name
-- of the device says it.
ALTER TABLE devices ADD COLUMN bmc_ssh_port INTEGER CHECK (bmc_ssh_port BETWEEN 1 AND 65535);
ALTER TABLE devices ADD COLUMN stand_side TEXT NOT NULL DEFAULT 'auto' CHECK (stand_side IN ('auto', 'left', 'right'));

-- A disk that will be full soon is a kind of issue of its own. As in 0011, a channel that told of every kind
-- does not begin to tell of it by itself.
UPDATE alert_channels SET match_except = json_set(match_except, '$.codes', json_insert(coalesce(json_extract(match_except, '$.codes'), '[]'), '$[#]', 'filesystem.filling'))
  WHERE codes = '[]' AND code_groups = '[]';
