-- The first schema. Later changes come as new numbered files; this one is never edited once
-- released, so that a database made by any release can be brought up to date step by step.
--
-- This is SQLite's, and where the tables and their columns are described. PostgreSQL and MySQL have
-- the same ones in files of the same number (../postgres, ../mysql), and a test holds the three
-- against each other.
--
-- Times are whole milliseconds since 1970 in UTC, as INTEGER: they sort and compare as numbers
-- in every query, and there is no text format to get wrong. No time column has a default: a
-- default fills in "now" where the truth is "not yet" (a token that was never used, a run that
-- has not finished).
--
-- Tables are STRICT so that a value of the wrong type is refused instead of kept as text.
-- Ids count up and are never used again after a delete (AUTOINCREMENT), so that a link, an
-- audit entry or a record of what the example made never comes to point at another thing.

-- Facts about this database itself: the setup state and the id of this installation.
CREATE TABLE meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
) STRICT;

-- What the example installation created, by kind and id, so that taking the example out again
-- deletes exactly that: never a thing someone made later under the same name. Ids are never
-- used twice (every table with an id counts up with AUTOINCREMENT), so a recorded id cannot
-- come to mean another thing. version is the thing's version when the example was loaded: a
-- thing at another version now was changed by someone, and is theirs as much as the example's.
CREATE TABLE example_items (
  entity  TEXT    NOT NULL,
  id      INTEGER NOT NULL,
  version INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (entity, id)
) STRICT, WITHOUT ROWID;

-- People who sign in. The role decides what they may do; a token never gets more than it.
-- Where people are known who sign in with an account they have already: an OpenID Connect provider
-- such as Keycloak or Entra ID, or a directory over LDAP such as Active Directory. The groups say
-- which role their members have.
CREATE TABLE identity_providers (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  name            TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  kind            TEXT    NOT NULL CHECK (kind IN ('oidc', 'ldap')),
  enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  admin_groups    TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(admin_groups) AND json_type(admin_groups) = 'array'),
  operator_groups TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(operator_groups) AND json_type(operator_groups) = 'array'),
  viewer_groups   TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(viewer_groups) AND json_type(viewer_groups) = 'array'),
  default_role    TEXT    NOT NULL DEFAULT 'none' CHECK (default_role IN ('none', 'viewer', 'operator')),
  ca              TEXT    NOT NULL DEFAULT '',
  issuer          TEXT    NOT NULL DEFAULT '',
  client_id       TEXT    NOT NULL DEFAULT '',
  scopes          TEXT    NOT NULL DEFAULT '',
  username_claim  TEXT    NOT NULL DEFAULT '',
  groups_claim    TEXT    NOT NULL DEFAULT '',
  servers         TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(servers) AND json_type(servers) = 'array'),
  security        TEXT    NOT NULL DEFAULT 'tls' CHECK (security IN ('tls', 'starttls', 'none')),
  bind_dn         TEXT    NOT NULL DEFAULT '',
  base_dn         TEXT    NOT NULL DEFAULT '',
  user_filter     TEXT    NOT NULL DEFAULT '',
  username_attr   TEXT    NOT NULL DEFAULT '',
  group_base_dn   TEXT    NOT NULL DEFAULT '',
  group_filter    TEXT    NOT NULL DEFAULT '',
  has_secret      INTEGER NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  version         INTEGER NOT NULL DEFAULT 1,
  created_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL
) STRICT;

-- The client secret or the password of a provider, sealed (internal/vault).
CREATE TABLE identity_secrets (
  provider_id INTEGER PRIMARY KEY REFERENCES identity_providers (id) ON DELETE CASCADE,
  sealed      BLOB    NOT NULL
) STRICT;

-- A user with a provider signs in there and has no password here; subject is what the provider
-- calls the person, which stays when the name changes.
CREATE TABLE users (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  username      TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  display_name  TEXT    NOT NULL DEFAULT '',
  password_hash TEXT    NOT NULL,
  role          TEXT    NOT NULL CHECK (role IN ('viewer', 'operator', 'admin')),
  locale        TEXT    NOT NULL DEFAULT '',
  theme         TEXT    NOT NULL DEFAULT '' CHECK (theme IN ('', 'light', 'dark')),
  disabled      INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
  provider_id   INTEGER REFERENCES identity_providers (id) ON DELETE CASCADE,
  subject       TEXT    NOT NULL DEFAULT '',
  version       INTEGER NOT NULL DEFAULT 1,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL,
  last_login_at INTEGER,
  CHECK ((provider_id IS NULL) = (subject = ''))
) STRICT;
CREATE UNIQUE INDEX users_subject ON users (provider_id, subject) WHERE provider_id IS NOT NULL;

-- Browser sessions. Only a hash of the cookie is kept, so a copy of the database signs nobody in.
CREATE TABLE sessions (
  token_hash   TEXT    PRIMARY KEY,
  user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  csrf         TEXT    NOT NULL,
  created_at   INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  expires_at   INTEGER NOT NULL,
  ip           TEXT    NOT NULL DEFAULT '',
  user_agent   TEXT    NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX sessions_user ON sessions (user_id);

-- Tokens for scripts and the command line. The prefix finds the row, the hash proves the secret.
CREATE TABLE tokens (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  name         TEXT    NOT NULL,
  prefix       TEXT    NOT NULL UNIQUE,
  secret_hash  TEXT    NOT NULL,
  scope        TEXT    NOT NULL CHECK (scope IN ('viewer', 'operator', 'admin')),
  created_at   INTEGER NOT NULL,
  last_used_at INTEGER,
  expires_at   INTEGER,
  revoked_at   INTEGER
) STRICT;
CREATE INDEX tokens_user ON tokens (user_id);

-- Where things are: a site has server rooms, a room has racks and other floor objects.
CREATE TABLE sites (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

CREATE TABLE rooms (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  site_id     INTEGER NOT NULL REFERENCES sites (id) ON DELETE RESTRICT,
  name        TEXT    NOT NULL COLLATE NOCASE,
  -- The floor in millimetres, and the raised-floor tile the plan's grid is drawn in.
  width_mm    INTEGER NOT NULL CHECK (width_mm BETWEEN 1000 AND 1000000),
  depth_mm    INTEGER NOT NULL CHECK (depth_mm BETWEEN 1000 AND 1000000),
  tile_mm     INTEGER NOT NULL DEFAULT 600 CHECK (tile_mm BETWEEN 100 AND 5000),
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL,
  UNIQUE (site_id, name)
) STRICT;

-- What else is on a floor, or over it: cooling units, UPS cabinets and distribution panels, air
-- circulators, sensors, doors, columns, walls, ramps, perforated tiles, cable trays, aisle zones,
-- arrows and labels.
CREATE TABLE room_objects (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id    INTEGER NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
  kind       TEXT    NOT NULL CHECK (kind IN ('cooling', 'ups', 'door', 'column', 'wall', 'zone', 'label', 'other',
                                              'tile', 'tray', 'panel', 'fan', 'sensor', 'ramp', 'arrow')),
  label      TEXT    NOT NULL DEFAULT '',
  x_mm       INTEGER NOT NULL,
  y_mm       INTEGER NOT NULL,
  w_mm       INTEGER NOT NULL CHECK (w_mm > 0),
  d_mm       INTEGER NOT NULL CHECK (d_mm > 0),
  rotation   INTEGER NOT NULL DEFAULT 0 CHECK (rotation IN (0, 90, 180, 270)),
  -- Held where it is in the plan editor, so that a hand after the racks does not take the wall.
  locked     INTEGER NOT NULL DEFAULT 0 CHECK (locked IN (0, 1)),
  -- How big its words are drawn; used by labels and by the names of areas.
  text_size  TEXT    NOT NULL DEFAULT 'normal' CHECK (text_size IN ('small', 'normal', 'large', 'huge')),
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX room_objects_room ON room_objects (room_id);

-- The picture under a room's plan, such as the architect's drawing the plan is traced from: the
-- file itself, so that a backup has it, and where it lies on the floor. The id is the room's; its
-- depth on the floor follows from its width.
CREATE TABLE room_pictures (
  id         INTEGER PRIMARY KEY REFERENCES rooms (id) ON DELETE CASCADE,
  type       TEXT    NOT NULL CHECK (type IN ('image/png', 'image/jpeg', 'image/webp')),
  w_px       INTEGER NOT NULL CHECK (w_px > 0),
  h_px       INTEGER NOT NULL CHECK (h_px > 0),
  -- What the file is known by: a page keeps a picture it has seen until this is another.
  hash       TEXT    NOT NULL,
  x_mm       INTEGER NOT NULL,
  y_mm       INTEGER NOT NULL,
  width_mm   INTEGER NOT NULL CHECK (width_mm > 0),
  opacity    INTEGER NOT NULL DEFAULT 50 CHECK (opacity BETWEEN 5 AND 100),
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  -- Last, so that the rest of a row is read without it.
  data       BLOB    NOT NULL
) STRICT;

-- Racks stand on a floor at a place in millimetres, with the front facing the way rotation says
-- (0 = the front faces down the plan, to larger y).
CREATE TABLE racks (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id        INTEGER NOT NULL REFERENCES rooms (id) ON DELETE RESTRICT,
  name           TEXT    NOT NULL COLLATE NOCASE,
  row_label      TEXT    NOT NULL DEFAULT '',
  x_mm           INTEGER NOT NULL,
  y_mm           INTEGER NOT NULL,
  rotation       INTEGER NOT NULL DEFAULT 0 CHECK (rotation IN (0, 90, 180, 270)),
  width_mm       INTEGER NOT NULL DEFAULT 600 CHECK (width_mm BETWEEN 100 AND 3000),
  depth_mm       INTEGER NOT NULL DEFAULT 1200 CHECK (depth_mm BETWEEN 100 AND 3000),
  height_u       INTEGER NOT NULL DEFAULT 42 CHECK (height_u BETWEEN 1 AND 100),
  status         TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'planned', 'staged', 'offline', 'decommissioning', 'failed')),
  power_budget_w INTEGER CHECK (power_budget_w IS NULL OR power_budget_w > 0),
  description    TEXT    NOT NULL DEFAULT '',
  tags           TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(tags) AND json_type(tags) = 'array'),
  locked         INTEGER NOT NULL DEFAULT 0 CHECK (locked IN (0, 1)),
  version        INTEGER NOT NULL DEFAULT 1,
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL,
  UNIQUE (room_id, name)
) STRICT;

-- What a device is for, in the words of the people who run it: "GPU node", "login node".
CREATE TABLE device_roles (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  color       TEXT    NOT NULL DEFAULT '',
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

-- How to reach a device that is not reachable straight from this server: hosts to go through,
-- in order. Each hop signs in with a credential from the vault.
CREATE TABLE access_paths (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

-- Secrets for SSH, BMCs and SNMP. The secret is sealed with the key in the data folder; the
-- database alone does not open it.
CREATE TABLE credentials (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  name         TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  kind         TEXT    NOT NULL CHECK (kind IN ('ssh_password', 'ssh_key', 'bmc', 'snmp_v2c', 'snmp_v3')),
  username     TEXT    NOT NULL DEFAULT '',
  secret       BLOB    NOT NULL,
  -- How sudo works with this account on a target: not at all, without a password, or with the
  -- account's own password.
  sudo         TEXT    NOT NULL DEFAULT 'none' CHECK (sudo IN ('none', 'nopasswd', 'password')),
  -- How an SNMPv3 user signs its messages and hides them; empty is not at all. The passwords of
  -- both are in secret, and messages are only hidden when they are signed.
  auth_protocol TEXT   NOT NULL DEFAULT '' CHECK (auth_protocol IN ('', 'md5', 'sha', 'sha224', 'sha256', 'sha384', 'sha512')),
  priv_protocol TEXT   NOT NULL DEFAULT '' CHECK (priv_protocol IN ('', 'des', 'aes', 'aes192', 'aes256', 'aes192c', 'aes256c')),
  description  TEXT    NOT NULL DEFAULT '',
  version      INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL,
  last_used_at INTEGER
) STRICT;

CREATE TABLE access_path_hops (
  path_id       INTEGER NOT NULL REFERENCES access_paths (id) ON DELETE CASCADE,
  seq           INTEGER NOT NULL CHECK (seq >= 0),
  host          TEXT    NOT NULL,
  port          INTEGER NOT NULL DEFAULT 22 CHECK (port BETWEEN 1 AND 65535),
  credential_id INTEGER NOT NULL REFERENCES credentials (id) ON DELETE RESTRICT,
  PRIMARY KEY (path_id, seq)
) STRICT;
CREATE INDEX access_path_hops_credential ON access_path_hops (credential_id);

CREATE TABLE devices (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  name                  TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  kind                  TEXT    NOT NULL CHECK (kind IN ('server', 'switch', 'storage', 'pdu', 'patch_panel', 'other')),
  role_id               INTEGER REFERENCES device_roles (id) ON DELETE RESTRICT,
  status                TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'planned', 'staged', 'offline', 'decommissioning', 'failed')),
  -- Where it is mounted. position_u is the lowest unit it takes, as NetBox counts.
  rack_id               INTEGER REFERENCES racks (id) ON DELETE RESTRICT,
  position_u            INTEGER CHECK (position_u IS NULL OR position_u BETWEEN 1 AND 100),
  height_u              INTEGER NOT NULL DEFAULT 1 CHECK (height_u BETWEEN 0 AND 100),
  face                  TEXT    NOT NULL DEFAULT 'front' CHECK (face IN ('front', 'rear')),
  full_depth            INTEGER NOT NULL DEFAULT 1 CHECK (full_depth IN (0, 1)),
  -- The units can be split across into bays, for the nodes of a chassis and half-width gear:
  -- node 2 of a four-node chassis is bay 2 of 4, and a device as wide as the rack bay 1 of 1.
  bays                  INTEGER NOT NULL DEFAULT 1 CHECK (bays BETWEEN 1 AND 24),
  bay                   INTEGER NOT NULL DEFAULT 1 CHECK (bay BETWEEN 1 AND 24),
  -- How to reach it: the first address cannot be found out by collection, so a person gives it.
  host_ip               TEXT,
  ssh_port              INTEGER NOT NULL DEFAULT 22 CHECK (ssh_port BETWEEN 1 AND 65535),
  access_path_id        INTEGER REFERENCES access_paths (id) ON DELETE RESTRICT,
  bmc_address           TEXT,
  bmc_protocol          TEXT    NOT NULL DEFAULT 'auto' CHECK (bmc_protocol IN ('auto', 'redfish', 'ipmi', 'none')),
  -- How a BMC's HTTPS certificate is trusted: the first one seen is kept (pin), the system's
  -- authorities check it (verify), or it is not checked at all (insecure, said per device).
  bmc_tls               TEXT    NOT NULL DEFAULT 'pin' CHECK (bmc_tls IN ('pin', 'verify', 'insecure')),
  bmc_access_path_id    INTEGER REFERENCES access_paths (id) ON DELETE RESTRICT,
  -- Switches and PDUs are read over SNMP, at host_ip when no other address is given. SNMP goes
  -- over UDP, which no SSH host passes on, so there is no path to choose for it.
  snmp_enabled          INTEGER NOT NULL DEFAULT 0 CHECK (snmp_enabled IN (0, 1)),
  snmp_address          TEXT,
  -- Whoever chooses where a device is reached gets what collection sends there, the secrets of
  -- the credentials included. A change to the columns above made by someone who is not an
  -- admin is marked here, with who made it, and collection sends nothing to the device until
  -- an admin confirms the change.
  reach_unconfirmed     INTEGER NOT NULL DEFAULT 0 CHECK (reach_unconfirmed IN (0, 1)),
  reach_changed_by      TEXT    NOT NULL DEFAULT '',
  -- What a person (or an import) says the device is. Collection keeps its own values in facts,
  -- and the two are compared, never merged.
  recorded_hostname     TEXT    NOT NULL DEFAULT '',
  recorded_manufacturer TEXT    NOT NULL DEFAULT '',
  recorded_model        TEXT    NOT NULL DEFAULT '',
  recorded_serial       TEXT    NOT NULL DEFAULT '',
  asset_tag             TEXT    NOT NULL DEFAULT '',
  description           TEXT    NOT NULL DEFAULT '',
  tags                  TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(tags) AND json_type(tags) = 'array'),
  collect_enabled       INTEGER NOT NULL DEFAULT 1 CHECK (collect_enabled IN (0, 1)),
  collect_interval_min  INTEGER CHECK (collect_interval_min IS NULL OR collect_interval_min >= 5),
  -- What is on a PDU's label: what it can give, and how many sockets it has.
  pdu_volts             INTEGER CHECK (pdu_volts IS NULL OR pdu_volts BETWEEN 1 AND 1000),
  pdu_amps              INTEGER CHECK (pdu_amps IS NULL OR pdu_amps BETWEEN 1 AND 1000),
  pdu_phases            INTEGER NOT NULL DEFAULT 1 CHECK (pdu_phases IN (1, 3)),
  pdu_outlets           INTEGER CHECK (pdu_outlets IS NULL OR pdu_outlets BETWEEN 1 AND 200),
  version               INTEGER NOT NULL DEFAULT 1,
  created_at            INTEGER NOT NULL,
  updated_at            INTEGER NOT NULL,
  -- A mounted device has a unit, and a unit means nothing without a rack.
  CHECK ((rack_id IS NULL AND position_u IS NULL) OR rack_id IS NOT NULL),
  CHECK (bay <= bays)
) STRICT;
-- An address is unique among the devices reached the same way: the same private address can be
-- two machines behind two different jump hosts.
CREATE UNIQUE INDEX devices_host_ip ON devices (host_ip, ifnull(access_path_id, 0)) WHERE host_ip IS NOT NULL;
CREATE UNIQUE INDEX devices_bmc_address ON devices (bmc_address, ifnull(bmc_access_path_id, 0)) WHERE bmc_address IS NOT NULL;
-- For finding a neighbor by the address it says it is managed at.
CREATE INDEX devices_snmp_address ON devices (snmp_address) WHERE snmp_address IS NOT NULL;
CREATE INDEX devices_rack ON devices (rack_id);
CREATE INDEX devices_role ON devices (role_id);

-- Which credential a device uses for what. A device's own choice wins over the rules below.
CREATE TABLE device_credentials (
  device_id     INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  purpose       TEXT    NOT NULL CHECK (purpose IN ('ssh', 'bmc', 'snmp')),
  credential_id INTEGER NOT NULL REFERENCES credentials (id) ON DELETE RESTRICT,
  PRIMARY KEY (device_id, purpose)
) STRICT;
CREATE INDEX device_credentials_credential ON device_credentials (credential_id);

-- Rules that give many devices a credential at once: every device, those of a role, with a tag,
-- in a room, with a name that matches a pattern, or with an address in a network.
CREATE TABLE credential_rules (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  credential_id INTEGER NOT NULL REFERENCES credentials (id) ON DELETE CASCADE,
  purpose       TEXT    NOT NULL CHECK (purpose IN ('ssh', 'bmc', 'snmp')),
  match         TEXT    NOT NULL CHECK (match IN ('all', 'role', 'tag', 'room', 'name_glob', 'cidr')),
  value         TEXT    NOT NULL DEFAULT '',
  priority      INTEGER NOT NULL DEFAULT 0,
  version       INTEGER NOT NULL DEFAULT 1,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL
) STRICT;

-- SSH host keys, kept the first time a host is seen. A different key later stops collection
-- until an admin accepts it; the key offered is kept beside the trusted one.
CREATE TABLE host_keys (
  id                  INTEGER PRIMARY KEY AUTOINCREMENT,
  -- The jump hosts in front, as host:port>host:port, '' when reached straight: the same address
  -- behind two different jump hosts is two machines with two keys.
  via                 TEXT    NOT NULL DEFAULT '',
  address             TEXT    NOT NULL,
  port                INTEGER NOT NULL,
  key_type            TEXT    NOT NULL,
  fingerprint         TEXT    NOT NULL,
  public_key          BLOB    NOT NULL,
  first_seen_at       INTEGER NOT NULL,
  last_seen_at        INTEGER NOT NULL,
  state               TEXT    NOT NULL DEFAULT 'trusted' CHECK (state IN ('trusted', 'changed')),
  offered_key         BLOB,
  offered_fingerprint TEXT,
  offered_at          INTEGER,
  UNIQUE (via, address, port, key_type)
) STRICT;

-- The same for the certificates of BMCs whose devices say bmc_tls = 'pin'.
CREATE TABLE tls_pins (
  id                  INTEGER PRIMARY KEY AUTOINCREMENT,
  via                 TEXT    NOT NULL DEFAULT '',
  address             TEXT    NOT NULL,
  port                INTEGER NOT NULL,
  fingerprint         TEXT    NOT NULL,
  subject             TEXT    NOT NULL DEFAULT '',
  first_seen_at       INTEGER NOT NULL,
  last_seen_at        INTEGER NOT NULL,
  state               TEXT    NOT NULL DEFAULT 'trusted' CHECK (state IN ('trusted', 'changed')),
  offered_fingerprint TEXT,
  offered_subject     TEXT,
  offered_at          INTEGER,
  UNIQUE (via, address, port)
) STRICT;

-- Cables. Each has two ends, and a port of a device can be the end of one cable only: the
-- unique index on cable_ends says so where no code can forget it.
-- Sign-in failures in a row of a credential on a device (the device's own or a jump host's on
-- the way to it). At three the schedule stops using it there, so that a wrong password does not
-- lock the account; it is kept here so that a restart does not start the count again. A sign-in
-- that works, or "collect now", clears it.
CREATE TABLE auth_strikes (
  device_id     INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  credential_id INTEGER NOT NULL REFERENCES credentials (id) ON DELETE CASCADE,
  failures      INTEGER NOT NULL,
  last_at       INTEGER NOT NULL,
  PRIMARY KEY (device_id, credential_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE cables (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  kind        TEXT    NOT NULL DEFAULT 'copper' CHECK (kind IN ('copper', 'fiber', 'dac', 'aoc', 'infiniband', 'power', 'other')),
  status      TEXT    NOT NULL DEFAULT 'connected' CHECK (status IN ('planned', 'connected', 'decommissioning')),
  length_m    REAL    CHECK (length_m IS NULL OR length_m > 0),
  color       TEXT    NOT NULL DEFAULT '',
  label       TEXT    NOT NULL DEFAULT '',
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

CREATE TABLE cable_ends (
  cable_id  INTEGER NOT NULL REFERENCES cables (id) ON DELETE CASCADE,
  side      TEXT    NOT NULL CHECK (side IN ('a', 'b')),
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE RESTRICT,
  -- eth0 and ETH0 are one port: devices and switches do not tell them apart.
  port      TEXT    NOT NULL COLLATE NOCASE CHECK (port <> ''),
  PRIMARY KEY (cable_id, side),
  UNIQUE (device_id, port)
) STRICT;

-- Address plans. What is in use is worked out from devices and collection; reservations are
-- what a person sets aside by hand.
CREATE TABLE prefixes (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  cidr        TEXT    NOT NULL UNIQUE,
  name        TEXT    NOT NULL DEFAULT '',
  vlan        INTEGER CHECK (vlan IS NULL OR vlan BETWEEN 1 AND 4094),
  vlan_name   TEXT    NOT NULL DEFAULT '',
  -- The router's address, the range a DHCP server hands out and the resolvers, '' and [] when not
  -- on record. The first free address offered for a reservation stays clear of the first two.
  gateway     TEXT    NOT NULL DEFAULT '',
  dhcp_start  TEXT    NOT NULL DEFAULT '',
  dhcp_end    TEXT    NOT NULL DEFAULT '',
  dns         TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(dns)),
  site_id     INTEGER REFERENCES sites (id) ON DELETE RESTRICT,
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

CREATE TABLE ip_reservations (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  address     TEXT    NOT NULL UNIQUE,
  name        TEXT    NOT NULL DEFAULT '',
  description TEXT    NOT NULL DEFAULT '',
  device_id   INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

-- Long work (collecting from many devices) is a job: it outlives the request that started it,
-- and a restart marks what was running as interrupted instead of leaving it "running" forever.
CREATE TABLE jobs (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  kind        TEXT    NOT NULL,
  state       TEXT    NOT NULL CHECK (state IN ('queued', 'running', 'done', 'failed', 'canceled', 'interrupted')),
  created_by  INTEGER REFERENCES users (id) ON DELETE SET NULL,
  actor       TEXT    NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL,
  started_at  INTEGER,
  finished_at INTEGER,
  total       INTEGER NOT NULL DEFAULT 0,
  done        INTEGER NOT NULL DEFAULT 0,
  failed      INTEGER NOT NULL DEFAULT 0,
  params      TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(params)),
  summary     TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(summary))
) STRICT;

-- The last look around the network for machines: what was asked for. There is one; the next takes
-- its place. Its job does the work and has its state, and takes it along when old jobs go.
CREATE TABLE scans (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id            INTEGER NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
  -- The addresses as the person wrote them, and how many they are.
  targets           TEXT    NOT NULL,
  addresses         INTEGER NOT NULL,
  -- The names among them that have no address.
  unresolved        TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(unresolved) AND json_type(unresolved) = 'array'),
  ssh               INTEGER NOT NULL CHECK (ssh IN (0, 1)),
  ssh_port          INTEGER NOT NULL DEFAULT 22 CHECK (ssh_port BETWEEN 1 AND 65535),
  bmc               INTEGER NOT NULL CHECK (bmc IN (0, 1)),
  access_path_id    INTEGER REFERENCES access_paths (id) ON DELETE SET NULL,
  -- The jump hosts of the path as host_keys.via has them, for the keys seen through them.
  via               TEXT    NOT NULL DEFAULT '',
  ssh_credential_id INTEGER REFERENCES credentials (id) ON DELETE SET NULL,
  bmc_credential_id INTEGER REFERENCES credentials (id) ON DELETE SET NULL
) STRICT;

-- What a scan found: one row for an address that answered. Which recorded device it is, and which
-- rows are one machine, is worked out when it is read, as devices come and change after the scan.
CREATE TABLE scan_finds (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  scan_id        INTEGER NOT NULL REFERENCES scans (id) ON DELETE CASCADE,
  side           TEXT    NOT NULL CHECK (side IN ('ssh', 'bmc')),
  address        TEXT    NOT NULL,
  port           INTEGER NOT NULL,
  name           TEXT    NOT NULL DEFAULT '',
  banner         TEXT    NOT NULL DEFAULT '',
  redfish        TEXT    NOT NULL DEFAULT '',
  ipmi           INTEGER NOT NULL DEFAULT 0 CHECK (ipmi IN (0, 1)),
  -- The SSH host key or the BMC's certificate, trusted for the device once the find is added.
  key_type       TEXT    NOT NULL DEFAULT '',
  fingerprint    TEXT    NOT NULL DEFAULT '',
  public_key     BLOB,
  subject        TEXT    NOT NULL DEFAULT '',
  sign_in        TEXT    NOT NULL DEFAULT '' CHECK (sign_in IN ('', 'waiting', 'ok', 'refused', 'held', 'known', 'key_changed', 'failed')),
  sign_in_detail TEXT    NOT NULL DEFAULT '',
  manufacturer   TEXT    NOT NULL DEFAULT '',
  model          TEXT    NOT NULL DEFAULT '',
  serial         TEXT    NOT NULL DEFAULT '',
  uuid           TEXT    NOT NULL DEFAULT '',
  hostname       TEXT    NOT NULL DEFAULT '',
  os             TEXT    NOT NULL DEFAULT '',
  macs           TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(macs) AND json_type(macs) = 'array'),
  UNIQUE (scan_id, address)
) STRICT;

-- One collection from one device by one way (SSH, Redfish, IPMI or SNMP).
CREATE TABLE runs (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id    INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  source       TEXT    NOT NULL CHECK (source IN ('ssh', 'redfish', 'ipmi', 'snmp')),
  -- full reads everything; status only how the device is doing, every few minutes.
  scope        TEXT    NOT NULL DEFAULT 'full' CHECK (scope IN ('full', 'status')),
  job_id       INTEGER REFERENCES jobs (id) ON DELETE SET NULL,
  started_at   INTEGER NOT NULL,
  finished_at  INTEGER,
  outcome      TEXT    CHECK (outcome IS NULL OR outcome IN ('ok', 'partial', 'failed')),
  error_class  TEXT    NOT NULL DEFAULT '',
  error_detail TEXT    NOT NULL DEFAULT '',
  sudo_used    INTEGER NOT NULL DEFAULT 0 CHECK (sudo_used IN (0, 1)),
  duration_ms  INTEGER
) STRICT;
CREATE INDEX runs_device ON runs (device_id, started_at DESC);
CREATE INDEX runs_job ON runs (job_id);
-- The last run of each device and source is the largest id in its part of this index (the id is
-- in every index): what "failing" asks, on the front page and in the device filter. Counting the
-- failing devices of 300,000 runs took 159 ms with a query for each run, 29 ms with this.
CREATE INDEX runs_source ON runs (device_id, source, scope);
-- The status reads that went well, which are kept for a day: there are hundreds a day of each
-- device, and the graphs hold what they read.
CREATE INDEX runs_status ON runs (finished_at) WHERE scope = 'status' AND outcome = 'ok';

-- One order to one device's BMC: turning it on or off, restarting it, what it starts from next,
-- the light. state says how far it got: confirmed is a change the BMC itself showed afterwards,
-- sent an order it took whose change was not seen, already a machine that was that way before,
-- for which nothing was sent. sent_at is when the order went out; an order that was never sent
-- has none, which tells a restart of the server before it from one after it.
CREATE TABLE power_actions (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id    INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  job_id       INTEGER REFERENCES jobs (id) ON DELETE SET NULL,
  action       TEXT    NOT NULL CHECK (action IN ('on', 'shutdown', 'restart', 'force_off', 'force_restart', 'boot', 'identify_on', 'identify_off', 'bmc_restart')),
  boot_device  TEXT    NOT NULL DEFAULT '' CHECK (boot_device IN ('', 'none', 'network', 'disk', 'cd', 'bios')),
  boot_always  INTEGER NOT NULL DEFAULT 0 CHECK (boot_always IN (0, 1)),
  state        TEXT    NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'already', 'confirmed', 'sent', 'failed', 'canceled', 'interrupted')),
  source       TEXT    NOT NULL DEFAULT '',
  power_before TEXT    NOT NULL DEFAULT '',
  power_after  TEXT    NOT NULL DEFAULT '',
  error_class  TEXT    NOT NULL DEFAULT '',
  error_detail TEXT    NOT NULL DEFAULT '',
  actor        TEXT    NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  sent_at      INTEGER,
  finished_at  INTEGER
) STRICT;
-- One order at a time for a device: two that overlap (off from one page, restart from another)
-- would leave it in a state nobody asked for.
CREATE UNIQUE INDEX power_actions_open ON power_actions (device_id) WHERE finished_at IS NULL;
CREATE INDEX power_actions_device ON power_actions (device_id, id);
CREATE INDEX power_actions_job ON power_actions (job_id);

-- What collection saw last, one row per device and fact. changed_at is when the value last
-- changed; observed_at is when it was last seen at all.
CREATE TABLE facts (
  device_id   INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  key         TEXT    NOT NULL,
  value       TEXT    NOT NULL CHECK (json_valid(value)),
  source      TEXT    NOT NULL,
  run_id      INTEGER NOT NULL,
  observed_at INTEGER NOT NULL,
  changed_at  INTEGER NOT NULL,
  PRIMARY KEY (device_id, key)
) WITHOUT ROWID, STRICT;
-- The facts the device search looks in, small enough to stay in memory. Without it the search
-- read five rows of the table for each device, among rows holding whole package lists: 860 ms
-- for a word over 20,000 devices; 55 ms with it. The keys are the ones the search names.
CREATE INDEX facts_search ON facts (device_id, key, value)
  WHERE key IN ('os.hostname', 'os.fqdn', 'system.serial', 'bmc.system.serial', 'system.product');
-- The power each BMC said last, for the counts of the front page and the power filter: 215 ms
-- to count 20,000 devices by reading each device's row, 0.5 ms from this.
CREATE INDEX facts_power ON facts (value) WHERE key = 'bmc.power_state';
-- The facts compared between the devices of one role and model (fleetFacts in fleet.go, the same
-- keys in the same order).
CREATE INDEX facts_fleet ON facts (device_id, key, value)
  WHERE key IN ('kernel.release', 'os.name', 'bios.version', 'bmc.bios.version', 'gpu.driver_version', 'memory.total_bytes');
-- The facts every device list shows beside the record (glanceKeys in devices.go, the same keys in
-- the same order, which is what lets SQLite use this). Read from the table they were 220 ms for
-- each 1,000 devices, nearly all of a list's time; 18 ms from this, at 7 MB for 20,000 devices.
CREATE INDEX facts_glance ON facts (device_id, key, value)
  WHERE key IN ('os.hostname', 'os.name', 'system.manufacturer', 'system.product', 'system.serial', 'cpu.model',
    'memory.total_bytes', 'bmc.system.manufacturer', 'bmc.system.model', 'bmc.system.serial', 'bmc.memory_total_bytes',
    'bmc.cpu_model', 'bmc.power_state', 'bmc.power_watts', 'bmc.inlet_temp_c');

-- The history: only what changed, not every value of every run.
CREATE TABLE fact_changes (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  key       TEXT    NOT NULL,
  old_value TEXT    CHECK (old_value IS NULL OR json_valid(old_value)),
  new_value TEXT    CHECK (new_value IS NULL OR json_valid(new_value)),
  run_id    INTEGER NOT NULL,
  at        INTEGER NOT NULL
) STRICT;
CREATE INDEX fact_changes_device ON fact_changes (device_id, at DESC);
-- The history older than its keeping time, which the daily clean-up deletes: without this it read
-- all 1.6 million changes to find them.
CREATE INDEX fact_changes_at ON fact_changes (at);

-- Facts the last run could not read, and why, so that a gap on a page says what it is.
CREATE TABLE fact_missing (
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  key       TEXT    NOT NULL,
  reason    TEXT    NOT NULL CHECK (reason IN ('needs_root', 'not_installed', 'unsupported', 'error', 'forbidden')),
  source    TEXT    NOT NULL,
  run_id    INTEGER NOT NULL,
  PRIMARY KEY (device_id, key)
) WITHOUT ROWID, STRICT;

-- Indexes over what collection saw, for search, address plans and the network picture.
CREATE TABLE observed_addresses (
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  interface TEXT    NOT NULL,
  address   TEXT    NOT NULL DEFAULT '',
  mac       TEXT    NOT NULL DEFAULT '',
  source    TEXT    NOT NULL
) STRICT;
CREATE INDEX observed_addresses_device ON observed_addresses (device_id);
CREATE INDEX observed_addresses_address ON observed_addresses (address);
CREATE INDEX observed_addresses_mac ON observed_addresses (mac);

CREATE TABLE observed_neighbors (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id    INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  local_port   TEXT    NOT NULL,
  chassis_id   TEXT    NOT NULL DEFAULT '',
  system_name  TEXT    NOT NULL DEFAULT '',
  port_id      TEXT    NOT NULL DEFAULT '',
  port_descr   TEXT    NOT NULL DEFAULT '',
  mgmt_address TEXT    NOT NULL DEFAULT '',
  source       TEXT    NOT NULL,
  -- What the neighbor is looked up by: the name up to its first dot, and the chassis in one case.
  short_name   TEXT    AS (lower(substr(system_name, 1, instr(system_name || '.', '.') - 1))) VIRTUAL,
  chassis_key  TEXT    AS (lower(chassis_id)) VIRTUAL
) STRICT;
CREATE INDEX observed_neighbors_device ON observed_neighbors (device_id);
-- Who sees this device: by the short name a neighbor gives itself, its chassis and its address. A
-- switch's ports are worked out from what the devices plugged into it saw.
CREATE INDEX observed_neighbors_name ON observed_neighbors (short_name);
CREATE INDEX observed_neighbors_chassis ON observed_neighbors (chassis_key);
CREATE INDEX observed_neighbors_mgmt ON observed_neighbors (mgmt_address);

-- The MAC addresses a switch has learned at its ports, as its last full SNMP read saw them: what
-- says at which port a server is that does not speak LLDP. Only ports that learned a few are
-- here; a port to another switch has learned thousands, which say nothing of what is plugged into
-- it, and only how many there are is kept, in the fact switch.macs.
CREATE TABLE observed_macs (
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  port      TEXT    NOT NULL,
  mac       TEXT    NOT NULL,
  vlan      INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (device_id, port, mac, vlan)
) WITHOUT ROWID, STRICT;
CREATE INDEX observed_macs_mac ON observed_macs (mac);

-- The last raw output of each way of collecting, gzip'ed: a better parser can read it again
-- without going back to the device. A BMC's status read every few minutes keeps its own (scope
-- status), so that it does not replace what the full read saw.
CREATE TABLE raw_outputs (
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  source    TEXT    NOT NULL,
  scope     TEXT    NOT NULL DEFAULT 'full' CHECK (scope IN ('full', 'status')),
  run_id    INTEGER NOT NULL,
  at        INTEGER NOT NULL,
  data      BLOB    NOT NULL,
  PRIMARY KEY (device_id, source, scope)
) STRICT;

-- Where what a person recorded and what collection saw disagree, worked out again whenever
-- either side changes, so that a list can filter on it without comparing every device.
CREATE TABLE drift_items (
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  kind      TEXT    NOT NULL CHECK (kind IN ('identity', 'hostname', 'address', 'cable', 'neighbor')),
  field     TEXT    NOT NULL,
  recorded  TEXT    NOT NULL DEFAULT '',
  observed  TEXT    NOT NULL DEFAULT '',
  since     INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind, field)
) WITHOUT ROWID, STRICT;

-- How each device is doing now: when each way last read it and whether its last run worked, and
-- the few numbers the lists show and sort by. The full readings are in facts and samples; this is
-- one small row a device, as the lists read it for every device they show.
CREATE TABLE device_now (
  device_id   INTEGER PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
  ssh_seen_at INTEGER,
  bmc_seen_at INTEGER,
  snmp_seen_at INTEGER,
  ssh_ok      INTEGER NOT NULL DEFAULT 0 CHECK (ssh_ok IN (0, 1)),
  bmc_ok      INTEGER NOT NULL DEFAULT 0 CHECK (bmc_ok IN (0, 1)),
  snmp_ok     INTEGER NOT NULL DEFAULT 0 CHECK (snmp_ok IN (0, 1)),
  cpu_busy    REAL,
  load_1m     REAL,
  memory_used REAL,
  disk_used   REAL,
  disk_mount  TEXT    NOT NULL DEFAULT '',
  cpu_temp    REAL,
  gpu_busy    REAL,
  gpu_memory  REAL,
  gpu_temp    REAL,
  power_watts REAL,
  inlet_temp  REAL,
  -- When and by whom the device was turned off from here: off on purpose is not a fault. Gone
  -- once the BMC says it is on again.
  turned_off_at INTEGER,
  turned_off_by TEXT    NOT NULL DEFAULT ''
) STRICT;

-- What is wrong with devices, opened when it is first found and closed when it is gone. acked_at
-- is when someone said they know of it: the device then no longer counts as unwell for it.
CREATE TABLE issues (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  code      TEXT    NOT NULL,
  subject   TEXT    NOT NULL DEFAULT '',
  level     TEXT    NOT NULL CHECK (level IN ('warning', 'critical')),
  value     REAL,
  unit      TEXT    NOT NULL DEFAULT '',
  detail    TEXT    NOT NULL DEFAULT '',
  opened_at INTEGER NOT NULL,
  closed_at INTEGER,
  acked_at  INTEGER,
  acked_by  TEXT    NOT NULL DEFAULT '',
  ack_note  TEXT    NOT NULL DEFAULT ''
) STRICT;
-- A fault is open once.
CREATE UNIQUE INDEX issues_open ON issues (device_id, code, subject) WHERE closed_at IS NULL;
-- The devices that are unwell, for the filters and the front page.
CREATE INDEX issues_level ON issues (level, device_id) WHERE closed_at IS NULL AND acked_at IS NULL;
CREATE INDEX issues_device ON issues (device_id, opened_at);
CREATE INDEX issues_closed ON issues (closed_at) WHERE closed_at IS NOT NULL;

-- Where to tell people of faults, and of which. address_hint is what may be shown of the address;
-- the address itself and the secret are in alert_secrets.
CREATE TABLE alert_channels (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  name          TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  kind          TEXT    NOT NULL CHECK (kind IN ('webhook', 'slack', 'teams', 'email')),
  enabled       INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  language      TEXT    NOT NULL DEFAULT 'en' CHECK (language IN ('en', 'ko')),
  level         TEXT    NOT NULL DEFAULT 'warning' CHECK (level IN ('warning', 'critical')),
  after_minutes INTEGER NOT NULL DEFAULT 0,
  tell_ended    INTEGER NOT NULL DEFAULT 1 CHECK (tell_ended IN (0, 1)),
  codes         TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(codes) AND json_type(codes) = 'array'),
  mail_host     TEXT    NOT NULL DEFAULT '',
  mail_port     INTEGER NOT NULL DEFAULT 0,
  mail_security TEXT    NOT NULL DEFAULT 'starttls' CHECK (mail_security IN ('starttls', 'tls', 'none')),
  mail_user     TEXT    NOT NULL DEFAULT '',
  mail_from     TEXT    NOT NULL DEFAULT '',
  mail_to       TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(mail_to) AND json_type(mail_to) = 'array'),
  address_hint  TEXT    NOT NULL DEFAULT '',
  has_secret    INTEGER NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  version       INTEGER NOT NULL DEFAULT 1,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL
) STRICT;

-- The address and the secret of a channel, sealed together (internal/vault).
CREATE TABLE alert_secrets (
  channel_id INTEGER PRIMARY KEY REFERENCES alert_channels (id) ON DELETE CASCADE,
  sealed     BLOB    NOT NULL
) STRICT;

-- The rooms a channel is limited to; none is every room. A room named here cannot be deleted, as
-- a channel that lost its only room would tell of all of them.
CREATE TABLE alert_channel_rooms (
  channel_id INTEGER NOT NULL REFERENCES alert_channels (id) ON DELETE CASCADE,
  room_id    INTEGER NOT NULL REFERENCES rooms (id),
  PRIMARY KEY (channel_id, room_id)
) WITHOUT ROWID, STRICT;
CREATE INDEX alert_channel_rooms_room ON alert_channel_rooms (room_id);

-- The open faults each channel was told of, and as how serious. A row goes when the channel was
-- told that the fault is over. told is 0 for a fault someone acknowledged before the channel was
-- told of it: only its end is told.
CREATE TABLE alert_told (
  channel_id INTEGER NOT NULL REFERENCES alert_channels (id) ON DELETE CASCADE,
  issue_id   INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
  level      TEXT    NOT NULL,
  told       INTEGER NOT NULL CHECK (told IN (0, 1)),
  PRIMARY KEY (channel_id, issue_id)
) WITHOUT ROWID, STRICT;
CREATE INDEX alert_told_issue ON alert_told (issue_id);

-- The messages to the channels: those still to be sent, and the log of those that were. content
-- is the message as internal/alerts keeps it, worded for the channel only when it is sent.
CREATE TABLE alert_sends (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  channel_id INTEGER NOT NULL REFERENCES alert_channels (id) ON DELETE CASCADE,
  kind       TEXT    NOT NULL CHECK (kind IN ('issues', 'test')),
  key        TEXT    NOT NULL,
  title      TEXT    NOT NULL,
  opened     INTEGER NOT NULL DEFAULT 0,
  ended      INTEGER NOT NULL DEFAULT 0,
  content    TEXT    NOT NULL,
  state      TEXT    NOT NULL CHECK (state IN ('waiting', 'sent', 'failed')),
  attempts   INTEGER NOT NULL DEFAULT 0,
  next_at    INTEGER,
  tried_at   INTEGER,
  done_at    INTEGER,
  status     INTEGER,
  error      TEXT    NOT NULL DEFAULT '',
  detail     TEXT    NOT NULL DEFAULT '',
  resend_of  INTEGER REFERENCES alert_sends (id) ON DELETE SET NULL,
  created_by TEXT    NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX alert_sends_waiting ON alert_sends (channel_id, id) WHERE state = 'waiting';
CREATE INDEX alert_sends_channel ON alert_sends (channel_id, id);
CREATE INDEX alert_sends_done ON alert_sends (done_at) WHERE done_at IS NOT NULL;
CREATE INDEX alert_sends_resend ON alert_sends (resend_of) WHERE resend_of IS NOT NULL;

-- Times in which nothing is told of a device, a rack, a room or, with none of them named, of
-- anything. The faults themselves are found and listed as always.
CREATE TABLE quiet_times (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id    INTEGER REFERENCES rooms (id) ON DELETE CASCADE,
  rack_id    INTEGER REFERENCES racks (id) ON DELETE CASCADE,
  device_id  INTEGER REFERENCES devices (id) ON DELETE CASCADE,
  starts_at  INTEGER NOT NULL,
  ends_at    INTEGER NOT NULL,
  reason     TEXT    NOT NULL DEFAULT '',
  created_by TEXT    NOT NULL DEFAULT '',
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  CHECK (ends_at > starts_at),
  CHECK ((room_id IS NOT NULL) + (rack_id IS NOT NULL) + (device_id IS NOT NULL) <= 1)
) STRICT;
CREATE INDEX quiet_times_room ON quiet_times (room_id) WHERE room_id IS NOT NULL;
CREATE INDEX quiet_times_rack ON quiet_times (rack_id) WHERE rack_id IS NOT NULL;
CREATE INDEX quiet_times_device ON quiet_times (device_id) WHERE device_id IS NOT NULL;
CREATE INDEX quiet_times_ends ON quiet_times (ends_at);

-- Readings over time, for the graphs (internal/metrics). A series is one line: a metric and the
-- part of a device it is of, shared by all devices. A row of samples is all the numbers of one
-- run, packed; a row of sample_hours the lowest, average and highest of each over an hour.
CREATE TABLE sample_series (
  id     INTEGER PRIMARY KEY,
  metric TEXT    NOT NULL,
  label  TEXT    NOT NULL,
  -- The last day (days since 1970) a reading came in on it, for PruneSamples.
  used_day INTEGER NOT NULL,
  UNIQUE (metric, label)
) STRICT;
CREATE TABLE samples (
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  source    TEXT    NOT NULL CHECK (source IN ('ssh', 'bmc', 'snmp')),
  at        INTEGER NOT NULL,
  data      BLOB    NOT NULL,
  PRIMARY KEY (device_id, source, at)
) WITHOUT ROWID, STRICT;
CREATE TABLE sample_hours (
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  source    TEXT    NOT NULL CHECK (source IN ('ssh', 'bmc', 'snmp')),
  hour      INTEGER NOT NULL,
  data      BLOB    NOT NULL,
  PRIMARY KEY (device_id, source, hour)
) WITHOUT ROWID, STRICT;

-- Every change anyone made, with the row before and after. before and after come last: a row
-- longer than a page goes on in a chain of overflow pages, and a column after a long one is
-- read only by walking that chain. The list of entries reads every column but those two, and
-- with them in the middle it walked megabytes for an entry of a large bulk edit.
CREATE TABLE audit (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  at         INTEGER NOT NULL,
  user_id    INTEGER REFERENCES users (id) ON DELETE SET NULL,
  token_id   INTEGER REFERENCES tokens (id) ON DELETE SET NULL,
  actor      TEXT    NOT NULL,
  action     TEXT    NOT NULL,
  entity     TEXT    NOT NULL,
  entity_id  INTEGER,
  summary    TEXT    NOT NULL DEFAULT '',
  request_id TEXT    NOT NULL DEFAULT '',
  ip         TEXT    NOT NULL DEFAULT '',
  before     TEXT    CHECK (before IS NULL OR json_valid(before)),
  after      TEXT    CHECK (after IS NULL OR json_valid(after)),
  -- What was done, without what it was done to: update of device.update.
  verb       TEXT    AS (substr(action, instr(action, '.') + 1)) VIRTUAL
) STRICT;
CREATE INDEX audit_at ON audit (at DESC);
-- The history of one thing, newest first: equal (entity, entity_id) keys are in id order.
CREATE INDEX audit_entity ON audit (entity, entity_id);
-- The log narrowed to one kind of thing, newest first. With only the index above, the entries
-- of a kind came in entity_id order and all of them were sorted by id first, the entries of a
-- bulk edit of 12 MB with them: 18.6 ms for a page of the devices of 360,000 entries, 417 ms once
-- the page held bulk edits. With this one the newest are read first and the page stops at its
-- limit: 0.1 ms.
CREATE INDEX audit_kind ON audit (entity);
-- The log of one person, newest first, the same way: 249 ms for someone with few entries, as
-- the whole log was read to find them; 0.07 ms.
CREATE INDEX audit_user ON audit (user_id);
-- The log narrowed to one kind of change, newest first: what was done is the second half of the
-- action. A kind that is rare read the whole log, 700 ms.
CREATE INDEX audit_verb ON audit (verb);
-- Everyone in the log with their count and last time, for its filter of people, read from this
-- index alone: 422 ms over 360,000 entries, 43 ms.
CREATE INDEX audit_actors ON audit (user_id, entity, at, actor);

-- Settings of this installation that an admin changes on the settings page.
CREATE TABLE settings (
  key        TEXT    PRIMARY KEY,
  value      TEXT    NOT NULL CHECK (json_valid(value)),
  updated_at INTEGER NOT NULL,
  updated_by TEXT    NOT NULL DEFAULT ''
) STRICT;
