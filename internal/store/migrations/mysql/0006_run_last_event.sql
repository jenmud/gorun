-- When a run last sent an event, so one whose program stopped without finishing it, such as a
-- container that restarted itself, can be told from one still going.
ALTER TABLE runs ADD COLUMN last_event_at VARCHAR(64);
