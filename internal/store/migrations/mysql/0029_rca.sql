-- The schema of sqlite/0029_rca.sql for MySQL and MariaDB. What the columns are is said there.

CREATE TABLE IF NOT EXISTS rcas (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  title VARCHAR(255) NOT NULL,
  state VARCHAR(32) NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'review', 'done')),
  severity VARCHAR(32) NOT NULL DEFAULT 'major' CHECK (severity IN ('minor', 'major', 'critical')),
  started_at BIGINT NOT NULL,
  noticed_at BIGINT,
  ended_at BIGINT,
  summary LONGTEXT NOT NULL DEFAULT (''),
  impact LONGTEXT NOT NULL DEFAULT (''),
  lessons LONGTEXT NOT NULL DEFAULT (''),
  done_at BIGINT,
  gathered_at BIGINT,
  left_out BIGINT NOT NULL DEFAULT 0,
  user_id BIGINT,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE SET NULL,
  INDEX rcas_started (started_at),
  INDEX rcas_user (user_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS rca_things (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  rca_id BIGINT NOT NULL,
  seq BIGINT NOT NULL,
  device_id BIGINT,
  room_id BIGINT,
  name VARCHAR(255) NOT NULL DEFAULT '',
  model LONGTEXT NOT NULL DEFAULT (''),
  place LONGTEXT NOT NULL DEFAULT (''),
  FOREIGN KEY (rca_id) REFERENCES rcas (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE SET NULL,
  INDEX rca_things_of (rca_id, seq),
  INDEX rca_things_device (device_id),
  INDEX rca_things_room (room_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS rca_issues (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  rca_id BIGINT NOT NULL,
  issue_id BIGINT NOT NULL,
  device_id BIGINT,
  device_name VARCHAR(255) NOT NULL DEFAULT '',
  code VARCHAR(255) NOT NULL DEFAULT '',
  issue LONGTEXT NOT NULL,
  opened_at BIGINT NOT NULL,
  acked_at BIGINT,
  closed_at BIGINT,
  FOREIGN KEY (rca_id) REFERENCES rcas (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL,
  CONSTRAINT rca_issues_of UNIQUE (rca_id, issue_id),
  INDEX rca_issues_issue (issue_id),
  INDEX rca_issues_device (device_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS rca_causes (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  rca_id BIGINT NOT NULL,
  seq BIGINT NOT NULL,
  role VARCHAR(32) NOT NULL DEFAULT 'root' CHECK (role IN ('root', 'trigger', 'factor')),
  kind VARCHAR(32) NOT NULL DEFAULT 'unknown' CHECK (kind IN ('hardware', 'firmware', 'software', 'config', 'network', 'power', 'cooling', 'work', 'capacity', 'design', 'external', 'unknown')),
  text LONGTEXT NOT NULL DEFAULT (''),
  whys LONGTEXT NOT NULL DEFAULT ('[]'),
  FOREIGN KEY (rca_id) REFERENCES rcas (id) ON DELETE CASCADE,
  INDEX rca_causes_of (rca_id, seq)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS rca_actions (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  rca_id BIGINT NOT NULL,
  seq BIGINT NOT NULL,
  kind VARCHAR(32) NOT NULL DEFAULT 'prevent' CHECK (kind IN ('fix', 'prevent', 'detect')),
  text LONGTEXT NOT NULL DEFAULT (''),
  owner VARCHAR(255) NOT NULL DEFAULT '',
  due_on VARCHAR(10) CHECK (due_on IS NULL OR due_on REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'),
  done_on VARCHAR(10) CHECK (done_on IS NULL OR done_on REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'),
  work_order_id BIGINT,
  rma_id BIGINT,
  FOREIGN KEY (rca_id) REFERENCES rcas (id) ON DELETE CASCADE,
  FOREIGN KEY (work_order_id) REFERENCES work_orders (id) ON DELETE SET NULL,
  FOREIGN KEY (rma_id) REFERENCES rmas (id) ON DELETE SET NULL,
  INDEX rca_actions_of (rca_id, seq),
  INDEX rca_actions_work (work_order_id),
  INDEX rca_actions_rma (rma_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS rca_entries (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  rca_id BIGINT NOT NULL,
  at BIGINT NOT NULL,
  kind VARCHAR(32) NOT NULL DEFAULT 'note' CHECK (kind IN ('issue_opened', 'issue_acked', 'issue_closed', 'log', 'change', 'power', 'work', 'window', 'note')),
  ref VARCHAR(255),
  device_id BIGINT,
  device_name VARCHAR(255) NOT NULL DEFAULT '',
  level VARCHAR(32) NOT NULL DEFAULT '' CHECK (level IN ('', 'info', 'warning', 'critical')),
  said LONGTEXT,
  text LONGTEXT NOT NULL DEFAULT (''),
  actor LONGTEXT NOT NULL DEFAULT (''),
  private BIGINT NOT NULL DEFAULT 0 CHECK (private IN (0, 1)),
  pinned BIGINT NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1)),
  hidden BIGINT NOT NULL DEFAULT 0 CHECK (hidden IN (0, 1)),
  FOREIGN KEY (rca_id) REFERENCES rcas (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL,
  INDEX rca_entries_of (rca_id, at),
  CONSTRAINT rca_entries_ref UNIQUE (rca_id, ref),
  INDEX rca_entries_device (device_id)
) CHARACTER SET utf8mb4 COLLATE {text};
