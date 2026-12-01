ALTER TABLE sessions ADD COLUMN owner_host text NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN owner_pid integer NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN owner_start text NOT NULL DEFAULT '';

CREATE INDEX sessions_owner_activity ON sessions (status, last_activity_at);
