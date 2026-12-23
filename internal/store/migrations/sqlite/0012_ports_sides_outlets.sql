-- Where a BMC's command line is, and which side of the rack a device of no height stands along.

-- bmc_ssh_port is null for the usual port. stand_side is as seen from the rear, and auto where the name
-- of the device says it.
ALTER TABLE devices ADD COLUMN bmc_ssh_port INTEGER CHECK (bmc_ssh_port BETWEEN 1 AND 65535);
ALTER TABLE devices ADD COLUMN stand_side TEXT NOT NULL DEFAULT 'auto' CHECK (stand_side IN ('auto', 'left', 'right'));
