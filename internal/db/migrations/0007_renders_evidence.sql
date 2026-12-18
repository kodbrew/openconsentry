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
-- refused as used. An unused render's text and values are cleared by the
-- hourly job once it has expired. Every row is deleted 72 hours after
-- expires_at, used or not, and a customer's rows are deleted when the
-- customer is erased. oc_guard_render allows no other change.
CREATE TABLE document_renders (
    -- Random (UUIDv4): the id is all a decision needs to name the render.
    render_id          uuid PRIMARY KEY,
    workspace_id       uuid NOT NULL REFERENCES workspaces ON DELETE CASCADE,
    mode               text NOT NULL CHECK (mode IN ('live', 'test')),
    document_id        uuid NOT NULL,
    version_id         uuid NOT NULL,
    -- The language of the content that was filled in (after the fallback).
    language           text NOT NULL CHECK (language ~ '^[a-z]{2}$'),
    -- The values as checked, in canonical JSON; NULL once used or expired.
    placeholder_values jsonb CHECK (placeholder_values IS NULL OR jsonb_typeof(placeholder_values) = 'object'),
    -- The filled-in text, byte for byte as returned; NULL once used or expired.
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
    CHECK ((rendered_html IS NULL) = (placeholder_values IS NULL)),
    CHECK (CASE WHEN used_by_event_id IS NULL
        THEN used_at IS NULL
        ELSE used_at IS NOT NULL AND rendered_html IS NULL AND placeholder_values IS NULL AND idem_key IS NULL
    END)
);
CREATE INDEX document_renders_expiry_idx ON document_renders (expires_at);
CREATE INDEX document_renders_customer_idx ON document_renders (customer_id) WHERE customer_id IS NOT NULL;
-- The caps on a customer's client renders (see consent.Render).
CREATE INDEX document_renders_client_idx ON document_renders (customer_id, created_at) WHERE source = 'client';
CREATE UNIQUE INDEX document_renders_idempotency ON document_renders (workspace_id, mode, idem_scope, idem_key)
    WHERE idem_key IS NOT NULL;

-- What a render is, and what it returned, never changes. The changes
-- allowed are: its use by a decision (used_by_event_id and used_at set, text,
-- values and Idempotency-Key cleared, in one step); clearing the text and
-- values of an unused render that has expired; releasing its
-- Idempotency-Key; and the key that made it becoming NULL when that key is
-- deleted. Rows may be deleted (see the comment on the table).
CREATE FUNCTION oc_guard_render() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.render_id = OLD.render_id AND NEW.workspace_id = OLD.workspace_id AND NEW.mode = OLD.mode
        AND NEW.document_id = OLD.document_id AND NEW.version_id = OLD.version_id AND NEW.language = OLD.language
        AND NEW.rendered_sha256 = OLD.rendered_sha256 AND NEW.source = OLD.source
        AND NEW.customer_id IS NOT DISTINCT FROM OLD.customer_id
        AND NEW.created_at = OLD.created_at AND NEW.expires_at = OLD.expires_at
        AND (NEW.created_by_key IS NOT DISTINCT FROM OLD.created_by_key OR NEW.created_by_key IS NULL)
        -- The Idempotency-Key stays or is released.
        AND ((NEW.idem_scope IS NOT DISTINCT FROM OLD.idem_scope AND NEW.idem_key IS NOT DISTINCT FROM OLD.idem_key
                AND NEW.request_hash IS NOT DISTINCT FROM OLD.request_hash)
            OR (NEW.idem_scope IS NULL AND NEW.idem_key IS NULL AND NEW.request_hash IS NULL))
        AND (
            -- Used by a decision: the text and values move to its evidence.
            (OLD.used_by_event_id IS NULL AND NEW.used_by_event_id IS NOT NULL AND NEW.used_at IS NOT NULL
                AND NEW.rendered_html IS NULL AND NEW.placeholder_values IS NULL)
            -- Not used (now or before): the text and values stay, or are
            -- cleared once the render has expired.
            OR (NEW.used_by_event_id IS NOT DISTINCT FROM OLD.used_by_event_id AND NEW.used_at IS NOT DISTINCT FROM OLD.used_at
                AND ((NEW.rendered_html IS NOT DISTINCT FROM OLD.rendered_html
                        AND NEW.placeholder_values IS NOT DISTINCT FROM OLD.placeholder_values)
                    OR (NEW.rendered_html IS NULL AND NEW.placeholder_values IS NULL AND OLD.expires_at <= now())))
        ) THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'openconsentry: % on % is not allowed', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER document_renders_guard
    BEFORE UPDATE ON document_renders
    FOR EACH ROW EXECUTE FUNCTION oc_guard_render();

-- The evidence of a decision recorded with a render: a copy of the stored
-- render, made in the recording transaction. render_key is the event's own
-- random key for the rendered_hash and values_hash in the chain
-- (HMAC-SHA256(render_key, ...)); without it those hashes cannot be tested
-- against guessed values.
--
-- Rows are never deleted. The only change allowed is the erasure of a
-- customer, which clears the text, the values and the key and sets erased_at,
-- and only once the decision's customer is marked erased and has no salt
-- (see oc_guard_evidence), as the verifier expects. A legal retention lock comes with a later migration.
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
        AND NEW.render_key IS NULL AND NEW.rendered_html IS NULL AND NEW.placeholder_values IS NULL
        AND EXISTS (SELECT 1 FROM consent_events e JOIN customers c ON c.id = e.customer_id
            WHERE e.id = OLD.event_id AND c.erased_at IS NOT NULL AND c.salt IS NULL) THEN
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
--
-- The checks are added NOT VALID, so adding them does not scan the table:
-- this migration runs in one transaction, and a scan here would hold the
-- ACCESS EXCLUSIVE lock of ALTER TABLE, blocking every recording, for as
-- long as it reads every event (a VALIDATE CONSTRAINT in the same
-- transaction would too). Every existing event has NULL in both new
-- columns, which satisfies all three checks, and new events are checked as
-- they are inserted (events are never updated). An operator can run
-- ALTER TABLE consent_events VALIDATE CONSTRAINT ... later; it takes only a
-- SHARE UPDATE EXCLUSIVE lock, which lets decisions be recorded.
ALTER TABLE consent_events
    ADD COLUMN rendered_hash bytea,
    ADD COLUMN values_hash bytea,
    ADD CONSTRAINT consent_events_rendered_hash_length CHECK (rendered_hash IS NULL OR length(rendered_hash) = 32) NOT VALID,
    ADD CONSTRAINT consent_events_values_hash_length CHECK (values_hash IS NULL OR length(values_hash) = 32) NOT VALID,
    ADD CONSTRAINT consent_events_render_hashes CHECK ((rendered_hash IS NULL) = (values_hash IS NULL)) NOT VALID;

-- Whether a client token may render the document: when on, values come only
-- from a server key's render made for the customer. NULL is the default of
-- the category: on for contracts, off otherwise.
ALTER TABLE documents
    ADD COLUMN values_from_server_only boolean;
