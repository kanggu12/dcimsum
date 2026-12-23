-- The schema of sqlite/0012_ports_sides_outlets.sql for PostgreSQL. What the columns are is said there.

ALTER TABLE devices ADD COLUMN bmc_ssh_port BIGINT CHECK (bmc_ssh_port BETWEEN 1 AND 65535);
ALTER TABLE devices ADD COLUMN stand_side TEXT COLLATE "C" NOT NULL DEFAULT 'auto' CHECK (stand_side IN ('auto', 'left', 'right'));
