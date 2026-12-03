-- WEB-29 T1: record when a tool call started, so the extended trajectory can
-- show real start/duration for tool events. Additive: rows written before this
-- migration keep NULL and the page shows "not recorded".
ALTER TABLE actions ADD COLUMN IF NOT EXISTS started_at timestamptz;
