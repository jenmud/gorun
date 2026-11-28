-- Which conversation a kept answer is a turn of, so the export can give each conversation whole.
ALTER TABLE assistant_captures ADD COLUMN conversation VARCHAR(64) NOT NULL DEFAULT '';
