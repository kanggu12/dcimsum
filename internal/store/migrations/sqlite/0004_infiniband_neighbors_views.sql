-- What InfiniBand ports are plugged into, beside what LLDP says of Ethernet ones.
--
-- A host's InfiniBand port has two names, the adapter's (mlx5_0/1) and that of the interface the
-- system has on it (ib0). local_port is the second where there is one, as that is what the port is
-- called elsewhere, and local_alias is then the first: a cable may be on record at either.
ALTER TABLE observed_neighbors ADD COLUMN medium TEXT NOT NULL DEFAULT 'ethernet' CHECK (medium IN ('ethernet', 'infiniband'));
ALTER TABLE observed_neighbors ADD COLUMN local_alias TEXT NOT NULL DEFAULT '';

-- The filters, the search and the order of a list under a name: query is what stands after the ? in
-- the address of the page, its keys in the order of their names, so that two of them compare as
-- text. A shared one is in everybody's list. A view goes with the account of who saved it.
CREATE TABLE saved_views (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  page       TEXT    NOT NULL CHECK (page IN ('devices', 'racks', 'issues', 'audit')),
  name       TEXT    NOT NULL COLLATE NOCASE,
  query      TEXT    NOT NULL,
  shared     INTEGER NOT NULL DEFAULT 0 CHECK (shared IN (0, 1)),
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE (user_id, page, name)
) STRICT;
