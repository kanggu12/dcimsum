-- The schema of sqlite/0028_reliability.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS reliability_devices (
  id BIGINT NOT NULL PRIMARY KEY,
  name LONGTEXT NOT NULL,
  kind VARCHAR(32) NOT NULL,
  maker LONGTEXT NOT NULL DEFAULT (''),
  model LONGTEXT NOT NULL DEFAULT (''),
  rack_id BIGINT,
  rack LONGTEXT NOT NULL DEFAULT (''),
  room_id BIGINT,
  room LONGTEXT NOT NULL DEFAULT (''),
  site_id BIGINT,
  site LONGTEXT NOT NULL DEFAULT (''),
  team_id BIGINT,
  gone_at BIGINT
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS reliability_spans (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  kind VARCHAR(16) NOT NULL CHECK (kind IN ('watched', 'planned', 'off')),
  from_at BIGINT NOT NULL,
  to_at BIGINT NOT NULL,
  CHECK (to_at > from_at),
  CONSTRAINT reliability_spans__device_id__kind__from_at UNIQUE (device_id, kind, from_at),
  INDEX reliability_spans_to (to_at)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS reliability_issues (
  id BIGINT NOT NULL PRIMARY KEY,
  device_id BIGINT NOT NULL,
  code VARCHAR(64) NOT NULL,
  opened_at BIGINT NOT NULL,
  critical_at BIGINT,
  eased_at BIGINT,
  acked_at BIGINT,
  closed_at BIGINT,
  gone BIGINT NOT NULL DEFAULT 0 CHECK (gone IN (0, 1)),
  INDEX reliability_issues_closed (closed_at)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS reliability_targets (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  site_id BIGINT,
  room_id BIGINT,
  team_id BIGINT,
  target DOUBLE NOT NULL CHECK (target > 0 AND target < 100),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CHECK ((site_id IS NOT NULL) + (room_id IS NOT NULL) + (team_id IS NOT NULL) = 1),
  CONSTRAINT reliability_targets__site_id UNIQUE (site_id),
  CONSTRAINT reliability_targets__room_id UNIQUE (room_id),
  CONSTRAINT reliability_targets__team_id UNIQUE (team_id),
  FOREIGN KEY (site_id) REFERENCES sites (id) ON DELETE CASCADE,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE CASCADE,
  FOREIGN KEY (team_id) REFERENCES teams (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};
