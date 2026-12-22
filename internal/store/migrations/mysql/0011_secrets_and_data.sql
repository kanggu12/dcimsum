-- The schema of sqlite/0011_secrets_and_data.sql for MySQL and MariaDB. What the tables and columns are
-- is said there, and how a column is added in 0008_ops.sql.

CREATE TABLE IF NOT EXISTS secret_stores (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  url LONGTEXT NOT NULL,
  ca LONGTEXT NOT NULL DEFAULT (''),
  namespace LONGTEXT NOT NULL DEFAULT (''),
  auth VARCHAR(32) NOT NULL CHECK (auth IN ('token', 'approle')),
  auth_mount LONGTEXT NOT NULL DEFAULT (''),
  role_id LONGTEXT NOT NULL DEFAULT (''),
  description LONGTEXT NOT NULL DEFAULT (''),
  has_secret BIGINT NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  asked_at BIGINT,
  answered_at BIGINT,
  error LONGTEXT NOT NULL DEFAULT (''),
  detail LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT secret_stores__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};
CREATE TABLE IF NOT EXISTS store_secrets (
  store_id BIGINT NOT NULL PRIMARY KEY,
  sealed LONGBLOB NOT NULL,
  FOREIGN KEY (store_id) REFERENCES secret_stores (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN store_id BIGINT, ADD CONSTRAINT credentials__store_id FOREIGN KEY (store_id) REFERENCES secret_stores (id) ON DELETE RESTRICT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'store_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN store_path LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'store_path');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN store_field LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'store_field');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN store_passphrase_field LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'store_passphrase_field');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN secret_at BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'secret_at');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS storage_days (
  day VARCHAR(10) NOT NULL,
  kind VARCHAR(32) NOT NULL,
  bytes BIGINT NOT NULL,
  row_count BIGINT NOT NULL,
  PRIMARY KEY (day, kind)
) CHARACTER SET utf8mb4 COLLATE {text};
CREATE TABLE IF NOT EXISTS place_hours (
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('all', 'room', 'rack')),
  place_id BIGINT NOT NULL,
  hour BIGINT NOT NULL,
  watts DOUBLE,
  peak DOUBLE,
  devices BIGINT NOT NULL DEFAULT 0,
  metered BIGINT NOT NULL DEFAULT 0,
  inlet DOUBLE,
  PRIMARY KEY (kind, place_id, hour)
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_index = (SELECT if(count(*) = 0,
  'CREATE INDEX issues_opened ON issues (opened_at)',
  'DO 0') FROM information_schema.statistics WHERE table_schema = database() AND table_name = 'issues' AND index_name = 'issues_opened');
PREPARE add_index FROM @add_index;
EXECUTE add_index;
DEALLOCATE PREPARE add_index;
