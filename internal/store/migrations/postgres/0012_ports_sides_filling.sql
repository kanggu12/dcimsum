-- The schema of sqlite/0012_ports_sides_filling.sql for PostgreSQL. What the columns are is said there.

ALTER TABLE devices ADD COLUMN bmc_ssh_port BIGINT CHECK (bmc_ssh_port BETWEEN 1 AND 65535);
ALTER TABLE devices ADD COLUMN stand_side TEXT COLLATE "C" NOT NULL DEFAULT 'auto' CHECK (stand_side IN ('auto', 'left', 'right'));

UPDATE alert_channels SET match_except = jsonb_set(match_except::jsonb, '{codes}', coalesce(match_except::jsonb -> 'codes', '[]'::jsonb) || '["filesystem.filling"]'::jsonb)::text
  WHERE codes = '[]' AND code_groups = '[]';
