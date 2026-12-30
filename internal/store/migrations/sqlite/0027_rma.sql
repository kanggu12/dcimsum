-- Parts and devices that go back to their maker, and what comes for them (RMA).

-- One return: who it goes to, under which numbers, and the day of each step. The state is not kept: it
-- is the last step that has a day. In what order the steps come depends on kind: advance (the new part
-- comes first and the old one is sent back by return_due), repair (it is sent in and comes back), onsite
-- (somebody comes with the part) and credit (it is sent in for its price).
--
-- case_number is the vendor's number for the fault and rma_number that for the return. contract is the
-- support contract it is under. contact is who asks, and vendor_contact who answers. ship_to is where the
-- new part goes and return_to where the old one does. outcome is how it ended, empty while it has not.
-- user_id is who wrote it down.
CREATE TABLE rmas (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  vendor TEXT NOT NULL DEFAULT '',
  case_number TEXT NOT NULL DEFAULT '',
  rma_number TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'advance' CHECK (kind IN ('advance', 'repair', 'onsite', 'credit')),
  contract TEXT NOT NULL DEFAULT '',
  contact TEXT NOT NULL DEFAULT '',
  vendor_contact TEXT NOT NULL DEFAULT '',
  ship_to TEXT NOT NULL DEFAULT '',
  return_to TEXT NOT NULL DEFAULT '',
  requested_on TEXT CHECK (requested_on IS NULL OR requested_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  approved_on TEXT CHECK (approved_on IS NULL OR approved_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  sent_on TEXT CHECK (sent_on IS NULL OR sent_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  received_on TEXT CHECK (received_on IS NULL OR received_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  closed_on TEXT CHECK (closed_on IS NULL OR closed_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  return_due TEXT CHECK (return_due IS NULL OR return_due GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  sent_carrier TEXT NOT NULL DEFAULT '',
  sent_tracking TEXT NOT NULL DEFAULT '',
  received_carrier TEXT NOT NULL DEFAULT '',
  received_tracking TEXT NOT NULL DEFAULT '',
  outcome TEXT NOT NULL DEFAULT '' CHECK (outcome IN ('', 'replaced', 'repaired', 'credited', 'refused', 'withdrawn')),
  note TEXT NOT NULL DEFAULT '',
  user_id INTEGER REFERENCES users (id) ON DELETE SET NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX rmas_open ON rmas (closed_on);
CREATE INDEX rmas_user ON rmas (user_id) WHERE user_id IS NOT NULL;

-- What goes back, in the order of seq: a part of a device, or with part 'device' the whole of it. What
-- the device and the part are is as it was when it was written down, as both change after. room_id is the
-- room that the device stood in, or that a part without a device is kept in, for who may see it. fault is
-- what is wrong with it and evidence what shows it: the lines of a log, a reading. issue_id is the issue
-- that it was written down from and issue what that said then as JSON, as issues go in time, new_serial the number of what came for it, and spare_id the spare part
-- that took its place meanwhile. spare_moved is what was done with one of them: taken out of its room for
-- this, and put back since.
CREATE TABLE rma_items (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  rma_id INTEGER NOT NULL REFERENCES rmas (id) ON DELETE CASCADE,
  seq INTEGER NOT NULL,
  device_id INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  room_id INTEGER REFERENCES rooms (id) ON DELETE SET NULL,
  device_name TEXT NOT NULL DEFAULT '',
  device_model TEXT NOT NULL DEFAULT '',
  device_serial TEXT NOT NULL DEFAULT '',
  asset_tag TEXT NOT NULL DEFAULT '',
  warranty_ends TEXT CHECK (warranty_ends IS NULL OR warranty_ends GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  place TEXT NOT NULL DEFAULT '',
  part TEXT NOT NULL DEFAULT 'other' CHECK (part IN ('device', 'power_supply', 'disk', 'memory', 'gpu', 'nic', 'cpu', 'raid', 'fan', 'board', 'module', 'other')),
  slot TEXT NOT NULL DEFAULT '',
  manufacturer TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  part_number TEXT NOT NULL DEFAULT '',
  serial TEXT NOT NULL DEFAULT '',
  firmware TEXT NOT NULL DEFAULT '',
  fault TEXT NOT NULL DEFAULT '',
  evidence TEXT NOT NULL DEFAULT '',
  issue_id INTEGER REFERENCES issues (id) ON DELETE SET NULL,
  issue TEXT CHECK (issue IS NULL OR json_valid(issue)),
  new_serial TEXT NOT NULL DEFAULT '',
  spare_id INTEGER REFERENCES spares (id) ON DELETE SET NULL,
  spare_moved TEXT NOT NULL DEFAULT '' CHECK (spare_moved IN ('', 'taken', 'put'))
) STRICT;
CREATE INDEX rma_items_of ON rma_items (rma_id, seq);
CREATE INDEX rma_items_device ON rma_items (device_id) WHERE device_id IS NOT NULL;
CREATE INDEX rma_items_room ON rma_items (room_id) WHERE room_id IS NOT NULL;
CREATE INDEX rma_items_issue ON rma_items (issue_id) WHERE issue_id IS NOT NULL;
CREATE INDEX rma_items_spare ON rma_items (spare_id) WHERE spare_id IS NOT NULL;

-- What was said and done about a return, as people write it down: a call, an answer.
CREATE TABLE rma_notes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  rma_id INTEGER NOT NULL REFERENCES rmas (id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  user_id INTEGER REFERENCES users (id) ON DELETE SET NULL,
  actor TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL
) STRICT;
CREATE INDEX rma_notes_of ON rma_notes (rma_id, at);
CREATE INDEX rma_notes_user ON rma_notes (user_id) WHERE user_id IS NOT NULL;

-- An old part that is to be sent back is a kind of issue of its own. As in 0011, a channel that told of
-- every kind does not begin to tell of it by itself.
UPDATE alert_channels SET match_except = json_set(match_except, '$.codes', json_insert(coalesce(json_extract(match_except, '$.codes'), '[]'), '$[#]', 'life.rma_return'))
  WHERE codes = '[]' AND code_groups = '[]';
