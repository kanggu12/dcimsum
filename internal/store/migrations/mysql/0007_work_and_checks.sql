-- The schema of sqlite/0007_work_and_checks.sql for MySQL and MariaDB. What the columns are is said
-- there.
--
-- A migration that was cut off is run again from its first statement: each table is made only where
-- it is missing, with its indexes in it. MySQL takes no check on a column that a foreign key sets to
-- null, so that a work order is in a window or has a time of its own is left to dcimsum here.

CREATE TABLE IF NOT EXISTS work_orders (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  title VARCHAR(255) NOT NULL,
  kind VARCHAR(32) NOT NULL DEFAULT 'other' CHECK (kind IN ('move', 'install', 'remove', 'other')),
  state VARCHAR(32) NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'planned', 'under_way', 'done', 'called_off')),
  assignee_id BIGINT,
  quiet_time_id BIGINT,
  starts_at BIGINT,
  ends_at BIGINT,
  ticket_url LONGTEXT NOT NULL DEFAULT (''),
  notes LONGTEXT NOT NULL DEFAULT (''),
  created_by LONGTEXT NOT NULL DEFAULT (''),
  done_at BIGINT,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (assignee_id) REFERENCES users (id) ON DELETE SET NULL,
  FOREIGN KEY (quiet_time_id) REFERENCES quiet_times (id) ON DELETE SET NULL,
  CHECK (ends_at IS NULL OR starts_at IS NOT NULL AND ends_at > starts_at),
  INDEX work_orders_state (state),
  INDEX work_orders_assignee (assignee_id),
  INDEX work_orders_quiet (quiet_time_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS work_steps (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  work_order_id BIGINT NOT NULL,
  seq BIGINT NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('move', 'install', 'remove', 'connect', 'disconnect', 'note')),
  text LONGTEXT NOT NULL DEFAULT (''),
  device_id BIGINT,
  rack_id BIGINT,
  position_u BIGINT,
  face VARCHAR(32) NOT NULL DEFAULT 'front' CHECK (face IN ('front', 'rear')),
  cable_id BIGINT,
  delete_record BIGINT NOT NULL DEFAULT 0 CHECK (delete_record IN (0, 1)),
  plan LONGTEXT NOT NULL DEFAULT (''),
  was LONGTEXT NOT NULL DEFAULT (''),
  done_at BIGINT,
  done_by LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (work_order_id) REFERENCES work_orders (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL,
  FOREIGN KEY (rack_id) REFERENCES racks (id) ON DELETE SET NULL,
  FOREIGN KEY (cable_id) REFERENCES cables (id) ON DELETE SET NULL,
  INDEX work_steps_order (work_order_id, seq),
  INDEX work_steps_device (device_id),
  INDEX work_steps_rack (rack_id),
  INDEX work_steps_cable (cable_id)
) CHARACTER SET utf8mb4 COLLATE {text};

-- That an open check's open_rack is its rack is left to dcimsum: MySQL takes no check on rack_id,
-- which its foreign key deletes with the rack.
CREATE TABLE IF NOT EXISTS rack_checks (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  rack_id BIGINT NOT NULL,
  open_rack BIGINT,
  started_by LONGTEXT NOT NULL DEFAULT (''),
  ended_at BIGINT,
  ended_by LONGTEXT NOT NULL DEFAULT (''),
  unmarked BIGINT NOT NULL DEFAULT 0,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (rack_id) REFERENCES racks (id) ON DELETE CASCADE,
  CHECK ((open_rack IS NULL) = (ended_at IS NOT NULL)),
  CONSTRAINT rack_checks__open_rack UNIQUE (open_rack),
  INDEX rack_checks_rack (rack_id, ended_at)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS rack_check_items (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  rack_check_id BIGINT NOT NULL,
  device_id BIGINT,
  verdict VARCHAR(32) NOT NULL CHECK (verdict IN ('as_recorded', 'missing', 'different', 'added')),
  name LONGTEXT NOT NULL DEFAULT (''),
  position_u BIGINT,
  height_u BIGINT NOT NULL DEFAULT 1,
  model LONGTEXT NOT NULL DEFAULT (''),
  serial LONGTEXT NOT NULL DEFAULT (''),
  note LONGTEXT NOT NULL DEFAULT (''),
  photo_id BIGINT,
  marked_by LONGTEXT NOT NULL DEFAULT (''),
  settled_at BIGINT,
  settled_by LONGTEXT NOT NULL DEFAULT (''),
  settled_how VARCHAR(32) NOT NULL DEFAULT '' CHECK (settled_how IN ('', 'serial', 'added', 'left')),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (rack_check_id) REFERENCES rack_checks (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL,
  FOREIGN KEY (photo_id) REFERENCES photos (id) ON DELETE SET NULL,
  CHECK ((settled_at IS NULL) = (settled_how = '')),
  CONSTRAINT rack_check_items__rack_check_id__device_id UNIQUE (rack_check_id, device_id),
  INDEX rack_check_items_device (device_id),
  INDEX rack_check_items_photo (photo_id)
) CHARACTER SET utf8mb4 COLLATE {text};

-- A fault is of a device or of a rack. That it is of one of the two is left to dcimsum: MySQL takes
-- no check on device_id or rack_id, which their foreign keys delete with what they point at.
ALTER TABLE issues MODIFY device_id BIGINT NULL;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE issues ADD COLUMN rack_id BIGINT, ADD FOREIGN KEY (rack_id) REFERENCES racks (id) ON DELETE CASCADE, ADD CONSTRAINT issues__rack_id__code__subject UNIQUE (rack_id, code, subject, is_open), ADD INDEX issues_rack (rack_id, opened_at)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'issues' AND column_name = 'rack_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;
