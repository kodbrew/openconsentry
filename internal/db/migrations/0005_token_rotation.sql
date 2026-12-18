-- Rotating a management token: the new token (rotated_to) takes over the
-- workspaces the old one owned, and the old one keeps working until its
-- expires_at (the overlap), reaching them through rotated_to. A token is
-- rotated at most once and its successor is always a new token, so the
-- rotated_to links form chains without cycles; the server follows at most
-- three links.
ALTER TABLE mgmt_tokens
    ADD COLUMN rotated_to uuid REFERENCES mgmt_tokens,
    ADD COLUMN rotated_at timestamptz,
    ADD CHECK (rotated_to IS DISTINCT FROM id),
    ADD CHECK ((rotated_to IS NULL) = (rotated_at IS NULL));
-- Each token succeeds at most one other.
CREATE UNIQUE INDEX mgmt_tokens_rotated_to_idx ON mgmt_tokens (rotated_to) WHERE rotated_to IS NOT NULL;
