# Together API (server/)

Go service that adds study groups to the Amgi fork: accounts, groups,
leaderboards, shared group decks and accountability (streaks, goals, nudges,
push). Postgres is the only store. The layout mirrors
`DiegoGarciaCo/realEstateAutomations`: one `apiCfg` container in
`internal/handlers`, one file per resource, services in their own packages,
sqlc in `internal/database`, goose migrations embedded from `sql/schema`.

Anki itself is **not** reimplemented here. Each person's collection syncs with
Anki's own sync server (`deploy/anki-sync`, compose service `anki-sync`). The
phone sends this API small review events (note GUID, rating, interval) after
each answer; everything social is computed from those.

## Layout

| Path | What |
|---|---|
| `cmd/api` | HTTP API |
| `cmd/worker` | Background loops (push delivery, reminders, recaps, cleanup) |
| `cmd/migrate` | goose runner over the embedded migrations |
| `sql/schema` | goose migrations; sqlc reads them as the schema |
| `sql/queries` | sqlc queries, one file per resource |
| `internal/database` | sqlc output. Never edit by hand: `make generate` |
| `internal/handlers` | `config.go` (Options, apiCfg, New), `routes.go`, `middleware.go`, `responses.go`, `errors.go`, then one file per resource |
| `internal/e2e` | End-to-end tests against real Postgres (`TEST_DATABASE_URL`) |

## Rules

- Handlers stay thin: decode, call a service or one query, respond. Business
  rules live in the service packages so the worker can reuse them.
- Client mistakes return `badRequest`/`notFound`/`forbidden`/`conflict` (messages are
  shown to users); everything else goes through `respondInternalError`.
- Every timestamp is `timestamptz`. A person's study day is a `date` computed by
  the phone with Anki's rollover hour (default 4am) and sent as `local_day`; the
  server's idea of "today" for a person is `dayFor(now, tz, rollover)`.
- Migrations always have a working Down. CI runs up → down-to 0 → up.

## Verify

```bash
go build ./... && go vet ./...
sqlc diff
make test-integration        # TEST_DATABASE_URL must point at a throwaway DB
```

## Phase 1 notes (accounts + groups, branch `together-phase-1`)

- Schema `00002_accounts_groups.sql`: `users` (apple_sub | dev_key, display name, emoji,
  timezone, `day_rollover_hour`), `sessions` (SHA-256 of an opaque `tg_…` token, 180-day
  sliding expiry), `groups` (8-char invite code without 0/O/1/I/L, group timezone),
  `group_members` (owner|member). Caps: 50 members per group, 20 groups per person.
- `internal/auth`: Apple identity tokens verified with stdlib RSA against Apple's JWKS
  (cached; refetched on unknown kid at most once a minute). `appletest` = fake JWKS + minter.
- `internal/accounts`: sign-in (Apple, or dev key when `AUTH_DEV_ENABLED`), token auth,
  profile edits (IANA timezone validated), account deletion (App Store requirement).
- `internal/groups`: owner leaving or deleting their account hands the group to the
  longest-standing member; the last one out deletes it. Non-members get 404, not 403.
- Service errors that users may see are `apperr.*`; handlers map them to statuses.
- Routes: `POST /v1/auth/{apple,dev,signout}`, `GET|PATCH|DELETE /v1/me`,
  `GET|POST /v1/groups`, `POST /v1/groups/join`, `GET|PATCH|DELETE /v1/groups/{id}`,
  `POST /v1/groups/{id}/{leave,invite/rotate}`, `DELETE /v1/groups/{id}/members/{userID}`.

## Phase 2 notes (reviews + leaderboards, branch `together-phase-2`)

- Schema `00003_reviews.sql`: `review_events` (unique `(user_id, client_id)` → uploads are
  idempotent; undo deletes by client_id), `user_days` (per-person daily totals, rebuilt
  from events for every touched day, plus `remaining_due` reported by the phone).
- `InsertReviewEvents` takes the batch as JSON (`jsonb_to_recordset`): sqlc can't type
  multi-array `unnest`. Keep `reviews.dbEvent` and the column list in step.
- `internal/days`: study-day math (rollover), week (Monday) / month starts, streaks.
- `internal/reviews`: `Ingest` validates (rating 1-4, kind, local_day within ±2 days of
  reviewed_at, not in the future, ≤500 per batch, duration clamped to 5 min), rebuilds
  `user_days`, then runs `Hooks` inside the transaction with before/after days and the
  touched cards (Phase 3 card state and Phase 4 activity hang off this).
- "Cleared" = phone reported `remaining_due = 0` and the person reviewed that day.
- `internal/stats`: `Me` (today, streaks, history) and `Leaderboard` (period week|month|all
  in the group's calendar; metric consistency (default: days cleared → days studied →
  reviews) | reviews | time | streak | retention; ties share a rank). Retention needs
  ≥10 review-queue answers. Each member's "today" is their own study day.
- Routes: `POST /v1/reviews`, `GET /v1/me/stats?days=`, `GET /v1/groups/{id}/leaderboard`.

## Phase 3 notes (shared group decks, branch `together-phase-3`)

- Schema `00004_group_decks.sql`: `users.share_struggles` (default true), `user_cards`
  (per-person card state rebuilt from events for touched notes by `decks.CardHook`, a
  `reviews.Hook`), `group_decks` (.apkg on disk in `DECKS_DIR/<id>.apkg`, sha256, version
  bumps per upload), `group_deck_notes` (GUID + plain-text label + card count).
- Words are matched across phones by **note GUID**, which survives .apkg import, so no
  deck-id mapping is needed and subdecks/renames don't matter.
- `internal/decks`: any member adds a deck; the creator or group owner edits, uploads the
  package (raw body, zip magic checked, `DECK_MAX_MB`, atomic rename, 30-minute deadline)
  and the note list (`PUT …/notes`, ≤60k notes, labels stripped of HTML, 16 MB body cap).
  Progress buckets: learning (interval 0), young (1-20), mature (21+).
- Struggling = ≥2 "again" in the window (default 14 days, max 90), or ≥1 on a card already
  lapsed 3+ times. "Strong" = every card of the note at 21+ days: who to ask for a trick.
  Opted-out people are left out of group lists and their own list shows `hidden: true`.
- Routes: `GET|POST /v1/groups/{id}/decks`, `GET|PATCH|DELETE /v1/group-decks/{deckID}`,
  `PUT|GET …/package`, `PUT …/notes`, `GET …/hard-words`, `GET …/members/{userID}/struggling`.

## Phase 4 notes (accountability + push, branch `together-phase-4`)

- Schema `00005_accountability.sql`: notification prefs on `users` (times are minutes after
  local midnight; reminder 20:00, quiet 22:00-08:00; start = end disables quiet hours),
  `groups.weekly_goal_reviews`, `devices` (APNs tokens, sandbox|production), `notifications`
  (push outbox, unique `dedupe_key`), `group_activity` (feed, unique `dedupe_key`),
  `group_recaps`.
- `internal/app` wires the whole graph once (review hooks: `decks.CardHook`, then
  `accountability.ReviewHook`; group join/leave and deck-created hooks). cmd/api, cmd/worker
  and the e2e tests all build from it — add new services there, not in main.
- `internal/push`: APNs token auth (ES256 JWT, raw r||s, reused 40 min), stdlib HTTP/2.
  410 / BadDeviceToken / Unregistered → `ErrUnregistered` → the device row is deleted.
  `pushtest.Fake` verifies the JWT with its own key; tokens starting `dead` get 410.
- `internal/accountability`:
  - `Notify` applies per-kind prefs and quiet hours: reminders and group updates are
    dropped during quiet hours (stale by morning); nudges, cheers and recaps are held
    until quiet hours end. `DeliverDue` claims with `FOR UPDATE SKIP LOCKED`, retries
    with exponential backoff, gives up after 5 attempts; no APNs config → `skipped`.
  - `ReviewHook`: "cleared" feed item; streak milestones (3, 7, 14, 30, …) → feed + push
    to the rest of the group; weekly goal crossed → feed + push once per week.
  - Nudge: only if the target hasn't studied on their own study day; once per pair per day
    (409 if they already studied, 429 if already nudged). Cheer: 🔥👏💪🎉⭐❤️, 5/pair/24h.
  - Group streak = days in a row every member who had joined by then studied; today
    doesn't break it until it's over. Summary lists not-yet-studied members first.
  - Reminders (worker, every 5 min): after the person's reminder time, if they haven't
    studied, once per day, naming groupmates who already did. Skipped between midnight
    and rollover. Recaps (worker, every 10 min): Sunday ≥ 18:00 group time, once per week,
    skipped for a week with no reviews.
- Worker CLI: `worker push-test <user-id>`, `worker recap <group-id>` (prints, sends nothing).
- Routes: `GET|PATCH /v1/me/notifications`, `PUT /v1/me/devices`, `DELETE /v1/me/devices/{token}`,
  `GET /v1/groups/{id}/{summary,feed,recap}`, `PUT /v1/groups/{id}/goal`,
  `POST /v1/groups/{id}/members/{userID}/{nudge,cheer}`.
