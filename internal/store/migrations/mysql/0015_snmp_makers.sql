-- The schema of sqlite/0015_snmp_makers.sql for MySQL and MariaDB. What the tables and columns are is said
-- there, and how these files are written in 0001_init.sql.

-- The check has a name of its own since 0005. Both are one statement, which can run again.
ALTER TABLE devices DROP CONSTRAINT devices__kind, ADD CONSTRAINT devices__kind CHECK (kind IN ('server', 'switch', 'storage', 'pdu', 'patch_panel', 'ups', 'cooling', 'sensor', 'other'));

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE room_objects ADD COLUMN probe VARCHAR(255) NOT NULL DEFAULT ''''',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'room_objects' AND column_name = 'probe');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS snmp_definitions (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  object_id VARCHAR(255) NOT NULL DEFAULT '',
  description LONGTEXT NOT NULL DEFAULT (''),
  entries LONGTEXT NOT NULL DEFAULT ('[]'),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT snmp_definitions__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS snmp_definition_devices (
  device_id BIGINT NOT NULL PRIMARY KEY,
  definition_id BIGINT NOT NULL,
  INDEX snmp_definition_devices_definition (definition_id),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  FOREIGN KEY (definition_id) REFERENCES snmp_definitions (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

UPDATE alert_channels SET codes = JSON_ARRAY_APPEND(codes, '$', 'snmp.bank_over', '$', 'snmp.smoke')
  WHERE codes LIKE '%"sensor"%' AND codes NOT LIKE '%snmp.bank_over%';
UPDATE alert_channels SET match_except = JSON_SET(match_except, '$.codes', JSON_ARRAY_APPEND(JSON_EXTRACT(match_except, '$.codes'), '$', 'snmp.bank_over', '$', 'snmp.smoke'))
  WHERE JSON_EXTRACT(match_except, '$.codes') LIKE '%"sensor"%' AND match_except NOT LIKE '%snmp.bank_over%';
UPDATE alert_channels SET match_except = JSON_SET(match_except, '$.codes', JSON_ARRAY_APPEND(coalesce(JSON_EXTRACT(match_except, '$.codes'), JSON_ARRAY()), '$', 'snmp.battery_replace', '$', 'snmp.self_test'))
  WHERE codes = '[]' AND code_groups = '[]' AND match_except NOT LIKE '%snmp.battery_replace%';
