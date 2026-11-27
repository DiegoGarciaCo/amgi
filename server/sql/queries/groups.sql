-- name: CreateGroup :one
INSERT INTO groups (name, emoji, owner_id, invite_code, timezone)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetGroup :one
SELECT * FROM groups WHERE id = $1;

-- name: GetGroupByInviteCode :one
SELECT * FROM groups WHERE invite_code = $1;

-- name: UpdateGroup :one
UPDATE groups SET
    name  = COALESCE(sqlc.narg(name), name),
    emoji = COALESCE(sqlc.narg(emoji), emoji)
WHERE id = @id
RETURNING *;

-- name: SetGroupInviteCode :one
UPDATE groups SET invite_code = $2 WHERE id = $1 RETURNING *;

-- name: SetGroupOwner :exec
UPDATE groups SET owner_id = $2 WHERE id = $1;

-- name: DeleteGroup :exec
DELETE FROM groups WHERE id = $1;

-- name: ListUserGroups :many
SELECT g.*, m.role,
       (SELECT count(*) FROM group_members x WHERE x.group_id = g.id)::int AS member_count
FROM groups g
JOIN group_members m ON m.group_id = g.id AND m.user_id = $1
ORDER BY g.created_at;

-- name: OwnedGroups :many
SELECT * FROM groups WHERE owner_id = $1 FOR UPDATE;

-- name: AddGroupMember :exec
INSERT INTO group_members (group_id, user_id, role) VALUES ($1, $2, $3)
ON CONFLICT (group_id, user_id) DO NOTHING;

-- name: GetGroupMember :one
SELECT * FROM group_members WHERE group_id = $1 AND user_id = $2;

-- name: RemoveGroupMember :execrows
DELETE FROM group_members WHERE group_id = $1 AND user_id = $2;

-- name: SetMemberRole :exec
UPDATE group_members SET role = $3 WHERE group_id = $1 AND user_id = $2;

-- name: CountGroupMembers :one
SELECT count(*)::int FROM group_members WHERE group_id = $1;

-- name: ListGroupMembers :many
SELECT u.id, u.display_name, u.emoji, u.timezone, u.day_rollover_hour, m.role, m.joined_at
FROM group_members m
JOIN users u ON u.id = m.user_id
WHERE m.group_id = $1
ORDER BY m.joined_at, u.display_name;

-- name: NextOwnerCandidate :one
-- The longest-standing member other than the leaving one.
SELECT user_id FROM group_members
WHERE group_id = $1 AND user_id <> $2
ORDER BY joined_at, user_id
LIMIT 1;
