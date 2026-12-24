-- The schema of sqlite/0021_chat_names.sql for PostgreSQL. What the columns are is said there.

ALTER TABLE alert_channels ADD COLUMN target_name TEXT COLLATE "C" NOT NULL DEFAULT '';
