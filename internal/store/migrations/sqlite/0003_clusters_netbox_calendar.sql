-- What clusters say of their nodes, NetBoxes that are read again and again, and the calendar of the
-- maintenance windows. PostgreSQL and MySQL have the same in files of the same number.

-- The clusters that are asked for the state of their nodes every minute: the API of a Kubernetes, a
-- Slurm through a device that has its commands, or a Prometheus or Alertmanager, whose alerts name
-- machines. issues is whether a node that is down is an issue of its device. labels are the labels of
-- an alert that name the machine, the first one that an alert has is taken.
--
-- What follows has_secret is what the last readings found and no part of what a person sets: it
-- changes every minute and does not count version up. answered_at is the last time the cluster
-- answered, and how old the states of its nodes are. error is why the last reading failed, empty
-- when it did not. left_out counts alerts that name no machine.
CREATE TABLE clusters (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  kind        TEXT    NOT NULL CHECK (kind IN ('kubernetes', 'slurm', 'prometheus')),
  enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  issues      INTEGER NOT NULL DEFAULT 1 CHECK (issues IN (0, 1)),
  url         TEXT    NOT NULL DEFAULT '',
  ca          TEXT    NOT NULL DEFAULT '',
  username    TEXT    NOT NULL DEFAULT '',
  labels      TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(labels) AND json_type(labels) = 'array'),
  device_id   INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  description TEXT    NOT NULL DEFAULT '',
  has_secret  INTEGER NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  software    TEXT    NOT NULL DEFAULT '',
  asked_at    INTEGER,
  answered_at INTEGER,
  error       TEXT    NOT NULL DEFAULT '',
  detail      TEXT    NOT NULL DEFAULT '',
  left_out    INTEGER NOT NULL DEFAULT 0,
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;
CREATE INDEX clusters_device ON clusters (device_id) WHERE device_id IS NOT NULL;

-- The token or password of a cluster, sealed with its id bound in. Apart from the rest, so that no
-- list of clusters reads it.
CREATE TABLE cluster_secrets (
  cluster_id INTEGER PRIMARY KEY REFERENCES clusters (id) ON DELETE CASCADE,
  sealed     BLOB    NOT NULL
) STRICT;

-- The nodes of the clusters as they were said to be last, and the device each was found to be.
-- matched is how it was found: picked by a person, or by its name, its hostname or its address;
-- many is a node that more than one device could be, and none one a person said is no device here.
-- state is the cluster's word made one of five, says what the cluster itself calls it. about is what
-- else it says as JSON: roles, partitions, version, taints, conditions, pods and alerts.
CREATE TABLE cluster_nodes (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  cluster_id INTEGER NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
  name       TEXT    NOT NULL,
  hostname   TEXT    NOT NULL DEFAULT '',
  addresses  TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(addresses) AND json_type(addresses) = 'array'),
  device_id  INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  matched    TEXT    NOT NULL DEFAULT '' CHECK (matched IN ('', 'picked', 'name', 'hostname', 'address', 'many', 'none')),
  state      TEXT    NOT NULL CHECK (state IN ('ready', 'drained', 'down', 'unknown', 'firing')),
  says       TEXT    NOT NULL DEFAULT '',
  since      INTEGER NOT NULL,
  reason     TEXT    NOT NULL DEFAULT '',
  set_by     TEXT    NOT NULL DEFAULT '',
  about      TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(about) AND json_type(about) = 'object'),
  UNIQUE (cluster_id, name)
) STRICT;
CREATE INDEX cluster_nodes_device ON cluster_nodes (device_id) WHERE device_id IS NOT NULL;

-- The device that a person picked for a node, or none. Kept by the node's name and apart from the
-- nodes, so that it holds for one that goes and comes back: an alert that fires again.
CREATE TABLE cluster_picks (
  cluster_id INTEGER NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
  node       TEXT    NOT NULL,
  device_id  INTEGER REFERENCES devices (id) ON DELETE CASCADE,
  PRIMARY KEY (cluster_id, node)
) STRICT, WITHOUT ROWID;
CREATE INDEX cluster_picks_device ON cluster_picks (device_id) WHERE device_id IS NOT NULL;

-- The NetBoxes that are read again and again. every_hours is how often, 0 only when someone asks.
-- differences is what happens to a field that a person changed here and NetBox has otherwise: add
-- changes nothing that is there, keep updates what NetBox wrote itself, and netbox has NetBox win.
-- partly takes in the rest when something is refused. moved is an address changed since the last
-- run, after which a thing has to have the same name to be the same.
--
-- What follows has_secret is of the last run, and does not count version up: when it began, how it
-- went, why it failed and what NetBox said its version is.
CREATE TABLE netboxes (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  name           TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  url            TEXT    NOT NULL,
  ca             TEXT    NOT NULL DEFAULT '',
  insecure_tls   INTEGER NOT NULL DEFAULT 0 CHECK (insecure_tls IN (0, 1)),
  every_hours    INTEGER NOT NULL DEFAULT 0 CHECK (every_hours BETWEEN 0 AND 168),
  differences    TEXT    NOT NULL DEFAULT 'keep' CHECK (differences IN ('add', 'keep', 'netbox')),
  create_missing INTEGER NOT NULL DEFAULT 0 CHECK (create_missing IN (0, 1)),
  partly         INTEGER NOT NULL DEFAULT 1 CHECK (partly IN (0, 1)),
  -- Whether an address that a run takes from it counts as confirmed by an admin.
  trust_addresses INTEGER NOT NULL DEFAULT 0 CHECK (trust_addresses IN (0, 1)),
  description    TEXT    NOT NULL DEFAULT '',
  moved          INTEGER NOT NULL DEFAULT 0 CHECK (moved IN (0, 1)),
  has_secret     INTEGER NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  run_at         INTEGER,
  outcome        TEXT    NOT NULL DEFAULT '' CHECK (outcome IN ('', 'done', 'partly', 'refused', 'failed')),
  error          TEXT    NOT NULL DEFAULT '',
  detail         TEXT    NOT NULL DEFAULT '',
  software       TEXT    NOT NULL DEFAULT '',
  version        INTEGER NOT NULL DEFAULT 1,
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL
) STRICT;

-- The token of a NetBox, sealed with its id bound in.
CREATE TABLE netbox_secrets (
  netbox_id INTEGER PRIMARY KEY REFERENCES netboxes (id) ON DELETE CASCADE,
  sealed    BLOB    NOT NULL
) STRICT;

-- What came from a NetBox. ref is the thing's number there, as device/74, and entity and item_id the
-- thing here: of eight kinds, so that no key can say it is there, and one that is not was deleted
-- here. source is the thing as NetBox had it at the last run, and version the version of the thing
-- here after it: with both as they were there is nothing to do. fields has, for every field NetBox
-- fills, what it said and how that was stored, which is how a change by a person is told from one by
-- NetBox. differs is a thing that has a field kept against NetBox. gone_at is when NetBox was first
-- seen without it.
CREATE TABLE netbox_items (
  netbox_id INTEGER NOT NULL REFERENCES netboxes (id) ON DELETE CASCADE,
  ref       TEXT    NOT NULL,
  entity    TEXT    NOT NULL,
  item_id   INTEGER NOT NULL,
  name      TEXT    NOT NULL,
  source    TEXT    NOT NULL,
  version   INTEGER NOT NULL,
  fields    TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(fields) AND json_type(fields) = 'object'),
  differs   INTEGER NOT NULL DEFAULT 0 CHECK (differs IN (0, 1)),
  gone_at   INTEGER,
  PRIMARY KEY (netbox_id, ref)
) STRICT, WITHOUT ROWID;

-- The runs of a NetBox, the latest of each are kept. report is what the run did and left, as JSON.
CREATE TABLE netbox_runs (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  netbox_id   INTEGER NOT NULL REFERENCES netboxes (id) ON DELETE CASCADE,
  job_id      INTEGER REFERENCES jobs (id) ON DELETE SET NULL,
  actor       TEXT    NOT NULL DEFAULT '',
  started_at  INTEGER NOT NULL,
  finished_at INTEGER NOT NULL,
  outcome     TEXT    NOT NULL CHECK (outcome IN ('done', 'partly', 'refused', 'failed')),
  error       TEXT    NOT NULL DEFAULT '',
  detail      TEXT    NOT NULL DEFAULT '',
  created     INTEGER NOT NULL DEFAULT 0,
  updated     INTEGER NOT NULL DEFAULT 0,
  untouched   INTEGER NOT NULL DEFAULT 0,
  kept        INTEGER NOT NULL DEFAULT 0,
  problems    INTEGER NOT NULL DEFAULT 0,
  gone        INTEGER NOT NULL DEFAULT 0,
  removed     INTEGER NOT NULL DEFAULT 0,
  report      TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(report) AND json_type(report) = 'object')
) STRICT;
CREATE INDEX netbox_runs_netbox ON netbox_runs (netbox_id, id);
CREATE INDEX netbox_runs_job ON netbox_runs (job_id) WHERE job_id IS NOT NULL;

-- The address at which a user's calendar program reads the maintenance windows, one a user. The key in
-- it is kept as a hash: whoever has a copy of the database has no address. locale is the language the
-- address was made in, for a user who has not chosen one.
CREATE TABLE calendar_keys (
  user_id    INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  key_hash   TEXT    NOT NULL UNIQUE,
  locale     TEXT    NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  used_at    INTEGER
) STRICT;
