-- The schema of sqlite/0025_energy.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS energy_meters (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  site_id BIGINT,
  room_id BIGINT,
  device_id BIGINT,
  name LONGTEXT NOT NULL,
  from_hour BIGINT,
  until_hour BIGINT,
  kept_hour BIGINT NOT NULL DEFAULT 0,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CHECK ((site_id IS NULL) <> (room_id IS NULL)),
  FOREIGN KEY (site_id) REFERENCES sites (id) ON DELETE CASCADE,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL,
  INDEX energy_meters_site (site_id),
  INDEX energy_meters_room (room_id),
  INDEX energy_meters_device (device_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS energy_hours (
  meter_id BIGINT NOT NULL,
  hour BIGINT NOT NULL,
  watts DOUBLE NOT NULL,
  PRIMARY KEY (meter_id, hour),
  FOREIGN KEY (meter_id) REFERENCES energy_meters (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS energy_months (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  site_id BIGINT,
  room_id BIGINT,
  month VARCHAR(7) NOT NULL,
  kwh DOUBLE NOT NULL CHECK (kwh > 0),
  cost DOUBLE CHECK (cost >= 0),
  note LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CHECK ((site_id IS NULL) <> (room_id IS NULL)),
  FOREIGN KEY (site_id) REFERENCES sites (id) ON DELETE CASCADE,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE CASCADE,
  CONSTRAINT energy_months_site__month UNIQUE (site_id, month),
  CONSTRAINT energy_months_room__month UNIQUE (room_id, month)
) CHARACTER SET utf8mb4 COLLATE {text};
