-- Placeholders ({{name}}) in document texts. A version declares them in
-- placeholders: {} for none (every version before this migration), else
-- {"format_version": 1, "items": [...]}. The declaration is written with the
-- draft and freezes when the version is published: oc_guard_version (0001)
-- refuses every UPDATE of a published row, this column included, and the
-- publishing UPDATE is the last one a version takes. The server validates
-- the declaration's shape; the database bounds it.
ALTER TABLE document_versions
    ADD COLUMN placeholders jsonb NOT NULL DEFAULT '{}' CHECK (
        jsonb_typeof(placeholders) = 'object'
        AND (placeholders = '{}'
             OR (jsonb_typeof(placeholders -> 'items') = 'array'
                 AND jsonb_array_length(placeholders -> 'items') BETWEEN 1 AND 30
                 AND placeholders -> 'format_version' = '1')));
