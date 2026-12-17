-- How the SDKs' consent screens look in this workspace: theme tokens for the
-- light and dark modes, the corner radius and a font family name. Every key
-- is optional; an unset key falls back to the SDK's default, and a value set
-- in the app's code wins over this one. The server validates the shape.
ALTER TABLE workspaces
    ADD COLUMN appearance jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(appearance) = 'object');

-- Whether the gate's reader asks the customer to scroll to the end of each
-- document before the checkbox unlocks. The app may override it per screen.
ALTER TABLE gates
    ADD COLUMN require_scroll_to_end boolean NOT NULL DEFAULT false;

-- Scrolling, when the application reported it with the presentation:
-- document_scrolled_to_end says whether the customer reached the end of this
-- event's document (only when the request listed scrolled_documents), and
-- scroll_required whether the screen asked for it. Events recorded without
-- them keep NULL here and their canonical form, so their hashes, as they were.
ALTER TABLE consent_events
    ADD COLUMN document_scrolled_to_end boolean,
    ADD COLUMN scroll_required boolean,
    ADD CONSTRAINT consent_events_scroll CHECK (
        (presentation_method <> '' OR (document_scrolled_to_end IS NULL AND scroll_required IS NULL))
        AND (document_scrolled_to_end IS NOT TRUE OR document_opened IS TRUE));
