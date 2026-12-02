ALTER TABLE sessions ADD COLUMN IF NOT EXISTS approval_mode text NOT NULL DEFAULT 'ask';
ALTER TABLE sessions DROP CONSTRAINT IF EXISTS sessions_approval_mode_check;
ALTER TABLE sessions ADD CONSTRAINT sessions_approval_mode_check
  CHECK (approval_mode IN ('ask', 'all_safe'));
