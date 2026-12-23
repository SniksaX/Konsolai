-- One copy of a text per project, not one per profile. Applied only where
-- memory_chunks exists, and again whenever 0007 recreates the table.
ALTER TABLE memory_chunks
  DROP CONSTRAINT IF EXISTS memory_chunks_profile_source_content_hash_key;

CREATE UNIQUE INDEX IF NOT EXISTS memory_chunks_dedupe
  ON memory_chunks (profile, source, COALESCE(project_id, 0), content_hash);

-- Files whose chunks went to another project are indexed again by /index.
DELETE FROM memory_files f
WHERE NOT EXISTS (
  SELECT 1 FROM memory_chunks c
  WHERE c.source = 'code' AND c.project_id = f.project_id
    AND c.ref->>'path' = f.path);
