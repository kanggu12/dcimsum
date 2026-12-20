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
