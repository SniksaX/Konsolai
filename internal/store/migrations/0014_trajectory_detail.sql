-- Deeper trajectory (F9): one row per model call behind a stored turn.
-- Additive: existing tables and rows are untouched.
CREATE TABLE IF NOT EXISTS llm_calls (
  id bigserial PRIMARY KEY,
  session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  seq integer NOT NULL,
  turn integer NOT NULL DEFAULT 0,
  step integer NOT NULL DEFAULT 0,
  model text NOT NULL DEFAULT '',
  started_at timestamptz NOT NULL,
  duration_ms bigint NOT NULL DEFAULT 0,
  first_token_ms bigint,
  generation_ms bigint,
  prompt_tokens integer,
  completion_tokens integer,
  reasoning_tokens integer,
  reasoning_text text NOT NULL DEFAULT '',
  tool_calls jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (session_id, seq)
);
CREATE INDEX IF NOT EXISTS llm_calls_session_seq_idx ON llm_calls (session_id, seq);
