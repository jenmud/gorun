-- A webhook's signing secret is kept encrypted, which is longer than what was typed.
ALTER TABLE webhooks MODIFY secret TEXT NOT NULL;
