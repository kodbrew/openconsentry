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
