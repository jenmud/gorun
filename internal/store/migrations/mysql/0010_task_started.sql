-- When a task started, so a run can show what ran when and where its time went.
ALTER TABLE tasks ADD COLUMN started_at VARCHAR(64);
