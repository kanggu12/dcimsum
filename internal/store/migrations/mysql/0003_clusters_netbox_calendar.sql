-- The schema of sqlite/0003_clusters_netbox_calendar.sql for MySQL and MariaDB. What the tables and columns are is said
-- there, and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS clusters (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('kubernetes', 'slurm', 'prometheus')),
  enabled BIGINT NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  issues BIGINT NOT NULL DEFAULT 1 CHECK (issues IN (0, 1)),
  url LONGTEXT NOT NULL DEFAULT (''),
  ca LONGTEXT NOT NULL DEFAULT (''),
  username LONGTEXT NOT NULL DEFAULT (''),
  labels LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(labels) = 'ARRAY'),
  device_id BIGINT,
  description LONGTEXT NOT NULL DEFAULT (''),
  has_secret BIGINT NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  software LONGTEXT NOT NULL DEFAULT (''),
  asked_at BIGINT,
  answered_at BIGINT,
  error LONGTEXT NOT NULL DEFAULT (''),
  detail LONGTEXT NOT NULL DEFAULT (''),
  left_out BIGINT NOT NULL DEFAULT 0,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT clusters__name UNIQUE (name),
  INDEX clusters_device (device_id),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS cluster_secrets (
  cluster_id BIGINT PRIMARY KEY,
  sealed LONGBLOB NOT NULL,
  FOREIGN KEY (cluster_id) REFERENCES clusters (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS cluster_nodes (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  cluster_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL,
  hostname LONGTEXT NOT NULL DEFAULT (''),
  addresses LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(addresses) = 'ARRAY'),
  device_id BIGINT,
  matched VARCHAR(32) NOT NULL DEFAULT '' CHECK (matched IN ('', 'picked', 'name', 'hostname', 'address', 'many', 'none')),
  state VARCHAR(32) NOT NULL CHECK (state IN ('ready', 'drained', 'down', 'unknown', 'firing')),
  says LONGTEXT NOT NULL DEFAULT (''),
  since BIGINT NOT NULL,
  reason LONGTEXT NOT NULL DEFAULT (''),
  set_by LONGTEXT NOT NULL DEFAULT (''),
  about LONGTEXT NOT NULL DEFAULT ('{}') CHECK (json_type(about) = 'OBJECT'),
  CONSTRAINT cluster_nodes__cluster_id__name UNIQUE (cluster_id, name),
  INDEX cluster_nodes_device (device_id),
  FOREIGN KEY (cluster_id) REFERENCES clusters (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS cluster_picks (
  cluster_id BIGINT NOT NULL,
  node VARCHAR(255) NOT NULL,
  device_id BIGINT,
  PRIMARY KEY (cluster_id, node),
  INDEX cluster_picks_device (device_id),
  FOREIGN KEY (cluster_id) REFERENCES clusters (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS netboxes (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  url LONGTEXT NOT NULL,
  ca LONGTEXT NOT NULL DEFAULT (''),
  insecure_tls BIGINT NOT NULL DEFAULT 0 CHECK (insecure_tls IN (0, 1)),
  every_hours BIGINT NOT NULL DEFAULT 0 CHECK (every_hours BETWEEN 0 AND 168),
  differences VARCHAR(32) NOT NULL DEFAULT 'keep' CHECK (differences IN ('add', 'keep', 'netbox')),
  create_missing BIGINT NOT NULL DEFAULT 0 CHECK (create_missing IN (0, 1)),
  partly BIGINT NOT NULL DEFAULT 1 CHECK (partly IN (0, 1)),
  trust_addresses BIGINT NOT NULL DEFAULT 0 CHECK (trust_addresses IN (0, 1)),
  description LONGTEXT NOT NULL DEFAULT (''),
  moved BIGINT NOT NULL DEFAULT 0 CHECK (moved IN (0, 1)),
  has_secret BIGINT NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  run_at BIGINT,
  outcome VARCHAR(32) NOT NULL DEFAULT '' CHECK (outcome IN ('', 'done', 'partly', 'refused', 'failed')),
  error LONGTEXT NOT NULL DEFAULT (''),
  detail LONGTEXT NOT NULL DEFAULT (''),
  software LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT netboxes__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS netbox_secrets (
  netbox_id BIGINT PRIMARY KEY,
  sealed LONGBLOB NOT NULL,
  FOREIGN KEY (netbox_id) REFERENCES netboxes (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS netbox_items (
  netbox_id BIGINT NOT NULL,
  ref VARCHAR(64) NOT NULL,
  entity VARCHAR(32) NOT NULL,
  item_id BIGINT NOT NULL,
  name LONGTEXT NOT NULL,
  source LONGTEXT NOT NULL,
  version BIGINT NOT NULL,
  fields LONGTEXT NOT NULL DEFAULT ('{}') CHECK (json_type(fields) = 'OBJECT'),
  differs BIGINT NOT NULL DEFAULT 0 CHECK (differs IN (0, 1)),
  gone_at BIGINT,
  PRIMARY KEY (netbox_id, ref),
  FOREIGN KEY (netbox_id) REFERENCES netboxes (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS netbox_runs (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  netbox_id BIGINT NOT NULL,
  job_id BIGINT,
  actor LONGTEXT NOT NULL DEFAULT (''),
  started_at BIGINT NOT NULL,
  finished_at BIGINT NOT NULL,
  outcome VARCHAR(32) NOT NULL CHECK (outcome IN ('done', 'partly', 'refused', 'failed')),
  error LONGTEXT NOT NULL DEFAULT (''),
  detail LONGTEXT NOT NULL DEFAULT (''),
  created BIGINT NOT NULL DEFAULT 0,
  updated BIGINT NOT NULL DEFAULT 0,
  untouched BIGINT NOT NULL DEFAULT 0,
  kept BIGINT NOT NULL DEFAULT 0,
  problems BIGINT NOT NULL DEFAULT 0,
  gone BIGINT NOT NULL DEFAULT 0,
  removed BIGINT NOT NULL DEFAULT 0,
  report LONGTEXT NOT NULL DEFAULT ('{}') CHECK (json_type(report) = 'OBJECT'),
  INDEX netbox_runs_netbox (netbox_id, id),
  INDEX netbox_runs_job (job_id),
  FOREIGN KEY (netbox_id) REFERENCES netboxes (id) ON DELETE CASCADE,
  FOREIGN KEY (job_id) REFERENCES jobs (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS calendar_keys (
  user_id BIGINT NOT NULL PRIMARY KEY,
  key_hash VARCHAR(64) NOT NULL,
  locale VARCHAR(16) NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL,
  used_at BIGINT,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  CONSTRAINT calendar_keys__key_hash UNIQUE (key_hash)
) CHARACTER SET utf8mb4 COLLATE {text};
