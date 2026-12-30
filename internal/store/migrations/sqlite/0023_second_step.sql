-- The second step of a sign-in: beside the password, a code of six digits from an app on the person's phone, that is
-- another one every 30 seconds (RFC 6238). It is for those who type their password here: the users of dcimsum's own and
-- those of a directory.
--   sealed     the secret that the app and dcimsum share, sealed with the secret key.
--   on_since   since when the step is asked for; null while it is being set up, until a first code came out right.
--   last_step  the 30 seconds that the last code taken was of, counted from 1970. One of the same or of earlier ones is
--              not taken again, so that whoever saw a code being typed cannot use it.
CREATE TABLE second_steps (
  user_id    INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  sealed     BLOB    NOT NULL,
  on_since   INTEGER,
  last_step  INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
) STRICT;

-- The codes to sign in with when the phone is gone: each works once, in the place of a code of the app. Only their
-- hashes are kept; used_at is when one was used.
CREATE TABLE recovery_codes (
  user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  hash    TEXT    NOT NULL,
  used_at INTEGER,
  PRIMARY KEY (user_id, hash)
) WITHOUT ROWID, STRICT;
