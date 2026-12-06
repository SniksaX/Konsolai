-- v0.8 scouts: one row per read-only child agent behind a parent "scout" tool
-- call. Additive: no column is added to messages or actions, so a child row
-- never appears in the parent's history, turn stats, resume or /undo.
-- parent_action_id names the parent "scout" action without a foreign key: the
-- session cascade and the regenerate turn cleanup remove the rows.
CREATE TABLE IF NOT EXISTS agent_runs (
  id bigserial PRIMARY KEY,
  session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  turn_id integer NOT NULL DEFAULT 0,
  parent_action_id bigint,
  agent text NOT NULL DEFAULT '',
  task text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT '',
  model text NOT NULL DEFAULT '',
  tokens_in integer NOT NULL DEFAULT 0,
  tokens_out integer NOT NULL DEFAULT 0,
  started_at timestamptz NOT NULL,
  ended_at timestamptz,
  summary text NOT NULL DEFAULT '',
  error text NOT NULL DEFAULT '',
  transcript jsonb,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS agent_runs_session_turn_idx ON agent_runs (session_id, turn_id, id);
