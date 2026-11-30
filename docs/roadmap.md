# Project Roadmap

This document outlines the phased development roadmap for DBVault, based on an audit of the current repository state and prioritized engineering milestones.

---

## 1. Current State

The repository implements all four database engines and storage providers,
Slack, retention and persistent cron schedules. See
[verified status](implementation-status.md) for executed checks.
DBVault supports logical incremental chains, native
WAL/binlog/oplog recovery chains, client-side and KMS/Vault envelope encryption,
native scheduling/retention, a Prometheus metrics exporter, independent
freshness monitoring and safer backup publication. Differential backups,
cross-timeline PostgreSQL recovery, published-image validation and live-cloud
validation remain future milestones. See
[logical delta chains and encrypted recovery operations](enhancements.md),
[native PITR](pitr.md) and [independent monitoring](independent-monitoring.md).

### Recovery operations

- [x] New dated restore destinations, destination safety backups, restore history
  and verified exports (`v0.5.0`).
- [x] Inline restore selection, source/destination plans and structured results
  (`v0.5.0`); JSON/automation never prompt.

- [x] SQLite recovery-drill CLI (`v0.3.0`) with isolated restore, structural validation,
  owned cleanup and immutable exact-backup health evidence.
- [x] PostgreSQL recovery drills in new Docker-isolated servers (`v0.4.0`).
- [x] MySQL/MongoDB recovery drills in new isolated Docker servers with fresh
  credentials, structural validation and real integration coverage.

### v0.9.0

- [x] Go 1.26.11 toolchain for standard-library security fixes, `govulncheck`
  in CI and Dependabot for Go modules, GitHub Actions and Docker images.
- [x] Maintained `go.yaml.in/yaml/v3` YAML library with byte-identical
  configuration output, and current patch/minor dependencies.
- [x] Interactive restore: aligned, filterable backup picker, labeled restore
  plan with `--clean` warning, typed destination-name confirmation for existing
  destinations, and progress throughput/ETA.
- [x] Reuse the backup picker for `delete`, `export`, `inspect` and `verify`.
- [x] Match full names in the picker and keep the selected storage configuration
  through execution.

### v0.9.1–v0.9.2 security updates

- [x] Patch Go dependencies and remove unused vulnerable image components.
- [x] Package PostgreSQL 16 and rebuilt MongoDB 100.20.0 clients with updated
  runtime libraries, preserving non-root users and archive compatibility.
- [x] Test archive restoration between upstream and packaged clients on
  Linux amd64 and arm64.
- [x] Document the Alpine musl branch-specific fix and Scout matching caveat.

### v0.10

- [x] Charm v2 migration: Huh v2, Bubble Tea v2 and Lip Gloss v2 under the
  `charm.land` import paths, with unchanged prompt, color and fallback policy.
  A pasted picker filter applies immediately (Huh v2 otherwise refreshes
  matches only on the next key press).
- [x] Current patch/minor Go dependencies, including the released
  `golang.org/x/crypto` v0.59.0 in place of the v0.9.1 pseudo-version.
- [x] Container security refresh: MongoDB Database Tools rebuilt from the
  100.20.1 security release with `x/net` 0.63.0 and `x/crypto` 0.59.0.
  `mongorestore` accepts a newer patch of the source 100.MINOR series, so
  100.20.0 backups remain restorable. PostgreSQL images rebuild from the
  current official minor release of each major.
- [x] PostgreSQL 17 and 18 client images (`postgres17`, `postgres18`) next to
  `postgres16`/`postgres`. Clients still match the server major: a PostgreSQL
  17+ `pg_restore` cannot restore into PostgreSQL 16, and an older one cannot
  read newer archives.

- [x] Calendar (grandfather-father-son) retention: `keep_daily`,
  `keep_weekly`, `keep_monthly` and `keep_yearly`, for logical backups and
  native PITR chains, with matching `cleanup` flags.
- [x] Per-object S3 Object Lock retention (`storage.s3.object_lock`, GOVERNANCE
  or COMPLIANCE) on archives, manifests and evidence, never on operation locks.
- [x] Opt-in source row counts (`protection.record_row_counts`) compared by
  recovery drills. Missing tables and count differences are warnings because
  counts are taken outside the dump snapshot.
- [x] Terminal tab/taskbar progress (`OSC 9;4`) on terminals known to render it.
- [x] `status --watch` refreshes the status in place.

### Candidates after v0.10

- [ ] Snapshot-consistent row counts (PostgreSQL exported snapshot shared with
  `pg_dump`) so count differences can fail drills.
- [ ] `doctor` check that an `object_lock` bucket has Object Lock enabled.
- [ ] Generic HTTPS webhook notifications with a stable JSON payload, then
  first-party Microsoft Teams, Discord and email channels next to Slack.
- [ ] Published image validation (see Phase 3).
- [ ] `govulncheck` gating of release images' native tool binaries, not only
  the DBVault module.

### Available in Phase 0:
- [x] Comprehensive architectural blueprint and pipeline design.
- [x] Standardized configuration schema specification (`dbvault.yaml`).
- [x] Clean architecture package boundary definitions.
- [x] Core interface definitions (`database.Adapter`, `storage.Provider`, `compression.Compressor`).
- [x] Threat model and security policies.
- [x] Architecture Decision Records (ADRs 0001 - 0006).

---

## 2. Completed Phase 1: Minimum Viable Engine

Phase 1 delivered an end-to-end backup and restore workflow for PostgreSQL to local storage.

### Targeted Deliverables:
- [x] **Go Module:** Go 1.26+ (`github.com/sungphan/DBVault`).
- [x] **CLI:** backup, restore, test, list, verify, inspect, delete, cleanup, config, version.
- [x] **PostgreSQL:** custom archives with pg_dump/pg_restore and authenticated psql preflight.
- [x] **Streaming Pipeline:** pipe error propagation and stored-byte SHA-256.
- [x] **Compression:** none, gzip, zstd streaming codecs.
- [x] **Local Storage:** confined keys and no-overwrite atomic publication.
- [x] **Metadata:** validated versioned JSON sidecars.
- [x] **Preflight:** native dependency/version and authenticated server-version query.

---

## 3. Completed Phase 2: Relational Multi-Engine & Cloud Storage

- [x] **MySQL Adapter:** Oracle MySQL 8.x/InnoDB dump/restore, matching release-series compatibility, and real Docker restore drills.
- [x] **AWS S3 Storage Provider:** Official SDK multipart upload and conditional publication; LocalStack restore drills.
- [x] **Retention Cleanup:** per-database age, count and calendar protections with dry-run.
- [x] **Dry-Run:** backup preflight and verified restore preflight.

---

## 4. Mid-Term Milestones (Phase 3: High-Performance & Observability)

- [x] **Zstandard:** streaming github.com/klauspost/compress/zstd.
- [x] **Slack Notifications:** HTTPS completion/failure messages; delivery outages do not alter backup results.
- [x] **Local Container Packaging:** Four non-root runtime targets for PostgreSQL, MySQL, MongoDB and SQLite; builds and version/native-client checks executed locally.
- [x] **Container release workflow (`v0.4.0`):** Versioned GHCR images for four
  runtime targets, Linux amd64/arm64, published after intentional release tags.
- [ ] **Published image validation:** Pull published GHCR and Docker Hub images by
  digest and smoke-test both Linux architectures.
- [x] **In-Process Scheduler:** Five-field cron, persistent CRUD, timezones, overlap prevention and cancellation.

---

## 5. Long-Term Horizons (Phase 4: Distributed & Enterprise Storage)

- [x] **MongoDB Adapter:** Native archives, quiesced-write contract and collection remapping.
- [x] **SQLite Adapter:** Consistent snapshots and online backup API restore.
- [x] **Google Cloud Storage (GCS):** Official SDK resumable uploads and emulator restore drills.
- [x] **Azure Blob Storage:** Official SDK block blobs and emulator restore drills.
- [x] **Client-Side Envelope Encryption:** AES-256-GCM with environment-referenced wrapping keys and key rotation.
- [x] **Managed key providers:** AWS KMS / HashiCorp Vault Transit envelope encryption.
- [x] **Native increments and PITR:** PostgreSQL WAL, MySQL binlogs and MongoDB replica-set oplogs through separate `pitr` commands.
- [x] **Native scheduled capture and retention:** Source-specific parent selection, periodic baselines and verified whole-chain cleanup.
- [x] **Logical incremental chains:** Dump deltas, dependency verification and retention protections.
- [x] **Scheduled recovery:** Latest-backup drills with owned target cleanup and evidence.
- [x] **Prometheus Metrics:** Integrated metrics exporter exposing backup durations, byte sizes, and failure counts.
