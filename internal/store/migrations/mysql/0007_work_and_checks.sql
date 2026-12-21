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
