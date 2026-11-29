# Publishing Study Together (unlisted App Store app)

Plan: an **unlisted** App Store app. It goes through normal App Review, isn't
searchable or browsable, and members install it from a direct link. Builds
never expire and updates keep everyone's data. Option 2 (a private Custom App
through Apple Business Manager) is at the end; **decide before the first
approval**, because Apple only offers private distribution before an app is approved.

## 1. One-time setup

### Names and addresses (in the repo)
- `Tuist/ProjectDescriptionHelpers/AppIdentity.swift`:
  - `displayName`: the name under the icon. App Store names must be unique, so check
    it's free in App Store Connect first (the listing name can be longer than the icon name).
  - `togetherAPIURL`: the church server, e.g. `https://api.yourchurch.org`. Built into the
    app so nobody types it (App Review included).
  - `prefix`: the bundle ID prefix (currently `com.diegogarciaco.together`; the app is
    `com.diegogarciaco.together.app`). If the church's account publishes the app, consider
    `org.yourchurch.together`. Change it before the first upload; it can't change after.
- Run `tuist generate --path AmgiApp`, then build to a phone and look at the name and icon.

### Developer account
- Best: the **church** enrolls as an organization (needs a D-U-N-S number; free to get,
  takes a few days) and requests the **nonprofit fee waiver** during enrollment (needs the
  EIN; free apps only). The account holder must be able to sign for the church; add
  yourself as Admin/Developer in App Store Connect → Users and Access.
- Otherwise your own $99/year individual account works the same way.

### Identifiers and keys (developer.apple.com → Certificates, IDs & Profiles)
- App IDs: `<prefix>.app` with **Sign in with Apple**, **Push Notifications** and
  **App Groups** (`group.<prefix>`); `<prefix>.app.widget` with App Groups;
  `<prefix>.app.watch`.
- Keys → **+** → Apple Push Notifications service → download the `.p8`
  (one download only). Put it in `server/.env`: `APNS_KEY`, `APNS_KEY_ID`, `APNS_TEAM_ID`,
  `APNS_TOPIC=<prefix>.app`. Set `APPLE_BUNDLE_IDS=<prefix>.app`.

### Server (`server/.env`, then `docker compose up -d --build`)
```
APP_NAME=Study Together
ORG_NAME=Grace Church
CONTACT_EMAIL=study@yourchurch.org      # required: shown on /support and in the app
ORG_ACCESS_CODE=GRACE2027               # optional; members enter it once
REQUIRE_TERMS=true
AUTH_DEV_ENABLED=false
PUBLIC_BASE_URL=https://api.yourchurch.org
```
Check from a phone on cellular (not Wi-Fi):
`https://api.yourchurch.org/privacy`, `/terms`, `/support`, `/healthz`.

### Demo group for App Review
```
docker compose exec worker /app/worker demo seed
# → group: …  invite code: ABCD2345
```
Remove it after approval with `worker demo remove` (it can stay; it's harmless).

## 2. App Store Connect

**My Apps → + → New App**: iOS, name, primary language English, bundle ID `<prefix>.app`,
SKU `study-together`, User Access: Full Access.

| Field | Value |
|---|---|
| Category | Education (secondary: Productivity) |
| Price | Free |
| Availability | United States (or everywhere members live) |
| Privacy Policy URL | `https://api.yourchurch.org/privacy` |
| Support URL | `https://api.yourchurch.org/support` |
| Copyright | `2026 Grace Church` |
| Distribution | Public (then request unlisted, step 4) |

**Subtitle:** Flashcards, studied together

**Description** (edit freely):
> Study Together is a flashcard app for our church's study groups. Learn with spaced
> repetition, and keep each other going: see your group's progress, keep a group streak,
> nudge and cheer friends, set a weekly goal, and help each other with the words someone
> keeps missing by sharing memory tricks.
>
> • Spaced repetition that works offline
> • Study the same shared decks as your group
> • Pace check: see when you'll finish a deck
> • Memory tricks and "help me with these" requests
> • Private by default: groups see stats, not your cards
>
> Works with Anki® decks (.apkg). Anki is a trademark of Ankitects Pty Ltd; this app is not
> affiliated with or endorsed by Ankitects. Free and open source (AGPL-3.0).

**Keywords:** flashcards,spaced repetition,study group,bible,memorize,language,hebrew,greek,church,vocabulary

**Screenshots** (6.9" iPhone required, 6.5" optional): Today tab of a group, leaderboard,
deck progress with pace, a word's memory tricks, the review screen, the library. Take them on
the demo group.

### Age rating questionnaire
Answer honestly; the important one is **user-generated content: yes** (memory tricks,
help requests, names), with moderation (report, block, filter, owner removal). There's no
unrestricted web access, chat or contact between strangers outside a group. Expect a
teen-level rating. Members under 13 aren't the target (the privacy policy says so).

### App Privacy (nutrition label)
"Do you or your third-party partners collect data?" **Yes.** For each type below:
*linked to the user*, **not** used for tracking, purpose **App Functionality** only.

| Category | Type | Why |
|---|---|---|
| Identifiers | User ID | Sign in with Apple identifier |
| Contact Info | Name | Display name shown to the group |
| Usage Data | Product Interaction | Review answers, times and intervals (stats, streaks) |
| User Content | Other User Content | Memory tricks, help requests, shared decks |

Not collected: email (never stored), location, contacts, health, financial, browsing,
diagnostics, advertising data. Keep this in step with `/privacy` and
`AmgiApp/Resources/PrivacyInfo.xcprivacy`.

### Export compliance
Info.plist already declares `ITSAppUsesNonExemptEncryption = NO` (HTTPS only), so the
encryption question won't block each build.

## 3. Build and upload
1. Bump **Version** (e.g. 1.0) and **Build** in the app target.
2. Xcode → Product → **Archive** (Any iOS Device). Archiving signs with the
   **production** push environment automatically.
3. Organizer → **Distribute App** → App Store Connect → Upload.
4. Try it through **TestFlight** first (internal testers: you and a few leaders), including
   a push test: `docker compose exec worker /app/worker push-test <your-user-id>`.

## 4. Submit, then request unlisted
In the version page, **App Review Information**:
- Sign-in required: **Yes**, but App Review uses its own Apple ID. Leave the username and
  password fields empty and explain in the notes (below).
- Contact: your name, phone, email.

**Notes** (paste and fill in):
```
This app is intended for UNLISTED distribution to members of Grace Church's study
groups (a specific organization). We will submit the unlisted distribution request
form after this submission.

The flashcard features work without an account. The Groups tab needs Sign in with
Apple:
1. Open the Groups tab.
2. Access code: GRACE2027
3. Turn on "I agree to the terms and community guidelines" and tap Sign in with Apple.
4. Tap + → Join with a code → ABCD2345 to join the "App Review Demo" group, which has
   sample members, a shared deck, leaderboards, memory tricks and a help request.

User-generated content (memory tricks, help requests, display names):
- Users must accept the terms and community guidelines (no tolerance for objectionable
  content) before creating an account or posting.
- A word filter blocks objectionable terms.
- Long-press any memory trick to Report it or Block its author. Three reports hide a
  trick immediately and the group owner is notified on every report; the organization
  reviews reports within 24 hours (see /terms).
- Blocking hides the person's content and stops their nudges and cheers.
- Group owners can delete any memory trick.
- Contact: study@yourchurch.org (also in Groups → profile → Help & privacy).

Account deletion: Groups → profile icon → Delete my account.
Push notifications are optional (reminders, nudges, group updates).
The app is free and open source (AGPL-3.0); it's not affiliated with Anki/Ankitects.
```
Then **Add for Review → Submit**, and right away send the unlisted request:
<https://developer.apple.com/support/unlisted-app-distribution/> → request form.

**Unlisted request text:**
```
App: Study Together (Apple ID <from App Store Connect>)
Audience: members of Grace Church's Bible and language study groups (about <N> people),
using their own iPhones.
Why unlisted: the app is only useful to people in our church's study groups; it relies on
the church's own server, new accounts need the church's access code, and groups are joined
by invite code. It isn't meant for the general public.
How people get the link: shared by group leaders at church and in our group messages.
```

Keep the Mac mini (and the tunnel) running during review. A server that's down is the
most common avoidable rejection for apps like this.

## 5. After approval
- App Store Connect shows the unlisted link (`apps.apple.com/…`). Share it (a QR code on a
  slide works well) along with the access code.
- **Updates**: bump the version, archive, upload, submit. Unlisted carries over to future
  versions. Updates keep everyone's decks, stats and settings.
- Watch `CONTACT_EMAIL` and moderation pushes; act on reports within a day.

## Option 2: private Custom App (Apple Business Manager)
Use this if the church wants the app visible **only** inside its Apple Business Manager
account instead of by link.
- The church enrolls in Apple Business Manager (free; needs a D-U-N-S number) and finds its
  **Organization ID** (Preferences → Enrollment information).
- In App Store Connect → Pricing and Availability → App Distribution Methods, choose
  **Private** and enter that Organization ID. This must be set **before the first approval**;
  an approved public/unlisted app can't become private (a new app record would be needed,
  and members would reinstall).
- Same App Review, same notes (minus the unlisted request).
- Members get it through **redemption codes** the church downloads in Apple Business Manager
  (one code per person; codes can't be reassigned; only for people in the church's country),
  or through MDM if the church manages devices.
- Everything in the app and server stays the same.

What I'd do: ship **unlisted** now. It's the least work for members (one link) and for
leaders (no codes to hand out). Pick Option 2 only if Apple declines the unlisted request
or the church needs strict control over who can install.
