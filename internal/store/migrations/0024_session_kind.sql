-- A chat is a session without a folder: its cwd is '' and it has no project.
ALTER TABLE sessions ADD COLUMN kind text NOT NULL DEFAULT 'code' CHECK (kind IN ('code', 'chat'));
