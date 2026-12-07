# ShadowSync server (`ss-server`)

**Shared context for offensive security teams and their AI agents.**

Built for engagements with more than one operator: pentests, red team operations, adversary emulation.

On an engagement, the context an AI agent needs (scope, confirmed findings, what a teammate tried an hour ago) lives in people's heads, chat threads and terminals, so every agent starts blank. ShadowSync keeps the whole engagement in one Obsidian vault on your own server, and puts the team's status, confirmed facts and broadcasts into each operator's Claude Code or Codex session automatically. Your agents start where your team is, not from zero.

![The web console: overview](docs/images/console-overview-light.png)

[Documentation](https://mateov101.github.io/shadowsync-docs/) · [CLI (start here)](https://github.com/MateoV101/shadowsync-cli) · [Obsidian plugin](https://github.com/MateoV101/shadowsync-obsidian-plugin) · [Docs source](https://github.com/MateoV101/shadowsync-docs) · [Security model](https://mateov101.github.io/shadowsync-docs/reference/security/) · [Known limits](https://mateov101.github.io/shadowsync-docs/reference/security/#known-limits)

This repository is the server: the vault API, device login, per-path write rules, encrypted storage, team broadcasts, the release check and the web console. It's written in Go and keeps metadata in Postgres and file contents on S3 (SeaweedFS in the Docker stacks) or local disk. Every server also serves the docs at `https://<host>:8445/docs/` to anyone signed in to its web console. For what ShadowSync is and how operators use it, start at [shadowsync-cli](https://github.com/MateoV101/shadowsync-cli). Release notes: [CHANGELOG.md](CHANGELOG.md).

## Deploy with Docker Compose

You need a Linux host with Docker and Docker Compose, reachable by the operators, ideally over a VPN. The stack runs three containers: `ss`, `postgres` and `seaweedfs`. Only `ss` publishes ports; Postgres and SeaweedFS sit on an internal Docker network.

```bash
git clone https://github.com/MateoV101/shadowsync-server
cd shadowsync-server
git checkout v1.0.0
cp deploy/.env.example deploy/.env
(umask 077; openssl rand -base64 32 > deploy/master.key)
sudo chown 65532:65532 deploy/master.key && sudo chmod 0400 deploy/master.key
```

The server runs as uid 65532, and Docker Compose mounts `master.key` with its owner and mode from the host, so the file must belong to 65532 (Docker Desktop doesn't need the `chown`).

In `deploy/.env`, set:

- `S3_SECRET_KEY` to a long random secret (`openssl rand -hex 24`; letters, digits and `. _ ~ + / = -` only). The server refuses the placeholder.
- `POSTGRES_PASSWORD` to a hex password (`openssl rand -hex 24`). It goes into the database URL unescaped, so the server refuses a malformed one.
- `SS_HOSTS` to the names and IPs operators use, for example `ss.example.com,192.0.2.10`.
- `SS_BIND` and `SS_CONSOLE_BIND` to the interfaces to listen on. Both default to loopback, so nothing is reachable until you choose.

Then build and start it:

```bash
docker compose -f deploy/docker-compose.yml up -d --build
docker compose -f deploy/docker-compose.yml logs ss     # prints a one-time setup code
```

The Compose file tags the image `ghcr.io/mateov101/shadowsync-server:1.0.0` and always builds it from your checkout (`pull_policy: build`). Each release also publishes that image to GitHub's container registry with a build attestation (`gh attestation verify oci://ghcr.io/mateov101/shadowsync-server:1.0.0 --owner MateoV101`). `deploy/portainer-stack.yml` is the same stack for Portainer, without a build step: it uses the published image (`SS_IMAGE`). File contents go to SeaweedFS over S3, on the internal network only. Moving an older stack's MinIO bucket: [Moving to SeaweedFS](https://mateov101.github.io/shadowsync-docs/admin/storage/#moving-from-minio-to-seaweedfs).

Open `https://<host>:8445` (loopback-only by default: reach it over SSH or the VPN), enter the setup code and create the first admin. Check health with `curl -k https://<host>:8444/v1/health`.

Back up `deploy/master.key` away from the server now. It encrypts every stored file, and losing it loses all data.

| Port | What | Auth |
|---|---|---|
| 8443 | Vault API | mTLS device certificate (clients without one fail the TLS handshake) |
| 8444 | Device login, certificate renewal, `/v1/health` | server TLS, rate-limited per credential and IP |
| 8445 | Web console and the docs at `/docs/` | password plus session cookie; keep it on loopback or the VPN |

Behind a reverse proxy, only 8445 can be terminated there. 8443 and 8444 need TLS passthrough, because `ss` pins the server's CA and the server identifies each device by its client certificate. Rate limits are kept per client IP, so behind any proxy all clients share one limit: publish the ports directly on the address clients connect to.

### Upgrading

Dump Postgres first and keep the copy off the server, then check out the new tag and rebuild. Schema changes are applied at start-up.

```bash
docker compose -f deploy/docker-compose.yml exec -T postgres \
  pg_dump -U shadowsync -Fc shadowsync > shadowsync-before-upgrade.pgdump
git fetch --tags && git checkout v<new version>
docker compose -f deploy/docker-compose.yml up -d --build
```

With Portainer, set `SS_IMAGE` to the new version's image. A restorable backup needs four things: the Postgres dump, the SeaweedFS volume or bucket, the `/data` volume (the CA and server certificate) and the master key, stored separately.

### Admin docs

- [Admin quickstart](https://mateov101.github.io/shadowsync-docs/get-started/admin/): from an empty host to a team that can work
- [Deploy the server](https://mateov101.github.io/shadowsync-docs/admin/deploy/) and [Requirements and ports](https://mateov101.github.io/shadowsync-docs/get-started/requirements/)
- [Versions and updates](https://mateov101.github.io/shadowsync-docs/admin/updates/#upgrading-the-server), including rolling back
- [Backups](https://mateov101.github.io/shadowsync-docs/admin/backups/) and [Storage and encryption](https://mateov101.github.io/shadowsync-docs/admin/storage/)
- [Security checklist](https://mateov101.github.io/shadowsync-docs/admin/security-checklist/) and [Admin troubleshooting](https://mateov101.github.io/shadowsync-docs/admin/troubleshooting/)
- [ss-server reference](https://mateov101.github.io/shadowsync-docs/reference/ss-server/): every flag and environment variable

**Locked out?** Inside the container: `docker compose -f deploy/docker-compose.yml exec ss /ss-server reset-password --user admin`.

**Without Docker** (for development; it still needs a Postgres, and `make test-db` starts a throwaway one):

```bash
export SS_DATABASE_URL='postgres://ss:ss@127.0.0.1:55432/ss?sslmode=disable'
go run ./cmd/ss-server serve --data ./ss-data
```

## How the parts fit

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/architecture-dark.png">
  <img alt="ShadowSync architecture. Two operator machines, alice and bob, each run Obsidian with the ShadowSync plugin, the ss CLI and the Claude Code or Codex agent on the same engagement vault of Markdown notes, which ss syncs with the ShadowSync server over mutual TLS on port 8443; the server keeps metadata in Postgres and files encrypted at rest in S3 (SeaweedFS), and admins and members use its web console on port 8445. Highlighted: when alice's agent confirms a finding and broadcasts it, the server sends it to everyone on the engagement, and bob's agent gets it at its next step, or wakes if it is idle." src="docs/images/architecture-light.png" width="880">
</picture>

| Repository | What |
|---|---|
| [shadowsync-server](https://github.com/MateoV101/shadowsync-server) | the server (`ss-server`): API, login, web console, storage, write rules, update check |
| [shadowsync-cli](https://github.com/MateoV101/shadowsync-cli) | the `ss` command: login, sync, agents and their vault tools, broadcasts, recorded terminal, vault setup, updates |
| [shadowsync-obsidian-plugin](https://github.com/MateoV101/shadowsync-obsidian-plugin) | the Obsidian plugin; `ss` bundles a copy and installs it into each vault |
| [shadowsync-docs](https://github.com/MateoV101/shadowsync-docs) | the documentation site, embedded here in `internal/console/docsite/` |

The server is the only place the write rules live. Each operator writes their own folder under `operators/`, any operator can add to the shared `facts/` pages, and only the engagement's owner edits `engagement/` (scope and rules). `ss` asks the server what it may write (`POST /v1/eng/<eng>/access`), and the server re-checks every write: [Who can write where](https://mateov101.github.io/shadowsync-docs/reference/permissions/).

## How it's built

- **Enrollment and identity.** A single-use device code carries the server CA's SHA-256 fingerprint, so `ss` pins the CA on first contact. Each machine then has its own mTLS client certificate (7 days) that renews itself at half-life with the same key, and can still renew up to 120 days after it expired. Codes are stored only as hashes, there are no long-lived API keys, and revoking a device or user cuts it off at once, open connections included.
- **Live sync with conflict handling.** The server orders every change and announces it on a per-engagement event stream. Clients merge notes line by line and keep conflict copies; contents are content-addressed (SHA-256), so a failed upload never corrupts a committed version. Paths are normalized and checked against the write rules before every write.
- **Prompt-injection handling.** Broadcasts with control characters (other than tabs, stored as spaces, and newlines in the body), text-direction controls or invisible characters (tag characters, zero-width characters and similar) are refused at write time, and the author always comes from the device certificate. Clients then quote, clean and label teammate text as data before an agent sees it.
- **Release integrity.** A daily check reads `release.json` and `checksums.txt` from the GitHub releases of the three code repositories, with no GitHub login, and tells each device which `ss` and plugin to install. `ss` downloads only from the owner built into it and checks each file against GitHub's `checksums.txt` itself. Every release file and the server image have a GitHub build provenance attestation.
- **Encryption at rest.** Each engagement has its own 256-bit key, wrapped by the master key. Contents are sealed with chunked AES-256-GCM and object names are HMACs. This protects the bucket and its backups, not a compromised server host, and Postgres metadata isn't encrypted: see [Known limits](https://mateov101.github.io/shadowsync-docs/reference/security/#known-limits).

## Build and test

Go 1.27.4 or newer, and Docker for the test database. Keep the repositories side by side (`../shadowsync-cli`, `../shadowsync-docs`).

```bash
make build          # bin/ss-server, version from the VERSION file
make test-db        # Postgres in Docker on 127.0.0.1:55432
make test           # unit and end-to-end tests (fs storage); the Makefile sets SS_TEST_DATABASE_URL
make race           # the same with the race detector
make lint vet vuln  # golangci-lint, go vet, govulncheck
make fuzz           # fuzz targets for ETags, zip checks, identities, encryption and paths
make hooks          # pre-commit hook: fmt, vet, lint
make ci             # vet, build, lint, test
```

Tests fail, not skip, without Postgres: each test creates its own schema in `SS_TEST_DATABASE_URL`. To run against S3: `docker compose -f deploy/docker-compose.test.yml up -d s3-test`, then `SS_TEST_S3=1 go test ./...`.

### The embedded docs

The console serves a built copy of [shadowsync-docs](https://github.com/MateoV101/shadowsync-docs) at `/docs/`, from `internal/console/docsite/`. After changing the docs:

```bash
make sync-docs    # builds ../shadowsync-docs with mkdocs --strict into internal/console/docsite
make check-docs   # fails if the docs changed since the last sync-docs
```

`sync-docs` uses `../shadowsync-docs/.venv` (see that repo's README to create it). Set `DOCS_DIR` if the docs live elsewhere.

### Tests cover

- An operator joining mid-engagement, a second device, a lost-device revoke, stale `If-Match` conflicts, blocking a user or removing a member mid-engagement, handing over ownership.
- Device codes (one-time use, expiry, wrong CA pin, rate limits), API keys refused, no client certificate, a foreign CA, an unknown device, certificate expiry over kept-alive connections, renewal and renewal after expiry.
- Hostile paths, case and Unicode collisions, empty, binary and oversize files, hash mismatches, 100 rapid writes, six concurrent operators, a storage outage, change-log compaction and snapshot resync, SSE events, audit of denied writes.
- Team broadcasts: ids, paging, roles, archived engagements, rate limits, field validation, events that never cross engagements, archives and exports.
- Console: setup code, temporary passwords, cross-origin and form-encoded requests rejected, lockouts, session timeouts, security headers, admin-only routes.
- Storage: encryption round-trips and tampering, master-key handling, cleanup races, gzip savings and hostile uploads; S3 under its own bucket prefix.
- Releases: checks against a fake GitHub (drafts, pre-releases, bad releases skipped and reported), compatibility and recommendation, update settings.

### Releasing

Bump `VERSION`, add the release notes to [CHANGELOG.md](CHANGELOG.md), and tag `vX.Y.Z`. The release carries `release.json` (`{component, version, min_client}`) and `checksums.txt`, which servers read for their update check. The release workflow also builds the image and publishes it to `ghcr.io/mateov101/shadowsync-server:<version>` with a build attestation; build it locally with `docker compose -f deploy/docker-compose.yml build`.

## Repository layout

| Folder | What |
|---|---|
| [`cmd/ss-server/`](cmd/ss-server) | `main`: `serve`, `reset-password`, `setup-code`, `version` |
| [`internal/api/`](internal/api) | vault API: files, sync, change feed, events, team broadcasts, versions, enrollment and renewal, storage cleanup |
| [`internal/console/`](internal/console) | web console handlers; [`static/`](internal/console/static) is the single-page app; `docsite/` the embedded docs |
| [`internal/meta/`](internal/meta) | Postgres store: schema, migrations, every query |
| [`internal/releases/`](internal/releases), [`internal/version/`](internal/version) | the GitHub release watcher and update settings; semver and the minimum accepted `ss` |
| [`internal/storage/`](internal/storage) | fs and S3 backends, encryption at rest |
| [`internal/server/`](internal/server) | wiring, data folder, start-up checks |
| [`internal/pki/`](internal/pki), [`internal/authz/`](internal/authz), [`internal/pathnorm/`](internal/pathnorm) | device CA, roles, path rules |
| [`deploy/`](deploy) | `Dockerfile`, `docker-compose.yml`, `portainer-stack.yml`, test compose |
| [`test/e2e/`](test/e2e) | end-to-end tests against a real server |
| [`testserver/`](testserver) | a real server in-process, for the CLI's tests |
| [`docs/`](docs) | design notes and the images used here |

## Reference

The admin guide in the docs covers all of this for day-to-day use; the details below are here for reviewers.

### Console sign-in

- First start: no account exists. The server prints a one-time **setup code** (also in `/data/setup-code`, 0600, deleted after use, new code on each restart until setup is done). The setup screen needs it to create the first admin, so whoever reaches the port first can't take the server.
- New users and password resets get a temporary password that must be replaced before anything else works. Changing a password ends every session of that user.
- Passwords follow the admin's rules (**Settings → Passwords**: 6 to 64 characters, 12 by default, optional minimums per character type) and are bcrypt-hashed. Sessions are server-side, with a 30-minute idle and 12-hour absolute timeout. Cookies are `HttpOnly; Secure; SameSite=Strict`.
- State-changing requests must carry a same-origin `Origin` header and a JSON body. Failed sign-ins and setup attempts are throttled per username and IP.
- Every console route is admin-only unless explicitly opened to members (their engagements, metrics, devices, account, the docs).
- While a page loads, the console shows a loading skeleton shaped like that page.
- At the first sign-in a welcome offers a guided tour on sample data; **Take the tour** in the sidebar opens it again.

### Devices

- Each machine is a device with its own certificate, enrolled with a single-use **device code** (`ssc_…`) that carries the CA's full SHA-256 fingerprint, so `ss` pins the CA on first contact. Codes are created in the console (by the user for themselves, or by an admin), last 15 minutes by default (1 minute to 24 hours), and are stored only as hashes.
- Device certificates last 7 days and renew at half-life over mTLS (`/v1/renew`). Expired ones can renew for 120 days (`/v1/renew-expired`, see [Security notes](#security-notes)).
- Revoking a device or blocking a user cuts it off immediately, including open connections. Certificate expiry and revocation are checked on every request.

### Versions and updates

- The version comes from the `VERSION` file (`make build`, the Docker build). `ss-server version`, `GET /v1/health` and the console's sidebar report it.
- `internal/releases` polls `api.github.com/repos/<owner>/{shadowsync-server,shadowsync-cli,shadowsync-obsidian-plugin}/releases` once a day (ETag-cached; at start-up when the last check is over a day old; and on **Check now**), reads each release's `release.json` (`min_server`, and `min_ss` for the plugin) and `checksums.txt`, and caches the result in the `settings` table. On failure it keeps the last good data. Drafts are ignored; pre-releases only when enabled.
- Settings (console → **Settings**, admins): check on/off (default on), GitHub owner (default `MateoV101`), and pre-releases. Releases are public, so the check uses no GitHub login.
- `GET /v1/versions` (mTLS, any device) returns the server version and latest release, the minimum accepted `ss` (`internal/version.MinClient`), the recommended `ss` and plugin for the caller's OS/arch (from the query or `User-Agent: ss/<v> (<os>/<arch>)`) with URL and SHA-256, and a verdict for the caller. `/v1/me` carries a compact summary. A release is compatible when its `min_server` ≤ this server and, for `ss`, its version ≥ `MinClient` with the same major version as the server; the recommended one is the newest compatible. `ss update` installs that one.
- Devices report `User-Agent` and `X-SS-Plugin`; the console shows them on the Devices page and raises Overview alerts for a newer server and for devices behind or below the minimum.

### Storage: encryption, cleanup, compression, retention

**Encryption at rest** is on for every new data dir.

- **Keys:** each engagement gets its own 256-bit data key, wrapped by the server master key and stored in Postgres.
- **Contents:** sealed with chunked AES-256-GCM, so truncation, reordering, bit flips and copying a blob to another engagement or name are all detected.
- **Object names:** an HMAC of the content hash, so the bucket doesn't reveal which known files it contains.
- **It protects** the bucket (S3) and its backups. **It doesn't protect against a compromised server host**, which needs the key to serve files. With `--storage fs` and the default `/data/master.key`, pass the key from a secret store (`SS_MASTER_KEY`) or `--master-key-file` on another volume.
- **Not encrypted:** the Postgres metadata (paths, owners, hashes, broadcasts, audit log).
- **A restorable backup needs four things:** the bucket (or `/data/blobs`), the Postgres database, the `/data` volume (CA and server certificate) and the master key. Dump Postgres with `docker compose -f deploy/docker-compose.yml exec -T postgres pg_dump -U shadowsync -Fc shadowsync > shadowsync.pgdump` (restore with `pg_restore -d`).
- **Start-up checks:** a wrong key is refused, and so is a missing key once data exists. The mode is fixed when the data dir is created: `--encryption auto|on|off`.

**Storage cleanup.** File versions that no current file uses are deleted every 6 hours (`--gc-interval`) and when an admin clicks **Cleanup…** on the console's Overview. Uploads and cleanup are serialized, so an upload that reuses an old blob can't lose it. Blobs younger than `--gc-grace` (1 hour) are kept. Any listing or database error aborts the run with nothing deleted. If the S3 bucket has versioning on, deletes only add delete markers; the server warns at start-up.

**Compression.** Downloads, snapshots and the change feed are gzipped when the client accepts it; `ss` gzips uploads when that saves at least 10%. Small payloads, already-compressed formats and the event stream are skipped; login and the console are never compressed. The size limit applies to the inflated size, and every download is checked against its SHA-256 ETag.

**Retention.** The cleanup loop also prunes old records. Change-log entries older than 90 days are dropped, with the file versions only they referenced (current files are kept), so a client that falls further behind resyncs from a snapshot. Audit records are kept 14 days (`--audit-retention` / `SS_AUDIT_RETENTION`) and team broadcasts 30 days (`--broadcast-retention`); `0` keeps either for good.

### Roles, teams and archiving

| Level | Role | Can |
|---|---|---|
| global | admin | everything: users, devices, teams, engagements, members, metrics, archive / restore / export, settings |
| engagement | owner | whoever created it: scope and README, adding and removing users and teams on their own engagement (stored as `lead` for compatibility) |
| engagement | operator | their own folder, every `facts/` page, and new `context/` notes |
| engagement | viewer | read only: no personal folder, nothing recorded, agents told they are read-only |

- Every person is one user: a console sign-in, devices for `ss`, and an admin flag. Admin status and blocking are checked on every request.
- Anyone can create an engagement and becomes its owner. Only admins create users; a new user has a temporary password and no access.
- Teams grant `operator` or `viewer`, never owner. Someone's role is their highest grant, direct or through a team. A blocked user never regains access through a team.
- The last owner of an engagement and the last admin who can sign in are protected.

**Archiving** freezes an engagement (every member request returns 423), packs every current file into one encrypted zip, reads it back and verifies every entry, and only then deletes the individual blobs. Any failure before that returns the engagement to active with nothing deleted; a crash mid-archive or mid-restore is repaired at the next start. Archive, restore and export run as background jobs. Exports are kept for an hour or until downloaded.

### Team broadcasts

A member (usually an agent working for an operator) posts a short announcement to everyone on the engagement. Other members' clients hear about it on the event stream and list it.

| Route (mTLS API) | Who | What |
|---|---|---|
| `POST /v1/eng/<eng>/broadcasts` | operators and owners (viewers get 403) | body `{"kind","severity","title","body","path","agent"}`; answers 201 with the stored broadcast |
| `GET /v1/eng/<eng>/broadcasts?after=N&limit=M` | every member, viewers included | `{"broadcasts":[…],"latest":N}`, ascending by id |
| `GET /console/api/engagements/<eng>/broadcasts?after=N&limit=M` (console) | members of the engagement, admins | the same JSON; also readable while archived |

A broadcast is `{"id","operator","device","agent","kind","severity","title","body","path","created_at"}` (`created_at` is RFC 3339 UTC, every field always present).

- **Fields:** `kind` is `finding`, `data` or `note`; `severity` is `info`, `low`, `medium`, `high` or `critical`; `agent` is `claude`, `codex` or empty. `title` is 1–120 characters after trimming; `body` (optional) at most 1000 characters, newlines allowed; `path` (optional) at most 300 bytes and a canonical vault path. A tab in the title or body is stored as a space. Any other control character (`\r` included), text-direction controls (U+202A–U+202E, U+2066–U+2069, U+200E/F, U+061C) and invisible characters in any of the three fields answer 400 naming the code point, as do unknown fields. Invisible means: the tag block U+E0000–U+E007F, variation selectors supplement U+E0100–U+E01EF, U+2060–U+2064, U+200B, U+FEFF, U+00AD, U+180E, the Hangul fillers U+115F, U+1160, U+3164, and U+2028/U+2029. U+FE0F and U+200D are allowed, so emoji such as `⚠️` and ZWJ sequences work.
- **Author:** operator and device come from the client certificate only; an `operator` (or any other unknown) field is refused with 400.
- **Ids** count from 1 per engagement and are never reused. `latest` is the highest id the engagement has used, 0 if none. `after` defaults to 0; `after=-1` returns the latest `limit`. `limit` defaults to 50 and is capped at 200.
- **Events:** `GET /v1/eng/<eng>/events` sends `event: broadcast` with `data: <id>` to that engagement's streams only. A slow stream may drop events, so clients list `?after=<last id seen>` on `hello`.
- **Limits:** at most 10 posts per minute and 500 per rolling 24 hours, per user and engagement (429). Archived or restoring engagements answer 423.
- **Audit:** each post is recorded as `broadcast` with its id and `kind/severity`, never the title or body. Refused posts (viewers, engagement state) are recorded as denied.
- **Archive and export** include them as `.shadowsync/broadcasts.jsonl`.
- **Retention:** `--broadcast-retention` / `SS_BROADCAST_RETENTION` (default `720h`; `0` keeps them).

### Write rules

| Path | The person it belongs to | Other operators | Owner |
|---|---|---|---|
| `operators/<me>/**` | rw | r | r |
| `facts/**` | any operator creates and edits; creator deletes | | rw |
| `context/**` | any operator creates; creator edits/deletes | | rw |
| `README.md`, `engagement/**`, anything else | r | r | rw |
| `.obsidian/`, `.trash/`, `.shadowsync/`, agent config anywhere | never synced | | |

Every path is normalized before authorization. The server rejects traversal, control characters, trailing dots or spaces, and names that collide on case-insensitive filesystems. NFD Unicode paths are converted to NFC. Contents are content-addressed (SHA-256), so a failed upload never corrupts a committed version.

### Security notes

- **Device certificates** are bound to the device's current serial: after a renewal the previous certificate keeps working for 10 minutes only, and renewal must keep the device's key.
- **Expired device certificates** (7-day lifetime) can be renewed for up to 120 days after expiry: `POST /v1/renew-expired` on the enrollment port takes the expired certificate and a CSR signed by the same device key. The certificate must chain to this CA, be the device's current one, and the device and its user must not be revoked. Attempts are rate-limited per IP and per device and audited as `device.renew_expired`. Set the window with `--expired-renew-grace` / `SS_EXPIRED_RENEW_GRACE` (`0` disables).
- **Paths:** `:` and other Windows-invalid characters, Windows device names (`CON`, `nul.md`), text-direction controls, and `.shadowsync`, `.git`, `.hg`, `.svn`, agent and editor config (Claude, Codex, Gemini, Cursor, Copilot, Windsurf, Cline, Roo, Continue, VS Code, JetBrains) at any depth are refused or never synced.
- **Limits:** API connections time out (10 min per request, 2 min idle); at most 16 event streams per device; upload spools are removed after a crash; sign-in failures are limited per user+IP, per IP and per user.
- **Change cursors** are per engagement, so members can't see write activity elsewhere.
- **Blocking and deleting users:** blocking cuts off sign-in, devices and team access at once and can be undone; you can't block yourself or the last admin. Only a blocked user can be deleted: their sign-in, devices, codes and memberships go, the audit log keeps their name, and the name can't be reused.
- **Passwords:** admins set the rules in **Settings → Passwords**: a minimum length from 6 to 64 (12 by default) and minimum counts of uppercase letters, lowercase letters, digits and symbols. Passwords are bcrypt-hashed and at most 72 bytes. First-run setup can't take over a blocked or deleted user's name.
- **Update check:** only `api.github.com` (or the configured API base) is contacted, with response size limits and no credentials.
- **Deploy:** the master key is a Docker secret file (`deploy/master.key`), not an environment variable; 8443/8444 bind to loopback unless `SS_BIND` says otherwise; the server refuses the example S3 secret key. The base and third-party images in `deploy/` are pinned by digest; the server runs as uid 65532 on distroless Debian 13, so `master.key` must be owned by 65532.

## Authorized use only

ShadowSync is for security testing you are authorized to do. Use it only on systems you own or have written permission to test, within the agreed scope. You are responsible for following the law and your engagement's rules of engagement.

## Status

Version 1.0.0. ShadowSync is a personal project, not a product for sale, and comes with no support commitment. Where to ask questions: [SUPPORT.md](SUPPORT.md). Report security issues as described in [SECURITY.md](SECURITY.md), not in public issues.

## Contributing

Issues are welcome: bug reports, questions and ideas. Pull requests from outside contributors aren't accepted; describe the change in an issue instead. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

ShadowSync is source-available, not open source. You may use, copy, modify and share it for any purpose except a Competing Use: making it available to others in a commercial product or service that substitutes for it or offers substantially similar functionality. Internal company use, paid penetration tests and red-team engagements are allowed. See [LICENSE.md](LICENSE.md) (FSL-1.1-ALv2); each release becomes Apache-2.0 two years after it is published. Third-party components are listed in [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES); the name and logo are covered by [TRADEMARKS.md](TRADEMARKS.md).
