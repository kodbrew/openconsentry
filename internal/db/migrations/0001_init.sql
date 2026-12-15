-- OpenConsentry initial schema.

CREATE TABLE users (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email          text NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
    name           text NOT NULL DEFAULT '' CHECK (length(name) <= 200),
    password_hash  text,
    is_superadmin  boolean NOT NULL DEFAULT false,
    oidc_issuer    text,
    oidc_subject   text,
    disabled_at    timestamptz,
    last_login_at  timestamptz,
    -- The password was first set through a link a workspace admin handed out, so
    -- that admin may know it. Such accounts get a fresh instance-issued link before
    -- they can gain wider rights (superadmin, a second workspace).
    password_via_workspace boolean NOT NULL DEFAULT false,
    -- The workspace whose admin created this account as an invite (NULL when an
    -- instance admin or the CLI created it). Only that workspace may issue links.
    invited_by_workspace uuid, -- foreign key added after workspaces
    -- Bumped by every change to how the account signs in or what it may do.
    -- A session is valid only for the epoch it was created in.
    auth_epoch     bigint NOT NULL DEFAULT 0,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (email),
    UNIQUE (oidc_issuer, oidc_subject)
);

-- One-time links for setting a password (new member or reset).
CREATE TABLE user_tokens (
    token_hash  bytea PRIMARY KEY,
    user_id     uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    purpose     text NOT NULL CHECK (purpose IN ('setup', 'reset')),
    -- 'workspace' links were issued by a workspace admin and are re-checked on use.
    scope       text NOT NULL DEFAULT 'instance' CHECK (scope IN ('instance', 'workspace')),
    -- The workspace whose admin issued a 'workspace' link.
    workspace_id uuid, -- foreign key added after workspaces
    CHECK ((scope = 'workspace') = (workspace_id IS NOT NULL)),
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    id_hash      bytea PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    csrf_token   text NOT NULL,
    auth_epoch   bigint NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_idx ON sessions (user_id);

CREATE TABLE workspaces (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug             text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$'),
    name             text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    default_language text NOT NULL DEFAULT 'en' CHECK (default_language ~ '^[a-z]{2}$'),
    languages        text[] NOT NULL DEFAULT '{en}',
    allowed_origins  text[] NOT NULL DEFAULT '{}',
    -- Days after which raw IP and User-Agent values are erased (NULL keeps them).
    network_retention_days integer CHECK (network_retention_days IS NULL OR network_retention_days BETWEEN 1 AND 36500),
    -- Editors may send document text to a machine translation provider.
    -- Only an instance superadmin turns this on.
    ai_translation   boolean NOT NULL DEFAULT false,
    created_at       timestamptz NOT NULL DEFAULT now(),
    archived_at      timestamptz,
    CHECK (default_language = ANY (languages))
);
ALTER TABLE user_tokens ADD FOREIGN KEY (workspace_id) REFERENCES workspaces ON DELETE CASCADE;
ALTER TABLE users ADD FOREIGN KEY (invited_by_workspace) REFERENCES workspaces ON DELETE SET NULL;


CREATE TABLE workspace_members (
    workspace_id uuid NOT NULL REFERENCES workspaces ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    role         text NOT NULL CHECK (role IN ('viewer', 'editor', 'publisher', 'admin')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX workspace_members_user_idx ON workspace_members (user_id);

CREATE TABLE api_keys (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces ON DELETE CASCADE,
    mode         text NOT NULL CHECK (mode IN ('live', 'test')),
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    -- 'app' keys serve applications; 'import' keys can only import past decisions.
    purpose      text NOT NULL DEFAULT 'app' CHECK (purpose IN ('app', 'import')),
    prefix       text NOT NULL,
    secret_hash  bytea NOT NULL UNIQUE,
    created_by   uuid REFERENCES users ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz
);
CREATE INDEX api_keys_workspace_idx ON api_keys (workspace_id);

CREATE TABLE documents (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces ON DELETE CASCADE,
    key          text NOT NULL CHECK (key ~ '^[a-z0-9]([a-z0-9_-]{0,62}[a-z0-9])?$'),
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 160),
    kind         text NOT NULL DEFAULT '' CHECK (length(kind) <= 60),
    description  text NOT NULL DEFAULT '' CHECK (length(description) <= 1000),
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz,
    UNIQUE (workspace_id, key),
    UNIQUE (workspace_id, id)
);

CREATE TABLE document_versions (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id   uuid NOT NULL,
    document_id    uuid NOT NULL,
    number         integer NOT NULL CHECK (number > 0),
    status         text NOT NULL CHECK (status IN ('draft', 'published')),
    change_summary text NOT NULL DEFAULT '' CHECK (length(change_summary) <= 1000),
    revision       integer NOT NULL DEFAULT 1,
    effective_at   timestamptz,
    published_at   timestamptz,
    published_by   uuid REFERENCES users ON DELETE SET NULL,
    created_by     uuid REFERENCES users ON DELETE SET NULL,
    updated_by     uuid REFERENCES users ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE,
    UNIQUE (document_id, number),
    UNIQUE (document_id, id),
    CHECK ((status = 'published') = (effective_at IS NOT NULL AND published_at IS NOT NULL))
);
CREATE UNIQUE INDEX document_versions_one_draft ON document_versions (document_id) WHERE status = 'draft';
CREATE INDEX document_versions_effective_idx ON document_versions (document_id, effective_at DESC) WHERE status = 'published';

CREATE TABLE version_contents (
    version_id uuid NOT NULL REFERENCES document_versions ON DELETE CASCADE,
    language   text NOT NULL CHECK (language ~ '^[a-z]{2}$'),
    title      text NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    body_html  text NOT NULL CHECK (length(body_html) <= 2000000),
    sha256     bytea CHECK (sha256 IS NULL OR length(sha256) = 32),
    PRIMARY KEY (version_id, language)
);

CREATE TABLE gates (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces ON DELETE CASCADE,
    key          text NOT NULL CHECK (key ~ '^[a-z0-9]([a-z0-9_-]{0,62}[a-z0-9])?$'),
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 160),
    description  text NOT NULL DEFAULT '' CHECK (length(description) <= 1000),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, key),
    UNIQUE (workspace_id, id)
);

CREATE TABLE gate_documents (
    workspace_id uuid NOT NULL,
    gate_id      uuid NOT NULL,
    document_id  uuid NOT NULL,
    required     boolean NOT NULL,
    position     integer NOT NULL DEFAULT 0,
    PRIMARY KEY (gate_id, document_id),
    FOREIGN KEY (workspace_id, gate_id) REFERENCES gates (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE RESTRICT
);

CREATE TABLE customers (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces ON DELETE CASCADE,
    mode         text NOT NULL CHECK (mode IN ('live', 'test')),
    external_id  text NOT NULL CHECK (length(external_id) BETWEEN 1 AND 200),
    display_name text NOT NULL DEFAULT '' CHECK (length(display_name) <= 200),
    email        text NOT NULL DEFAULT '' CHECK (length(email) <= 254),
    -- Key for the HMACs of personal fields in the evidence chain. Deleted on erasure.
    salt         bytea CHECK (salt IS NULL OR length(salt) = 32),
    erased_at    timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((erased_at IS NULL) = (salt IS NOT NULL)),
    UNIQUE (workspace_id, mode, external_id),
    UNIQUE (workspace_id, mode, id)
);
CREATE INDEX customers_search_idx ON customers (workspace_id, mode, last_seen_at DESC);

CREATE TABLE client_tokens (
    token_hash   bytea PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces ON DELETE CASCADE,
    mode         text NOT NULL,
    customer_id  uuid NOT NULL REFERENCES customers ON DELETE CASCADE,
    -- Revoking the key that minted a token revokes the token.
    api_key_id   uuid NOT NULL REFERENCES api_keys ON DELETE CASCADE,
    expires_at   timestamptz NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX client_tokens_expiry_idx ON client_tokens (expires_at);

-- Evidence. Rows are never updated or deleted. Personal data is not stored
-- here: only HMACs keyed with the customer's salt (see event_personal).
CREATE TABLE consent_events (
    id              uuid PRIMARY KEY,
    workspace_id    uuid NOT NULL REFERENCES workspaces ON DELETE RESTRICT,
    mode            text NOT NULL CHECK (mode IN ('live', 'test')),
    seq             bigint NOT NULL CHECK (seq > 0),
    customer_id     uuid NOT NULL,
    subject_hash    bytea NOT NULL CHECK (length(subject_hash) = 32),
    document_id     uuid NOT NULL,
    document_key    text NOT NULL,
    version_id      uuid NOT NULL,
    version_number  integer NOT NULL,
    language        text NOT NULL,
    sha256          bytea NOT NULL CHECK (length(sha256) = 32),
    action          text NOT NULL CHECK (action IN ('accepted', 'declined', 'withdrawn')),
    gate_key        text NOT NULL DEFAULT '',
    source          text NOT NULL CHECK (source IN ('api', 'client', 'import')),
    ip_hash         bytea NOT NULL CHECK (length(ip_hash) = 32),
    ua_hash         bytea NOT NULL CHECK (length(ua_hash) = 32),
    metadata_hash   bytea NOT NULL CHECK (length(metadata_hash) = 32),
    occurred_at     timestamptz NOT NULL,
    recorded_at     timestamptz NOT NULL,
    prev_hash       bytea NOT NULL CHECK (length(prev_hash) = 32),
    hash            bytea NOT NULL CHECK (length(hash) = 32),
    canonical       text NOT NULL,
    -- For source = 'import': the system the decision came from, and import_ref,
    -- the hex HMAC of system || 0x00 || its id there, keyed with the customer's
    -- salt. The id itself may be personal data, so it lives only in the
    -- erasable import_refs table.
    import_system   text NOT NULL DEFAULT '',
    import_ref      text NOT NULL DEFAULT '',
    CHECK ((source = 'import') = (import_system <> '' AND import_ref <> '')),
    UNIQUE (workspace_id, mode, seq),
    FOREIGN KEY (workspace_id, mode, customer_id) REFERENCES customers (workspace_id, mode, id) ON DELETE RESTRICT,
    FOREIGN KEY (document_id, version_id) REFERENCES document_versions (document_id, id) ON DELETE RESTRICT
);
CREATE INDEX consent_events_customer_idx ON consent_events (customer_id, seq);
CREATE INDEX consent_events_recent_idx ON consent_events (workspace_id, mode, recorded_at DESC);
CREATE INDEX consent_events_version_idx ON consent_events (version_id);

-- Raw personal values of an event. Erasable: retention clears ip/user_agent,
-- customer erasure clears everything. The chain keeps verifying either way.
CREATE TABLE event_personal (
    event_id          uuid PRIMARY KEY REFERENCES consent_events ON DELETE RESTRICT,
    customer_id       uuid NOT NULL REFERENCES customers ON DELETE RESTRICT,
    external_id       text,
    ip                text,
    user_agent        text,
    -- Per-event key for the ip/user_agent HMACs; deleted with them by retention.
    network_key       bytea CHECK (network_key IS NULL OR length(network_key) = 32),
    metadata          text,
    recorded_at       timestamptz NOT NULL,
    network_erased_at timestamptz,
    erased_at         timestamptz
);
CREATE INDEX event_personal_customer_idx ON event_personal (customer_id);
CREATE INDEX event_personal_retention_idx ON event_personal (recorded_at) WHERE network_erased_at IS NULL;

-- Source ids of imported decisions. Re-running an import never duplicates a
-- decision: the primary key finds the event a source id was stored as. Not
-- evidence (the chain holds only import_ref) and erasable: erasing a customer
-- deletes their rows and leaves a tombstone per source id (import_tombstones),
-- so the same source id cannot be imported again.
CREATE TABLE import_refs (
    workspace_id uuid NOT NULL REFERENCES workspaces ON DELETE RESTRICT,
    mode         text NOT NULL CHECK (mode IN ('live', 'test')),
    system       text NOT NULL,
    import_id    text NOT NULL CHECK (length(import_id) BETWEEN 1 AND 200),
    event_id     uuid NOT NULL UNIQUE REFERENCES consent_events ON DELETE RESTRICT,
    customer_id  uuid NOT NULL REFERENCES customers ON DELETE RESTRICT,
    PRIMARY KEY (workspace_id, mode, system, import_id)
);
CREATE INDEX import_refs_customer_idx ON import_refs (customer_id);

-- Source ids of erased customers' imported decisions, so an import cannot
-- bring an erased person back. ref is an HMAC of system || 0x00 || id keyed
-- with a per-workspace key derived from the server's tombstone key
-- (OC_TOMBSTONE_KEY), which is never stored in the database: a dump alone
-- does not allow guessing ids against these rows. No column names a
-- customer, but the limits are: a row is written in the same transaction as
-- its erasure (so commit time and order can tie it to the erasure's audit
-- entry), and whoever holds both the key and the database can test a guessed
-- low-entropy source id (a row number, an email) against these rows.
CREATE TABLE import_tombstones (
    workspace_id uuid NOT NULL REFERENCES workspaces ON DELETE CASCADE,
    mode         text NOT NULL CHECK (mode IN ('live', 'test')),
    ref          bytea NOT NULL CHECK (length(ref) = 32),
    PRIMARY KEY (workspace_id, mode, ref)
);

CREATE TABLE chain_heads (
    workspace_id uuid NOT NULL REFERENCES workspaces ON DELETE RESTRICT,
    mode         text NOT NULL CHECK (mode IN ('live', 'test')),
    seq          bigint NOT NULL,
    hash         bytea NOT NULL,
    PRIMARY KEY (workspace_id, mode)
);

-- Results of idempotent consent requests.
CREATE TABLE consent_requests (
    -- Idempotency is per customer. key_hash and request_hash are HMACs keyed with the
    -- customer's salt, so once the customer is erased they link to nobody.
    workspace_id    uuid NOT NULL REFERENCES workspaces ON DELETE RESTRICT,
    mode            text NOT NULL,
    customer_id     uuid NOT NULL REFERENCES customers ON DELETE RESTRICT,
    key_hash        bytea NOT NULL,
    request_hash    bytea NOT NULL,
    event_ids       uuid[] NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, key_hash)
);

-- Latest decision per customer and document (derived, rebuilt from events if needed).
CREATE TABLE customer_documents (
    customer_id    uuid NOT NULL REFERENCES customers ON DELETE RESTRICT,
    document_id    uuid NOT NULL REFERENCES documents ON DELETE RESTRICT,
    event_id       uuid NOT NULL REFERENCES consent_events,
    action         text NOT NULL,
    version_id     uuid NOT NULL,
    version_number integer NOT NULL,
    updated_at     timestamptz NOT NULL,
    -- Chain position of event_id. The newest decision is the one with the highest
    -- seq, never the latest wall-clock time: replicas' clocks can disagree.
    seq            bigint NOT NULL,
    PRIMARY KEY (customer_id, document_id)
);
CREATE INDEX customer_documents_document_idx ON customer_documents (document_id, version_id);

CREATE TABLE audit_log (
    id           bigserial PRIMARY KEY,
    workspace_id uuid REFERENCES workspaces ON DELETE SET NULL,
    user_id      uuid REFERENCES users ON DELETE SET NULL,
    action       text NOT NULL,
    target       text NOT NULL DEFAULT '',
    details      jsonb NOT NULL DEFAULT '{}',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_workspace_idx ON audit_log (workspace_id, id DESC);

-- Integrity guards ---------------------------------------------------------

CREATE FUNCTION oc_reject_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'openconsentry: % on % is not allowed', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER consent_events_append_only
    BEFORE UPDATE OR DELETE ON consent_events
    FOR EACH ROW EXECUTE FUNCTION oc_reject_change();
CREATE TRIGGER consent_events_no_truncate
    BEFORE TRUNCATE ON consent_events
    FOR EACH STATEMENT EXECUTE FUNCTION oc_reject_change();
CREATE TRIGGER audit_log_append_only
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION oc_reject_change();
CREATE TRIGGER consent_requests_append_only
    BEFORE UPDATE OR DELETE ON consent_requests
    FOR EACH ROW EXECUTE FUNCTION oc_reject_change();

-- A published version is frozen. A draft may be updated or published once.
-- A version is created as a draft; publishing is the only way to become
-- published, and it must follow the publication rules (see below), so the
-- database enforces them whatever code runs against it.
CREATE FUNCTION oc_guard_version() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    last_effective timestamptz;
    last_imported  timestamptz;
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status <> 'draft' THEN
            RAISE EXCEPTION 'openconsentry: a version is created as a draft'
                USING ERRCODE = 'insufficient_privilege';
        END IF;
        RETURN NEW;
    END IF;
    IF OLD.status = 'published' THEN
        RAISE EXCEPTION 'openconsentry: published version % is immutable', OLD.id
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP = 'UPDATE' THEN
        IF NEW.id <> OLD.id OR NEW.document_id <> OLD.document_id
           OR NEW.workspace_id <> OLD.workspace_id OR NEW.number <> OLD.number THEN
            RAISE EXCEPTION 'openconsentry: version identity is immutable'
                USING ERRCODE = 'insufficient_privilege';
        END IF;
        IF NEW.status = 'published' AND EXISTS (
            SELECT 1 FROM version_contents WHERE version_id = NEW.id AND sha256 IS NULL) THEN
            RAISE EXCEPTION 'openconsentry: version % has unhashed content', NEW.id
                USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.status = 'published' AND NOT EXISTS (
            SELECT 1 FROM version_contents WHERE version_id = NEW.id) THEN
            RAISE EXCEPTION 'openconsentry: version % has no content', NEW.id
                USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.status = 'published' THEN
            -- Publication rules. They read other rows, so they need to see
            -- the latest committed state under the document's lock: a
            -- REPEATABLE READ or SERIALIZABLE snapshot could miss decisions
            -- recorded after it was taken.
            IF current_setting('transaction_isolation') <> 'read committed' THEN
                RAISE EXCEPTION 'openconsentry: publish versions in a READ COMMITTED transaction'
                    USING ERRCODE = 'insufficient_privilege';
            END IF;
            -- Recording, withdrawing and importing share-lock the document,
            -- so the checks below are ordered against them.
            PERFORM 1 FROM documents WHERE id = NEW.document_id FOR UPDATE;
            -- published_at is the database clock at this moment, never the
            -- caller's value nor the transaction's start: nobody can choose
            -- it. Without an effective time the version takes effect now.
            NEW.published_at := clock_timestamp();
            IF NEW.effective_at IS NULL THEN
                NEW.effective_at := NEW.published_at;
            END IF;
            -- Every stored text hash is the SHA-256 of its text.
            IF EXISTS (SELECT 1 FROM version_contents WHERE version_id = NEW.id
                       AND sha256 <> sha256(convert_to(body_html, 'UTF8'))) THEN
                RAISE EXCEPTION 'openconsentry: version % has a content hash that does not match its text', NEW.id
                    USING ERRCODE = 'check_violation';
            END IF;
            -- Versions are published in the order of their numbers and take
            -- effect in that order.
            IF EXISTS (SELECT 1 FROM document_versions WHERE document_id = NEW.document_id
                       AND status = 'published' AND number >= NEW.number) THEN
                RAISE EXCEPTION 'openconsentry: version % must have a higher number than every published version', NEW.id
                    USING ERRCODE = 'check_violation';
            END IF;
            SELECT max(effective_at) INTO last_effective FROM document_versions
                WHERE document_id = NEW.document_id AND status = 'published' AND id <> NEW.id;
            IF last_effective IS NOT NULL AND NEW.effective_at <= last_effective THEN
                RAISE EXCEPTION 'openconsentry: version % must take effect after %', NEW.id, last_effective
                    USING ERRCODE = 'check_violation';
            END IF;
            -- Sanity bounds against mistyped years (0201 for 2021, 2205 for 2025).
            IF NEW.effective_at < timestamptz '2000-01-01 00:00:00+00' THEN
                RAISE EXCEPTION 'openconsentry: version % cannot take effect before 2000', NEW.id
                    USING ERRCODE = 'check_violation';
            END IF;
            IF NEW.effective_at > NEW.published_at + interval '10 years' THEN
                RAISE EXCEPTION 'openconsentry: version % cannot take effect more than 10 years after publication', NEW.id
                    USING ERRCODE = 'check_violation';
            END IF;
            -- Imported decisions already point at an earlier version for
            -- their time; a new version cannot claim that time.
            SELECT max(occurred_at) INTO last_imported FROM consent_events
                WHERE version_id IN (SELECT id FROM document_versions WHERE document_id = NEW.document_id)
                  AND source = 'import';
            IF last_imported IS NOT NULL AND NEW.effective_at <= last_imported THEN
                RAISE EXCEPTION 'openconsentry: version % cannot take effect before imported decisions of earlier versions', NEW.id
                    USING ERRCODE = 'check_violation';
            END IF;
            -- A past effective time (beyond one minute of clock tolerance) is
            -- only for texts of an earlier system, before any decision about
            -- the document was recorded here.
            IF NEW.effective_at < NEW.published_at - interval '1 minute' AND EXISTS (
                SELECT 1 FROM consent_events
                WHERE version_id IN (SELECT id FROM document_versions WHERE document_id = NEW.document_id)
                  AND source <> 'import') THEN
                RAISE EXCEPTION 'openconsentry: decisions about the document of version % were recorded, so it cannot take effect in the past', NEW.id
                    USING ERRCODE = 'check_violation';
            END IF;
        END IF;
        RETURN NEW;
    END IF;
    RETURN OLD;
END $$;

CREATE TRIGGER document_versions_guard
    BEFORE INSERT OR UPDATE OR DELETE ON document_versions
    FOR EACH ROW EXECUTE FUNCTION oc_guard_version();

-- A fingerprint of the tombstone key, HMAC-SHA256(key,
-- "openconsentry.tombstone-key-check.v1"), so a server started with another
-- key refuses to run instead of silently making every tombstone ineffective.
-- It is not the key and does not reveal it.
CREATE TABLE tombstone_key_check (
    id          boolean PRIMARY KEY DEFAULT true CHECK (id),
    fingerprint bytea NOT NULL CHECK (length(fingerprint) = 32),
    set_at      timestamptz NOT NULL DEFAULT now()
);

-- Tombstones are never changed or removed, except with their workspace.
CREATE FUNCTION oc_guard_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = OLD.workspace_id) THEN
        RETURN OLD; -- the workspace is being deleted (ON DELETE CASCADE)
    END IF;
    RAISE EXCEPTION 'openconsentry: % on import_tombstones is not allowed', TG_OP
        USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER import_tombstones_guard
    BEFORE UPDATE OR DELETE ON import_tombstones
    FOR EACH ROW EXECUTE FUNCTION oc_guard_tombstone();
CREATE TRIGGER import_tombstones_no_truncate
    BEFORE TRUNCATE ON import_tombstones
    FOR EACH STATEMENT EXECUTE FUNCTION oc_reject_change();

-- Content belongs to one version for good: moving a row to another version
-- would let a draft's text replace a published one.
CREATE FUNCTION oc_guard_content() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.version_id IS DISTINCT FROM OLD.version_id THEN
        RAISE EXCEPTION 'openconsentry: content cannot move to another version'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP IN ('UPDATE', 'DELETE') AND EXISTS (
        SELECT 1 FROM document_versions WHERE id = OLD.version_id AND status = 'published') THEN
        RAISE EXCEPTION 'openconsentry: content of a published version is immutable'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP IN ('INSERT', 'UPDATE') AND EXISTS (
        SELECT 1 FROM document_versions WHERE id = NEW.version_id AND status = 'published') THEN
        RAISE EXCEPTION 'openconsentry: content of a published version is immutable'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER version_contents_guard
    BEFORE INSERT OR UPDATE OR DELETE ON version_contents
    FOR EACH ROW EXECUTE FUNCTION oc_guard_content();
