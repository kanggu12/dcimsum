-- What an order to a device does around the switch itself: the nodes of the device taken out of work
-- in their clusters before it goes off and put back after it is on, and the steps of it.

-- Whether dcimsum may take a node of the cluster out of work before the node's device is switched
-- off: drain it in Slurm, or cordon it and evict its pods in Kubernetes. It takes rights that reading
-- does not, so it is off until someone turns it on.
ALTER TABLE clusters ADD COLUMN drain INTEGER NOT NULL DEFAULT 0 CHECK (drain IN (0, 1));

-- How an order reaches the device, and what it does besides the switch:
--   via        bmc; outlets, the outlets of PDUs that the device's power cables go to; or outlet,
--              one outlet of a PDU, named in outlet, where the device is the PDU.
--   drain      the device's nodes are taken out of work first, and it is switched off once they run
--              nothing more, after drain_wait seconds at most. Past that nothing is switched.
--   put_back   once the device is on and its nodes answer their clusters again, those that dcimsum
--              took out of work are put back.
ALTER TABLE power_actions ADD COLUMN via TEXT NOT NULL DEFAULT 'bmc' CHECK (via IN ('bmc', 'outlets', 'outlet'));
ALTER TABLE power_actions ADD COLUMN outlet TEXT NOT NULL DEFAULT '';
ALTER TABLE power_actions ADD COLUMN drain INTEGER NOT NULL DEFAULT 0 CHECK (drain IN (0, 1));
ALTER TABLE power_actions ADD COLUMN drain_wait INTEGER NOT NULL DEFAULT 0 CHECK (drain_wait >= 0);
ALTER TABLE power_actions ADD COLUMN put_back INTEGER NOT NULL DEFAULT 0 CHECK (put_back IN (0, 1));

-- The steps of an order besides the switch, as they happened: a node taken out of work, the wait
-- until it ran nothing more, a node put back, an outlet switched and read back. Putting nodes back on
-- its own is a job without an order, and its steps have no power_action_id. The audit log has each
-- of them too; this is the order's own record, which the job's page shows.
CREATE TABLE power_steps (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id          INTEGER REFERENCES jobs (id) ON DELETE SET NULL,
  device_id       INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  power_action_id INTEGER REFERENCES power_actions (id) ON DELETE CASCADE,
  at              INTEGER NOT NULL,
  step            TEXT    NOT NULL CHECK (step IN ('drain', 'wait', 'put_back', 'outlet_on', 'outlet_off', 'outlet_cycle', 'read_back')),
  -- A node as cluster/node, or an outlet as PDU/outlet.
  target          TEXT    NOT NULL DEFAULT '',
  state           TEXT    NOT NULL CHECK (state IN ('done', 'already', 'skipped', 'refused', 'timeout', 'failed')),
  detail          TEXT    NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX power_steps_job ON power_steps (job_id, id);
CREATE INDEX power_steps_device ON power_steps (device_id, id);
CREATE INDEX power_steps_action ON power_steps (power_action_id);

-- A credential for switching a PDU's outlets, apart from the one that reads it: snmp_write, an SNMP
-- write community or a v3 user that may set. SQLite cannot change a check, so the two tables that
-- name what a credential is for are made again with every row they had, and the same numbers.
CREATE TABLE device_credentials_new (
  device_id     INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  purpose       TEXT    NOT NULL CHECK (purpose IN ('ssh', 'bmc', 'snmp', 'snmp_write')),
  credential_id INTEGER NOT NULL REFERENCES credentials (id) ON DELETE RESTRICT,
  PRIMARY KEY (device_id, purpose)
) STRICT;
INSERT INTO device_credentials_new (device_id, purpose, credential_id) SELECT device_id, purpose, credential_id FROM device_credentials;
DROP TABLE device_credentials;
ALTER TABLE device_credentials_new RENAME TO device_credentials;
CREATE INDEX device_credentials_credential ON device_credentials (credential_id);

CREATE TABLE credential_rules_new (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  credential_id INTEGER NOT NULL REFERENCES credentials (id) ON DELETE CASCADE,
  purpose       TEXT    NOT NULL CHECK (purpose IN ('ssh', 'bmc', 'snmp', 'snmp_write')),
  match         TEXT    NOT NULL CHECK (match IN ('all', 'role', 'tag', 'room', 'name_glob', 'cidr')),
  value         TEXT    NOT NULL DEFAULT '',
  priority      INTEGER NOT NULL DEFAULT 0,
  version       INTEGER NOT NULL DEFAULT 1,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL
) STRICT;
INSERT INTO credential_rules_new (id, credential_id, purpose, match, value, priority, version, created_at, updated_at)
  SELECT id, credential_id, purpose, match, value, priority, version, created_at, updated_at FROM credential_rules;
-- A rule's number is never given twice, also after the last ones were deleted: the new table goes on
-- from where the old one was.
DELETE FROM sqlite_sequence WHERE name = 'credential_rules_new';
INSERT INTO sqlite_sequence (name, seq) SELECT 'credential_rules_new', seq FROM sqlite_sequence WHERE name = 'credential_rules';
DROP TABLE credential_rules;
ALTER TABLE credential_rules_new RENAME TO credential_rules;
