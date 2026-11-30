-- +goose Up

-- Privacy first: word-level sharing (which words you know and struggle with)
-- is now opt-in for new accounts. Stats (streaks, reviews, progress counts)
-- are still shared with your groups; card text never is unless you opt in or
-- post it yourself (a memory trick, a help request).
ALTER TABLE users ALTER COLUMN share_struggles SET DEFAULT false;
-- Pushes for memory tricks on your words and help requests you could answer.
ALTER TABLE users ADD COLUMN notify_tips boolean NOT NULL DEFAULT true;

-- Pace check: when each card was first seen.
ALTER TABLE user_cards ADD COLUMN first_reviewed_at timestamptz;
UPDATE user_cards uc SET first_reviewed_at = COALESCE(
    (SELECT min(e.reviewed_at) FROM review_events e
     WHERE e.user_id = uc.user_id AND e.note_guid = uc.note_guid AND e.card_ord = uc.card_ord),
    uc.last_reviewed_at);
ALTER TABLE user_cards ALTER COLUMN first_reviewed_at SET NOT NULL;
CREATE INDEX user_cards_first_seen_idx ON user_cards (user_id, first_reviewed_at);

-- An optional "finish by" date for the whole group.
ALTER TABLE group_decks ADD COLUMN target_date date;

-- Deck updates: which version of the package each member has imported.
CREATE TABLE group_deck_installs (
    group_deck_id uuid NOT NULL REFERENCES group_decks(id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    version       integer NOT NULL CHECK (version > 0),
    installed_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_deck_id, user_id)
);

-- Memory tricks: one per person per word (posting again edits it).
CREATE TABLE deck_tips (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    group_deck_id uuid NOT NULL REFERENCES group_decks(id) ON DELETE CASCADE,
    note_guid     text NOT NULL,
    author_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body          text NOT NULL CHECK (length(body) BETWEEN 1 AND 500),
    hidden        boolean NOT NULL DEFAULT false, -- reported enough times, or removed by the group owner
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (group_deck_id, note_guid, author_id)
);
CREATE INDEX deck_tips_word_idx ON deck_tips (group_deck_id, note_guid);
CREATE TRIGGER deck_tips_updated_at BEFORE UPDATE ON deck_tips
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE tip_votes (
    tip_id     uuid NOT NULL REFERENCES deck_tips(id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tip_id, user_id)
);

CREATE TABLE tip_reports (
    tip_id      uuid NOT NULL REFERENCES deck_tips(id) ON DELETE CASCADE,
    reporter_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reason      text NOT NULL DEFAULT '' CHECK (length(reason) <= 300),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tip_id, reporter_id)
);

-- Blocking hides the blocked person's tips, help requests and feed items from
-- the blocker, and stops their nudges and cheers.
CREATE TABLE user_blocks (
    blocker_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    blocked_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (blocker_id, blocked_id),
    CHECK (blocker_id <> blocked_id)
);
CREATE INDEX user_blocks_blocked_idx ON user_blocks (blocked_id);

-- "Help me with these": a member shares the words they're stuck on.
CREATE TABLE help_requests (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    group_deck_id uuid NOT NULL REFERENCES group_decks(id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    note_guids    text[] NOT NULL CHECK (cardinality(note_guids) BETWEEN 1 AND 20),
    message       text NOT NULL DEFAULT '' CHECK (length(message) <= 300),
    created_at    timestamptz NOT NULL DEFAULT now(),
    resolved_at   timestamptz
);
CREATE INDEX help_requests_deck_idx ON help_requests (group_deck_id, created_at DESC);

ALTER TABLE group_activity DROP CONSTRAINT group_activity_kind_check;
ALTER TABLE group_activity ADD CONSTRAINT group_activity_kind_check CHECK (kind IN (
    'joined', 'left', 'cleared', 'streak', 'nudge', 'cheer', 'goal_reached', 'deck_added', 'recap',
    'deck_updated', 'tip', 'help_request'));

-- +goose Down
DELETE FROM group_activity WHERE kind IN ('deck_updated', 'tip', 'help_request');
ALTER TABLE group_activity DROP CONSTRAINT group_activity_kind_check;
ALTER TABLE group_activity ADD CONSTRAINT group_activity_kind_check CHECK (kind IN (
    'joined', 'left', 'cleared', 'streak', 'nudge', 'cheer', 'goal_reached', 'deck_added', 'recap'));
DROP TABLE help_requests;
DROP TABLE user_blocks;
DROP TABLE tip_reports;
DROP TABLE tip_votes;
DROP TABLE deck_tips;
DROP TABLE group_deck_installs;
ALTER TABLE group_decks DROP COLUMN target_date;
DROP INDEX user_cards_first_seen_idx;
ALTER TABLE user_cards DROP COLUMN first_reviewed_at;
ALTER TABLE users DROP COLUMN notify_tips;
ALTER TABLE users ALTER COLUMN share_struggles SET DEFAULT true;
