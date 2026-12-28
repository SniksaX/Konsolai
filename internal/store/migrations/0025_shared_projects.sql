-- Projects: sessions that share files and rules. Everything is added, no
-- existing row changes. The older table "projects" is something else: it knows
-- the git repositories and their commands.
CREATE TABLE shared_projects (
  id bigserial PRIMARY KEY,
  profile text NOT NULL,
  -- '' is a folder that nobody gave a name yet
  name text NOT NULL DEFAULT '',
  -- '' is a project without a folder
  folder text NOT NULL DEFAULT '',
  rules text NOT NULL DEFAULT '',
  -- the remote hosts that may see the files
  remote_hosts text[] NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (name <> '' OR folder <> '')
);

CREATE UNIQUE INDEX shared_projects_folder ON shared_projects (profile, folder) WHERE folder <> '';
CREATE UNIQUE INDEX shared_projects_name ON shared_projects (profile, lower(name)) WHERE name <> '';

CREATE TABLE shared_files (
  id bigserial PRIMARY KEY,
  project_id bigint NOT NULL REFERENCES shared_projects ON DELETE CASCADE,
  name text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('text', 'picture')),
  content bytea NOT NULL,
  size int NOT NULL,
  sha256 text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (project_id, name)
);

-- NULL is the project of the session's own folder
ALTER TABLE sessions ADD COLUMN shared_project_id bigint REFERENCES shared_projects ON DELETE SET NULL;

CREATE INDEX sessions_shared_project ON sessions (shared_project_id) WHERE shared_project_id IS NOT NULL;

-- the part of prompt_tokens that shared files took, estimated
ALTER TABLE llm_calls ADD COLUMN shared_tokens int;

-- every folder of today is a project
INSERT INTO shared_projects (profile, folder)
SELECT DISTINCT s.profile, COALESCE(p.root, s.cwd)
FROM sessions s
LEFT JOIN projects p ON p.id = s.project_id
WHERE s.kind = 'code' AND COALESCE(p.root, s.cwd) <> '';
