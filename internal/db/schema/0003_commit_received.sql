-- When the metadata was written to this database. The server uses it to keep
-- recently uploaded commits while pruning old ones that no ref reaches.
ALTER TABLE commits ADD COLUMN received_at_ns INTEGER NOT NULL DEFAULT 0;

CREATE INDEX commits_received ON commits(received_at_ns);
