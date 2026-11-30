-- name: InsertReviewEvents :many
-- Idempotent: an event already uploaded (same client_id) is skipped. The batch
-- arrives as a JSON array (reviews.Event) so one statement inserts it all.
INSERT INTO review_events (user_id, client_id, reviewed_at, local_day, note_guid, card_ord, deck_id,
                           rating, kind, duration_ms, interval_days)
SELECT @user_id::uuid, e.client_id, e.reviewed_at, e.local_day, e.note_guid, e.card_ord, e.deck_id,
       e.rating, e.kind, e.duration_ms, e.interval_days
FROM jsonb_to_recordset(@events::jsonb)
     AS e(client_id uuid, reviewed_at timestamptz, local_day date, note_guid text, card_ord smallint,
          deck_id bigint, rating smallint, kind text, duration_ms integer, interval_days integer)
ON CONFLICT (user_id, client_id) DO NOTHING
RETURNING local_day, note_guid, card_ord;

-- name: DeleteReviewEvents :many
-- Undo on the phone removes the answer here too.
DELETE FROM review_events
WHERE user_id = @user_id AND client_id = ANY(@client_ids::uuid[])
RETURNING local_day, note_guid, card_ord;

-- name: RefreshUserDays :exec
-- Recomputes the totals for the given days from the events (a day whose events
-- were all undone goes back to zero). remaining_due is kept.
INSERT INTO user_days AS d (user_id, local_day, reviews, new_cards, again, review_answers, review_again, study_ms)
SELECT @user_id, day.local_day,
       count(e.id)::int,
       count(e.id) FILTER (WHERE e.kind = 'new')::int,
       count(e.id) FILTER (WHERE e.rating = 1)::int,
       count(e.id) FILTER (WHERE e.kind = 'review')::int,
       count(e.id) FILTER (WHERE e.kind = 'review' AND e.rating = 1)::int,
       COALESCE(sum(e.duration_ms), 0)::bigint
FROM unnest(@days::date[]) AS day(local_day)
LEFT JOIN review_events e ON e.user_id = @user_id AND e.local_day = day.local_day
GROUP BY day.local_day
ON CONFLICT (user_id, local_day) DO UPDATE SET
    reviews = EXCLUDED.reviews, new_cards = EXCLUDED.new_cards, again = EXCLUDED.again,
    review_answers = EXCLUDED.review_answers, review_again = EXCLUDED.review_again,
    study_ms = EXCLUDED.study_ms;

-- name: SetRemainingDue :exec
INSERT INTO user_days (user_id, local_day, remaining_due, due_reported_at)
VALUES (@user_id, @local_day, @remaining_due, now())
ON CONFLICT (user_id, local_day) DO UPDATE SET
    remaining_due = EXCLUDED.remaining_due, due_reported_at = EXCLUDED.due_reported_at;

-- name: GetUserDays :many
SELECT * FROM user_days
WHERE user_id = @user_id AND local_day = ANY(@days::date[]);

-- name: UserDaysBetween :many
SELECT * FROM user_days
WHERE user_id = @user_id AND local_day BETWEEN @from_day AND @to_day
ORDER BY local_day;

-- name: UserStudiedDays :many
-- Days with at least one review, newest first (streaks).
SELECT local_day FROM user_days
WHERE user_id = @user_id AND reviews > 0 AND local_day >= @since
ORDER BY local_day DESC;

-- name: GroupMemberDays :many
-- Every member's daily totals in a window, for leaderboards.
SELECT d.* FROM user_days d
JOIN group_members m ON m.user_id = d.user_id AND m.group_id = @group_id
WHERE d.local_day BETWEEN @from_day AND @to_day
ORDER BY d.user_id, d.local_day;

-- name: GroupStudiedDays :many
-- Every member's studied days since a date, newest first (streaks).
SELECT d.user_id, d.local_day FROM user_days d
JOIN group_members m ON m.user_id = d.user_id AND m.group_id = @group_id
WHERE d.reviews > 0 AND d.local_day >= @since
ORDER BY d.user_id, d.local_day DESC;
