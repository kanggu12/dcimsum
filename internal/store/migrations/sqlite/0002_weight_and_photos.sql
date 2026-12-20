-- What a device weighs and how much a rack carries.

-- In kilograms, and null while nobody has said: a sum over a rack leaves those devices out and says
-- how many they are.
ALTER TABLE devices ADD COLUMN weight_kg REAL CHECK (weight_kg IS NULL OR weight_kg > 0);
-- What the rack may hold together, as its maker or the floor under it allows.
ALTER TABLE racks ADD COLUMN max_weight_kg REAL CHECK (max_weight_kg IS NULL OR max_weight_kg > 0);
