-- Document categories. "consent" needs an explicit decision (explicit consent,
-- marketing); "contract" (terms of use, a sales contract) and "notice" (a
-- privacy notice, acknowledged rather than consented to) may be accepted with
-- clickwrap. Existing documents stay "consent" until an administrator saves a
-- category, which sets category_confirmed_at.
ALTER TABLE documents
    ADD COLUMN category text NOT NULL DEFAULT 'consent' CHECK (category IN ('consent', 'contract', 'notice')),
    ADD COLUMN category_confirmed_at timestamptz;

-- Public document pages. public_id is NULL while the page is off; turning it
-- on, or making a new link, stores a fresh random id, so an old link stops
-- working at once.
ALTER TABLE documents
    ADD COLUMN public_id text UNIQUE CHECK (public_id ~ '^d_[a-z2-7]{16}$');

-- How a decision was presented, when the application said so with the
-- request: explicitly, or as clickwrap (accepted by the button that completes
-- an action, such as "Buy"). Events recorded without it keep these empty, and
-- their canonical form, so their hashes, stay as they were.
ALTER TABLE consent_events
    ADD COLUMN presentation_method text NOT NULL DEFAULT '' CHECK (presentation_method IN ('', 'explicit', 'clickwrap')),
    ADD COLUMN action_label text NOT NULL DEFAULT '' CHECK (char_length(action_label) <= 80),
    ADD COLUMN surface text NOT NULL DEFAULT '' CHECK (surface ~ '^[a-z0-9_-]{0,40}$'),
    ADD COLUMN links_shown boolean,
    ADD COLUMN document_opened boolean,
    ADD CONSTRAINT consent_events_presentation CHECK (
        CASE WHEN presentation_method = ''
            THEN action_label = '' AND surface = '' AND links_shown IS NULL AND document_opened IS NULL
            ELSE links_shown IS NOT NULL AND document_opened IS NOT NULL
        END
        AND (presentation_method <> 'clickwrap' OR (action = 'accepted' AND action_label <> '')));
