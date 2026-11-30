# Together: study groups for this Amgi fork

Friends study the same decks, see each other's progress, keep each other
accountable and help with the words someone keeps missing.

- Server: `server/` (Go + Postgres, goose, sqlc). Setup: `server/README.md`.
  Engineering notes per phase: `server/AGENTS.md`.
- App: `AmgiFeatures/Sources/TogetherKit` (client, outbox) and
  `AmgiFeatures/Sources/GroupsFeature` (the Groups tab).

## Phases

| Phase | What | Branch | Status |
|---|---|---|---|
| 0 | Server scaffold, Docker stack (Postgres, API, worker, Anki sync server, Cloudflare Tunnel), bundle IDs | `together-phase-0` | Server done, tested |
| 1 | Sign in with Apple, groups, invite codes, account deletion | `together-phase-1` | Server done, tested |
| 2 | Review upload (outbox), streaks, leaderboards (consistency first) | `together-phase-2` | Server done, tested |
| 3 | Shared group decks, progress per member, hardest words, who can help | `together-phase-3` | Server done, tested |
| 4 | Group streak, weekly goal, nudges, cheers, reminders, Sunday recap, push | `together-phase-4` | Server done, tested |
| iOS | Groups tab + review hook for phases 1-4 | `together-ios` | Written, **not yet built in Xcode** |
| 5 | Memory tricks per word, "help me with these", report/block | — | Next |
| 6 | Privacy policy, App Store listing, TestFlight | — | — |

## First run on the Mac mini

1. Server: `cd server && cp .env.example .env`, set `POSTGRES_PASSWORD`, `SYNC_USERn`,
   `AUTH_DEV_ENABLED=true` (only while testing on your LAN), then `docker compose up -d --build`.
2. App: `tuist install && tuist generate --path AmgiApp`, set your team in Signing,
   enable the **Sign in with Apple** and **Push Notifications** capabilities for
   `com.diegogarciaco.together.app` in the developer portal, build to your phone.
3. Groups tab → server `http://<mac-mini-ip>:8080` (or the tunnel URL) → sign in.
4. Push: create an APNs key (Developer → Keys), set `APNS_KEY`, `APNS_KEY_ID`,
   `APNS_TEAM_ID` in `server/.env`, restart the worker, then
   `docker compose exec worker /app/worker push-test <your user id>`.

## Phase 5 ideas (from planning)

- Memory tricks: per word, friends post how they remember it; shown to whoever is struggling.
- "Help me with these": send your hardest words to the group; replies are tips or a mini session.
- Rescue suggestions: "You know 6 of Maya's struggling words well. Share a trick?"
- Report and block (required by Apple once people can post text).
- Pace check: "at this rate you'll finish the deck by March".
