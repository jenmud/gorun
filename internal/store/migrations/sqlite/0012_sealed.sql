-- A webhook's signing secret is kept encrypted, which is longer than what was typed. TEXT already
-- holds it here, so this changes nothing.
UPDATE webhooks SET secret = secret WHERE id = '';
