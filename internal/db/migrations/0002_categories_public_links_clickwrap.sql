-- Document categories. "consent" needs an explicit decision (explicit consent,
-- marketing); "contract" (terms of use, a sales contract) and "notice" (a
-- privacy notice, acknowledged rather than consented to) may be accepted with
-- clickwrap. Existing documents stay "consent" until an administrator saves a
-- category, which sets category_confirmed_at.
ALTER TABLE documents
    ADD COLUMN category text NOT NULL DEFAULT 'consent' CHECK (category IN ('consent', 'contract', 'notice')),
    ADD COLUMN category_confirmed_at timestamptz;

-- Public document pages at /doc/{workspace slug}/{public slug}. public_slug
-- has the shape of a workspace slug and is unique within the workspace; it is
-- set when the page is first turned on and kept while it is off.
-- public_enabled is the switch. A changed slug breaks the old address.
ALTER TABLE documents
    ADD COLUMN public_slug text CHECK (public_slug ~ '^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$'),
    ADD COLUMN public_enabled boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT documents_public_slug_unique UNIQUE (workspace_id, public_slug),
    ADD CONSTRAINT documents_public_enabled_slug CHECK (NOT public_enabled OR public_slug IS NOT NULL);

-- /doc/assets/ serves the pages' stylesheet and fonts, so no workspace may be
-- called "assets".
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM workspaces WHERE slug = 'assets') THEN
        RAISE EXCEPTION 'a workspace has the slug "assets", which public document pages need for their files; '
            'rename it before upgrading';
    END IF;
END $$;
ALTER TABLE workspaces ADD CONSTRAINT workspaces_slug_not_reserved CHECK (slug <> 'assets');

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
