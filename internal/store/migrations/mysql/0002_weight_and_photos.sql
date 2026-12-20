-- The schema of sqlite/0002_weight_and_photos.sql for MySQL and MariaDB. What the columns are is said
-- there.
--
-- MySQL has no IF NOT EXISTS for a column, as it has for a table: a column that is there already is
-- passed over by migrateOne.

ALTER TABLE devices ADD COLUMN weight_kg DOUBLE CHECK (weight_kg IS NULL OR weight_kg > 0);

ALTER TABLE racks ADD COLUMN max_weight_kg DOUBLE CHECK (max_weight_kg IS NULL OR max_weight_kg > 0);

-- That a photo is of one thing is held by the store alone, as that a quiet time is for one: MySQL
-- takes no check of a column that goes with another table's row.
CREATE TABLE IF NOT EXISTS photos (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  rack_id BIGINT,
  device_id BIGINT,
  caption LONGTEXT NOT NULL DEFAULT (''),
  type VARCHAR(32) NOT NULL CHECK (type IN ('image/png', 'image/jpeg', 'image/webp')),
  w_px BIGINT NOT NULL CHECK (w_px > 0),
  h_px BIGINT NOT NULL CHECK (h_px > 0),
  bytes BIGINT NOT NULL CHECK (bytes > 0),
  hash LONGTEXT NOT NULL,
  created_by LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  thumb LONGBLOB NOT NULL,
  data LONGBLOB NOT NULL,
  FOREIGN KEY (rack_id) REFERENCES racks (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  INDEX photos_rack (rack_id),
  INDEX photos_device (device_id)
) CHARACTER SET utf8mb4 COLLATE {text};
