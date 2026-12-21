-- The schema of sqlite/0006_life_and_patching.sql for MySQL and MariaDB. What the tables and columns
-- are is said there, and how these files are written in 0001_init.sql.
--
-- MySQL has no IF NOT EXISTS for a column, as it has for a table: a column that is there already,
-- from a run of this file that was cut off, is passed over by migrateOne. A day is text of ten
-- letters.

ALTER TABLE devices ADD COLUMN bought_on VARCHAR(10) CHECK (bought_on IS NULL OR bought_on REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}$');

ALTER TABLE devices ADD COLUMN warranty_ends VARCHAR(10) CHECK (warranty_ends IS NULL OR warranty_ends REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}$');

ALTER TABLE devices ADD COLUMN support_contract LONGTEXT NOT NULL DEFAULT ('');

ALTER TABLE devices ADD COLUMN support_number LONGTEXT NOT NULL DEFAULT ('');

CREATE TABLE IF NOT EXISTS device_models (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  manufacturer VARCHAR(255) COLLATE {names} NOT NULL DEFAULT '',
  model VARCHAR(255) COLLATE {names} NOT NULL,
  end_of_sale VARCHAR(10) CHECK (end_of_sale IS NULL OR end_of_sale REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'),
  end_of_support VARCHAR(10) CHECK (end_of_support IS NULL OR end_of_support REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT device_models__manufacturer__model UNIQUE (manufacturer, model)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS spares (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  room_id BIGINT NOT NULL,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  manufacturer LONGTEXT NOT NULL DEFAULT (''),
  part_number LONGTEXT NOT NULL DEFAULT (''),
  quantity BIGINT NOT NULL DEFAULT 0 CHECK (quantity >= 0),
  minimum BIGINT NOT NULL DEFAULT 0 CHECK (minimum >= 0),
  location LONGTEXT NOT NULL DEFAULT (''),
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE RESTRICT,
  CONSTRAINT spares__room_id__name UNIQUE (room_id, name)
) CHARACTER SET utf8mb4 COLLATE {text};

ALTER TABLE devices ADD COLUMN panel_ports BIGINT CHECK (panel_ports IS NULL OR panel_ports BETWEEN 1 AND 512);
