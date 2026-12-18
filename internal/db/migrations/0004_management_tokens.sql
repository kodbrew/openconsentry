-- Management tokens: bearer credentials for the management API (/api/v1).
-- A token with workspace_id NULL is an instance token; it reaches only the
-- workspaces it created itself (workspaces.created_by_token). Only the
-- SHA-256 of the secret is kept, like api_keys. Tokens are never deleted,
-- only revoked, so the audit log keeps pointing at them.
CREATE TABLE mgmt_tokens (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id     uuid REFERENCES workspaces ON DELETE CASCADE,
    name             text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    prefix           text NOT NULL,
    secret_hash      bytea NOT NULL UNIQUE,
    -- The expanded scope list, never a role name: a scope added later does
    -- not widen existing tokens.
    scopes           text[] NOT NULL CHECK (
        cardinality(scopes) > 0
        AND scopes <@ ARRAY['read', 'documents:write', 'documents:publish', 'gates:write', 'appearance:write',
                            'evidence:verify', 'keys:write', 'settings:write', 'audit:read', 'workspaces:write']::text[]),
    created_by_user  uuid REFERENCES users ON DELETE SET NULL,
    -- Tokens cannot create tokens yet; the column keeps the shape of the
    -- other *_by_token columns.
    created_by_token uuid REFERENCES mgmt_tokens,
    created_via      text NOT NULL CHECK (created_via IN ('panel', 'token', 'cli')),
    created_at       timestamptz NOT NULL DEFAULT now(),
    expires_at       timestamptz,
    -- Written at most once a minute.
    last_used_at     timestamptz,
    revoked_at       timestamptz,
    revoked_by_user  uuid REFERENCES users ON DELETE SET NULL,
    revoked_by_token uuid REFERENCES mgmt_tokens,
    -- Creating, changing and archiving workspaces is for instance tokens.
    CHECK (workspace_id IS NULL OR NOT ('workspaces:write' = ANY (scopes)))
);
CREATE INDEX mgmt_tokens_workspace_idx ON mgmt_tokens (workspace_id, created_at);
CREATE INDEX mgmt_tokens_created_by_user_idx ON mgmt_tokens (created_by_user, created_at);

-- Idempotency-Key records of create requests. actor is the token or user id.
-- Responses that carried a secret are stored without it. Rows older than a
-- day are purged.
CREATE TABLE mgmt_requests (
    actor        uuid NOT NULL,
    key_hash     bytea NOT NULL,
    route        text NOT NULL,
    request_hash bytea NOT NULL,
    status       integer,
    response     jsonb,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (actor, key_hash)
);
CREATE INDEX mgmt_requests_created_idx ON mgmt_requests (created_at);

-- Who acted: a user (user_id), a management token (token_id), or neither
-- (an application key or the server itself). via says through what.
-- Adding columns does not fire the append-only row trigger.
ALTER TABLE audit_log
    ADD COLUMN token_id uuid REFERENCES mgmt_tokens,
    ADD COLUMN via text CHECK (via IN ('panel', 'token', 'cli', 'api', 'system'));

-- A token's work is never attributed to a person.
ALTER TABLE workspaces ADD COLUMN created_by_token uuid REFERENCES mgmt_tokens;
CREATE INDEX workspaces_created_by_token_idx ON workspaces (created_by_token) WHERE created_by_token IS NOT NULL;
ALTER TABLE api_keys ADD COLUMN created_by_token uuid REFERENCES mgmt_tokens;
CREATE INDEX api_keys_created_by_token_idx ON api_keys (created_by_token, created_at) WHERE created_by_token IS NOT NULL;
CREATE INDEX api_keys_created_by_idx ON api_keys (created_by, created_at) WHERE created_by IS NOT NULL;
ALTER TABLE document_versions
    ADD COLUMN created_by_token uuid REFERENCES mgmt_tokens,
    ADD COLUMN updated_by_token uuid REFERENCES mgmt_tokens,
    ADD COLUMN published_by_token uuid REFERENCES mgmt_tokens;
