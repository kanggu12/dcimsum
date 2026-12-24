-- The schema of sqlite/0014_reservations.sql for MySQL and MariaDB. What the columns are is said there.

CREATE TABLE IF NOT EXISTS rack_reservations (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  rack_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL,
  position_u BIGINT NOT NULL CHECK (position_u >= 1),
  height_u BIGINT NOT NULL CHECK (height_u >= 1),
  face VARCHAR(32) NOT NULL DEFAULT 'front' CHECK (face IN ('front', 'rear')),
  full_depth BIGINT NOT NULL DEFAULT 1 CHECK (full_depth IN (0, 1)),
  devices BIGINT NOT NULL DEFAULT 0 CHECK (devices >= 0),
  device_u BIGINT NOT NULL DEFAULT 0 CHECK (device_u >= 0),
  device_bays BIGINT NOT NULL DEFAULT 1 CHECK (device_bays >= 1),
  device_name VARCHAR(255) NOT NULL DEFAULT '',
  kind VARCHAR(32) NOT NULL DEFAULT 'server',
  manufacturer LONGTEXT NOT NULL DEFAULT (''),
  model LONGTEXT NOT NULL DEFAULT (''),
  power_w BIGINT CHECK (power_w IS NULL OR power_w > 0),
  weight_kg DOUBLE CHECK (weight_kg IS NULL OR weight_kg > 0),
  kept_until VARCHAR(10) CHECK (kept_until IS NULL OR kept_until REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'),
  note LONGTEXT NOT NULL DEFAULT (''),
  kept_by LONGTEXT NOT NULL DEFAULT (''),
  user_id BIGINT,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (rack_id) REFERENCES racks (id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE SET NULL,
  INDEX rack_reservations_rack (rack_id, position_u),
  INDEX rack_reservations_user (user_id)
) CHARACTER SET utf8mb4 COLLATE {text};

UPDATE alert_channels SET match_except = JSON_SET(match_except, '$.codes', JSON_ARRAY_APPEND(coalesce(JSON_EXTRACT(match_except, '$.codes'), JSON_ARRAY()), '$', 'space.reservation_over'))
  WHERE codes = '[]' AND code_groups = '[]' AND match_except NOT LIKE '%space.reservation_over%';
