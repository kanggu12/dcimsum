-- Who sees and changes what: places that people are given, and teams that have racks and devices of their own.

-- A team is some people with racks and devices of their own, as a department or a customer in a room that several
-- share. mark is a few letters that stand for it where its name has no room, as in a rack on the plan.
CREATE TABLE teams (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  mark        TEXT    NOT NULL DEFAULT '',
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

CREATE TABLE team_members (
  team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  PRIMARY KEY (team_id, user_id)
) WITHOUT ROWID, STRICT;
CREATE INDEX team_members_user ON team_members (user_id);

-- The groups of identity providers whose people are of a team, by the name an admin wrote down (sso.Role).
CREATE TABLE team_groups (
  team_id     INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
  provider_id INTEGER NOT NULL REFERENCES identity_providers (id) ON DELETE CASCADE,
  name        TEXT    NOT NULL,
  PRIMARY KEY (team_id, provider_id, name)
) WITHOUT ROWID, STRICT;
CREATE INDEX team_groups_provider ON team_groups (provider_id);

-- The groups of an identity provider that are given some places and not everything. role is what their people may do
-- with what is of a team of theirs.
CREATE TABLE place_groups (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  provider_id INTEGER NOT NULL REFERENCES identity_providers (id) ON DELETE CASCADE,
  name        TEXT    NOT NULL,
  role        TEXT    NOT NULL CHECK (role IN ('viewer', 'operator')),
  UNIQUE (provider_id, name)
) STRICT;

-- A site or a room that is given to a user, a team or a group, and what they may do there. A site is all of its
-- rooms, those that are made later among them.
CREATE TABLE place_grants (
  id       INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id  INTEGER REFERENCES users (id) ON DELETE CASCADE,
  team_id  INTEGER REFERENCES teams (id) ON DELETE CASCADE,
  group_id INTEGER REFERENCES place_groups (id) ON DELETE CASCADE,
  site_id  INTEGER REFERENCES sites (id) ON DELETE CASCADE,
  room_id  INTEGER REFERENCES rooms (id) ON DELETE CASCADE,
  role     TEXT    NOT NULL CHECK (role IN ('viewer', 'operator')),
  CHECK ((user_id IS NOT NULL) + (team_id IS NOT NULL) + (group_id IS NOT NULL) = 1),
  CHECK ((site_id IS NULL) <> (room_id IS NULL))
) STRICT;
CREATE INDEX place_grants_user ON place_grants (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX place_grants_team ON place_grants (team_id) WHERE team_id IS NOT NULL;
CREATE INDEX place_grants_group ON place_grants (group_id) WHERE group_id IS NOT NULL;
CREATE INDEX place_grants_site ON place_grants (site_id) WHERE site_id IS NOT NULL;
CREATE INDEX place_grants_room ON place_grants (room_id) WHERE room_id IS NOT NULL;

-- With everywhere the role of a user holds in all places; without it only for what is of their teams, and the places
-- they are given say what they may do there. sso_groups are the groups that their provider named when they signed in
-- last.
ALTER TABLE users ADD COLUMN everywhere INTEGER NOT NULL DEFAULT 1 CHECK (everywhere IN (0, 1));
ALTER TABLE users ADD COLUMN sso_groups TEXT NOT NULL DEFAULT '[]';

-- Whose a rack or a device is. A device without a team of its own is of the one that its rack is of.
ALTER TABLE racks ADD COLUMN team_id INTEGER REFERENCES teams (id) ON DELETE SET NULL;
ALTER TABLE devices ADD COLUMN team_id INTEGER REFERENCES teams (id) ON DELETE SET NULL;
CREATE INDEX racks_team ON racks (team_id) WHERE team_id IS NOT NULL;
CREATE INDEX devices_team ON devices (team_id) WHERE team_id IS NOT NULL;

-- Who made a work order: one that has no step yet is of no place, and is theirs to see.
ALTER TABLE work_orders ADD COLUMN user_id INTEGER REFERENCES users (id) ON DELETE SET NULL;
CREATE INDEX work_orders_user ON work_orders (user_id) WHERE user_id IS NOT NULL;
UPDATE work_orders SET user_id = (SELECT u.id FROM users u WHERE u.username = work_orders.created_by);

-- The devices and the racks that a step names, in its columns or in what it keeps as JSON, by which it is told who sees
-- its work order. thing_id is the id of one that can be gone by now, and room_id and team_id are then where it stood and
-- whose it was: the steps of its last days are still those of that room. They are null while it is there, and where nobody
-- knows. things_known is 0 for a step that nobody has gone through yet, as those that were there before.
CREATE TABLE work_step_things (
  step_id  INTEGER NOT NULL REFERENCES work_steps (id) ON DELETE CASCADE,
  kind     TEXT    NOT NULL CHECK (kind IN ('device', 'rack')),
  thing_id INTEGER NOT NULL,
  room_id  INTEGER,
  team_id  INTEGER,
  PRIMARY KEY (step_id, kind, thing_id)
) WITHOUT ROWID, STRICT;
CREATE INDEX work_step_things_thing ON work_step_things (kind, thing_id);
ALTER TABLE work_steps ADD COLUMN things_known INTEGER NOT NULL DEFAULT 0 CHECK (things_known IN (0, 1));

-- What the devices of a team draw in each hour is added up like that of a room, and what those of them draw that stand in
-- a room, as a part of both: place_id has the team in its upper half then, and the room in the lower one. present is how many devices it had
-- when it was, and units the rack units they took: null for the hours that were over before anybody counted them. The
-- text of the table is changed in place, as in 0015.
PRAGMA writable_schema = ON;
UPDATE sqlite_schema SET sql = replace(sql, '''all'', ''room'', ''rack''', '''all'', ''room'', ''rack'', ''team'', ''part''') WHERE type = 'table' AND name = 'place_hours';
PRAGMA writable_schema = RESET;
ALTER TABLE place_hours ADD COLUMN units INTEGER;
ALTER TABLE place_hours ADD COLUMN present INTEGER;

-- The part of the chain of power that a fault names, and the one whose failure it speaks of, by their levels (source,
-- panel, circuit, pdu) and ids: whoever does not see a part is not told its name. Empty for every other fault, and for
-- those that were found before.
ALTER TABLE issues ADD COLUMN part_level TEXT NOT NULL DEFAULT '';
ALTER TABLE issues ADD COLUMN part_id INTEGER;
ALTER TABLE issues ADD COLUMN other_level TEXT NOT NULL DEFAULT '';
ALTER TABLE issues ADD COLUMN other_id INTEGER;

-- The device that a port is on record to lead to, beyond the patch panels on the way: what does not match names it.
ALTER TABLE drift_items ADD COLUMN peer_id INTEGER;

-- Whether the range of a network was given by somebody who does not see everything. Such a network says of the addresses in
-- it that others have nothing to its people: it can be written down over any that there are.
ALTER TABLE prefixes ADD COLUMN by_some INTEGER NOT NULL DEFAULT 0 CHECK (by_some IN (0, 1));
