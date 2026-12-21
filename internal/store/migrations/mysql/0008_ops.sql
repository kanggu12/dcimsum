-- The schema of sqlite/0008_ops.sql for MySQL and MariaDB. What the columns are is said there.
--
-- A migration that was cut off is run again from its first statement, and MySQL knows no IF NOT
-- EXISTS for a column: each one is added by a statement that is made only where it is missing.

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE clusters ADD COLUMN drain BIGINT NOT NULL DEFAULT 0 CHECK (drain IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'clusters' AND column_name = 'drain');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE power_actions ADD COLUMN via VARCHAR(32) NOT NULL DEFAULT ''bmc'' CHECK (via IN (''bmc'', ''outlets'', ''outlet''))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'power_actions' AND column_name = 'via');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE power_actions ADD COLUMN outlet LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'power_actions' AND column_name = 'outlet');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE power_actions ADD COLUMN drain BIGINT NOT NULL DEFAULT 0 CHECK (drain IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'power_actions' AND column_name = 'drain');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE power_actions ADD COLUMN drain_wait BIGINT NOT NULL DEFAULT 0 CHECK (drain_wait >= 0)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'power_actions' AND column_name = 'drain_wait');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE power_actions ADD COLUMN put_back BIGINT NOT NULL DEFAULT 0 CHECK (put_back IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'power_actions' AND column_name = 'put_back');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS power_steps (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  job_id BIGINT,
  device_id BIGINT NOT NULL,
  power_action_id BIGINT,
  at BIGINT NOT NULL,
  step VARCHAR(32) NOT NULL CHECK (step IN ('drain', 'wait', 'put_back', 'outlet_on', 'outlet_off', 'outlet_cycle', 'read_back')),
  target LONGTEXT NOT NULL DEFAULT (''),
  state VARCHAR(32) NOT NULL CHECK (state IN ('done', 'already', 'skipped', 'refused', 'timeout', 'failed')),
  detail LONGTEXT NOT NULL DEFAULT (''),
  FOREIGN KEY (job_id) REFERENCES jobs (id) ON DELETE SET NULL,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  FOREIGN KEY (power_action_id) REFERENCES power_actions (id) ON DELETE CASCADE,
  INDEX power_steps_job (job_id, id),
  INDEX power_steps_device (device_id, id),
  INDEX power_steps_action (power_action_id)
) CHARACTER SET utf8mb4 COLLATE {text};

-- The credential for switching a PDU's outlets, snmp_write. The check of 0001 on what a credential is
-- for has a name the database chose: MariaDB keeps it with the column, and a column given again
-- without it loses it; MySQL keeps it with the table as <table>_chk_<n>, found by what it checks.
-- The new check has a name of its own, and each step passes over what was done before a cut.
ALTER TABLE device_credentials MODIFY purpose VARCHAR(32) NOT NULL;

SET @drop_check = (SELECT coalesce(min(concat('ALTER TABLE device_credentials DROP CONSTRAINT `', t.constraint_name, '`')), 'DO 0')
  FROM information_schema.table_constraints t JOIN information_schema.check_constraints c
  ON c.constraint_schema = t.constraint_schema AND c.constraint_name = t.constraint_name
  WHERE t.table_schema = database() AND t.table_name = 'device_credentials' AND t.constraint_type = 'CHECK'
  AND c.check_clause LIKE '%snmp%' AND c.check_clause NOT LIKE '%snmp_write%');
PREPARE drop_check FROM @drop_check;
EXECUTE drop_check;
DEALLOCATE PREPARE drop_check;

SET @add_check = (SELECT if(count(*) = 0,
  'ALTER TABLE device_credentials ADD CONSTRAINT device_credentials__purpose CHECK (purpose IN (''ssh'', ''bmc'', ''snmp'', ''snmp_write''))',
  'DO 0') FROM information_schema.check_constraints WHERE constraint_schema = database() AND constraint_name = 'device_credentials__purpose');
PREPARE add_check FROM @add_check;
EXECUTE add_check;
DEALLOCATE PREPARE add_check;

ALTER TABLE credential_rules MODIFY purpose VARCHAR(32) NOT NULL;

SET @drop_check = (SELECT coalesce(min(concat('ALTER TABLE credential_rules DROP CONSTRAINT `', t.constraint_name, '`')), 'DO 0')
  FROM information_schema.table_constraints t JOIN information_schema.check_constraints c
  ON c.constraint_schema = t.constraint_schema AND c.constraint_name = t.constraint_name
  WHERE t.table_schema = database() AND t.table_name = 'credential_rules' AND t.constraint_type = 'CHECK'
  AND c.check_clause LIKE '%snmp%' AND c.check_clause NOT LIKE '%snmp_write%');
PREPARE drop_check FROM @drop_check;
EXECUTE drop_check;
DEALLOCATE PREPARE drop_check;

SET @add_check = (SELECT if(count(*) = 0,
  'ALTER TABLE credential_rules ADD CONSTRAINT credential_rules__purpose CHECK (purpose IN (''ssh'', ''bmc'', ''snmp'', ''snmp_write''))',
  'DO 0') FROM information_schema.check_constraints WHERE constraint_schema = database() AND constraint_name = 'credential_rules__purpose');
PREPARE add_check FROM @add_check;
EXECUTE add_check;
DEALLOCATE PREPARE add_check;
