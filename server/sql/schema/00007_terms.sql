-- +goose Up

-- When the person agreed to the terms and community guidelines (required by
-- App Review for apps with user content). NULL = not yet; they're asked in the app.
ALTER TABLE users ADD COLUMN terms_accepted_at timestamptz;

-- +goose Down
ALTER TABLE users DROP COLUMN terms_accepted_at;
