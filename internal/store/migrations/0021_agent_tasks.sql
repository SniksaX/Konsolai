-- v0.9.0 agents: the task list a lead hands to its agents (one row per task),
-- and two columns that name an agent where it already leaves rows. Additive
-- only: a new table and three nullable columns with no default. No existing
-- column changes and nothing is backfilled.
-- title, brief and acceptance are free text written masked (the store masks
-- them on insert). agent_run_id names the agent_runs row that worked the task
-- without a foreign key. The session cascade and the regenerate turn cleanup
-- remove the rows, as for agent_runs.parent_action_id.
CREATE TABLE IF NOT EXISTS agent_tasks (
  id bigserial PRIMARY KEY,
  session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  turn_id integer NOT NULL DEFAULT 0,
  task_key text NOT NULL DEFAULT '',
  title text NOT NULL DEFAULT '',
  brief text NOT NULL DEFAULT '',
  owner text NOT NULL DEFAULT '',
  effort text NOT NULL DEFAULT '',
  targets jsonb,
  depends_on jsonb,
  acceptance text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT '',
  agent_run_id bigint,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS agent_tasks_session_turn_idx ON agent_tasks (session_id, turn_id, id);
-- The agent's readable name and effort preset at the time it ran, NULL for
-- rows stored before 0021.
ALTER TABLE agent_runs ADD COLUMN IF NOT EXISTS name text NULL;
ALTER TABLE agent_runs ADD COLUMN IF NOT EXISTS effort text NULL;
-- The agent id of a scout's model call, NULL for the lead and for rows stored
-- before 0021.
ALTER TABLE llm_calls ADD COLUMN IF NOT EXISTS agent text NULL;
