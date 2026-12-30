-- The schema of sqlite/0023_second_step.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS second_steps (
  user_id BIGINT NOT NULL PRIMARY KEY,
  sealed LONGBLOB NOT NULL,
  on_since BIGINT,
  last_step BIGINT NOT NULL DEFAULT 0,
  created_at BIGINT NOT NULL,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS recovery_codes (
  user_id BIGINT NOT NULL,
  hash VARCHAR(100) NOT NULL,
  used_at BIGINT,
  PRIMARY KEY (user_id, hash),
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};
