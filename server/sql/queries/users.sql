-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByAppleSub :one
SELECT * FROM users WHERE apple_sub = $1;

-- name: GetUserByDevKey :one
SELECT * FROM users WHERE dev_key = $1;

-- name: CreateUser :one
INSERT INTO users (apple_sub, dev_key, display_name, emoji, timezone, day_rollover_hour)
VALUES (sqlc.narg(apple_sub), sqlc.narg(dev_key), @display_name, @emoji, @timezone, @day_rollover_hour)
RETURNING *;

-- name: UpdateUser :one
-- Only the fields that are set change.
UPDATE users SET
    display_name      = COALESCE(sqlc.narg(display_name), display_name),
    emoji             = COALESCE(sqlc.narg(emoji), emoji),
    timezone          = COALESCE(sqlc.narg(timezone), timezone),
    day_rollover_hour = COALESCE(sqlc.narg(day_rollover_hour), day_rollover_hour)
WHERE id = @id
RETURNING *;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = $1;

-- name: CreateSession :one
INSERT INTO sessions (user_id, token_hash, device_name, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: SessionUser :one
SELECT u.* FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now();

-- name: TouchSession :exec
-- Sliding expiry, written at most once an hour per session.
UPDATE sessions SET last_used_at = now(), expires_at = now() + @extend::interval
WHERE token_hash = @token_hash AND last_used_at < now() - interval '1 hour';

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at < now();

-- name: AcceptTerms :one
UPDATE users SET terms_accepted_at = COALESCE(terms_accepted_at, now()) WHERE id = $1 RETURNING *;
