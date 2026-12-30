-- Secrets that $NAME in a Gorunfile reads. value is encrypted with the key in a file outside the
-- database; key_id tells which key, so a gorun with another one can say so.
CREATE TABLE IF NOT EXISTS secrets (
	name VARCHAR(64) NOT NULL PRIMARY KEY,
	value TEXT NOT NULL,
	key_id VARCHAR(16) NOT NULL,
	updated_by VARCHAR(255) NOT NULL,
	updated_at VARCHAR(64) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
