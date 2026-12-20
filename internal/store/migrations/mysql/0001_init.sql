-- The schema of sqlite/0001_init.sql for MySQL and MariaDB. What the tables and columns are is said there.
--
-- {names} and {text} are collations, which the two databases call by other names: the first takes
-- letters in any case for the same and is for names, the second compares by the bytes as SQLite does.
-- Text in a key or an index has a length, as it must have one there, and all other text has none.
--
-- MySQL has no index on a part of a table. One that keeps things apart is on a column more, which
-- is null for the rows it is not about: nulls are never the same.
--
-- A constraint's or a unique index's name ends in the column that a message names: after the last __.
--
-- Each of these statements is kept once it ran, so one that did not come to its end is run again
-- from the first, and passes over what is there.

CREATE TABLE IF NOT EXISTS meta (
  `key` VARCHAR(100) PRIMARY KEY,
  value LONGTEXT NOT NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS example_items (
  entity VARCHAR(50) NOT NULL,
  id BIGINT NOT NULL,
  version BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (entity, id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS identity_providers (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('oidc', 'ldap')),
  enabled BIGINT NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  admin_groups LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(admin_groups) = 'ARRAY'),
  operator_groups LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(operator_groups) = 'ARRAY'),
  viewer_groups LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(viewer_groups) = 'ARRAY'),
  default_role VARCHAR(32) NOT NULL DEFAULT 'none' CHECK (default_role IN ('none', 'viewer', 'operator')),
  ca LONGTEXT NOT NULL DEFAULT (''),
  issuer LONGTEXT NOT NULL DEFAULT (''),
  client_id LONGTEXT NOT NULL DEFAULT (''),
  scopes LONGTEXT NOT NULL DEFAULT (''),
  username_claim LONGTEXT NOT NULL DEFAULT (''),
  groups_claim LONGTEXT NOT NULL DEFAULT (''),
  servers LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(servers) = 'ARRAY'),
  security VARCHAR(32) NOT NULL DEFAULT 'tls' CHECK (security IN ('tls', 'starttls', 'none')),
  bind_dn LONGTEXT NOT NULL DEFAULT (''),
  base_dn LONGTEXT NOT NULL DEFAULT (''),
  user_filter LONGTEXT NOT NULL DEFAULT (''),
  username_attr LONGTEXT NOT NULL DEFAULT (''),
  group_base_dn LONGTEXT NOT NULL DEFAULT (''),
  group_filter LONGTEXT NOT NULL DEFAULT (''),
  has_secret BIGINT NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT identity_providers__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS identity_secrets (
  provider_id BIGINT PRIMARY KEY,
  sealed LONGBLOB NOT NULL,
  FOREIGN KEY (provider_id) REFERENCES identity_providers (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS users (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  username VARCHAR(255) COLLATE {names} NOT NULL,
  display_name LONGTEXT NOT NULL DEFAULT (''),
  password_hash LONGTEXT NOT NULL,
  role VARCHAR(32) NOT NULL CHECK (role IN ('viewer', 'operator', 'admin')),
  locale LONGTEXT NOT NULL DEFAULT (''),
  theme VARCHAR(32) NOT NULL DEFAULT '' CHECK (theme IN ('', 'light', 'dark')),
  disabled BIGINT NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
  provider_id BIGINT,
  subject VARCHAR(600) NOT NULL DEFAULT '',
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  last_login_at BIGINT,
  CONSTRAINT users__username UNIQUE (username),
  FOREIGN KEY (provider_id) REFERENCES identity_providers (id) ON DELETE CASCADE,
  CONSTRAINT users__provider_id__subject UNIQUE (provider_id, subject)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS sessions (
  token_hash VARCHAR(128) PRIMARY KEY,
  user_id BIGINT NOT NULL,
  csrf LONGTEXT NOT NULL,
  created_at BIGINT NOT NULL,
  last_seen_at BIGINT NOT NULL,
  expires_at BIGINT NOT NULL,
  ip LONGTEXT NOT NULL DEFAULT (''),
  user_agent LONGTEXT NOT NULL DEFAULT (''),
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  INDEX sessions_user (user_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS tokens (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  name LONGTEXT NOT NULL,
  prefix VARCHAR(64) NOT NULL,
  secret_hash LONGTEXT NOT NULL,
  scope VARCHAR(32) NOT NULL CHECK (scope IN ('viewer', 'operator', 'admin')),
  created_at BIGINT NOT NULL,
  last_used_at BIGINT,
  expires_at BIGINT,
  revoked_at BIGINT,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  CONSTRAINT tokens__prefix UNIQUE (prefix),
  INDEX tokens_user (user_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS sites (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT sites__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS rooms (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  site_id BIGINT NOT NULL,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  width_mm BIGINT NOT NULL CHECK (width_mm BETWEEN 1000 AND 1000000),
  depth_mm BIGINT NOT NULL CHECK (depth_mm BETWEEN 1000 AND 1000000),
  tile_mm BIGINT NOT NULL DEFAULT 600 CHECK (tile_mm BETWEEN 100 AND 5000),
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (site_id) REFERENCES sites (id) ON DELETE RESTRICT,
  CONSTRAINT rooms__site_id__name UNIQUE (site_id, name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS room_objects (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  room_id BIGINT NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('cooling', 'ups', 'door', 'column', 'wall', 'zone', 'label', 'other', 'tile', 'tray', 'panel', 'fan', 'sensor', 'ramp', 'arrow')),
  label LONGTEXT NOT NULL DEFAULT (''),
  x_mm BIGINT NOT NULL,
  y_mm BIGINT NOT NULL,
  w_mm BIGINT NOT NULL CHECK (w_mm > 0),
  d_mm BIGINT NOT NULL CHECK (d_mm > 0),
  rotation BIGINT NOT NULL DEFAULT 0 CHECK (rotation IN (0, 90, 180, 270)),
  locked BIGINT NOT NULL DEFAULT 0 CHECK (locked IN (0, 1)),
  text_size VARCHAR(32) NOT NULL DEFAULT 'normal' CHECK (text_size IN ('small', 'normal', 'large', 'huge')),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE CASCADE,
  INDEX room_objects_room (room_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS room_pictures (
  id BIGINT PRIMARY KEY,
  type VARCHAR(32) NOT NULL CHECK (type IN ('image/png', 'image/jpeg', 'image/webp')),
  w_px BIGINT NOT NULL CHECK (w_px > 0),
  h_px BIGINT NOT NULL CHECK (h_px > 0),
  hash LONGTEXT NOT NULL,
  x_mm BIGINT NOT NULL,
  y_mm BIGINT NOT NULL,
  width_mm BIGINT NOT NULL CHECK (width_mm > 0),
  opacity BIGINT NOT NULL DEFAULT 50 CHECK (opacity BETWEEN 5 AND 100),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  data LONGBLOB NOT NULL,
  FOREIGN KEY (id) REFERENCES rooms (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS racks (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  room_id BIGINT NOT NULL,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  row_label LONGTEXT NOT NULL DEFAULT (''),
  x_mm BIGINT NOT NULL,
  y_mm BIGINT NOT NULL,
  rotation BIGINT NOT NULL DEFAULT 0 CHECK (rotation IN (0, 90, 180, 270)),
  width_mm BIGINT NOT NULL DEFAULT 600 CHECK (width_mm BETWEEN 100 AND 3000),
  depth_mm BIGINT NOT NULL DEFAULT 1200 CHECK (depth_mm BETWEEN 100 AND 3000),
  height_u BIGINT NOT NULL DEFAULT 42 CHECK (height_u BETWEEN 1 AND 100),
  status VARCHAR(32) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'planned', 'staged', 'offline', 'decommissioning', 'failed')),
  power_budget_w BIGINT CHECK (power_budget_w IS NULL OR power_budget_w > 0),
  description LONGTEXT NOT NULL DEFAULT (''),
  tags LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(tags) = 'ARRAY'),
  locked BIGINT NOT NULL DEFAULT 0 CHECK (locked IN (0, 1)),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE RESTRICT,
  CONSTRAINT racks__room_id__name UNIQUE (room_id, name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS device_roles (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  color LONGTEXT NOT NULL DEFAULT (''),
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT device_roles__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS access_paths (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT access_paths__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS credentials (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('ssh_password', 'ssh_key', 'bmc', 'snmp_v2c', 'snmp_v3')),
  username LONGTEXT NOT NULL DEFAULT (''),
  secret LONGBLOB NOT NULL,
  sudo VARCHAR(32) NOT NULL DEFAULT 'none' CHECK (sudo IN ('none', 'nopasswd', 'password')),
  auth_protocol VARCHAR(32) NOT NULL DEFAULT '' CHECK (auth_protocol IN ('', 'md5', 'sha', 'sha224', 'sha256', 'sha384', 'sha512')),
  priv_protocol VARCHAR(32) NOT NULL DEFAULT '' CHECK (priv_protocol IN ('', 'des', 'aes', 'aes192', 'aes256', 'aes192c', 'aes256c')),
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  last_used_at BIGINT,
  CONSTRAINT credentials__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS access_path_hops (
  path_id BIGINT NOT NULL,
  seq BIGINT NOT NULL CHECK (seq >= 0),
  host LONGTEXT NOT NULL,
  port BIGINT NOT NULL DEFAULT 22 CHECK (port BETWEEN 1 AND 65535),
  credential_id BIGINT NOT NULL,
  FOREIGN KEY (path_id) REFERENCES access_paths (id) ON DELETE CASCADE,
  FOREIGN KEY (credential_id) REFERENCES credentials (id) ON DELETE RESTRICT,
  PRIMARY KEY (path_id, seq),
  INDEX access_path_hops_credential (credential_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS devices (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('server', 'switch', 'storage', 'pdu', 'patch_panel', 'other')),
  role_id BIGINT,
  status VARCHAR(32) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'planned', 'staged', 'offline', 'decommissioning', 'failed')),
  rack_id BIGINT,
  position_u BIGINT CHECK (position_u IS NULL OR position_u BETWEEN 1 AND 100),
  height_u BIGINT NOT NULL DEFAULT 1 CHECK (height_u BETWEEN 0 AND 100),
  face VARCHAR(32) NOT NULL DEFAULT 'front' CHECK (face IN ('front', 'rear')),
  full_depth BIGINT NOT NULL DEFAULT 1 CHECK (full_depth IN (0, 1)),
  bays BIGINT NOT NULL DEFAULT 1 CHECK (bays BETWEEN 1 AND 24),
  bay BIGINT NOT NULL DEFAULT 1 CHECK (bay BETWEEN 1 AND 24),
  host_ip VARCHAR(255),
  ssh_port BIGINT NOT NULL DEFAULT 22 CHECK (ssh_port BETWEEN 1 AND 65535),
  access_path_id BIGINT,
  bmc_address VARCHAR(255),
  bmc_protocol VARCHAR(32) NOT NULL DEFAULT 'auto' CHECK (bmc_protocol IN ('auto', 'redfish', 'ipmi', 'none')),
  bmc_tls VARCHAR(32) NOT NULL DEFAULT 'pin' CHECK (bmc_tls IN ('pin', 'verify', 'insecure')),
  bmc_access_path_id BIGINT,
  snmp_enabled BIGINT NOT NULL DEFAULT 0 CHECK (snmp_enabled IN (0, 1)),
  snmp_address VARCHAR(255),
  reach_unconfirmed BIGINT NOT NULL DEFAULT 0 CHECK (reach_unconfirmed IN (0, 1)),
  reach_changed_by LONGTEXT NOT NULL DEFAULT (''),
  recorded_hostname LONGTEXT NOT NULL DEFAULT (''),
  recorded_manufacturer LONGTEXT NOT NULL DEFAULT (''),
  recorded_model LONGTEXT NOT NULL DEFAULT (''),
  recorded_serial LONGTEXT NOT NULL DEFAULT (''),
  asset_tag LONGTEXT NOT NULL DEFAULT (''),
  description LONGTEXT NOT NULL DEFAULT (''),
  tags LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(tags) = 'ARRAY'),
  collect_enabled BIGINT NOT NULL DEFAULT 1 CHECK (collect_enabled IN (0, 1)),
  collect_interval_min BIGINT CHECK (collect_interval_min IS NULL OR collect_interval_min >= 5),
  pdu_volts BIGINT CHECK (pdu_volts IS NULL OR pdu_volts BETWEEN 1 AND 1000),
  pdu_amps BIGINT CHECK (pdu_amps IS NULL OR pdu_amps BETWEEN 1 AND 1000),
  pdu_phases BIGINT NOT NULL DEFAULT 1 CHECK (pdu_phases IN (1, 3)),
  pdu_outlets BIGINT CHECK (pdu_outlets IS NULL OR pdu_outlets BETWEEN 1 AND 200),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  host_path BIGINT AS (ifnull(access_path_id, 0)) VIRTUAL,
  bmc_path BIGINT AS (ifnull(bmc_access_path_id, 0)) VIRTUAL,
  CONSTRAINT devices__name UNIQUE (name),
  FOREIGN KEY (role_id) REFERENCES device_roles (id) ON DELETE RESTRICT,
  FOREIGN KEY (rack_id) REFERENCES racks (id) ON DELETE RESTRICT,
  FOREIGN KEY (access_path_id) REFERENCES access_paths (id) ON DELETE RESTRICT,
  FOREIGN KEY (bmc_access_path_id) REFERENCES access_paths (id) ON DELETE RESTRICT,
  CHECK ((rack_id IS NULL AND position_u IS NULL) OR rack_id IS NOT NULL),
  CHECK (bay <= bays),
  CONSTRAINT devices__host_ip UNIQUE (host_ip, host_path),
  CONSTRAINT devices__bmc_address UNIQUE (bmc_address, bmc_path),
  INDEX devices_snmp_address (snmp_address),
  INDEX devices_rack (rack_id),
  INDEX devices_role (role_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS device_credentials (
  device_id BIGINT NOT NULL,
  purpose VARCHAR(32) NOT NULL CHECK (purpose IN ('ssh', 'bmc', 'snmp')),
  credential_id BIGINT NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  FOREIGN KEY (credential_id) REFERENCES credentials (id) ON DELETE RESTRICT,
  PRIMARY KEY (device_id, purpose),
  INDEX device_credentials_credential (credential_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS credential_rules (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  credential_id BIGINT NOT NULL,
  purpose VARCHAR(32) NOT NULL CHECK (purpose IN ('ssh', 'bmc', 'snmp')),
  `match` VARCHAR(32) NOT NULL CHECK (`match` IN ('all', 'role', 'tag', 'room', 'name_glob', 'cidr')),
  value LONGTEXT NOT NULL DEFAULT (''),
  priority BIGINT NOT NULL DEFAULT 0,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (credential_id) REFERENCES credentials (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS host_keys (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  via VARCHAR(400) NOT NULL DEFAULT '',
  address VARCHAR(255) NOT NULL,
  port BIGINT NOT NULL,
  key_type VARCHAR(64) NOT NULL,
  fingerprint LONGTEXT NOT NULL,
  public_key LONGBLOB NOT NULL,
  first_seen_at BIGINT NOT NULL,
  last_seen_at BIGINT NOT NULL,
  state VARCHAR(32) NOT NULL DEFAULT 'trusted' CHECK (state IN ('trusted', 'changed')),
  offered_key LONGBLOB,
  offered_fingerprint LONGTEXT,
  offered_at BIGINT,
  CONSTRAINT host_keys__via__address__port__key_type UNIQUE (via, address, port, key_type)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS tls_pins (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  via VARCHAR(400) NOT NULL DEFAULT '',
  address VARCHAR(255) NOT NULL,
  port BIGINT NOT NULL,
  fingerprint LONGTEXT NOT NULL,
  subject LONGTEXT NOT NULL DEFAULT (''),
  first_seen_at BIGINT NOT NULL,
  last_seen_at BIGINT NOT NULL,
  state VARCHAR(32) NOT NULL DEFAULT 'trusted' CHECK (state IN ('trusted', 'changed')),
  offered_fingerprint LONGTEXT,
  offered_subject LONGTEXT,
  offered_at BIGINT,
  CONSTRAINT tls_pins__via__address__port UNIQUE (via, address, port)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS auth_strikes (
  device_id BIGINT NOT NULL,
  credential_id BIGINT NOT NULL,
  failures BIGINT NOT NULL,
  last_at BIGINT NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  FOREIGN KEY (credential_id) REFERENCES credentials (id) ON DELETE CASCADE,
  PRIMARY KEY (device_id, credential_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS cables (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  kind VARCHAR(32) NOT NULL DEFAULT 'copper' CHECK (kind IN ('copper', 'fiber', 'dac', 'aoc', 'infiniband', 'power', 'other')),
  status VARCHAR(32) NOT NULL DEFAULT 'connected' CHECK (status IN ('planned', 'connected', 'decommissioning')),
  length_m DOUBLE CHECK (length_m IS NULL OR length_m > 0),
  color LONGTEXT NOT NULL DEFAULT (''),
  label LONGTEXT NOT NULL DEFAULT (''),
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS cable_ends (
  cable_id BIGINT NOT NULL,
  side VARCHAR(32) NOT NULL CHECK (side IN ('a', 'b')),
  device_id BIGINT NOT NULL,
  port VARCHAR(255) COLLATE {names} NOT NULL CHECK (port <> ''),
  FOREIGN KEY (cable_id) REFERENCES cables (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE RESTRICT,
  PRIMARY KEY (cable_id, side),
  CONSTRAINT cable_ends__device_id__port UNIQUE (device_id, port)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS prefixes (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  cidr VARCHAR(64) NOT NULL,
  name LONGTEXT NOT NULL DEFAULT (''),
  vlan BIGINT CHECK (vlan IS NULL OR vlan BETWEEN 1 AND 4094),
  vlan_name LONGTEXT NOT NULL DEFAULT (''),
  gateway LONGTEXT NOT NULL DEFAULT (''),
  dhcp_start LONGTEXT NOT NULL DEFAULT (''),
  dhcp_end LONGTEXT NOT NULL DEFAULT (''),
  dns LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_valid(dns)),
  site_id BIGINT,
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT prefixes__cidr UNIQUE (cidr),
  FOREIGN KEY (site_id) REFERENCES sites (id) ON DELETE RESTRICT
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS ip_reservations (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  address VARCHAR(64) NOT NULL,
  name LONGTEXT NOT NULL DEFAULT (''),
  description LONGTEXT NOT NULL DEFAULT (''),
  device_id BIGINT,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT ip_reservations__address UNIQUE (address),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS jobs (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  kind LONGTEXT NOT NULL,
  state VARCHAR(32) NOT NULL CHECK (state IN ('queued', 'running', 'done', 'failed', 'canceled', 'interrupted')),
  created_by BIGINT,
  actor LONGTEXT NOT NULL DEFAULT (''),
  created_at BIGINT NOT NULL,
  started_at BIGINT,
  finished_at BIGINT,
  total BIGINT NOT NULL DEFAULT 0,
  done BIGINT NOT NULL DEFAULT 0,
  failed BIGINT NOT NULL DEFAULT 0,
  params LONGTEXT NOT NULL DEFAULT ('{}') CHECK (json_valid(params)),
  summary LONGTEXT NOT NULL DEFAULT ('{}') CHECK (json_valid(summary)),
  FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS scans (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  job_id BIGINT NOT NULL,
  targets LONGTEXT NOT NULL,
  addresses BIGINT NOT NULL,
  unresolved LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(unresolved) = 'ARRAY'),
  ssh BIGINT NOT NULL CHECK (ssh IN (0, 1)),
  ssh_port BIGINT NOT NULL DEFAULT 22 CHECK (ssh_port BETWEEN 1 AND 65535),
  bmc BIGINT NOT NULL CHECK (bmc IN (0, 1)),
  access_path_id BIGINT,
  via LONGTEXT NOT NULL DEFAULT (''),
  ssh_credential_id BIGINT,
  bmc_credential_id BIGINT,
  FOREIGN KEY (job_id) REFERENCES jobs (id) ON DELETE CASCADE,
  FOREIGN KEY (access_path_id) REFERENCES access_paths (id) ON DELETE SET NULL,
  FOREIGN KEY (ssh_credential_id) REFERENCES credentials (id) ON DELETE SET NULL,
  FOREIGN KEY (bmc_credential_id) REFERENCES credentials (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS scan_finds (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  scan_id BIGINT NOT NULL,
  side VARCHAR(32) NOT NULL CHECK (side IN ('ssh', 'bmc')),
  address VARCHAR(255) NOT NULL,
  port BIGINT NOT NULL,
  name LONGTEXT NOT NULL DEFAULT (''),
  banner LONGTEXT NOT NULL DEFAULT (''),
  redfish LONGTEXT NOT NULL DEFAULT (''),
  ipmi BIGINT NOT NULL DEFAULT 0 CHECK (ipmi IN (0, 1)),
  key_type LONGTEXT NOT NULL DEFAULT (''),
  fingerprint LONGTEXT NOT NULL DEFAULT (''),
  public_key LONGBLOB,
  subject LONGTEXT NOT NULL DEFAULT (''),
  sign_in VARCHAR(32) NOT NULL DEFAULT '' CHECK (sign_in IN ('', 'waiting', 'ok', 'refused', 'held', 'known', 'key_changed', 'failed')),
  sign_in_detail LONGTEXT NOT NULL DEFAULT (''),
  manufacturer LONGTEXT NOT NULL DEFAULT (''),
  model LONGTEXT NOT NULL DEFAULT (''),
  serial LONGTEXT NOT NULL DEFAULT (''),
  uuid LONGTEXT NOT NULL DEFAULT (''),
  hostname LONGTEXT NOT NULL DEFAULT (''),
  os LONGTEXT NOT NULL DEFAULT (''),
  macs LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(macs) = 'ARRAY'),
  FOREIGN KEY (scan_id) REFERENCES scans (id) ON DELETE CASCADE,
  CONSTRAINT scan_finds__scan_id__address UNIQUE (scan_id, address)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS runs (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  source VARCHAR(32) NOT NULL CHECK (source IN ('ssh', 'redfish', 'ipmi', 'snmp')),
  scope VARCHAR(32) NOT NULL DEFAULT 'full' CHECK (scope IN ('full', 'status')),
  job_id BIGINT,
  started_at BIGINT NOT NULL,
  finished_at BIGINT,
  outcome VARCHAR(32) CHECK (outcome IS NULL OR outcome IN ('ok', 'partial', 'failed')),
  error_class LONGTEXT NOT NULL DEFAULT (''),
  error_detail LONGTEXT NOT NULL DEFAULT (''),
  sudo_used BIGINT NOT NULL DEFAULT 0 CHECK (sudo_used IN (0, 1)),
  duration_ms BIGINT,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  FOREIGN KEY (job_id) REFERENCES jobs (id) ON DELETE SET NULL,
  INDEX runs_device (device_id, started_at DESC),
  INDEX runs_job (job_id),
  INDEX runs_source (device_id, source, scope),
  INDEX runs_status (finished_at)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS power_actions (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  job_id BIGINT,
  action VARCHAR(32) NOT NULL CHECK (action IN ('on', 'shutdown', 'restart', 'force_off', 'force_restart', 'boot', 'identify_on', 'identify_off', 'bmc_restart')),
  boot_device VARCHAR(32) NOT NULL DEFAULT '' CHECK (boot_device IN ('', 'none', 'network', 'disk', 'cd', 'bios')),
  boot_always BIGINT NOT NULL DEFAULT 0 CHECK (boot_always IN (0, 1)),
  state VARCHAR(32) NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'already', 'confirmed', 'sent', 'failed', 'canceled', 'interrupted')),
  source LONGTEXT NOT NULL DEFAULT (''),
  power_before LONGTEXT NOT NULL DEFAULT (''),
  power_after LONGTEXT NOT NULL DEFAULT (''),
  error_class LONGTEXT NOT NULL DEFAULT (''),
  error_detail LONGTEXT NOT NULL DEFAULT (''),
  actor LONGTEXT NOT NULL DEFAULT (''),
  created_at BIGINT NOT NULL,
  sent_at BIGINT,
  finished_at BIGINT,
  is_open TINYINT AS (CASE WHEN finished_at IS NULL THEN 1 END) VIRTUAL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  FOREIGN KEY (job_id) REFERENCES jobs (id) ON DELETE SET NULL,
  CONSTRAINT power_actions__device_id UNIQUE (device_id, is_open),
  INDEX power_actions_device (device_id, id),
  INDEX power_actions_job (job_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS facts (
  device_id BIGINT NOT NULL,
  `key` VARCHAR(191) NOT NULL,
  value LONGTEXT NOT NULL,
  source LONGTEXT NOT NULL,
  run_id BIGINT NOT NULL,
  observed_at BIGINT NOT NULL,
  changed_at BIGINT NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  PRIMARY KEY (device_id, `key`),
  INDEX facts_key (`key`, device_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS fact_changes (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  `key` LONGTEXT NOT NULL,
  old_value LONGTEXT,
  new_value LONGTEXT,
  run_id BIGINT NOT NULL,
  at BIGINT NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  INDEX fact_changes_device (device_id, at DESC),
  INDEX fact_changes_at (at)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS fact_missing (
  device_id BIGINT NOT NULL,
  `key` VARCHAR(191) NOT NULL,
  reason VARCHAR(32) NOT NULL CHECK (reason IN ('needs_root', 'not_installed', 'unsupported', 'error', 'forbidden')),
  source LONGTEXT NOT NULL,
  run_id BIGINT NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  PRIMARY KEY (device_id, `key`)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS observed_addresses (
  device_id BIGINT NOT NULL,
  interface LONGTEXT NOT NULL,
  address VARCHAR(255) NOT NULL DEFAULT '',
  mac VARCHAR(64) NOT NULL DEFAULT '',
  source LONGTEXT NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  INDEX observed_addresses_device (device_id),
  INDEX observed_addresses_address (address),
  INDEX observed_addresses_mac (mac)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS observed_neighbors (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  local_port LONGTEXT NOT NULL,
  chassis_id LONGTEXT NOT NULL DEFAULT (''),
  system_name LONGTEXT NOT NULL DEFAULT (''),
  port_id LONGTEXT NOT NULL DEFAULT (''),
  port_descr LONGTEXT NOT NULL DEFAULT (''),
  mgmt_address VARCHAR(255) NOT NULL DEFAULT '',
  source LONGTEXT NOT NULL,
  short_name VARCHAR(255) AS (lower(substr(system_name, 1, instr(system_name || '.', '.') - 1))) VIRTUAL,
  chassis_key VARCHAR(255) AS (lower(chassis_id)) VIRTUAL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  INDEX observed_neighbors_device (device_id),
  INDEX observed_neighbors_name (short_name),
  INDEX observed_neighbors_chassis (chassis_key),
  INDEX observed_neighbors_mgmt (mgmt_address)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS observed_macs (
  device_id BIGINT NOT NULL,
  port VARCHAR(255) NOT NULL,
  mac VARCHAR(64) NOT NULL,
  vlan BIGINT NOT NULL DEFAULT 0,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  PRIMARY KEY (device_id, port, mac, vlan),
  INDEX observed_macs_mac (mac)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS raw_outputs (
  device_id BIGINT NOT NULL,
  source VARCHAR(32) NOT NULL,
  scope VARCHAR(32) NOT NULL DEFAULT 'full' CHECK (scope IN ('full', 'status')),
  run_id BIGINT NOT NULL,
  at BIGINT NOT NULL,
  data LONGBLOB NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  PRIMARY KEY (device_id, source, scope)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS drift_items (
  device_id BIGINT NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('identity', 'hostname', 'address', 'cable', 'neighbor')),
  field VARCHAR(255) NOT NULL,
  recorded LONGTEXT NOT NULL DEFAULT (''),
  observed LONGTEXT NOT NULL DEFAULT (''),
  since BIGINT NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  PRIMARY KEY (device_id, kind, field)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS device_now (
  device_id BIGINT PRIMARY KEY,
  ssh_seen_at BIGINT,
  bmc_seen_at BIGINT,
  snmp_seen_at BIGINT,
  ssh_ok BIGINT NOT NULL DEFAULT 0 CHECK (ssh_ok IN (0, 1)),
  bmc_ok BIGINT NOT NULL DEFAULT 0 CHECK (bmc_ok IN (0, 1)),
  snmp_ok BIGINT NOT NULL DEFAULT 0 CHECK (snmp_ok IN (0, 1)),
  cpu_busy DOUBLE,
  load_1m DOUBLE,
  memory_used DOUBLE,
  disk_used DOUBLE,
  disk_mount LONGTEXT NOT NULL DEFAULT (''),
  cpu_temp DOUBLE,
  gpu_busy DOUBLE,
  gpu_memory DOUBLE,
  gpu_temp DOUBLE,
  power_watts DOUBLE,
  inlet_temp DOUBLE,
  turned_off_at BIGINT,
  turned_off_by LONGTEXT NOT NULL DEFAULT (''),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS issues (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  code VARCHAR(64) NOT NULL,
  subject VARCHAR(400) NOT NULL DEFAULT '',
  level VARCHAR(32) NOT NULL CHECK (level IN ('warning', 'critical')),
  value DOUBLE,
  unit LONGTEXT NOT NULL DEFAULT (''),
  detail LONGTEXT NOT NULL DEFAULT (''),
  opened_at BIGINT NOT NULL,
  closed_at BIGINT,
  acked_at BIGINT,
  acked_by LONGTEXT NOT NULL DEFAULT (''),
  ack_note LONGTEXT NOT NULL DEFAULT (''),
  is_open TINYINT AS (CASE WHEN closed_at IS NULL THEN 1 END) VIRTUAL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  CONSTRAINT issues__device_id__code__subject UNIQUE (device_id, code, subject, is_open),
  INDEX issues_level (level, device_id),
  INDEX issues_device (device_id, opened_at),
  INDEX issues_closed (closed_at)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS alert_channels (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('webhook', 'slack', 'teams', 'email')),
  enabled BIGINT NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  language VARCHAR(32) NOT NULL DEFAULT 'en' CHECK (language IN ('en', 'ko')),
  level VARCHAR(32) NOT NULL DEFAULT 'warning' CHECK (level IN ('warning', 'critical')),
  after_minutes BIGINT NOT NULL DEFAULT 0,
  tell_ended BIGINT NOT NULL DEFAULT 1 CHECK (tell_ended IN (0, 1)),
  codes LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(codes) = 'ARRAY'),
  mail_host LONGTEXT NOT NULL DEFAULT (''),
  mail_port BIGINT NOT NULL DEFAULT 0,
  mail_security VARCHAR(32) NOT NULL DEFAULT 'starttls' CHECK (mail_security IN ('starttls', 'tls', 'none')),
  mail_user LONGTEXT NOT NULL DEFAULT (''),
  mail_from LONGTEXT NOT NULL DEFAULT (''),
  mail_to LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(mail_to) = 'ARRAY'),
  address_hint LONGTEXT NOT NULL DEFAULT (''),
  has_secret BIGINT NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT alert_channels__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS alert_secrets (
  channel_id BIGINT PRIMARY KEY,
  sealed LONGBLOB NOT NULL,
  FOREIGN KEY (channel_id) REFERENCES alert_channels (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS alert_channel_rooms (
  channel_id BIGINT NOT NULL,
  room_id BIGINT NOT NULL,
  FOREIGN KEY (channel_id) REFERENCES alert_channels (id) ON DELETE CASCADE,
  FOREIGN KEY (room_id) REFERENCES rooms (id),
  PRIMARY KEY (channel_id, room_id),
  INDEX alert_channel_rooms_room (room_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS alert_told (
  channel_id BIGINT NOT NULL,
  issue_id BIGINT NOT NULL,
  level LONGTEXT NOT NULL,
  told BIGINT NOT NULL CHECK (told IN (0, 1)),
  FOREIGN KEY (channel_id) REFERENCES alert_channels (id) ON DELETE CASCADE,
  FOREIGN KEY (issue_id) REFERENCES issues (id) ON DELETE CASCADE,
  PRIMARY KEY (channel_id, issue_id),
  INDEX alert_told_issue (issue_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS alert_sends (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  channel_id BIGINT NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('issues', 'test')),
  `key` LONGTEXT NOT NULL,
  title LONGTEXT NOT NULL,
  opened BIGINT NOT NULL DEFAULT 0,
  ended BIGINT NOT NULL DEFAULT 0,
  content LONGTEXT NOT NULL,
  state VARCHAR(32) NOT NULL CHECK (state IN ('waiting', 'sent', 'failed')),
  attempts BIGINT NOT NULL DEFAULT 0,
  next_at BIGINT,
  tried_at BIGINT,
  done_at BIGINT,
  status BIGINT,
  error LONGTEXT NOT NULL DEFAULT (''),
  detail LONGTEXT NOT NULL DEFAULT (''),
  resend_of BIGINT,
  created_by LONGTEXT NOT NULL DEFAULT (''),
  created_at BIGINT NOT NULL,
  FOREIGN KEY (channel_id) REFERENCES alert_channels (id) ON DELETE CASCADE,
  FOREIGN KEY (resend_of) REFERENCES alert_sends (id) ON DELETE SET NULL,
  INDEX alert_sends_waiting (channel_id, id),
  INDEX alert_sends_channel (channel_id, id),
  INDEX alert_sends_done (done_at),
  INDEX alert_sends_resend (resend_of)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS quiet_times (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  room_id BIGINT,
  rack_id BIGINT,
  device_id BIGINT,
  starts_at BIGINT NOT NULL,
  ends_at BIGINT NOT NULL,
  reason LONGTEXT NOT NULL DEFAULT (''),
  created_by LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE CASCADE,
  FOREIGN KEY (rack_id) REFERENCES racks (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  CHECK (ends_at > starts_at),
  INDEX quiet_times_room (room_id),
  INDEX quiet_times_rack (rack_id),
  INDEX quiet_times_device (device_id),
  INDEX quiet_times_ends (ends_at)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS sample_series (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  metric VARCHAR(64) NOT NULL,
  label VARCHAR(255) NOT NULL,
  used_day BIGINT NOT NULL,
  CONSTRAINT sample_series__metric__label UNIQUE (metric, label)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS samples (
  device_id BIGINT NOT NULL,
  source VARCHAR(32) NOT NULL CHECK (source IN ('ssh', 'bmc', 'snmp')),
  at BIGINT NOT NULL,
  data LONGBLOB NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  PRIMARY KEY (device_id, source, at)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS sample_hours (
  device_id BIGINT NOT NULL,
  source VARCHAR(32) NOT NULL CHECK (source IN ('ssh', 'bmc', 'snmp')),
  hour BIGINT NOT NULL,
  data LONGBLOB NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  PRIMARY KEY (device_id, source, hour)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS audit (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  at BIGINT NOT NULL,
  user_id BIGINT,
  token_id BIGINT,
  actor VARCHAR(255) NOT NULL,
  action VARCHAR(100) NOT NULL,
  entity VARCHAR(64) NOT NULL,
  entity_id BIGINT,
  summary LONGTEXT NOT NULL DEFAULT (''),
  request_id LONGTEXT NOT NULL DEFAULT (''),
  ip LONGTEXT NOT NULL DEFAULT (''),
  `before` LONGTEXT,
  after LONGTEXT,
  verb VARCHAR(64) AS (substr(action, instr(action, '.') + 1)) VIRTUAL,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE SET NULL,
  FOREIGN KEY (token_id) REFERENCES tokens (id) ON DELETE SET NULL,
  INDEX audit_at (at DESC),
  INDEX audit_entity (entity, entity_id),
  INDEX audit_kind (entity),
  INDEX audit_user (user_id),
  INDEX audit_verb (verb),
  INDEX audit_actors (user_id, entity, at, actor)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS settings (
  `key` VARCHAR(100) PRIMARY KEY,
  value LONGTEXT NOT NULL CHECK (json_valid(value)),
  updated_at BIGINT NOT NULL,
  updated_by LONGTEXT NOT NULL DEFAULT ('')
) CHARACTER SET utf8mb4 COLLATE {text};
