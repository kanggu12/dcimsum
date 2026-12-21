-- The schema of sqlite/0009_opendcim.sql for MySQL and MariaDB. What the tables and columns are is
-- said there, and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS opendcims (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  url LONGTEXT NOT NULL,
  auth VARCHAR(32) NOT NULL DEFAULT 'basic' CHECK (auth IN ('key', 'basic')),
  username LONGTEXT NOT NULL,
  ca LONGTEXT NOT NULL DEFAULT (''),
  insecure_tls BIGINT NOT NULL DEFAULT 0 CHECK (insecure_tls IN (0, 1)),
  weights VARCHAR(32) NOT NULL DEFAULT 'lb' CHECK (weights IN ('lb', 'kg')),
  description LONGTEXT NOT NULL DEFAULT (''),
  has_secret BIGINT NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  imported_at BIGINT,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT opendcims__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};
CREATE TABLE IF NOT EXISTS opendcim_secrets (
  opendcim_id BIGINT PRIMARY KEY,
  sealed LONGBLOB NOT NULL,
  FOREIGN KEY (opendcim_id) REFERENCES opendcims (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};
