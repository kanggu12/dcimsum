-- The schema of sqlite/0002_weight_and_photos.sql for MySQL and MariaDB. What the columns are is said
-- there.
--
-- MySQL has no IF NOT EXISTS for a column, as it has for a table: a column that is there already is
-- passed over by migrateOne.

ALTER TABLE devices ADD COLUMN weight_kg DOUBLE CHECK (weight_kg IS NULL OR weight_kg > 0);

ALTER TABLE racks ADD COLUMN max_weight_kg DOUBLE CHECK (max_weight_kg IS NULL OR max_weight_kg > 0);
