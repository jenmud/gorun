-- How a kept answer's tasks went when their checks were tried on a server before saving, as JSON
-- (gorun.Trial), or NULL when they weren't tried. MySQL gives TEXT no default.
ALTER TABLE assistant_captures ADD COLUMN trial TEXT NULL;
