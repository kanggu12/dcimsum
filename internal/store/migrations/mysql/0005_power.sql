-- The schema of sqlite/0005_power.sql for MySQL and MariaDB. What the tables and columns are is said
-- there, and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS power_sources (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  kind VARCHAR(32) NOT NULL DEFAULT 'ups' CHECK (kind IN ('ups', 'utility')),
  side VARCHAR(32) NOT NULL DEFAULT '',
  rated_w BIGINT CHECK (rated_w IS NULL OR rated_w > 0),
  device_id BIGINT,
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT power_sources__name UNIQUE (name),
  INDEX power_sources_device (device_id),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS power_panels (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  room_id BIGINT NOT NULL,
  source_id BIGINT,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  volts BIGINT CHECK (volts IS NULL OR volts BETWEEN 1 AND 1000),
  amps BIGINT CHECK (amps IS NULL OR amps BETWEEN 1 AND 10000),
  phases BIGINT NOT NULL DEFAULT 3 CHECK (phases IN (1, 3)),
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT power_panels__room_id__name UNIQUE (room_id, name),
  INDEX power_panels_source (source_id),
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE RESTRICT,
  FOREIGN KEY (source_id) REFERENCES power_sources (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS power_circuits (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  panel_id BIGINT NOT NULL,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  breaker VARCHAR(255) NOT NULL DEFAULT '',
  volts BIGINT NOT NULL CHECK (volts BETWEEN 1 AND 1000),
  amps BIGINT NOT NULL CHECK (amps BETWEEN 1 AND 1000),
  phases BIGINT NOT NULL DEFAULT 1 CHECK (phases IN (1, 3)),
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT power_circuits__panel_id__name UNIQUE (panel_id, name),
  FOREIGN KEY (panel_id) REFERENCES power_panels (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS pdu_circuits (
  device_id BIGINT PRIMARY KEY,
  circuit_id BIGINT NOT NULL,
  INDEX pdu_circuits_circuit (circuit_id),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  FOREIGN KEY (circuit_id) REFERENCES power_circuits (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};
