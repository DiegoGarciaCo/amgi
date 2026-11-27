-- +goose Up

-- People. Signing in with Apple sets apple_sub; dev_key is for the simulator and
-- tests (only accepted when AUTH_DEV_ENABLED=true).
CREATE TABLE users (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    apple_sub         text UNIQUE,
    dev_key           text UNIQUE,
    display_name      text NOT NULL CHECK (length(display_name) BETWEEN 1 AND 40),
    emoji             text NOT NULL DEFAULT '🙂' CHECK (length(emoji) BETWEEN 1 AND 16),
    timezone          text NOT NULL DEFAULT 'America/Chicago',
    -- Anki's "next day starts at" hour; a study day runs rollover → rollover.
    day_rollover_hour smallint NOT NULL DEFAULT 4 CHECK (day_rollover_hour BETWEEN 0 AND 23),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CHECK (apple_sub IS NOT NULL OR dev_key IS NOT NULL)
);
CREATE TRIGGER users_updated_at BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Opaque bearer tokens; only a SHA-256 of the token is stored.
CREATE TABLE sessions (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   bytea NOT NULL UNIQUE,
    device_name  text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE TABLE groups (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    emoji       text NOT NULL DEFAULT '📚' CHECK (length(emoji) BETWEEN 1 AND 16),
    -- Ownership moves to the longest-standing member when the owner leaves or
    -- deletes their account (groups.Service does this before the delete).
    owner_id    uuid NOT NULL REFERENCES users(id),
    invite_code text NOT NULL UNIQUE,
    -- The group's calendar (weeks, recaps) runs in this zone: the creator's at creation.
    timezone    text NOT NULL DEFAULT 'America/Chicago',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER groups_updated_at BEFORE UPDATE ON groups
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE group_members (
    group_id  uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    user_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role      text NOT NULL DEFAULT 'member' CHECK (role IN ('owner', 'member')),
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX group_members_user_idx ON group_members (user_id);

-- +goose Down
DROP TABLE group_members;
DROP TABLE groups;
DROP TABLE sessions;
DROP TABLE users;
