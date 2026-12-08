-- v0.8.3: the prompt tokens a provider served from its cache
-- (usage.prompt_tokens_details.cached_tokens), for the cache hit rate in the
-- Trajectory and the status bar. Additive and nullable with no default: old
-- rows keep NULL (unknown) and display as before. No backfill. No other column
-- or table changes.
ALTER TABLE llm_calls ADD COLUMN IF NOT EXISTS cached_tokens integer NULL;
