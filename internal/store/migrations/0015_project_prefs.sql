-- F4 sidebar project layout: one additive table for the page's per-profile
-- project preferences. Rows are keyed by (profile, path) where path is an
-- absolute display key only: the directory on disk is never renamed, moved or
-- touched by this feature. Label is the trimmed page label (empty = use the
-- folder name), hidden and position drive the sidebar order, parent is the
-- absolute path of another top-level project or empty for a top-level row.
CREATE TABLE IF NOT EXISTS project_prefs (
  profile text NOT NULL,
  path text NOT NULL,
  label text NOT NULL DEFAULT '',
  hidden boolean NOT NULL DEFAULT false,
  position integer NOT NULL DEFAULT 0,
  parent text NOT NULL DEFAULT '',
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (profile, path)
);
