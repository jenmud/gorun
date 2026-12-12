-- How a kept answer's tasks went when their checks were tried on a server before saving, as JSON
-- (gorun.Trial), or '' when they weren't tried.
ALTER TABLE assistant_captures ADD COLUMN trial TEXT NOT NULL DEFAULT '';
