-- +goose Up

-- Whether others in your groups can see which words you're struggling with.
ALTER TABLE users ADD COLUMN share_struggles boolean NOT NULL DEFAULT true;

-- Each person's state per card, rebuilt from review_events for the cards an
-- upload touches. Joined to group_deck_notes for deck progress.
CREATE TABLE user_cards (
    user_id          uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    note_guid        text NOT NULL,
    card_ord         smallint NOT NULL,
    reviews          integer NOT NULL,
    agains           integer NOT NULL,
    lapses           integer NOT NULL, -- "again" on a card that was in the review queue
    last_rating      smallint NOT NULL,
    interval_days    integer NOT NULL,
    last_reviewed_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, note_guid, card_ord)
);
CREATE INDEX user_cards_note_idx ON user_cards (note_guid);
CREATE INDEX review_events_note_idx ON review_events (note_guid, reviewed_at);

-- A deck the group studies together. The .apkg lives on disk (DECKS_DIR);
-- its note list (GUID + a short label) lives in group_deck_notes.
CREATE TABLE group_decks (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id       uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    name           text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    description    text NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    created_by     uuid REFERENCES users(id) ON DELETE SET NULL,
    note_count     integer NOT NULL DEFAULT 0,
    card_count     integer NOT NULL DEFAULT 0,
    package_size   bigint,
    package_sha256 text,
    version        integer NOT NULL DEFAULT 0, -- bumps on every package upload
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX group_decks_group_idx ON group_decks (group_id);
CREATE TRIGGER group_decks_updated_at BEFORE UPDATE ON group_decks
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE group_deck_notes (
    group_deck_id uuid NOT NULL REFERENCES group_decks(id) ON DELETE CASCADE,
    note_guid     text NOT NULL,
    label         text NOT NULL DEFAULT '',  -- the note's sort field, plain text
    card_count    smallint NOT NULL DEFAULT 1,
    PRIMARY KEY (group_deck_id, note_guid)
);
CREATE INDEX group_deck_notes_guid_idx ON group_deck_notes (note_guid);

-- +goose Down
DROP TABLE group_deck_notes;
DROP TABLE group_decks;
DROP INDEX review_events_note_idx;
DROP TABLE user_cards;
ALTER TABLE users DROP COLUMN share_struggles;
