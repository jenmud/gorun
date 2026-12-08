-- When someone marked a run stopped by hand, and who, for a run that stopped reporting without
-- finishing, so the history and the assistant can tell it from one that finished.
ALTER TABLE runs ADD COLUMN marked_stopped_at VARCHAR(64);
ALTER TABLE runs ADD COLUMN marked_stopped_by VARCHAR(255);
