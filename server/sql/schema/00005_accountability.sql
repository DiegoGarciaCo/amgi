-- +goose Up

-- Notification preferences. Times are minutes after local midnight.
ALTER TABLE users
    ADD COLUMN reminders_enabled  boolean  NOT NULL DEFAULT true,
    ADD COLUMN reminder_minute    smallint NOT NULL DEFAULT 1200 CHECK (reminder_minute BETWEEN 0 AND 1439), -- 20:00
    ADD COLUMN quiet_start_minute smallint NOT NULL DEFAULT 1320 CHECK (quiet_start_minute BETWEEN 0 AND 1439), -- 22:00
    ADD COLUMN quiet_end_minute   smallint NOT NULL DEFAULT 480  CHECK (quiet_end_minute BETWEEN 0 AND 1439),  -- 08:00
    ADD COLUMN notify_nudges      boolean  NOT NULL DEFAULT true,
    ADD COLUMN notify_cheers      boolean  NOT NULL DEFAULT true,
    ADD COLUMN notify_group       boolean  NOT NULL DEFAULT true, -- friends' streaks, goal reached
    ADD COLUMN notify_recap       boolean  NOT NULL DEFAULT true;

-- Weekly group goal: total reviews by everyone, Monday-Sunday in the group's calendar.
ALTER TABLE groups ADD COLUMN weekly_goal_reviews integer CHECK (weekly_goal_reviews > 0);

-- APNs device tokens.
CREATE TABLE devices (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token        text NOT NULL UNIQUE CHECK (length(token) BETWEEN 32 AND 200),
    environment  text NOT NULL DEFAULT 'production' CHECK (environment IN ('sandbox', 'production')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX devices_user_idx ON devices (user_id);

-- Push outbox. The worker delivers rows whose send_after has passed.
CREATE TABLE notifications (
    id         bigserial PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind       text NOT NULL,
    title      text NOT NULL,
    body       text NOT NULL,
    data       jsonb NOT NULL DEFAULT '{}',
    -- One notification per key, ever (e.g. reminder:<user>:<day>).
    dedupe_key text UNIQUE,
    send_after timestamptz NOT NULL DEFAULT now(),
    status     text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'skipped', 'failed')),
    attempts   integer NOT NULL DEFAULT 0,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz
);
CREATE INDEX notifications_due_idx ON notifications (send_after) WHERE status = 'pending';

-- What happened in a group, newest first in the feed.
CREATE TABLE group_activity (
    id         bigserial PRIMARY KEY,
    group_id   uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    actor_id   uuid REFERENCES users(id) ON DELETE CASCADE,
    target_id  uuid REFERENCES users(id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('joined', 'left', 'cleared', 'streak', 'nudge', 'cheer',
                                             'goal_reached', 'deck_added', 'recap')),
    data       jsonb NOT NULL DEFAULT '{}',
    dedupe_key text UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX group_activity_feed_idx ON group_activity (group_id, id DESC);
CREATE INDEX group_activity_pair_idx ON group_activity (actor_id, target_id, kind, created_at);

CREATE TABLE group_recaps (
    group_id   uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    week_start date NOT NULL,
    data       jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, week_start)
);

-- +goose Down
DROP TABLE group_recaps;
DROP TABLE group_activity;
DROP TABLE notifications;
DROP TABLE devices;
ALTER TABLE groups DROP COLUMN weekly_goal_reviews;
ALTER TABLE users
    DROP COLUMN reminders_enabled, DROP COLUMN reminder_minute, DROP COLUMN quiet_start_minute,
    DROP COLUMN quiet_end_minute, DROP COLUMN notify_nudges, DROP COLUMN notify_cheers,
    DROP COLUMN notify_group, DROP COLUMN notify_recap;
