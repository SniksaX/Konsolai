-- WEB-31b: store the shell exit code with the action and the last turn reason on
-- the session so both survive a restart. Additive and nullable: the frozen
-- v0.5.1 files stay byte-identical and old rows keep NULL.
ALTER TABLE actions ADD COLUMN IF NOT EXISTS exit_code integer NULL;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS last_reason text NULL;
