-- The other files of an imported Gorunfile, such as its scripts and config files, by the stored
-- Gorunfile's name and their path beside it. gorun -serve writes them to a folder its tasks run in.
CREATE TABLE IF NOT EXISTS gorunfile_files (
	name VARCHAR(64) NOT NULL,
	path VARCHAR(512) NOT NULL,
	mode INTEGER NOT NULL,
	content LONGBLOB NOT NULL,
	saved_at VARCHAR(64) NOT NULL,
	PRIMARY KEY (name, path)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
