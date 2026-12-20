-- The schema of sqlite/0004_infiniband_neighbors_views.sql for MySQL and MariaDB. What the columns
-- are is said there.
--
-- A migration that was cut off is run again from its first statement, and MySQL knows no IF NOT
-- EXISTS for a column: each one is added by a statement that is made only where it is missing.

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE observed_neighbors ADD COLUMN medium VARCHAR(32) NOT NULL DEFAULT ''ethernet'' CHECK (medium IN (''ethernet'', ''infiniband''))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'observed_neighbors' AND column_name = 'medium');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE observed_neighbors ADD COLUMN local_alias VARCHAR(255) NOT NULL DEFAULT ''''',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'observed_neighbors' AND column_name = 'local_alias');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS saved_views (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  page VARCHAR(32) NOT NULL CHECK (page IN ('devices', 'racks', 'issues', 'audit')),
  name VARCHAR(255) COLLATE {names} NOT NULL,
  query LONGTEXT NOT NULL,
  shared BIGINT NOT NULL DEFAULT 0 CHECK (shared IN (0, 1)),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  CONSTRAINT saved_views__user_id__page__name UNIQUE (user_id, page, name)
) CHARACTER SET utf8mb4 COLLATE {text};
