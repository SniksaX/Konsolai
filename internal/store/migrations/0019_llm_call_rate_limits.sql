-- v0.8.1: the 429 waits of a model call, shown in the Trajectory as spans
-- inside the call step. Additive and nullable with no default: old rows keep
-- NULL and display as before. No other column or table changes.
ALTER TABLE llm_calls ADD COLUMN IF NOT EXISTS rate_limits jsonb NULL;
