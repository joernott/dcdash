-- API tokens (task 27.3): start workflows with a bearer token, as the token's role. Only the
-- SHA-256 of the secret is stored. Names stay unique after a revocation, so that the actor
-- token:<name> in the audit log always means one token.
CREATE TABLE api_tokens (
    id         TEXT PRIMARY KEY,           -- the public part of the token
    name       TEXT NOT NULL UNIQUE,
    role       TEXT NOT NULL,
    workflows  TEXT NOT NULL,              -- JSON array: the workflows it may start
    hash       TEXT NOT NULL,              -- hex SHA-256 of the secret part
    created    INTEGER NOT NULL,           -- Unix seconds
    created_by TEXT NOT NULL,
    expires    INTEGER NOT NULL,
    revoked    INTEGER NOT NULL DEFAULT 0, -- Unix seconds; 0 while valid
    last_used  INTEGER NOT NULL DEFAULT 0
) STRICT;
