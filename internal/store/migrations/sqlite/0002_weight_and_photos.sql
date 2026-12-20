-- What a device weighs and how much a rack carries, and photos of both.

-- In kilograms, and null while nobody has said: a sum over a rack leaves those devices out and says
-- how many they are.
ALTER TABLE devices ADD COLUMN weight_kg REAL CHECK (weight_kg IS NULL OR weight_kg > 0);
-- What the rack may hold together, as its maker or the floor under it allows.
ALTER TABLE racks ADD COLUMN max_weight_kg REAL CHECK (max_weight_kg IS NULL OR max_weight_kg > 0);

-- Photos of racks and devices, taken in the server room for those who are not there: the files
-- themselves, so that a backup has them.
CREATE TABLE photos (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  -- What it is of: one of the two. It goes with it.
  rack_id    INTEGER REFERENCES racks (id) ON DELETE CASCADE,
  device_id  INTEGER REFERENCES devices (id) ON DELETE CASCADE,
  caption    TEXT    NOT NULL DEFAULT '',
  type       TEXT    NOT NULL CHECK (type IN ('image/png', 'image/jpeg', 'image/webp')),
  -- As it is seen, after the turn that is noted in the file.
  w_px       INTEGER NOT NULL CHECK (w_px > 0),
  h_px       INTEGER NOT NULL CHECK (h_px > 0),
  -- How large the file is, which the list says without reading it.
  bytes      INTEGER NOT NULL CHECK (bytes > 0),
  -- What the file is known by: a page keeps a photo it has seen, as its file never changes.
  hash       TEXT    NOT NULL,
  -- Who added it, by the name the audit log has.
  created_by TEXT    NOT NULL DEFAULT '',
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  -- Both last, so that the rest of a row is read without them. The small one is for lists; it is
  -- empty for a file the server could not make one of, and lists have the file itself then.
  thumb      BLOB    NOT NULL,
  data       BLOB    NOT NULL,
  CHECK ((rack_id IS NULL) <> (device_id IS NULL))
) STRICT;
CREATE INDEX photos_rack ON photos (rack_id) WHERE rack_id IS NOT NULL;
CREATE INDEX photos_device ON photos (device_id) WHERE device_id IS NOT NULL;
