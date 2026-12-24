-- The schema of sqlite/0016_models.sql for MySQL and MariaDB. What the tables and columns are is said
-- there, and how a column is added in 0008_ops.sql.

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN kind VARCHAR(32) NOT NULL DEFAULT '''' CHECK (kind IN ('''', ''server'', ''switch'', ''storage'', ''pdu'', ''patch_panel'', ''ups'', ''cooling'', ''sensor'', ''other''))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'kind');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN part_number LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'part_number');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN height_u BIGINT CHECK (height_u IS NULL OR height_u BETWEEN 0 AND 100)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'height_u');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN full_depth BIGINT CHECK (full_depth IS NULL OR full_depth IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'full_depth');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN weight_kg DOUBLE CHECK (weight_kg IS NULL OR weight_kg > 0)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'weight_kg');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN max_watts BIGINT CHECK (max_watts IS NULL OR max_watts > 0)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'max_watts');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN power_inlets BIGINT CHECK (power_inlets IS NULL OR power_inlets BETWEEN 1 AND 32)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'power_inlets');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN airflow VARCHAR(32) NOT NULL DEFAULT ''''',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'airflow');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN ports LONGTEXT NOT NULL DEFAULT (''[]'') CHECK (json_valid(ports))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'ports');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN library_manufacturer LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'library_manufacturer');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_models ADD COLUMN library_model LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_models' AND column_name = 'library_model');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE devices ADD COLUMN power_inlets BIGINT CHECK (power_inlets IS NULL OR power_inlets BETWEEN 1 AND 32)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'devices' AND column_name = 'power_inlets');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS device_peaks (
  device_id BIGINT NOT NULL PRIMARY KEY,
  watts DOUBLE NOT NULL,
  hour BIGINT NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};
