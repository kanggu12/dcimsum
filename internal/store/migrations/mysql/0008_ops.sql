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
