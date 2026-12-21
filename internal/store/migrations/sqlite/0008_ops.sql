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
