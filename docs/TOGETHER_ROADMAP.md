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
| 5 | Pace check, deck updates, privacy-first defaults, memory tricks, help requests, rescue suggestions, report/block | `together-phase-5` | Server done, tested; iOS written, **not yet built** |
| 6 | Privacy policy, App Store listing, TestFlight, review | — | Next |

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

## Phase 5 (built)

- **Pace check**: each member's new cards/day over two weeks and the date they'll have
  seen the whole deck at that rate. The deck owner can set a group "finish by" date;
  everyone then sees the pace they need and whether they're on track.
- **Deck updates**: whoever shared a deck taps "Publish an update from my copy"; everyone
  else gets a push and an Update button (or turns on automatic updates). Anki matches notes
  by GUID, so fixes land in place and review history is kept.
- **Privacy first**: new accounts share stats only. Word-level sharing (which words you
  know and keep missing) is an opt-in toggle. Asking for help shares the words you choose.
- **Quiet hours for nudges**: shipped in Phase 4 (nudges wait until quiet hours end).
- **Memory tricks**: on any word, post how you remember it; people stuck on that word get a
  heads-up; mark tricks helpful.
- **"Help me with these"**: one tap sends your hardest words to the group; people who know
  them well get pinged.
- **Rescue suggestions**: "You know 4 of Ben's struggling words well. Share a trick?"
- **Safety**: report (3 reports hide a trick, the group owner is alerted), block, owner
  removal, a word filter. These are what App Review guideline 1.2 asks for.

## Phase 6 checklist (App Store)

- Privacy policy page (what's collected: Apple sign-in ID, display name, study stats,
  note IDs of reviewed cards, optional word-level data, push tokens; where it's stored:
  your server; deletion: in-app). Host it (e.g. `https://api.yourdomain/privacy`).
- App Store privacy "nutrition label" matching the policy.
- Terms / community guidelines line for memory tricks (required with user content).
- A contact method in the app for reports (an email in Together settings).
- App name, icon, screenshots, description; age rating questionnaire (user content → 12+
  is typical with moderation in place).
- Demo account for App Review (enable a dev key only for the reviewer, or a test Apple ID)
  and a reachable server.
- TestFlight build with production APNs (`aps-environment` production in the archive).
