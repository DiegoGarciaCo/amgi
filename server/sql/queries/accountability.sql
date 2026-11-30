-- name: UpdateNotificationPrefs :one
UPDATE users SET
    reminders_enabled  = COALESCE(sqlc.narg(reminders_enabled), reminders_enabled),
    reminder_minute    = COALESCE(sqlc.narg(reminder_minute), reminder_minute),
    quiet_start_minute = COALESCE(sqlc.narg(quiet_start_minute), quiet_start_minute),
    quiet_end_minute   = COALESCE(sqlc.narg(quiet_end_minute), quiet_end_minute),
    notify_nudges      = COALESCE(sqlc.narg(notify_nudges), notify_nudges),
    notify_cheers      = COALESCE(sqlc.narg(notify_cheers), notify_cheers),
    notify_group       = COALESCE(sqlc.narg(notify_group), notify_group),
    notify_recap       = COALESCE(sqlc.narg(notify_recap), notify_recap),
    notify_tips        = COALESCE(sqlc.narg(notify_tips), notify_tips)
WHERE id = @id
RETURNING *;

-- name: UpsertDevice :exec
-- A token moves to whoever registered it last (shared or handed-down phones).
INSERT INTO devices (user_id, token, environment) VALUES ($1, $2, $3)
ON CONFLICT (token) DO UPDATE SET user_id = EXCLUDED.user_id, environment = EXCLUDED.environment, last_seen_at = now();

-- name: DeleteUserDevice :exec
DELETE FROM devices WHERE user_id = $1 AND token = $2;

-- name: DeleteDeviceToken :exec
DELETE FROM devices WHERE token = $1;

-- name: ListUserDevices :many
SELECT * FROM devices WHERE user_id = $1 ORDER BY last_seen_at DESC;

-- name: EnqueueNotification :one
INSERT INTO notifications (user_id, kind, title, body, data, dedupe_key, send_after)
VALUES (@user_id, @kind, @title, @body, @data, sqlc.narg(dedupe_key), @send_after)
ON CONFLICT (dedupe_key) DO NOTHING
RETURNING id;

-- name: ClaimDueNotifications :many
-- Locks a batch so two workers never send the same push.
SELECT * FROM notifications
WHERE status = 'pending' AND send_after <= now()
ORDER BY send_after, id
LIMIT @max_rows
FOR UPDATE SKIP LOCKED;

-- name: FinishNotification :exec
UPDATE notifications SET status = @status, last_error = sqlc.narg(last_error),
    attempts = attempts + 1, sent_at = CASE WHEN @status = 'sent' THEN now() ELSE sent_at END
WHERE id = @id;

-- name: RetryNotification :exec
UPDATE notifications SET attempts = attempts + 1, last_error = @last_error, send_after = @send_after
WHERE id = @id;

-- name: InsertActivity :one
INSERT INTO group_activity (group_id, actor_id, target_id, kind, data, dedupe_key)
VALUES (@group_id, sqlc.narg(actor_id), sqlc.narg(target_id), @kind, @data, sqlc.narg(dedupe_key))
ON CONFLICT (dedupe_key) DO NOTHING
RETURNING id;

-- name: GroupFeed :many
SELECT a.id, a.kind, a.data, a.created_at,
       a.actor_id, au.display_name AS actor_name, au.emoji AS actor_emoji,
       a.target_id, tu.display_name AS target_name, tu.emoji AS target_emoji
FROM group_activity a
LEFT JOIN users au ON au.id = a.actor_id
LEFT JOIN users tu ON tu.id = a.target_id
WHERE a.group_id = @group_id AND a.id < @before_id
  AND NOT EXISTS (SELECT 1 FROM user_blocks b WHERE b.blocker_id = @viewer_id
                  AND (b.blocked_id = a.actor_id OR b.blocked_id = a.target_id))
ORDER BY a.id DESC
LIMIT @max_rows;

-- name: CountPairActivity :one
SELECT count(*)::int FROM group_activity
WHERE actor_id = @actor_id AND target_id = @target_id AND kind = @kind AND created_at > @since;

-- name: UserGroupIDs :many
SELECT group_id FROM group_members WHERE user_id = $1;

-- name: SetGroupGoal :one
UPDATE groups SET weekly_goal_reviews = sqlc.narg(goal) WHERE id = @id RETURNING *;

-- name: GroupReviewsBetween :one
SELECT COALESCE(sum(d.reviews), 0)::int
FROM user_days d
JOIN group_members m ON m.user_id = d.user_id AND m.group_id = @group_id
WHERE d.local_day BETWEEN @from_day AND @to_day;

-- name: ReminderCandidates :many
-- People who want reminders and have a phone to get them on.
SELECT u.* FROM users u
WHERE u.reminders_enabled AND EXISTS (SELECT 1 FROM devices d WHERE d.user_id = u.id);

-- name: ListAllGroups :many
SELECT * FROM groups ORDER BY id;

-- name: RecapExists :one
SELECT EXISTS (SELECT 1 FROM group_recaps WHERE group_id = $1 AND week_start = $2);

-- name: InsertRecap :execrows
INSERT INTO group_recaps (group_id, week_start, data) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: LatestRecap :one
SELECT * FROM group_recaps WHERE group_id = $1 ORDER BY week_start DESC LIMIT 1;

-- name: GroupMembersFull :many
SELECT u.*, m.role, m.joined_at FROM group_members m
JOIN users u ON u.id = m.user_id
WHERE m.group_id = $1
ORDER BY m.joined_at;
