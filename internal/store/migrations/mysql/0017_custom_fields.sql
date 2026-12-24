-- The schema of sqlite/0017_custom_fields.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS custom_fields (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  field_key VARCHAR(40) NOT NULL,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('text', 'number', 'date', 'choice', 'boolean', 'link')),
  unit VARCHAR(255) NOT NULL DEFAULT '',
  description LONGTEXT NOT NULL DEFAULT (''),
  targets LONGTEXT NOT NULL CHECK (json_type(targets) = 'ARRAY'),
  choices LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(choices) = 'ARRAY'),
  former LONGTEXT NOT NULL DEFAULT ('{}') CHECK (json_type(former) = 'OBJECT'),
  position BIGINT NOT NULL DEFAULT 0,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT custom_fields__key UNIQUE (field_key),
  CONSTRAINT custom_fields__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

-- That a value is of one thing is held by the store alone, as with photos (0002).
CREATE TABLE IF NOT EXISTS field_values (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  field_id BIGINT NOT NULL,
  device_id BIGINT,
  rack_id BIGINT,
  value LONGTEXT NOT NULL,
  words VARCHAR(255) NOT NULL,
  number DOUBLE,
  FOREIGN KEY (field_id) REFERENCES custom_fields (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  FOREIGN KEY (rack_id) REFERENCES racks (id) ON DELETE CASCADE,
  UNIQUE INDEX field_values_device (device_id, field_id),
  UNIQUE INDEX field_values_rack (rack_id, field_id),
  INDEX field_values_words (field_id, words, device_id, rack_id),
  INDEX field_values_number (field_id, number, device_id, rack_id)
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE opendcims ADD COLUMN attributes LONGTEXT NOT NULL DEFAULT (''[]'') CHECK (json_type(attributes) = ''ARRAY'')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'opendcims' AND column_name = 'attributes');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;
