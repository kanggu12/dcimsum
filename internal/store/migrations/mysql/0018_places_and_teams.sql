-- The schema of sqlite/0018_places_and_teams.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS teams (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  mark VARCHAR(32) NOT NULL DEFAULT '',
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT teams__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS team_members (
  team_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  FOREIGN KEY (team_id) REFERENCES teams (id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  PRIMARY KEY (team_id, user_id),
  INDEX team_members_user (user_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS team_groups (
  team_id BIGINT NOT NULL,
  provider_id BIGINT NOT NULL,
  name VARCHAR(500) NOT NULL,
  FOREIGN KEY (team_id) REFERENCES teams (id) ON DELETE CASCADE,
  FOREIGN KEY (provider_id) REFERENCES identity_providers (id) ON DELETE CASCADE,
  PRIMARY KEY (team_id, provider_id, name),
  INDEX team_groups_provider (provider_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS place_groups (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  provider_id BIGINT NOT NULL,
  name VARCHAR(500) NOT NULL,
  role VARCHAR(32) NOT NULL CHECK (role IN ('viewer', 'operator')),
  CONSTRAINT place_groups__provider_id__name UNIQUE (provider_id, name),
  FOREIGN KEY (provider_id) REFERENCES identity_providers (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS place_grants (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id BIGINT,
  team_id BIGINT,
  group_id BIGINT,
  site_id BIGINT,
  room_id BIGINT,
  role VARCHAR(32) NOT NULL CHECK (role IN ('viewer', 'operator')),
  CHECK ((user_id IS NOT NULL) + (team_id IS NOT NULL) + (group_id IS NOT NULL) = 1),
  CHECK ((site_id IS NULL) <> (room_id IS NULL)),
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  FOREIGN KEY (team_id) REFERENCES teams (id) ON DELETE CASCADE,
  FOREIGN KEY (group_id) REFERENCES place_groups (id) ON DELETE CASCADE,
  FOREIGN KEY (site_id) REFERENCES sites (id) ON DELETE CASCADE,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE CASCADE,
  INDEX place_grants_user (user_id),
  INDEX place_grants_team (team_id),
  INDEX place_grants_group (group_id),
  INDEX place_grants_site (site_id),
  INDEX place_grants_room (room_id)
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE users ADD COLUMN everywhere BIGINT NOT NULL DEFAULT 1 CHECK (everywhere IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'users' AND column_name = 'everywhere');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE users ADD COLUMN sso_groups LONGTEXT NOT NULL DEFAULT (''[]'')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'users' AND column_name = 'sso_groups');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE racks ADD COLUMN team_id BIGINT, ADD CONSTRAINT racks__team_id FOREIGN KEY (team_id) REFERENCES teams (id) ON DELETE SET NULL, ADD INDEX racks_team (team_id)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'racks' AND column_name = 'team_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE devices ADD COLUMN team_id BIGINT, ADD CONSTRAINT devices__team_id FOREIGN KEY (team_id) REFERENCES teams (id) ON DELETE SET NULL, ADD INDEX devices_team (team_id)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'devices' AND column_name = 'team_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE work_orders ADD COLUMN user_id BIGINT, ADD CONSTRAINT work_orders__user_id FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE SET NULL, ADD INDEX work_orders_user (user_id)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'work_orders' AND column_name = 'user_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

UPDATE work_orders w JOIN users u ON u.username = w.created_by COLLATE {names} SET w.user_id = u.id WHERE w.user_id IS NULL;

CREATE TABLE IF NOT EXISTS work_step_things (
  step_id BIGINT NOT NULL,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('device', 'rack')),
  thing_id BIGINT NOT NULL,
  room_id BIGINT,
  team_id BIGINT,
  FOREIGN KEY (step_id) REFERENCES work_steps (id) ON DELETE CASCADE,
  PRIMARY KEY (step_id, kind, thing_id),
  INDEX work_step_things_thing (kind, thing_id)
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE work_steps ADD COLUMN things_known BIGINT NOT NULL DEFAULT 0 CHECK (things_known IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'work_steps' AND column_name = 'things_known');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

ALTER TABLE place_hours MODIFY kind VARCHAR(32) NOT NULL;

SET @drop_check = (SELECT coalesce(min(concat('ALTER TABLE place_hours DROP CONSTRAINT `', t.constraint_name, '`')), 'DO 0')
  FROM information_schema.table_constraints t JOIN information_schema.check_constraints c
  ON c.constraint_schema = t.constraint_schema AND c.constraint_name = t.constraint_name
  WHERE t.table_schema = database() AND t.table_name = 'place_hours' AND t.constraint_type = 'CHECK'
  AND c.check_clause LIKE '%rack%' AND c.check_clause NOT LIKE '%team%');
PREPARE drop_check FROM @drop_check;
EXECUTE drop_check;
DEALLOCATE PREPARE drop_check;

SET @add_check = (SELECT if(count(*) = 0,
  'ALTER TABLE place_hours ADD CONSTRAINT place_hours__kind CHECK (kind IN (''all'', ''room'', ''rack'', ''team'', ''part''))',
  'DO 0') FROM information_schema.check_constraints WHERE constraint_schema = database() AND constraint_name = 'place_hours__kind');
PREPARE add_check FROM @add_check;
EXECUTE add_check;
DEALLOCATE PREPARE add_check;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE place_hours ADD COLUMN units BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'place_hours' AND column_name = 'units');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE place_hours ADD COLUMN present BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'place_hours' AND column_name = 'present');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE issues ADD COLUMN part_level VARCHAR(32) NOT NULL DEFAULT ''''',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'issues' AND column_name = 'part_level');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE issues ADD COLUMN part_id BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'issues' AND column_name = 'part_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE issues ADD COLUMN other_level VARCHAR(32) NOT NULL DEFAULT ''''',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'issues' AND column_name = 'other_level');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE issues ADD COLUMN other_id BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'issues' AND column_name = 'other_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE drift_items ADD COLUMN peer_id BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'drift_items' AND column_name = 'peer_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE prefixes ADD COLUMN by_some BIGINT NOT NULL DEFAULT 0 CHECK (by_some IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'prefixes' AND column_name = 'by_some');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;
