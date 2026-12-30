-- the notes of a project: rules holds the same text, joined
ALTER TABLE shared_projects ADD COLUMN notes text[] NOT NULL DEFAULT '{}';
