-- The other files of an imported Gorunfile, such as its scripts and config files, by the stored
-- Gorunfile's name and their path beside it. gorun -serve writes them to a folder its tasks run in.
CREATE TABLE IF NOT EXISTS gorunfile_files (
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	mode INTEGER NOT NULL,
	content BYTEA NOT NULL,
	saved_at TEXT NOT NULL,
	PRIMARY KEY (name, path)
);
