-- The pictures of a user message: [{"hash","type","name","width","height"}].
-- NULL for a message without pictures. The files are on disk.
ALTER TABLE messages ADD COLUMN attachments jsonb;
