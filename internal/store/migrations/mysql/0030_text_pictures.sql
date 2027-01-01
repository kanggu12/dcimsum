-- The schema of sqlite/0030_text_pictures.sql for MySQL and MariaDB. What the columns are is said there.
CREATE TABLE IF NOT EXISTS text_pictures (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(64) NOT NULL UNIQUE,
  type VARCHAR(32) NOT NULL CHECK (type IN ('image/png', 'image/jpeg', 'image/webp')),
  w_px BIGINT NOT NULL CHECK (w_px > 0),
  h_px BIGINT NOT NULL CHECK (h_px > 0),
  bytes BIGINT NOT NULL CHECK (bytes > 0),
  created_by LONGTEXT NOT NULL DEFAULT (''),
  created_at BIGINT NOT NULL,
  unused_since BIGINT,
  thumb LONGBLOB NOT NULL,
  data LONGBLOB NOT NULL
) CHARACTER SET utf8mb4 COLLATE {text};
