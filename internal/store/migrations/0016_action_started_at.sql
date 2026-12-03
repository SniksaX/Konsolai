-- WEB-29b: record when a tool call started and which tool call it executes.
-- Additive and nullable so the frozen v0.5.1 schema rules keep their bytes and
-- old rows stay valid, and the trajectory adapter reads both columns and falls back
-- to the WEB-29 legacy meta marker for rows written before this migration.
ALTER TABLE actions ADD COLUMN IF NOT EXISTS started_at timestamptz NULL;
ALTER TABLE actions ADD COLUMN IF NOT EXISTS tool_call_id text NULL;
