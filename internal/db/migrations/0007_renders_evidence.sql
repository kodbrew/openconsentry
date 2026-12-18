-- Server renders of versions with placeholders, and the evidence of what a
-- decision was about.
--
-- A render is the text of a version filled in with an application's values,
-- exactly as it is shown to the reader. The server fills it once, stores it
-- here and returns it with a render_id; a decision recorded with that
-- render_id copies the stored text, the values, the version and the language
-- into event_evidence inside the recording transaction. Nothing is ever filled
-- in a second time: the evidence is the copy of what was returned.
--
-- Renders are short-lived. One is usable until expires_at (24 hours) and by
-- one decision only. Once used, its text and values are cleared here (the
-- evidence row holds them) and the row stays as a marker, so a second use is
-- refused as used. Every row is deleted 72 hours after expires_at, used or
-- not, and a customer's rows are deleted when the customer is erased.
CREATE TABLE document_renders (
    -- Random (UUIDv4): the id is all a decision needs to name the render.
    render_id          uuid PRIMARY KEY,
    workspace_id       uuid NOT NULL REFERENCES workspaces ON DELETE CASCADE,
    mode               text NOT NULL CHECK (mode IN ('live', 'test')),
    document_id        uuid NOT NULL,
    version_id         uuid NOT NULL,
    -- The language of the content that was filled in (after the fallback).
    language           text NOT NULL CHECK (language ~ '^[a-z]{2}$'),
    -- The values as checked, in canonical JSON; NULL once used.
    placeholder_values jsonb CHECK (placeholder_values IS NULL OR jsonb_typeof(placeholder_values) = 'object'),
    -- The filled-in text, byte for byte as returned; NULL once used.
    rendered_html      text,
    rendered_sha256    bytea NOT NULL CHECK (length(rendered_sha256) = 32),
    -- Who asked: a server key ('api'), or a client token ('client', with the
    -- token's customer). created_by_key is the server key, or the key that
    -- issued the client token.
    source             text NOT NULL CHECK (source IN ('api', 'client')),
    created_by_key     uuid REFERENCES api_keys ON DELETE SET NULL,
    -- The customer the render is for: always set for a client token, set on
    -- the server route when the request named one. A decision with this
    -- render must be this customer's.
    customer_id        uuid,
    -- Idempotency-Key of the request: its scope ('api', or 'client:' and the
    -- customer id), the SHA-256 of the key and of the request. Cleared once
    -- the render is used, so a later request with the key renders anew.
    idem_scope         text,
    idem_key           bytea CHECK (idem_key IS NULL OR length(idem_key) = 32),
    request_hash       bytea CHECK (request_hash IS NULL OR length(request_hash) = 32),
    created_at         timestamptz NOT NULL,
    expires_at         timestamptz NOT NULL,
    used_by_event_id   uuid UNIQUE REFERENCES consent_events ON DELETE RESTRICT,
    used_at            timestamptz,
    FOREIGN KEY (document_id, version_id) REFERENCES document_versions (document_id, id),
    FOREIGN KEY (workspace_id, mode, customer_id) REFERENCES customers (workspace_id, mode, id),
    CHECK (source = 'api' OR customer_id IS NOT NULL),
    CHECK (expires_at > created_at),
    CHECK ((idem_key IS NULL) = (idem_scope IS NULL) AND (idem_key IS NULL) = (request_hash IS NULL)),
    CHECK (CASE WHEN used_by_event_id IS NULL
        THEN used_at IS NULL AND rendered_html IS NOT NULL AND placeholder_values IS NOT NULL
        ELSE used_at IS NOT NULL AND rendered_html IS NULL AND placeholder_values IS NULL AND idem_key IS NULL
    END)
);
CREATE INDEX document_renders_expiry_idx ON document_renders (expires_at);
CREATE INDEX document_renders_customer_idx ON document_renders (customer_id) WHERE customer_id IS NOT NULL;
CREATE UNIQUE INDEX document_renders_idempotency ON document_renders (workspace_id, mode, idem_scope, idem_key)
    WHERE idem_key IS NOT NULL;

-- The evidence of a decision recorded with a render: a copy of the stored
-- render, made in the recording transaction. render_key is the event's own
-- random key for the rendered_hash and values_hash in the chain
-- (HMAC-SHA256(render_key, ...)); without it those hashes cannot be tested
-- against guessed values.
--
-- Rows are never deleted. The only change allowed is the erasure of a
-- customer, which clears the text, the values and the key and sets erased_at
-- (see oc_guard_evidence). A legal retention lock comes with a later
-- migration.
CREATE TABLE event_evidence (
    event_id           uuid PRIMARY KEY REFERENCES consent_events ON DELETE RESTRICT,
    version_id         uuid NOT NULL,
    language           text NOT NULL,
    render_key         bytea CHECK (render_key IS NULL OR length(render_key) = 32),
    rendered_html      text,
    placeholder_values jsonb,
    recorded_at        timestamptz NOT NULL,
    erased_at          timestamptz,
    CHECK (CASE WHEN erased_at IS NULL
        THEN render_key IS NOT NULL AND rendered_html IS NOT NULL AND placeholder_values IS NOT NULL
        ELSE render_key IS NULL AND rendered_html IS NULL AND placeholder_values IS NULL
    END)
);

CREATE FUNCTION oc_guard_evidence() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE'
        AND OLD.erased_at IS NULL AND NEW.erased_at IS NOT NULL
        AND NEW.event_id = OLD.event_id AND NEW.version_id = OLD.version_id
        AND NEW.language = OLD.language AND NEW.recorded_at = OLD.recorded_at
        AND NEW.render_key IS NULL AND NEW.rendered_html IS NULL AND NEW.placeholder_values IS NULL THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'openconsentry: % on % is not allowed', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER event_evidence_guard
    BEFORE UPDATE OR DELETE ON event_evidence
    FOR EACH ROW EXECUTE FUNCTION oc_guard_evidence();
CREATE TRIGGER event_evidence_no_truncate
    BEFORE TRUNCATE ON event_evidence
    FOR EACH STATEMENT EXECUTE FUNCTION oc_reject_change();

-- The chain fields of a decision recorded with a render:
-- rendered_hash = HMAC-SHA256(render_key, SHA-256 of the filled-in text) and
-- values_hash = HMAC-SHA256(render_key, canonical JSON of the values). Both
-- or neither. Events without them keep their canonical form, so their
-- hashes, as they were.
ALTER TABLE consent_events
    ADD COLUMN rendered_hash bytea CHECK (rendered_hash IS NULL OR length(rendered_hash) = 32),
    ADD COLUMN values_hash bytea CHECK (values_hash IS NULL OR length(values_hash) = 32),
    ADD CONSTRAINT consent_events_render_hashes CHECK ((rendered_hash IS NULL) = (values_hash IS NULL));

-- Whether a client token may render the document: when on, values come only
-- from a server key's render made for the customer. NULL is the default of
-- the category: on for contracts, off otherwise.
ALTER TABLE documents
    ADD COLUMN values_from_server_only boolean;
