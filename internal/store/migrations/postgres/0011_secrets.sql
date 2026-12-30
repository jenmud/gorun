-- Secrets that $NAME in a Gorunfile reads. value is encrypted with the key in a file outside the
-- database; key_id tells which key, so a gorun with another one can say so.
CREATE TABLE IF NOT EXISTS secrets (
	name TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	key_id TEXT NOT NULL,
	updated_by TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
