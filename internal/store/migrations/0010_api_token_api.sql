-- API tokens for the REST API (task 29.1): a token with api = 1 authenticates every request
-- under /api/v1 as its role. Existing tokens keep starting their workflows only.
ALTER TABLE api_tokens ADD COLUMN api INTEGER NOT NULL DEFAULT 0;
