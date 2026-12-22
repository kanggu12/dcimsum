-- The schema of sqlite/0010_servers.sql for MySQL and MariaDB. What the tables and columns are is
-- said there, and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS servers (
  id VARCHAR(64) NOT NULL PRIMARY KEY,
  name VARCHAR(255) NOT NULL,
  address VARCHAR(500) NOT NULL,
  certificate VARCHAR(200) NOT NULL DEFAULT '',
  version VARCHAR(100) NOT NULL,
  session VARCHAR(200) NOT NULL DEFAULT '',
  alone BIGINT NOT NULL DEFAULT 0 CHECK (alone IN (0, 1)),
  collects BIGINT NOT NULL DEFAULT 1 CHECK (collects IN (0, 1)),
  started_at BIGINT NOT NULL,
  seen_at BIGINT NOT NULL
) CHARACTER SET utf8mb4 COLLATE {text};
CREATE TABLE IF NOT EXISTS leader (
  id BIGINT NOT NULL PRIMARY KEY CHECK (id = 1),
  server VARCHAR(64) NOT NULL,
  term BIGINT NOT NULL,
  ends_at BIGINT NOT NULL
) CHARACTER SET utf8mb4 COLLATE {text};
CREATE TABLE IF NOT EXISTS events (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  server VARCHAR(64) NOT NULL,
  sent_at BIGINT NOT NULL,
  body LONGTEXT NOT NULL,
  INDEX events_sent (sent_at)
) CHARACTER SET utf8mb4 COLLATE {text};
INSERT IGNORE INTO leader (id, server, term, ends_at) VALUES (1, '', 0, 0);

-- Where a server gave the table a key of its own that nobody sees (sql_generate_invisible_primary_key),
-- it takes no other beside that: a new table takes its place, as SQLite's does. Where it did not, a
-- group reads nothing from a table without a key, and the column is added to it.
SET @seen = 1 /*!80030 , SESSION show_gipk_in_create_table_and_information_schema = ON */;
SET @lacks = (SELECT count(*) = 0 FROM information_schema.columns WHERE table_schema = database() AND table_name = 'observed_addresses' AND column_name = 'id');
SET @todo = @lacks AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = database() AND table_name = 'observed_addresses' AND column_name = 'my_row_id');
SET @step = IF(@lacks AND NOT @todo, 'ALTER TABLE observed_addresses ADD COLUMN id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY FIRST', 'DO 0');
PREPARE step FROM @step;
EXECUTE step;
DEALLOCATE PREPARE step;
DROP TABLE IF EXISTS observed_addresses_new;
SET @step = IF(@todo, 'CREATE TABLE observed_addresses_new (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  interface LONGTEXT NOT NULL,
  address VARCHAR(255) NOT NULL DEFAULT '''',
  mac VARCHAR(64) NOT NULL DEFAULT '''',
  source LONGTEXT NOT NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  INDEX observed_addresses_device (device_id),
  INDEX observed_addresses_address (address),
  INDEX observed_addresses_mac (mac)
) CHARACTER SET utf8mb4 COLLATE {text}', 'DO 0');
PREPARE step FROM @step;
EXECUTE step;
DEALLOCATE PREPARE step;
SET @step = IF(@todo, 'INSERT INTO observed_addresses_new (device_id, interface, address, mac, source) SELECT device_id, interface, address, mac, source FROM observed_addresses', 'DO 0');
PREPARE step FROM @step;
EXECUTE step;
DEALLOCATE PREPARE step;
SET @step = IF(@todo, 'RENAME TABLE observed_addresses TO observed_addresses_old, observed_addresses_new TO observed_addresses', 'DO 0');
PREPARE step FROM @step;
EXECUTE step;
DEALLOCATE PREPARE step;
DROP TABLE IF EXISTS observed_addresses_old;
