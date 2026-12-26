-- API keys limited to a list of scopes ("limited" keys in the panel).
--
-- They have their own purpose, 'scoped', instead of being 'app' keys with a
-- list: a server older than this migration does not know the list, and
-- refuses a purpose it does not know. During a rolling upgrade or after a
-- rollback a limited key therefore stops working; it never becomes a full
-- one. Existing keys keep their purpose and have no list.
--
-- Every request with a key reads this table, and an ALTER that waits (for a
-- backup, say) makes them all wait behind it. Give up after 5 s instead; the
-- migration can be run again.
SET LOCAL lock_timeout = '5s';
ALTER TABLE api_keys
    ADD COLUMN scopes text[],
    DROP CONSTRAINT api_keys_purpose_check,
    ADD CONSTRAINT api_keys_purpose_check CHECK (purpose IN ('app', 'import', 'scoped')),
    -- The server writes the list when the key is created and never changes it. A scope
    -- added in a later version does not widen existing keys.
    ADD CONSTRAINT api_keys_scopes_check CHECK (
        (purpose = 'scoped') = (scopes IS NOT NULL)
        AND (scopes IS NULL OR (cardinality(scopes) > 0
            AND scopes <@ ARRAY['documents:list', 'documents:render', 'consents:write', 'evidence:read',
                                'evidence:extend', 'customers:erase']::text[])));
