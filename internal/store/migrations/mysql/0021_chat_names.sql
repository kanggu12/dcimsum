-- The schema of sqlite/0021_chat_names.sql for MySQL and MariaDB. What the columns are is said there,
-- and how these files are written in 0001_init.sql.

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN target_name LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'target_name');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;
