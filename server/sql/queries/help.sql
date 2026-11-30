-- Memory tricks, help requests, blocks and reports (Phase 5).

-- name: UpsertTip :one
-- One trick per person per word: posting again edits it (and un-hides nothing:
-- a hidden tip stays hidden until the owner restores it by deleting and reposting).
INSERT INTO deck_tips (group_deck_id, note_guid, author_id, body)
VALUES (@group_deck_id, @note_guid, @author_id, @body)
ON CONFLICT (group_deck_id, note_guid, author_id) DO UPDATE SET body = EXCLUDED.body
RETURNING id, group_deck_id, note_guid, author_id, body, hidden, created_at, updated_at, (xmax = 0)::bool AS inserted;

-- name: GetTip :one
SELECT * FROM deck_tips WHERE id = $1;

-- name: DeleteTip :exec
DELETE FROM deck_tips WHERE id = $1;

-- name: HideTip :exec
UPDATE deck_tips SET hidden = true WHERE id = $1;

-- name: WordTips :many
-- Visible tips for a word, most helpful first, minus anyone the viewer blocked.
SELECT t.id, t.note_guid, t.body, t.created_at, t.updated_at,
       t.author_id, u.display_name AS author_name, u.emoji AS author_emoji,
       (SELECT count(*) FROM tip_votes v WHERE v.tip_id = t.id)::int AS helpful,
       EXISTS (SELECT 1 FROM tip_votes v WHERE v.tip_id = t.id AND v.user_id = @viewer_id) AS i_found_helpful
FROM deck_tips t
JOIN users u ON u.id = t.author_id
WHERE t.group_deck_id = @group_deck_id AND t.note_guid = @note_guid AND NOT t.hidden
  AND NOT EXISTS (SELECT 1 FROM user_blocks b WHERE b.blocker_id = @viewer_id AND b.blocked_id = t.author_id)
ORDER BY helpful DESC, t.created_at;

-- name: TipCounts :many
SELECT t.note_guid, count(*)::int AS tips
FROM deck_tips t
WHERE t.group_deck_id = @group_deck_id AND t.note_guid = ANY(@guids::text[]) AND NOT t.hidden
  AND NOT EXISTS (SELECT 1 FROM user_blocks b WHERE b.blocker_id = @viewer_id AND b.blocked_id = t.author_id)
GROUP BY t.note_guid;

-- name: MyTipGuids :many
SELECT note_guid FROM deck_tips WHERE group_deck_id = @group_deck_id AND author_id = @author_id;

-- name: AddTipVote :exec
INSERT INTO tip_votes (tip_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: RemoveTipVote :exec
DELETE FROM tip_votes WHERE tip_id = $1 AND user_id = $2;

-- name: CountTipVotes :one
SELECT count(*)::int FROM tip_votes WHERE tip_id = $1;

-- name: AddTipReport :execrows
INSERT INTO tip_reports (tip_id, reporter_id, reason) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: CountTipReports :one
SELECT count(*)::int FROM tip_reports WHERE tip_id = $1;

-- name: BlockUser :exec
INSERT INTO user_blocks (blocker_id, blocked_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: UnblockUser :exec
DELETE FROM user_blocks WHERE blocker_id = $1 AND blocked_id = $2;

-- name: ListBlocks :many
SELECT u.id, u.display_name, u.emoji, b.created_at
FROM user_blocks b JOIN users u ON u.id = b.blocked_id
WHERE b.blocker_id = $1
ORDER BY b.created_at DESC;

-- name: IsBlocked :one
SELECT EXISTS (SELECT 1 FROM user_blocks WHERE blocker_id = @blocker_id AND blocked_id = @blocked_id);

-- name: BlockedBy :many
-- Everyone who blocked this person (so their activity doesn't reach those people).
SELECT blocker_id FROM user_blocks WHERE blocked_id = $1;

-- name: CreateHelpRequest :one
INSERT INTO help_requests (group_deck_id, user_id, note_guids, message)
VALUES (@group_deck_id, @user_id, @note_guids::text[], @message)
RETURNING *;

-- name: RecentHelpRequests :one
SELECT count(*)::int FROM help_requests
WHERE group_deck_id = @group_deck_id AND user_id = @user_id AND created_at > @since;

-- name: OpenHelpRequests :many
SELECT h.id, h.user_id, h.note_guids, h.message, h.created_at,
       u.display_name, u.emoji
FROM help_requests h
JOIN users u ON u.id = h.user_id
WHERE h.group_deck_id = @group_deck_id AND h.resolved_at IS NULL AND h.created_at > @since
  AND NOT EXISTS (SELECT 1 FROM user_blocks b WHERE b.blocker_id = @viewer_id AND b.blocked_id = h.user_id)
ORDER BY h.created_at DESC
LIMIT 50;

-- name: GetHelpRequest :one
SELECT * FROM help_requests WHERE id = $1;

-- name: ResolveHelpRequest :exec
UPDATE help_requests SET resolved_at = now() WHERE id = $1 AND resolved_at IS NULL;

-- name: WordStrugglers :many
-- Everyone in the group stuck on one word lately (sharing or not): they get a
-- private push when someone posts a trick for it. Nothing here is shown to others.
SELECT e.user_id
FROM review_events e
JOIN group_members m ON m.group_id = @group_id AND m.user_id = e.user_id
WHERE e.note_guid = @note_guid AND e.reviewed_at >= @since
GROUP BY e.user_id
HAVING count(*) FILTER (WHERE e.rating = 1) >= 2;

-- name: StrongForWords :many
-- Members who know any of these words well (sharing or not): a help request
-- pings them privately.
SELECT DISTINCT q.user_id FROM (
    SELECT uc.user_id, uc.note_guid
    FROM user_cards uc
    JOIN group_members m ON m.group_id = @group_id AND m.user_id = uc.user_id
    WHERE uc.note_guid = ANY(@guids::text[])
    GROUP BY uc.user_id, uc.note_guid
    HAVING min(uc.interval_days) >= 21
) q;
