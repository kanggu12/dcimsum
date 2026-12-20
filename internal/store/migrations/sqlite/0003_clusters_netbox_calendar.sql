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
