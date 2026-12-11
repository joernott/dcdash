-- Workflow instances (task 24.7, ADR 0011). Times are Unix milliseconds, 0 if unset.

-- The definition versions instances run with, by the SHA-256 of the file.
CREATE TABLE workflow_definitions (
    hash       TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    content    BLOB NOT NULL,
    created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE workflow_instances (
    id           TEXT PRIMARY KEY,
    workflow     TEXT NOT NULL,
    version      TEXT NOT NULL REFERENCES workflow_definitions (hash),
    parent       TEXT NOT NULL DEFAULT '',
    parent_token TEXT NOT NULL DEFAULT '',
    state        TEXT NOT NULL,              -- running, incident, completed, canceled
    starter      TEXT NOT NULL,              -- user name
    starter_info TEXT NOT NULL,              -- JSON: user name, display name, source
    input        TEXT NOT NULL,              -- JSON object: the start variables, secret ones as "[secret]"
    secrets      BLOB,                       -- the secret start variables (JSON object), encrypted; NULL when ended
    secret_fields TEXT NOT NULL,             -- JSON array: the names of the secret start variables
    vars         TEXT NOT NULL,              -- JSON object: the instance variables
    context      TEXT NOT NULL,              -- JSON object: the page context
    completions  TEXT NOT NULL,              -- JSON array: the tasks that can be compensated
    steps        INTEGER NOT NULL,
    started      INTEGER NOT NULL,
    deadline     INTEGER NOT NULL,
    ended        INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE INDEX workflow_instances_active ON workflow_instances (ended, started);
CREATE INDEX workflow_instances_workflow ON workflow_instances (workflow, started);
CREATE INDEX workflow_instances_starter ON workflow_instances (starter, started);

-- The tokens of the instances that haven't ended, with their incidents.
CREATE TABLE workflow_tokens (
    id          TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES workflow_instances (id) ON DELETE CASCADE,
    position    INTEGER NOT NULL,
    state       TEXT NOT NULL,
    data        TEXT NOT NULL                -- JSON: the token
) STRICT;

CREATE INDEX workflow_tokens_instance ON workflow_tokens (instance_id, position);

CREATE TABLE workflow_history (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    instance_id TEXT NOT NULL REFERENCES workflow_instances (id) ON DELETE CASCADE,
    time        INTEGER NOT NULL,
    token       TEXT NOT NULL,
    element     TEXT NOT NULL,
    event       TEXT NOT NULL,
    code        TEXT NOT NULL DEFAULT '',
    message     TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX workflow_history_instance ON workflow_history (instance_id, id);
