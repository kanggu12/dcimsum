-- What stands on the labels of devices, racks and cables, kept by a name for everybody. words are its lines as JSON, with
-- the fields in braces; qr and barcode what those codes hold; logo the address of a picture among
-- text_pictures. standard is the one that is used for its things where nobody chose another, one for each at most.
CREATE TABLE label_templates (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  entity     TEXT    NOT NULL CHECK (entity IN ('device', 'rack', 'cable')),
  width_mm   REAL    NOT NULL CHECK (width_mm BETWEEN 10 AND 300),
  height_mm  REAL    NOT NULL CHECK (height_mm BETWEEN 10 AND 300),
  words      TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(words)),
  qr         TEXT    NOT NULL DEFAULT '',
  qr_side    TEXT    NOT NULL DEFAULT 'left' CHECK (qr_side IN ('left', 'right')),
  barcode    TEXT    NOT NULL DEFAULT '',
  logo       TEXT    NOT NULL DEFAULT '',
  logo_side  TEXT    NOT NULL DEFAULT 'right' CHECK (logo_side IN ('left', 'right')),
  align      TEXT    NOT NULL DEFAULT 'left' CHECK (align IN ('left', 'center')),
  font       TEXT    NOT NULL DEFAULT 'sans' CHECK (font IN ('sans', 'mono')),
  border     INTEGER NOT NULL DEFAULT 0 CHECK (border IN (0, 1)),
  repeats    INTEGER NOT NULL DEFAULT 1 CHECK (repeats BETWEEN 1 AND 6),
  standard   INTEGER NOT NULL DEFAULT 0 CHECK (standard IN (0, 1)),
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
) STRICT;

-- The label printers on the network, which take ZPL. address has its port where that is not 9100; dpi is the dots to an
-- inch that it prints; font the name of one that is on the printer, for letters that its own does not have.
CREATE TABLE label_printers (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  address    TEXT    NOT NULL,
  dpi        INTEGER NOT NULL DEFAULT 203 CHECK (dpi IN (203, 300, 600)),
  font       TEXT    NOT NULL DEFAULT '',
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
) STRICT;
