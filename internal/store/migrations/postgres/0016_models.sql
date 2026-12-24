-- The schema of sqlite/0016_models.sql for PostgreSQL. What the tables and columns are is said there.

ALTER TABLE device_models ADD COLUMN kind TEXT COLLATE "C" NOT NULL DEFAULT '' CHECK (kind IN ('', 'server', 'switch', 'storage', 'pdu', 'patch_panel', 'ups', 'cooling', 'sensor', 'other'));
ALTER TABLE device_models ADD COLUMN part_number TEXT COLLATE "C" NOT NULL DEFAULT '';
ALTER TABLE device_models ADD COLUMN height_u BIGINT CHECK (height_u IS NULL OR height_u BETWEEN 0 AND 100);
ALTER TABLE device_models ADD COLUMN full_depth BIGINT CHECK (full_depth IS NULL OR full_depth IN (0, 1));
ALTER TABLE device_models ADD COLUMN weight_kg DOUBLE PRECISION CHECK (weight_kg IS NULL OR weight_kg > 0);
ALTER TABLE device_models ADD COLUMN max_watts BIGINT CHECK (max_watts IS NULL OR max_watts > 0);
ALTER TABLE device_models ADD COLUMN power_inlets BIGINT CHECK (power_inlets IS NULL OR power_inlets BETWEEN 1 AND 32);
ALTER TABLE device_models ADD COLUMN airflow TEXT COLLATE "C" NOT NULL DEFAULT '';
ALTER TABLE device_models ADD COLUMN ports TEXT COLLATE "C" NOT NULL DEFAULT '[]' CHECK (ports::jsonb IS NOT NULL);
ALTER TABLE device_models ADD COLUMN library_manufacturer TEXT COLLATE "C" NOT NULL DEFAULT '';
ALTER TABLE device_models ADD COLUMN library_model TEXT COLLATE "C" NOT NULL DEFAULT '';

ALTER TABLE devices ADD COLUMN power_inlets BIGINT CHECK (power_inlets IS NULL OR power_inlets BETWEEN 1 AND 32);

CREATE TABLE device_peaks (
  device_id BIGINT PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
  watts DOUBLE PRECISION NOT NULL,
  hour BIGINT NOT NULL
);
