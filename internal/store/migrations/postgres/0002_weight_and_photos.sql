-- The schema of sqlite/0002_weight_and_photos.sql for PostgreSQL. What the columns are is said there.

ALTER TABLE devices ADD COLUMN weight_kg DOUBLE PRECISION CHECK (weight_kg IS NULL OR weight_kg > 0);

ALTER TABLE racks ADD COLUMN max_weight_kg DOUBLE PRECISION CHECK (max_weight_kg IS NULL OR max_weight_kg > 0);
