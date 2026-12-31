-- Whether a user must choose a new password before doing anything else, as the first admin must.
ALTER TABLE users ADD COLUMN new_password INTEGER NOT NULL DEFAULT 0;
