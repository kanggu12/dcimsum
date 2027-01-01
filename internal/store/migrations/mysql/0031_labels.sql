-- The schema of sqlite/0031_labels.sql for MySQL and MariaDB. What the columns are is said there.
CREATE TABLE IF NOT EXISTS label_templates (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  entity VARCHAR(16) NOT NULL CHECK (entity IN ('device', 'rack', 'cable')),
  width_mm DOUBLE NOT NULL CHECK (width_mm BETWEEN 10 AND 300),
  height_mm DOUBLE NOT NULL CHECK (height_mm BETWEEN 10 AND 300),
  words LONGTEXT NOT NULL,
  qr LONGTEXT NOT NULL,
  qr_side VARCHAR(8) NOT NULL DEFAULT 'left' CHECK (qr_side IN ('left', 'right')),
  barcode LONGTEXT NOT NULL,
  logo VARCHAR(100) NOT NULL DEFAULT '',
  logo_side VARCHAR(8) NOT NULL DEFAULT 'right' CHECK (logo_side IN ('left', 'right')),
  align VARCHAR(8) NOT NULL DEFAULT 'left' CHECK (align IN ('left', 'center')),
  font VARCHAR(8) NOT NULL DEFAULT 'sans' CHECK (font IN ('sans', 'mono')),
  border BIGINT NOT NULL DEFAULT 0 CHECK (border IN (0, 1)),
  repeats BIGINT NOT NULL DEFAULT 1 CHECK (repeats BETWEEN 1 AND 6),
  standard BIGINT NOT NULL DEFAULT 0 CHECK (standard IN (0, 1)),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT label_templates__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS label_printers (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  address VARCHAR(300) NOT NULL,
  dpi BIGINT NOT NULL DEFAULT 203 CHECK (dpi IN (203, 300, 600)),
  font VARCHAR(64) NOT NULL DEFAULT '',
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT label_printers__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};
