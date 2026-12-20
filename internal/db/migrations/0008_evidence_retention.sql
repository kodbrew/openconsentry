-- Legal retention of the evidence of filled-in texts.
--
-- Upgrading: stop every server running a build of 0007 that was never
-- released (one that erases evidence without knowing about holds) before
-- applying this migration; such a server's erasure of a customer with held
-- evidence is refused by the trigger below.
--
-- A document says how long the evidence of a decision on it (its
-- event_evidence row: the text shown, the values and the render key) is
-- kept after the customer is erased: evidence_retention_years, counted from
-- the decision, with the basis for keeping it, which a hold never lacks.
-- 0 is "none" (basis NULL): an erasure clears the evidence at once, as
-- before this migration. The default, also for existing documents, is 10
-- years with a generic basis.
ALTER TABLE documents
    ADD COLUMN evidence_retention_years integer NOT NULL DEFAULT 10
        CHECK (evidence_retention_years BETWEEN 0 AND 100),
    ADD COLUMN evidence_retention_basis text DEFAULT 'Evidence of the decision'
        CHECK (char_length(evidence_retention_basis) BETWEEN 1 AND 200),
    ADD CONSTRAINT documents_evidence_retention_basis
        CHECK ((evidence_retention_years = 0) = (evidence_retention_basis IS NULL));

-- On each evidence row:
--   retain_until        the end of the legal hold, computed from the
--                       document's setting when the decision is recorded
--                       and frozen there; NULL for none (and for every row
--                       recorded before this migration). It can only move
--                       later (POST /v1/evidence/extend).
--   hold_basis          the document's basis at that moment; set with every
--                       hold and never changed (an extension that creates
--                       a hold gives it a fixed basis).
--   customer_erased_at  set when the customer was erased while the hold
--                       ran: the text, values and key were kept.
--   subject_lookup      HMAC-SHA256 of the erased customer's id, under a
--                       per-workspace key derived from the server's
--                       OC_TOMBSTONE_KEY (never stored in the database), so
--                       the application that still knows the id can find
--                       the evidence (GET /v1/evidence). Cleared with the
--                       evidence.
-- When the hold ends, the hourly job clears the text, values, key and
-- lookup of held rows and sets erased_at, as an erasure without a hold
-- would have done.
--
-- New columns are nullable without a default and the checks are NOT VALID,
-- so the ALTER does not rewrite or scan event_evidence: every existing row
-- has NULL in all four, which satisfies the checks (see 0007 for why). The
-- two CREATE INDEX statements below do read the whole table; it is small
-- (the table came with 0007, in the same unreleased version).
ALTER TABLE event_evidence
    ADD COLUMN retain_until timestamptz,
    ADD COLUMN hold_basis text,
    ADD COLUMN customer_erased_at timestamptz,
    ADD COLUMN subject_lookup bytea,
    ADD CONSTRAINT event_evidence_subject_lookup_length CHECK (subject_lookup IS NULL OR length(subject_lookup) = 32) NOT VALID,
    ADD CONSTRAINT event_evidence_hold CHECK (customer_erased_at IS NULL OR retain_until IS NOT NULL) NOT VALID,
    ADD CONSTRAINT event_evidence_lookup_held CHECK (subject_lookup IS NULL OR (customer_erased_at IS NOT NULL AND erased_at IS NULL)) NOT VALID,
    ADD CONSTRAINT event_evidence_basis_with_hold CHECK ((hold_basis IS NULL) = (retain_until IS NULL)) NOT VALID;

-- GET /v1/evidence for an erased customer.
CREATE INDEX event_evidence_subject_lookup_idx ON event_evidence (subject_lookup) WHERE subject_lookup IS NOT NULL;
-- The hourly job: only held rows that still have their text.
CREATE INDEX event_evidence_hold_idx ON event_evidence (retain_until) WHERE customer_erased_at IS NOT NULL AND erased_at IS NULL;

-- Evidence rows are never deleted. What an evidence row is (event, version,
-- language, recording time, hold basis once set) never changes, and its
-- text, values and key never change while they exist. The changes allowed,
-- each on its own and only before the row is erased:
--   extension  retain_until is moved later, or set with a basis where the
--              row had no hold;
--   hold       the customer is erased (marked erased, no salt) while
--              retain_until is in the future: customer_erased_at is set,
--              and subject_lookup may be (an erasure by an older server
--              leaves no id to compute it from);
--   erasure    the customer is erased and the hold, if any, has ended: the
--              text, values, key and lookup are cleared and erased_at set.
-- The database clock decides that a hold has ended.
CREATE OR REPLACE FUNCTION oc_guard_evidence() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    customer_erased boolean;
    same_text boolean;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.erased_at IS NULL
        AND NEW.event_id = OLD.event_id AND NEW.version_id = OLD.version_id
        AND NEW.language = OLD.language AND NEW.recorded_at = OLD.recorded_at
        AND (NEW.hold_basis IS NOT DISTINCT FROM OLD.hold_basis
            OR (OLD.hold_basis IS NULL AND OLD.retain_until IS NULL AND NEW.retain_until IS NOT NULL)) THEN
        SELECT c.erased_at IS NOT NULL AND c.salt IS NULL INTO customer_erased
            FROM consent_events e JOIN customers c ON c.id = e.customer_id WHERE e.id = OLD.event_id;
        same_text := NEW.erased_at IS NULL AND NEW.render_key = OLD.render_key
            AND NEW.rendered_html = OLD.rendered_html AND NEW.placeholder_values = OLD.placeholder_values;
        -- Extension.
        IF same_text AND NEW.customer_erased_at IS NOT DISTINCT FROM OLD.customer_erased_at
            AND NEW.subject_lookup IS NOT DISTINCT FROM OLD.subject_lookup
            AND NEW.retain_until IS NOT NULL AND (OLD.retain_until IS NULL OR NEW.retain_until > OLD.retain_until) THEN
            RETURN NEW;
        END IF;
        -- Hold.
        IF same_text AND NEW.retain_until IS NOT DISTINCT FROM OLD.retain_until AND NEW.hold_basis IS NOT DISTINCT FROM OLD.hold_basis
            AND OLD.customer_erased_at IS NULL AND NEW.customer_erased_at IS NOT NULL AND OLD.subject_lookup IS NULL
            AND OLD.retain_until > now() AND customer_erased THEN
            RETURN NEW;
        END IF;
        -- Erasure.
        IF NEW.erased_at IS NOT NULL AND NEW.render_key IS NULL AND NEW.rendered_html IS NULL
            AND NEW.placeholder_values IS NULL AND NEW.subject_lookup IS NULL
            AND NEW.retain_until IS NOT DISTINCT FROM OLD.retain_until AND NEW.hold_basis IS NOT DISTINCT FROM OLD.hold_basis
            AND NEW.customer_erased_at IS NOT DISTINCT FROM OLD.customer_erased_at
            AND (OLD.retain_until IS NULL OR OLD.retain_until <= now()) AND customer_erased THEN
            RETURN NEW;
        END IF;
    END IF;
    RAISE EXCEPTION 'openconsentry: % on % is not allowed', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'insufficient_privilege';
END $$;
