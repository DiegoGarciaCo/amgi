-- name: DeleteUserCards :exec
DELETE FROM user_cards WHERE user_id = @user_id AND note_guid = ANY(@guids::text[]);

-- name: RebuildUserCards :exec
-- Card state for the given notes, from that person's events (latest answer wins).
INSERT INTO user_cards (user_id, note_guid, card_ord, reviews, agains, lapses, last_rating, interval_days, last_reviewed_at, first_reviewed_at)
SELECT e.user_id, e.note_guid, e.card_ord,
       count(*)::int,
       count(*) FILTER (WHERE e.rating = 1)::int,
       count(*) FILTER (WHERE e.rating = 1 AND e.kind = 'review')::int,
       (array_agg(e.rating ORDER BY e.reviewed_at DESC, e.id DESC))[1]::smallint,
       (array_agg(e.interval_days ORDER BY e.reviewed_at DESC, e.id DESC))[1]::int,
       max(e.reviewed_at)::timestamptz,
       min(e.reviewed_at)::timestamptz
FROM review_events e
WHERE e.user_id = @user_id AND e.note_guid = ANY(@guids::text[])
GROUP BY e.user_id, e.note_guid, e.card_ord;

-- name: CreateGroupDeck :one
INSERT INTO group_decks (group_id, name, description, created_by)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetGroupDeck :one
SELECT * FROM group_decks WHERE id = $1;

-- name: ListGroupDecks :many
SELECT d.*,
       (SELECT count(*) FROM user_cards uc
        JOIN group_deck_notes n ON n.group_deck_id = d.id AND n.note_guid = uc.note_guid
        WHERE uc.user_id = @user_id)::int AS my_seen_cards,
       COALESCE((SELECT i.version FROM group_deck_installs i
        WHERE i.group_deck_id = d.id AND i.user_id = @user_id), 0)::int AS my_installed_version
FROM group_decks d
WHERE d.group_id = @group_id
ORDER BY d.created_at;

-- name: UpdateGroupDeck :one
UPDATE group_decks SET
    name        = COALESCE(sqlc.narg(name), name),
    description = COALESCE(sqlc.narg(description), description)
WHERE id = @id
RETURNING *;

-- name: SetGroupDeckPackage :one
UPDATE group_decks SET package_size = $2, package_sha256 = $3, version = version + 1
WHERE id = $1
RETURNING *;

-- name: DeleteGroupDeck :exec
DELETE FROM group_decks WHERE id = $1;

-- name: ClearDeckNotes :exec
DELETE FROM group_deck_notes WHERE group_deck_id = $1;

-- name: InsertDeckNotes :execrows
INSERT INTO group_deck_notes (group_deck_id, note_guid, label, card_count)
SELECT @deck_id::uuid, n.guid, n.label, n.cards
FROM jsonb_to_recordset(@notes::jsonb) AS n(guid text, label text, cards smallint)
ON CONFLICT (group_deck_id, note_guid) DO UPDATE SET label = EXCLUDED.label, card_count = EXCLUDED.card_count;

-- name: SetDeckCounts :one
UPDATE group_decks d SET note_count = c.notes, card_count = c.cards
FROM (SELECT count(*)::int AS notes, COALESCE(sum(gn.card_count), 0)::int AS cards
      FROM group_deck_notes gn WHERE gn.group_deck_id = @id::uuid) c
WHERE d.id = @id::uuid
RETURNING d.*;

-- name: DeckProgress :many
-- Per member: cards seen in this deck, split by how well they're known.
SELECT m.user_id,
       count(uc.note_guid)::int AS seen,
       count(uc.note_guid) FILTER (WHERE uc.interval_days = 0)::int AS learning,
       count(uc.note_guid) FILTER (WHERE uc.interval_days BETWEEN 1 AND 20)::int AS young,
       count(uc.note_guid) FILTER (WHERE uc.interval_days >= 21)::int AS mature,
       COALESCE(sum(uc.lapses), 0)::int AS lapses
FROM group_members m
LEFT JOIN (user_cards uc JOIN group_deck_notes n ON n.group_deck_id = @group_deck_id AND n.note_guid = uc.note_guid)
       ON uc.user_id = m.user_id
WHERE m.group_id = @group_id
GROUP BY m.user_id;

-- name: DeckRecentActivity :many
-- Per member: answers and agains on this deck since a time.
SELECT e.user_id, count(*)::int AS reviews, count(*) FILTER (WHERE e.rating = 1)::int AS agains
FROM review_events e
JOIN group_deck_notes n ON n.group_deck_id = @group_deck_id AND n.note_guid = e.note_guid
JOIN group_members m ON m.group_id = @group_id AND m.user_id = e.user_id
WHERE e.reviewed_at >= @since
GROUP BY e.user_id;

-- name: DeckStruggles :many
-- Who is struggling with which word lately: at least 2 "again"s in the window,
-- or 1 on a card already forgotten 3+ times. People who opted out are skipped
-- unless it's the viewer looking at themselves (@only_user).
WITH recent AS (
    SELECT e.user_id, e.note_guid,
           count(*)::int AS reviews,
           count(*) FILTER (WHERE e.rating = 1)::int AS agains
    FROM review_events e
    JOIN group_deck_notes n ON n.group_deck_id = @group_deck_id AND n.note_guid = e.note_guid
    JOIN group_members m ON m.group_id = @group_id AND m.user_id = e.user_id
    JOIN users u ON u.id = e.user_id
    WHERE e.reviewed_at >= @since
      AND (sqlc.narg(only_user)::uuid IS NULL OR e.user_id = sqlc.narg(only_user)::uuid)
      AND (u.share_struggles OR e.user_id = sqlc.narg(only_user)::uuid)
    GROUP BY e.user_id, e.note_guid
)
SELECT r.user_id, r.note_guid, r.reviews, r.agains,
       COALESCE(max(uc.lapses), 0)::int AS lapses,
       COALESCE(min(uc.interval_days), 0)::int AS interval_days,
       n.label
FROM recent r
JOIN group_deck_notes n ON n.group_deck_id = @group_deck_id AND n.note_guid = r.note_guid
LEFT JOIN user_cards uc ON uc.user_id = r.user_id AND uc.note_guid = r.note_guid
GROUP BY r.user_id, r.note_guid, r.reviews, r.agains, n.label
HAVING r.agains >= 2 OR (r.agains >= 1 AND COALESCE(max(uc.lapses), 0) >= 3)
ORDER BY r.agains DESC, lapses DESC;

-- name: StrongMembers :many
-- Members who know these words well (every card of the note at 21+ days): the
-- people to ask for a memory trick. Word-level sharing is opt-in, so only
-- people who share are listed.
SELECT uc.user_id, uc.note_guid
FROM user_cards uc
JOIN group_members m ON m.group_id = @group_id AND m.user_id = uc.user_id
JOIN users u ON u.id = uc.user_id AND u.share_struggles
WHERE uc.note_guid = ANY(@guids::text[])
GROUP BY uc.user_id, uc.note_guid
HAVING min(uc.interval_days) >= 21;

-- name: SetShareStruggles :one
UPDATE users SET share_struggles = $2 WHERE id = $1 RETURNING *;

-- name: DeckPace :many
-- Per member: cards seen in this deck, and how many of those were first seen since @since.
SELECT m.user_id,
       count(uc.note_guid)::int AS seen,
       count(uc.note_guid) FILTER (WHERE uc.first_reviewed_at >= @since)::int AS new_since
FROM group_members m
LEFT JOIN (user_cards uc JOIN group_deck_notes n ON n.group_deck_id = @group_deck_id AND n.note_guid = uc.note_guid)
       ON uc.user_id = m.user_id
WHERE m.group_id = @group_id
GROUP BY m.user_id;

-- name: SetDeckTarget :one
UPDATE group_decks SET target_date = sqlc.narg(target_date) WHERE id = @id RETURNING *;

-- name: UpsertInstall :exec
INSERT INTO group_deck_installs (group_deck_id, user_id, version) VALUES ($1, $2, $3)
ON CONFLICT (group_deck_id, user_id) DO UPDATE SET version = EXCLUDED.version, installed_at = now();

-- name: DeckInstalls :many
SELECT user_id, version FROM group_deck_installs WHERE group_deck_id = $1;

-- name: MyStrongNotes :many
-- The viewer's own well-known words among these notes (no sharing check: it's their data).
SELECT note_guid FROM user_cards
WHERE user_id = @user_id AND note_guid = ANY(@guids::text[])
GROUP BY note_guid
HAVING min(interval_days) >= 21;

-- name: DeckNoteLabels :many
SELECT note_guid, label FROM group_deck_notes
WHERE group_deck_id = @group_deck_id AND note_guid = ANY(@guids::text[]);
