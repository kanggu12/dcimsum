-- Pictures that stand in the texts people write: a note, a report. The files themselves, so that a backup has them.
CREATE TABLE text_pictures (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  -- What a text names it by, /pictures/1280x720-k3v9q2m7x4t8n6b5c1d0: its size, so that a page leaves the room for it, and
  -- what nobody guesses, as whoever may read a text may see what is in it.
  name       TEXT    NOT NULL UNIQUE,
  type       TEXT    NOT NULL CHECK (type IN ('image/png', 'image/jpeg', 'image/webp')),
  w_px       INTEGER NOT NULL CHECK (w_px > 0),
  h_px       INTEGER NOT NULL CHECK (h_px > 0),
  bytes      INTEGER NOT NULL CHECK (bytes > 0),
  created_by TEXT    NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  -- Since when no text names it, or NULL while one does: it is deleted once that is 30 days.
  unused_since INTEGER,
  -- Both last, as of photos.
  thumb      BLOB    NOT NULL,
  data       BLOB    NOT NULL
) STRICT;
