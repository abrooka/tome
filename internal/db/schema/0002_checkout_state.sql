-- Local working-copy state: the snapshot the work tree last matched.

CREATE TABLE checkout_state (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    commit_hash   TEXT NOT NULL,
    updated_at_ns INTEGER NOT NULL
) STRICT;
