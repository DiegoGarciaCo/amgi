-- +goose Up

-- One row per answer on someone's phone. The app keeps an outbox and uploads
-- batches; client_id makes uploads idempotent, and undo deletes by client_id.
CREATE TABLE review_events (
    id            bigserial PRIMARY KEY,
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    client_id     uuid NOT NULL,
    reviewed_at   timestamptz NOT NULL,
    -- The study day on the phone (Anki rollover applied), not a UTC date.
    local_day     date NOT NULL,
    note_guid     text NOT NULL CHECK (length(note_guid) BETWEEN 1 AND 64),
    card_ord      smallint NOT NULL DEFAULT 0 CHECK (card_ord >= 0),
    deck_id       bigint NOT NULL DEFAULT 0,      -- local Anki deck id (informational)
    rating        smallint NOT NULL CHECK (rating BETWEEN 1 AND 4), -- again, hard, good, easy
    -- The card's queue before the answer.
    kind          text NOT NULL CHECK (kind IN ('new', 'learning', 'review', 'relearning')),
    duration_ms   integer NOT NULL DEFAULT 0 CHECK (duration_ms BETWEEN 0 AND 3600000),
    -- The interval after the answer; 0 while still in (re)learning steps.
    interval_days integer NOT NULL DEFAULT 0 CHECK (interval_days >= 0),
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, client_id)
);
CREATE INDEX review_events_user_day_idx ON review_events (user_id, local_day);

-- Per-person daily totals, rebuilt from review_events for every day a batch touches.
CREATE TABLE user_days (
    user_id         uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    local_day       date NOT NULL,
    reviews         integer NOT NULL DEFAULT 0,
    new_cards       integer NOT NULL DEFAULT 0,
    again           integer NOT NULL DEFAULT 0,
    -- Answers on cards in the review queue, and how many of those were "again":
    -- retention = 1 - review_again / review_answers.
    review_answers  integer NOT NULL DEFAULT 0,
    review_again    integer NOT NULL DEFAULT 0,
    study_ms        bigint  NOT NULL DEFAULT 0,
    -- Reviews + learning cards still due, as last reported by the phone. NULL = unknown.
    remaining_due   integer CHECK (remaining_due >= 0),
    due_reported_at timestamptz,
    PRIMARY KEY (user_id, local_day)
);

-- +goose Down
DROP TABLE user_days;
DROP TABLE review_events;
