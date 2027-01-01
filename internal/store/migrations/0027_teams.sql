-- teams and what each of their turns did
CREATE TABLE teams (
  id bigserial PRIMARY KEY,
  profile text NOT NULL,
  -- NULL is a team without a project
  project_id bigint REFERENCES shared_projects ON DELETE RESTRICT,
  -- the general lead of a project, which has no workers
  general boolean NOT NULL DEFAULT false,
  -- its reports go to the general lead too
  to_general boolean NOT NULL DEFAULT true,
  name text NOT NULL CHECK (name <> ''),
  card jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX teams_name ON teams (profile, COALESCE(project_id, 0), lower(name));
CREATE UNIQUE INDEX teams_general ON teams (profile, COALESCE(project_id, 0)) WHERE general;

ALTER TABLE sessions ADD COLUMN team_id bigint REFERENCES teams ON DELETE RESTRICT;
CREATE INDEX sessions_team ON sessions (team_id) WHERE team_id IS NOT NULL;

CREATE TABLE team_runs (
  id bigserial PRIMARY KEY,
  session_id uuid NOT NULL REFERENCES sessions ON DELETE CASCADE,
  turn_id integer NOT NULL,
  status text NOT NULL,
  -- the members, tasks, states, reasons, file names and cost, never file contents
  state jsonb NOT NULL,
  report text NOT NULL DEFAULT '',
  started_at timestamptz NOT NULL DEFAULT now(),
  ended_at timestamptz,
  UNIQUE (session_id, turn_id)
);
