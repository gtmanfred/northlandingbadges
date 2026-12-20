# North Landing Badge Distribution System

Digital badge delivery for [North Landing Community](https://www.discgolfscene.com/club/7500/north-landing-dgc).
Physical badge handout at the on-site shop ends next year, so this service watches
DiscGolfScene registrations, generates a badge with the right expiration, and emails
it with Apple Wallet and Google Wallet passes attached.

Implements [SPEC.md](SPEC.md).

## How it works

```
GitHub Actions (hourly cron)
        │  POST /tasks/poll   (Bearer POLL_TRIGGER_TOKEN)
        ▼
   Fly.io machine (scales to zero between triggers)
        │
        ├── DiscGolfScene ── log in, POST CSV export ─→ parse ─→ classify pass type
        │                                                      │
        │                              SQLite claim (dedupe) ◄──┘
        │                                        │
        │                          expiration ─→ badge PNG ─→ .pkpass (PKCS#7)
        │                                                  └─→ Google Wallet JWT
        │                                        │
        │                            delivery guard (EMAIL_MODE)
        │                                        │
        └──────────────────── Gmail SMTP (app password) ─→ registrant
```

Each poll cycle logs in to DiscGolfScene, POSTs the club-admin CSV export for the
configured event, classifies each row's division into a badge tier (`MEM`,
`FNDR`, `SPON`), and derives each registration ID from the event slug plus the
registrant's email (case-insensitive). Rows without an email cannot be badged
and are reported in the cycle's `ingest_warnings` rather than aborting the run.

Alternative ingestion: `POST /webhooks/discgolfscene` runs the same pipeline for a
single registration if the club backend can post webhooks (spec §4, Option A).

### Expiration rules

| Pass | Expiration |
|---|---|
| Day Pass on date *X* | *X* + 1 day at 23:59:59, club-local |
| Season Membership (`MEM`) for season *YYYY* | Dec 31 *YYYY* at 23:59:59, club-local |
| Course Sponsor (`SPON`) for season *YYYY* | Dec 31 *YYYY* at 23:59:59, club-local |
| Course Founder (`FNDR`) | Never — issued once per registrant |

Season expiry comes from the season year of the DiscGolfScene event, **not** the
purchase date: registration for a season opens in November of the prior year, so
a purchase year would expire those badges before the season began. A season label
carrying no year is rejected rather than guessed at.

Founder badges never expire, so a founder who re-registers in a later season is
recorded as `skipped_founder_existing` and mailed nothing.

Calendar arithmetic runs in `CLUB_TIMEZONE` (default `America/New_York`), so a
Dec 31 day pass rolls into the next year, leap days are handled, and DST
transitions do not shift the wall clock.

### Badge versions

`badge.Version` (`internal/badge/render.go`) is the badge/email design version. Each
ledger row records the version it was delivered with; rows from before versioning
read as version 1. To push a badge change to people who already have one, bump the
constant and deploy: the next poll cycle re-sends every registration in the
configured event (`DGS_EVENT_SLUG`) whose recorded version is lower, and reports
them as `reissued`. Earlier seasons are never fetched, so they are left alone. A
failed re-send restores the prior ledger row and retries next cycle. Reissues obey
`EMAIL_MODE` like any other send. The admin listing shows each row's `badge_version`.
Version 2 changed the QR code from the registrant's PDGA page to their registration ID, which the gate scanner looks up (`GET /api/verify/{id}`).

## HTTP surface

| Route | Auth | Purpose |
|---|---|---|
| `GET /healthz` | none | Reports `status`, `email_mode`, `version`, schema version. Used by the post-deploy smoke test. |
| `POST /tasks/poll` | `Authorization: Bearer $POLL_TRIGGER_TOKEN` (or `X-Poll-Token`) | Runs one poll cycle. Idempotent. Returns a JSON report. `401` without a valid token. |
| `POST /webhooks/discgolfscene` | `DGS_WEBHOOK_SECRET` (falls back to the poll token) | Processes one registration payload. |
| `GET /passes/{id}.pkpass?t=…` | per-pass token from the email link | Serves the signed Apple Wallet bundle. |
| `GET /api/verify/{id}` | none | Gate scanner lookup. `{id}` is the registration ID encoded in the badge QR. Returns `{"status":"valid","name":"..."}` or `{"status":"invalid"}` (unknown, removed from DiscGolfScene, expired or malformed all look the same), or `503 {"status":"unavailable"}` when DiscGolfScene cannot be reached and nothing is cached. Answers come from a snapshot of the DiscGolfScene export refreshed at most every `ROSTER_TTL`. |
| `GET /admin/processed[?year=YYYY]` | `ADMIN_TOKEN` (falls back to the poll token) | Lists processed registrations — email, pass type, expiry, action — newest first. `year` filters on badge expiry year; founder badges never expire and so appear only unfiltered. `400` on a non-numeric year. |
| `DELETE /admin/processed/{id}` | `ADMIN_TOKEN` (falls back to the poll token) | Forgets one registration and its stored passes, so the next cycle re-issues the badge. Any emailed wallet link for it stops working. `404` if unknown. |

Examples:

```bash
curl -H "Authorization: Bearer $ADMIN_TOKEN" \
  'https://badges.example.com/admin/processed?year=2026'

curl -X DELETE -H "Authorization: Bearer $ADMIN_TOKEN" \
  https://badges.example.com/admin/processed/REG-12345
```

There is no UI and no user database — DiscGolfScene remains the source of truth
(spec §2).

## Configuration

Required:

| Variable | Notes |
|---|---|
| `POLL_TRIGGER_TOKEN` | Shared secret with the `poll.yml` workflow. Startup fails without it. |
| `GMAIL_USER`, `GMAIL_APP_PASSWORD` | Google App Password, not the account password. Required unless `EMAIL_MODE=dry_run`. |

Optional:

| Variable | Default | Notes |
|---|---|---|
| `PORT` | `8080` | |
| `DB_PATH` | `/data/badges.db` | On the Fly volume. |
| `BASE_URL` | `http://localhost:8080` | Origin used to build the Apple Wallet download link. |
| `CLUB_TIMEZONE` | `America/New_York` | Drives every expiration wall clock. |
| `SMTP_ADDR` | `smtp.gmail.com:587` | Production uses `securesmtp.siteprotect.com:587` (STARTTLS); the host must match the server certificate, which is issued to that name. |
| `EMAIL_FROM_NAME` | `North Landing Community` | |
| `EMAIL_REPLY_TO` | `membership@northlanding.net` | Reply-To on badge emails. The sender is `GMAIL_USER` (set to `noreply@northlanding.net`), so replies are redirected here. |
| `DGS_EVENT_SLUG` | — | Membership event slug, e.g. `North_Landing_Disc_Golf_Membership_2026_Season`. Update yearly. Unset means webhook-only; poll cycles become no-ops. |
| `DGS_SEASON_YEAR` | — | Season year, e.g. `2026`. Update yearly, alongside the slug. |
| `DGS_EMAIL`, `DGS_PASSWORD` | — | Club-admin login with staff access on that event. |
| `DGS_BASE_URL` | `https://www.discgolfscene.com` | Origin for login and the export. Override only for tests. |
| `DGS_WEBHOOK_SECRET` | poll token | Secret for the webhook endpoint. |
| `ROSTER_TTL` | `5m` | How long a DiscGolfScene export snapshot is trusted for gate verification (Go duration, for example `90s`). A registration removed on DiscGolfScene shows as invalid within this long. |
| `ADMIN_TOKEN` | poll token | Secret for the `/admin` endpoints. Set it to grant ledger read/delete without handing out the scheduler's trigger. |
| `APPLE_PASS_TYPE_ID`, `APPLE_TEAM_ID`, `APPLE_CERT_PEM`, `APPLE_KEY_PEM`, `APPLE_WWDR_PEM`, `APPLE_ORG_NAME` | — | Unset means emails ship without a `.pkpass`. |
| `GOOGLE_WALLET_ENABLED` | `on` | Feature flag: `on` (also `true`/`1`/`yes`), `off` (also `false`/`0`/`no`), or `apple`. `off` drops the Save-to-Google-Wallet button (emails show a "TBD" placeholder) even when credentials are set. `apple` mints no Google link and points the "Add to Google Wallet" button at the Apple `.pkpass`, which Google Wallet on Android can import; it needs the Apple settings above but no Google credentials. |
| `GOOGLE_ISSUER_ID`, `GOOGLE_CLASS_ID`, `GOOGLE_SA_EMAIL`, `GOOGLE_SA_KEY_PEM` | — | Unset means no Save-to-Google-Wallet button. |

### Delivery guard (acceptance testing)

Acceptance testing runs against live DiscGolfScene data, so outbound mail is
gated per recipient (spec §4):

| `EMAIL_MODE` | Behaviour | Recorded action |
|---|---|---|
| `live` (default when unset) | Mail goes to the real registrant. | `sent` |
| `allowlist` | Only `EMAIL_ALLOWLIST` addresses are mailed (case-insensitive, trimmed); everyone else is logged and skipped. | `sent` / `skipped` |
| `redirect` | Everything goes to `EMAIL_REDIRECT_TO`, subject prefixed `[would-send: real@user.com]`, body says so. | `redirected` |
| `dry_run` | Renders and logs the message, sends nothing. | `dry_run` |

The guard gates **only** the SMTP send. Badge generation, pass signing and the
SQLite dedupe record all run unchanged, so a guarded run exercises the whole
pipeline. A suppressed registration still counts as processed — re-sending after
switching to `live` requires deliberately clearing its dedupe row:

```sh
fly ssh console -C "sqlite3 /data/badges.db \"DELETE FROM processed_registrations WHERE registration_id='DGS-88231'\""
```

Startup fails fast on `allowlist` with an empty `EMAIL_ALLOWLIST`, or `redirect`
with no `EMAIL_REDIRECT_TO`.

## Local development

```sh
make test        # full suite with -race
make lint        # gofmt + go vet + staticcheck
make cover       # per-function coverage
make run         # run locally in dry_run mode
make golden      # regenerate golden HTML emails (review the diff)
```

No test sends real email: the SMTP capture server (`internal/smtptest`) binds to
`127.0.0.1` only, and no code path in the suite reaches `smtp.gmail.com`. The
suite passes with zero secrets configured.

Trigger a cycle locally:

```sh
curl -X POST localhost:8080/tasks/poll -H 'Authorization: Bearer local-dev-token'
```

Simulate a registration:

```sh
curl -X POST localhost:8080/webhooks/discgolfscene \
  -H 'Authorization: Bearer local-dev-token' \
  -d '{"order_id":"TEST-1","name":"Casey Chains","email":"you@example.com",
       "item":"Day Pass","purchased_at":"2026-07-04T10:15:00-04:00"}'
```

## Deployment

```sh
fly launch --no-deploy            # or: fly apps create northlandingbadges
fly volumes create badges_data --region iad --size 1   # must match primary_region

fly secrets set \
  POLL_TRIGGER_TOKEN="$(openssl rand -hex 32)" \
  GMAIL_USER="noreply@northlanding.net" \
  GMAIL_APP_PASSWORD="xxxx xxxx xxxx xxxx" \
  DGS_EVENT_SLUG="North_Landing_Disc_Golf_Membership_2026_Season" \
  DGS_SEASON_YEAR="2026" \
  DGS_EMAIL="club-admin@example.com" DGS_PASSWORD="…" \
  APPLE_PASS_TYPE_ID="pass.com.northlanding.badge" \
  APPLE_TEAM_ID="ABCDE12345" \
  APPLE_CERT_PEM="$(cat apple-pass-cert.pem)" \
  APPLE_KEY_PEM="$(cat apple-pass-key.pem)" \
  APPLE_WWDR_PEM="$(cat wwdr.pem)" \
  GOOGLE_ISSUER_ID="33880000000…" \
  GOOGLE_CLASS_ID="33880000000….north-landing-badge" \
  GOOGLE_SA_EMAIL="wallet@project.iam.gserviceaccount.com" \
  GOOGLE_SA_KEY_PEM="$(cat google-sa-key.pem)"
```

GitHub Actions needs the repository secret `POLL_TRIGGER_TOKEN` (same value),
`FLY_API_TOKEN`, and for the daily contract check `DGS_EVENT_SLUG`,
`DGS_SEASON_YEAR`, `DGS_EMAIL`, `DGS_PASSWORD`. Optional repository variables:
`APP_URL`, `EXPECTED_EMAIL_MODE`.

Deploys happen from `deploy.yml` after `ci.yml` goes green on `main`, then a smoke
test asserts the live app's reported `EMAIL_MODE` matches `EXPECTED_EMAIL_MODE`.

### Acceptance testing against live data

```sh
fly secrets set EMAIL_MODE=allowlist EMAIL_ALLOWLIST="you@example.com"
# ... run poll.yml manually, confirm only you receive mail ...
fly secrets unset EMAIL_MODE EMAIL_ALLOWLIST   # back to live
```

Remember to set the `EXPECTED_EMAIL_MODE` repository variable while testing, or
the post-deploy smoke test will (correctly) fail the deploy.

> Do not use this on production to rehearse a badge version bump. A reissue records
> each registration at the new version even when the delivery guard suppresses the
> email, so a guarded run on the production ledger uses the reissue up for everyone
> it skipped. Use a review app (below).

### Review apps (one per pull request, allowlist, one recipient)

Every pull request from a branch in this repository is deployed by
`.github/workflows/review-app.yml` to its own Fly app,
`https://northlandingbadges-pr-<number>.fly.dev`, and the app is destroyed when the PR
closes. Each has its own volume and ledger, reads the real DiscGolfScene export, and is
pinned (in `fly.review.toml`) to `EMAIL_MODE=allowlist`, so only the addresses in the
`REVIEW_EMAIL_ALLOWLIST` secret can be mailed. Fork PRs are skipped. Nothing schedules
polls on a review app.

One-time setup (needs your GitHub and Fly access):

1. Create an org-scoped Fly token: `fly tokens org <your-org>`.
2. In the repository settings, create an environment named `review`, with the variable
   `FLY_ORG` (your Fly org slug) and these secrets: `FLY_API_TOKEN`,
   `REVIEW_EMAIL_ALLOWLIST` (your own address only), `REVIEW_POLL_TOKEN` (any long random
   string), `GMAIL_USER`, `GMAIL_APP_PASSWORD`, `DGS_EVENT_SLUG`, `DGS_SEASON_YEAR`,
   `DGS_EMAIL`, `DGS_PASSWORD`. Use the same SMTP and DiscGolfScene values as production.
   Most values cannot contain spaces (the action splits secrets on whitespace).
   `GMAIL_APP_PASSWORD` and `DGS_PASSWORD` are the exception: the workflow sets them in
   a separate `flyctl secrets set` step, so spaces and characters like `$`, `#` and
   quotes are fine in those two. A multi-address
   `REVIEW_EMAIL_ALLOWLIST` is comma separated with no spaces. A secret that is not set
   silently becomes empty, and allowlist mode then refuses to start.
3. Protect the `review` environment (required reviewers or a deployment branch policy):
   code from the PR branch runs with these secrets.

Use it:

```sh
APP=northlandingbadges-pr-123            # your PR number
curl -s https://$APP.fly.dev/healthz | jq '{status, email_mode, version}'   # email_mode must be "allowlist"
curl -s -X POST -H "Authorization: Bearer $REVIEW_POLL_TOKEN" https://$APP.fly.dev/tasks/poll | jq
curl -s -H "Authorization: Bearer $REVIEW_POLL_TOKEN" https://$APP.fly.dev/admin/processed | jq
```

You only receive mail if the event has a registration with your own email address.
Point the Android scanner at it with `./gradlew assembleDebug -PapiBaseUrl=...`, or,
with the release-style build, switch the running app to the PR in developer mode (tap
the top right corner seven times, enter the PR number).
Every push redeploys the PR's code to the same app and keeps its ledger. To rehearse a
badge version bump you need a ledger at the old version first: before the first poll,
deploy `main` to the app by hand (copy `fly.review.toml` into a `main` checkout, then
`fly deploy -c fly.review.toml -a $APP`), poll, then push to the PR (or re-run the
workflow) so the new version deploys, and poll again.

Review apps build badges and emails but no Apple pass (the Apple PEM secrets are
multi-line and cannot go through the action), so the pass QR is covered by unit tests
and `cmd/mintpass` rather than by a review app. If the workflow fails or you close the
PR with the app left behind, remove it with `fly apps destroy $APP`.

### Wallet credentials

* **Apple** — in the Apple Developer portal create a Pass Type ID
  (`pass.com.northlanding.badge`), download its certificate, export the
  certificate and private key as PEM, and fetch the Apple WWDR intermediate.
  Passes are signed in-process with PKCS#7; no `openssl` binary is needed at
  runtime.
* **Google** — create a Google Wallet issuer account and a generic pass class,
  then a service account with Wallet Object issuer access. `GOOGLE_SA_KEY_PEM` is
  the `private_key` field from its JSON key.

Test keys in `internal/testkeys/` are self-signed throwaways so CI can verify
signing with no secrets. They are not Apple or Google credentials and no device
will trust them.

To check real Apple credentials on a device without deploying or mailing anyone,
`cmd/mintpass` writes one signed `.pkpass` to disk:

```sh
set -a; . ./.env; set +a          # APPLE_* material, never committed
go run ./cmd/mintpass -name "Test Member" -email you@example.com -pdga 123456
```

AirDrop the result to an iPhone. `-testkeys` signs with the throwaway certs
instead, which is enough to inspect layout but produces a pass iOS refuses to
add. Other flags: `-type`, `-year`, `-slug`, `-out`, `-print-json`. The `-pdga` flag only sets the caption under the QR; the QR itself always encodes the registration ID. To mint a pass that the gate scanner will accept, pass the real event slug and a registrant's email: `-slug "$DGS_EVENT_SLUG" -email registrant@example.com`.

### Google Wallet class template

The card layout — which `textModulesData` rows show on the pass FACE, versus
buried in the details area below it — lives on the Google Wallet **class**,
not in this codebase. `SaveJWT` only fills in the object; without a
`classTemplateInfo.cardTemplateOverride` on the class, Google files every text
module below the card and the pass shows no expiry at all (confirmed by
minting a mockup and viewing it on a phone).

The class has already been PATCHed by hand with the override below, saved as
`docs/google-wallet-class-template.json`:

```json
{
  "classTemplateInfo": {
    "cardTemplateOverride": {
      "cardRowTemplateInfos": [
        {
          "twoItems": {
            "startItem": {
              "firstValue": { "fields": [{ "fieldPath": "object.textModulesData['expires']" }] }
            },
            "endItem": {
              "firstValue": { "fields": [{ "fieldPath": "object.textModulesData['member']" }] }
            }
          }
        },
        {
          "oneItem": {
            "item": {
              "firstValue": { "fields": [{ "fieldPath": "object.textModulesData['registration']" }] }
            }
          }
        }
      ]
    }
  }
}
```

Each `fieldPath` binds to a `textModulesData` id emitted by `SaveJWT`
(`expires`, `member`, `registration`). Renaming an id in code without
re-PATCHing the class silently empties that row on every pass — nothing
fails loudly, the row just goes blank.

Nothing in this codebase manages Wallet classes, so if the class ever needs
recreating, reapply the override by hand:

```sh
curl -X PATCH \
  "https://walletobjects.googleapis.com/walletobjects/v1/genericClass/$GOOGLE_CLASS_ID" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d @docs/google-wallet-class-template.json
```

## Migrating regions

A Fly volume cannot move between regions, and the SQLite file on it is the dedupe
ledger. Starting a machine on an empty volume re-mails every registration, so copy
the data across before the new machine first runs. `fly deploy` auto-creates an empty
volume if none exists in the target region, which is why the order below matters.

**Merging the PR that changes `primary_region` triggers `deploy.yml`.** Do steps 1–5
first and merge last.

1. Create the new volume: `fly volumes create badges_data --region iad --size 1`
2. Stop the old machine so the DB closes cleanly and the WAL is checkpointed:
   `fly machine stop <old-machine-id>`
3. Start it and copy the file out immediately, before the next hourly poll:
   `fly machine start <old-machine-id> && fly ssh sftp get /data/badges.db ./badges.db`
   (also fetch `/data/badges.db-wal` if it exists; a stop/start cycle normally leaves none)
4. Seed the new volume. Attach it to a temporary machine in iad and `sftp put` the file
   to `/data/badges.db`:
   `fly machine run alpine --region iad --volume <new-volume-id>:/data --name seed sleep 3600`
5. Verify the copy (row count in `processed_registrations` matches), then destroy the
   seed machine and the old one: `fly machine destroy --force <id>`
6. Merge the PR. CI deploys; the new machine attaches the seeded iad volume.
7. Check `/healthz`, trigger a poll with `workflow_dispatch`, and confirm no duplicate
   emails. Delete the old ord volume once a few days of polls look right:
   `fly volumes destroy <old-volume-id>`

## Android scanner

The `android/` directory holds the gate phone app. It scans the QR code on a badge (the 12 character registration ID), asks `GET /api/verify/{id}` whether the badge is valid, and fills the screen: green with the attendee's name for a valid badge, red for an invalid one, and grey when the server cannot be reached or gives an unreadable answer. A grey screen is never a pass.

`API_BASE_URL` defaults to `https://northlandingbadges.fly.dev` and can be overridden at build time with `./gradlew assembleDebug -PapiBaseUrl=...`.

The Gradle wrapper is not committed yet. Generate it once: install Gradle (or open `android/` in Android Studio, which can generate it), run `cd android && gradle wrapper --gradle-version 8.10.2`, and commit the generated `gradlew`, `gradlew.bat` and `gradle/wrapper` files. After that, use `./gradlew`.

```bash
cd android && ./gradlew assembleDebug
# APK: android/app/build/outputs/apk/debug/app-debug.apk
adb install -r app/build/outputs/apk/debug/app-debug.apk   # sideload
```

### CI builds and releases

`.github/workflows/android.yml` builds the app without a local Android toolchain (it installs Gradle 8.10.2 itself, so the missing wrapper does not matter):

* **Pull requests** that touch `android/` run the unit tests and build a debug APK that defaults to the PR's own review app. Download it from the run's artifacts (`scanner-pr-<n>-debug-apk`). The workflow runs with no secrets, and fork PRs build too.
* **Tags named `v*`** build a signed release APK pointing at production and attach it to the GitHub release for that tag (created with generated notes if it does not exist). The version name is the tag without the `v`, and the version code is the workflow run number.

One-time setup for releases. Create a keystore and keep a backup somewhere safe: every later update has to be signed with the same key, or phones refuse to install it over the old app.

```bash
keytool -genkeypair -v -keystore release.jks -alias scanner -keyalg RSA -keysize 2048 -validity 10000
```

```bash
base64 < release.jks | gh secret set ANDROID_KEYSTORE_BASE64 --repo OWNER/REPO
```

Then set `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS` and `ANDROID_KEY_PASSWORD` the same way (`gh secret set NAME --repo OWNER/REPO` prompts for the value). They are repository secrets, readable only by the release job. To cut a release:

```bash
git tag v1.0.0 && git push origin v1.0.0
```

### Developer mode

Tap the top right corner of the screen seven times to open a dialog that points the app at a pull request's review app (`https://northlandingbadges-pr-<n>.fly.dev`) or back at production. The choice is remembered, and an orange `DEV SERVER: PR n` banner stays on screen until production is selected again. Only a PR number is accepted, never a host.

## Layout

```
cmd/server              service entrypoint and wiring
cmd/contract-check      daily live-parser check (opens an issue on failure)
internal/config         env loading + fail-fast validation
internal/domain         Registration, PassType, classification
internal/expiry         expiration arithmetic
internal/dgs            DiscGolfScene webhook parsing + CSV export ingest
internal/store          SQLite ledger, migrations, dedupe claims
internal/badge          badge PNG, .pkpass icon/logo artwork
internal/email          HTML/text rendering + MIME serialization
internal/mailer         delivery guard + SMTP transport
internal/wallet/applepass   signed .pkpass bundles
internal/wallet/googlepass  Save-to-Google-Wallet JWTs
internal/poll           the cycle that ties it together
internal/server         HTTP routes
internal/smtptest       in-process SMTP capture server (tests)
internal/integration    full-stack tests: real HTTP, real SQLite, real SMTP
```

## Deliberate trade-offs

* **SQLite on a volume, not Postgres.** The only state is "has this registration
  ID been handled". One file on the Fly volume costs nothing and keeps the app to
  a single container. A single writer connection removes `SQLITE_BUSY` handling
  entirely.
* **Pure-Go SQLite driver.** `modernc.org/sqlite` avoids cgo, so the image is a
  static binary on distroless.
* **Hand-rolled Google Wallet JWT and PKCS#7 via one small library.** No JWT
  dependency to keep current; signing is `crypto/rsa` plus `encoding/json`.
* **Claim-then-build dedupe.** The SQLite insert happens *before* the email, so
  concurrent or retried cycles cannot double-mail. If the pipeline fails before a
  delivery decision, the claim is released and the next cycle retries.
* **Guard-suppressed registrations stay processed.** Testing must not be able to
  double-mail real registrants later; recovering a specific badge is a deliberate
  manual delete.
* **The export is header-driven.** Columns are located by header name, not
  position, so a reordered export does not silently shift fields into the wrong
  ones. A row that cannot be parsed is reported and skipped rather than aborting
  the cycle.
* **No periodic Fly health check.** Polling `/healthz` would keep the machine
  awake and defeat scale-to-zero; the deploy smoke test hits it once instead.
