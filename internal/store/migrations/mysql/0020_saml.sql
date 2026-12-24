-- The schema of sqlite/0020_saml.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how these files are written in 0001_init.sql.

-- The check of the column kind has a name that the database chose. How it is found and dropped is in 0008_ops.sql.
ALTER TABLE identity_providers MODIFY kind VARCHAR(32) NOT NULL;

SET @drop_check = (SELECT coalesce(min(concat('ALTER TABLE identity_providers DROP CONSTRAINT `', t.constraint_name, '`')), 'DO 0')
  FROM information_schema.table_constraints t JOIN information_schema.check_constraints c
  ON c.constraint_schema = t.constraint_schema AND c.constraint_name = t.constraint_name
  WHERE t.table_schema = database() AND t.table_name = 'identity_providers' AND t.constraint_type = 'CHECK'
  AND c.check_clause LIKE '%ldap%' AND c.check_clause NOT LIKE '%saml%');
PREPARE drop_check FROM @drop_check;
EXECUTE drop_check;
DEALLOCATE PREPARE drop_check;

SET @add_check = (SELECT if(count(*) = 0,
  'ALTER TABLE identity_providers ADD CONSTRAINT identity_providers__kind CHECK (kind IN (''oidc'', ''saml'', ''ldap''))',
  'DO 0') FROM information_schema.check_constraints WHERE constraint_schema = database() AND constraint_name = 'identity_providers__kind');
PREPARE add_check FROM @add_check;
EXECUTE add_check;
DEALLOCATE PREPARE add_check;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE identity_providers ADD COLUMN metadata_url LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'identity_providers' AND column_name = 'metadata_url');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE identity_providers ADD COLUMN sign_in_url LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'identity_providers' AND column_name = 'sign_in_url');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE identity_providers ADD COLUMN certificates LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'identity_providers' AND column_name = 'certificates');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE identity_providers ADD COLUMN name_claim LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'identity_providers' AND column_name = 'name_claim');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE identity_providers ADD COLUMN email_claim LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'identity_providers' AND column_name = 'email_claim');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE identity_providers ADD COLUMN allow_unsolicited BIGINT NOT NULL DEFAULT 0 CHECK (allow_unsolicited IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'identity_providers' AND column_name = 'allow_unsolicited');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE identity_providers ADD COLUMN metadata_at BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'identity_providers' AND column_name = 'metadata_at');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE identity_providers ADD COLUMN metadata_error LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'identity_providers' AND column_name = 'metadata_error');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS saml_keys (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  certificate LONGTEXT NOT NULL,
  sealed LONGBLOB NOT NULL,
  created_at BIGINT NOT NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS saml_answers (
  token_hash VARCHAR(100) NOT NULL PRIMARY KEY,
  provider_id BIGINT NOT NULL,
  user_id BIGINT,
  request VARCHAR(255) NOT NULL DEFAULT '',
  answer LONGTEXT NOT NULL DEFAULT (''),
  expires_at BIGINT NOT NULL,
  FOREIGN KEY (provider_id) REFERENCES identity_providers (id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS saml_used (
  provider_id BIGINT NOT NULL,
  assertion VARCHAR(100) NOT NULL,
  expires_at BIGINT NOT NULL,
  PRIMARY KEY (provider_id, assertion),
  FOREIGN KEY (provider_id) REFERENCES identity_providers (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};
