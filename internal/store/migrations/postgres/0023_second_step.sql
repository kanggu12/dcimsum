-- The schema of sqlite/0023_second_step.sql for PostgreSQL. What the tables and columns are is said there.

CREATE TABLE second_steps (
  user_id BIGINT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  sealed BYTEA NOT NULL,
  on_since BIGINT,
  last_step BIGINT NOT NULL DEFAULT 0,
  created_at BIGINT NOT NULL
);

CREATE TABLE recovery_codes (
  user_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  hash TEXT COLLATE "C" NOT NULL,
  used_at BIGINT,
  PRIMARY KEY (user_id, hash)
);
