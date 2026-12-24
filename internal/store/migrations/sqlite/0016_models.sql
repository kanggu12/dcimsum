-- What a model of device is like, kept once for all its devices, and the most power each device drew.

-- device_models had the days its maker sells and supports a model until. What it is as a thing in a rack
-- stands beside them now, each value null (or empty) where nobody has said: then what the library in the
-- binary (internal/catalog) has of the model goes for it. max_watts is the most one draws.
ALTER TABLE device_models ADD COLUMN kind TEXT NOT NULL DEFAULT '' CHECK (kind IN ('', 'server', 'switch', 'storage', 'pdu', 'patch_panel', 'ups', 'cooling', 'sensor', 'other'));
ALTER TABLE device_models ADD COLUMN part_number TEXT NOT NULL DEFAULT '';
ALTER TABLE device_models ADD COLUMN height_u INTEGER CHECK (height_u IS NULL OR height_u BETWEEN 0 AND 100);
ALTER TABLE device_models ADD COLUMN full_depth INTEGER CHECK (full_depth IS NULL OR full_depth IN (0, 1));
ALTER TABLE device_models ADD COLUMN weight_kg REAL CHECK (weight_kg IS NULL OR weight_kg > 0);
ALTER TABLE device_models ADD COLUMN max_watts INTEGER CHECK (max_watts IS NULL OR max_watts > 0);
ALTER TABLE device_models ADD COLUMN power_inlets INTEGER CHECK (power_inlets IS NULL OR power_inlets BETWEEN 1 AND 32);
ALTER TABLE device_models ADD COLUMN airflow TEXT NOT NULL DEFAULT '';
-- Its ports, as [{"group": "network", "names": "Ethernet1/[1-48]", "type": "10gbase-t"}].
ALTER TABLE device_models ADD COLUMN ports TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(ports));
-- The model of the library it is, by the library's names, where a person has said so: empty for the one
-- that is found by its own names, if any.
ALTER TABLE device_models ADD COLUMN library_manufacturer TEXT NOT NULL DEFAULT '';
ALTER TABLE device_models ADD COLUMN library_model TEXT NOT NULL DEFAULT '';

-- How many power supplies with a cable of their own a device has, null where nobody has said.
ALTER TABLE devices ADD COLUMN power_inlets INTEGER CHECK (power_inlets IS NULL OR power_inlets BETWEEN 1 AND 32);

-- The most power a device drew in the last 30 days, as it said itself, and the hour (since 1970) it was in,
-- kept up from sample_hours once an hour is over. To look for it in the hours of 20,000 devices each time
-- somebody asks for the models would take most of a minute.
CREATE TABLE device_peaks (
  device_id INTEGER PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
  watts     REAL    NOT NULL,
  hour      INTEGER NOT NULL
) STRICT;
