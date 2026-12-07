# Changelog

All notable changes to `ss-server`. Versions follow [semantic versioning](https://semver.org). The release notes for every ShadowSync component are also in the [docs changelog](https://github.com/MateoV101/shadowsync-docs/blob/main/docs/changelog/index.md).

## 1.0.0

The first release.

- **Vault API:** one shared vault per engagement, with a change log, live events, snapshots, version history and per-path write rules checked on every write.
- **Devices:** login with single-use device codes that pin the server CA; 7-day device certificates that renew themselves, and can renew up to 120 days after expiry; immediate revocation.
- **Roles:** admins; owner, operator and viewer per engagement; teams that grant a role on every engagement they're attached to.
- **Storage:** encryption at rest with a key per engagement wrapped by the master key; S3 (SeaweedFS in the Docker stacks) or local disk; cleanup of unused content; gzip for sync traffic.
- **Postgres** for all metadata, with schema changes applied at start-up.
- **Team broadcasts:** stored per engagement (30 days by default), announced on the event stream, rate-limited, invisible characters refused, included in archives and exports.
- **Archive, restore and export** as background jobs, verified before anything is deleted.
- **Web console:** Overview with alerts and per-browser acknowledgements; Engagements (overview with broadcasts, members with storage, teams); Users; Teams; Devices with `ss` and plugin versions and pending codes; Audit log with filters and paging; Settings for versions and update checks; Account; Help → Docs, the docs built in at `/docs/`; the server version in the sidebar.
- **Users:** block (reversible: sign-in, devices and team access stop at once), unblock, and permanent delete of a blocked user that keeps their name in the audit log and retires it.
- **Storage quota:** each user may own at most 50 GiB of live files across all engagements (`--max-user-storage`, 0 disables).
- **Password rules:** admins set the minimum length (6 to 64, 12 by default) and minimum counts of uppercase letters, lowercase letters, digits and symbols.
- **Updates:** a daily check of GitHub releases for the server, `ss` and the plugin (configurable owner, pre-releases, can be turned off; no GitHub login needed); `GET /v1/versions` tells each device which `ss` and plugin to install; devices report their versions.
- **Deploy:** Docker Compose and Portainer stacks with Postgres 17 and SeaweedFS 4.56, base and third-party images pinned by digest, image `ghcr.io/mateov101/shadowsync-server:1.0.0` on distroless Debian 13, published to GHCR with build provenance; `GET /v1/health` reports the version.
