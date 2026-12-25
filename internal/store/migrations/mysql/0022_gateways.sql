-- The schema of sqlite/0022_gateways.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS gateways (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  description LONGTEXT NOT NULL DEFAULT (''),
  keep_reading BIGINT NOT NULL DEFAULT 0 CHECK (keep_reading IN (0, 1)),
  token_prefix VARCHAR(32),
  token_hash VARCHAR(100) NOT NULL DEFAULT '',
  token_at BIGINT,
  linked_at BIGINT,
  seen_at BIGINT,
  lost_at BIGINT,
  lost_why VARCHAR(32) NOT NULL DEFAULT '' CHECK (lost_why IN ('', 'closed', 'silent', 'broken', 'server', 'token')),
  address LONGTEXT NOT NULL DEFAULT (''),
  host LONGTEXT NOT NULL DEFAULT (''),
  program LONGTEXT NOT NULL DEFAULT (''),
  networks LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(networks) = 'ARRAY'),
  programs LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(programs) = 'ARRAY'),
  addresses LONGTEXT NOT NULL DEFAULT ('[]') CHECK (json_type(addresses) = 'ARRAY'),
  new_from_at BIGINT,
  links BIGINT NOT NULL DEFAULT 0,
  connections BIGINT NOT NULL DEFAULT 0,
  reads_not VARCHAR(32) NOT NULL DEFAULT '',
  waiting BIGINT NOT NULL DEFAULT 0,
  waiting_from BIGINT,
  handed_over BIGINT NOT NULL DEFAULT 0,
  handed_at BIGINT,
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT gateways__name UNIQUE (name),
  CONSTRAINT gateways__token_prefix UNIQUE (token_prefix)
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE access_paths ADD COLUMN gateway_id BIGINT, ADD CONSTRAINT access_paths__gateway_id FOREIGN KEY (gateway_id) REFERENCES gateways (id) ON DELETE RESTRICT, ADD INDEX access_paths_gateway (gateway_id)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'access_paths' AND column_name = 'gateway_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS gateway_taken (
  stream VARCHAR(64) NOT NULL,
  device_id BIGINT NOT NULL,
  source VARCHAR(32) NOT NULL CHECK (source IN ('ssh', 'bmc', 'snmp')),
  upto BIGINT NOT NULL,
  at BIGINT NOT NULL,
  PRIMARY KEY (stream, device_id, source),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  INDEX gateway_taken_device (device_id)
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE runs ADD COLUMN late BIGINT NOT NULL DEFAULT 0 CHECK (late IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'runs' AND column_name = 'late');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;
