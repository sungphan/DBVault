# Changelog

All notable changes to DBVault will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

## [Unreleased]

## [v0.10.5] - 2026-12-22

### Fixed
- Draw interactive menus again. `init` and the backup pickers of `restore`,
  `export`, `inspect`, `verify` and `delete` accepted keys on a blank screen.
- Stop repeating the plan and `--confirm` warning after a restore or deletion
  is confirmed in a menu.
- Report a canceled menu as one line instead of an error with usage help.
- Wait for `archive_command` during PostgreSQL PITR captures. Captures checked
  the archive too early and failed with "WAL archive is incomplete"; on
  PostgreSQL 17 and later idle servers failed the same way.
- Queue scheduled jobs that are due together instead of skipping all but one.
  A job is skipped only while its own previous run is unfinished.
- Apply retention separately to each table/collection selection, so cleanup no
  longer deletes the only backup of one selection because of another.
- Wait up to 10 seconds for a locked SQLite database instead of 0.1 seconds.
- Skip unreadable records in `dbvault history` with a warning instead of failing.
- Use the current advisory exclusions when the weekly refresh scans the images
  of the latest release.

### Added
- `schedule add --timeout` replaces the two-hour limit for each run of a job.
  Earlier releases cannot read a schedule file that contains a custom timeout.

### Security
- Require GnuTLS 3.8.10-10.el9_9 (ELSA-2026-119875) or newer in the MySQL
  image for CVE-2026-127039 and CVE-2026-127040. The image build now enforces
  every minimum package version, including glibc, for release images too.
- Exclude four Oracle Linux advisories that cover only FIPS packages from the
  MySQL image scan, whatever the regular package version. Advisories for the
  regular packages still block, and CI rejects images with a FIPS package.

## [v0.10.4] - 2026-12-14

### Changed
- Logical cleanup still checks archive integrity before deletion and no longer
  appends verification records. Existing records remain available.

### Security
- Require OpenSSL 3.5.10-1.0.1.el9_9 (ELSA-2026-111466) and RPM
  4.16.1.3-45.el9_9 (ELSA-2026-111400) or newer in the MySQL image.
  CI checks both minimum versions.
- Update golang.org/x/net to 0.64.0 for CVE-2026-97044 and CVE-2026-97047.

### Fixed
- Fail selective PostgreSQL restores when a requested table or schema is missing.
- Reject incomplete timezone-prefixed schedules without crashing.
- Report cancelled incremental health checks as unknown when verification
  stops while reading a base backup.
- Use the same base checks for incremental dry runs and backups.
- Match the Grype exclusions for Oracle Linux FIPS-only advisories to the
  OpenSSL 3.5.10 packages, so the image scan does not block the patched image.

## [v0.10.3] - 2026-12-09

### Security
- Build PostgreSQL and MongoDB images on Alpine 3.25 with musl 1.2.6-r7 and
  BusyBox/ssl_client 1.38.0-r9, clearing the Docker Scout findings for
  CVE-2026-107891 and CVE-2026-140044.
- Apply all pending Oracle Linux 9 errata in the MySQL image, including the
  zstd fix for CVE-2026-124851 and the glib2, libmodulemd and GCC runtime
  updates.
- Build with Go 1.26.12, and rebuild MongoDB Database Tools with
  golang.org/x/net 0.64.0 and golang.org/x/crypto 0.60.0.
- Fail CI and release image builds on fixable high or critical vulnerabilities,
  and sign release images with Sigstore keyless signatures.

### Changed
- Upload large S3 objects with the AWS SDK transfer manager
  (`feature/s3/transfermanager`), replacing the deprecated `feature/s3/manager`.
  Conditional writes, Object Lock retention, server-side encryption and
  aborting failed multipart uploads behave as before.
- Pin every container base image by digest, and rebuild the latest release's
  images weekly so published tags receive OS security updates.
- Update AWS SDK, Azure SDK and modernc.org/sqlite dependencies.

### Fixed
- Sync local storage directory after successful deletions on POSIX so an
  interrupted cleanup can resume with its manifest, archive and marker in order.

## [v0.10.2] - 2026-12-02

### Security
- Require OpenSSL 3.5.10-r0 and BusyBox/ssl_client 1.37.0-r32 or newer in
  Alpine 3.24 PostgreSQL and MongoDB images, with CI checks for the patched
  package versions.

## [v0.10.1] - 2026-11-30

### Changed
- Migrate the GitHub repository references and Go module to
  `github.com/sungphan/DBVault`. Install this release with
  `go install github.com/sungphan/DBVault/cmd/dbvault@v0.10.1`.
- Point the CLI update check and release documentation to the new GitHub
  namespace. New GitHub Container Registry images use `ghcr.io/sungphan/dbvault`.

## [v0.10.0] - 2026-11-27

### Added
- PostgreSQL 17 and 18 container images (`postgres17`, `postgres18`; GHCR
  `vX.Y.Z-postgres17`/`-postgres18`). `postgres` stays an alias of
  `postgres16`. Choose the image matching the server's major version. The
  `POSTGRES_MAJOR` build argument selects the client for local builds, and
  images carry an `io.dbvault.postgres-major` label.
- Calendar retention rules `retention.keep_daily`, `keep_weekly`,
  `keep_monthly` and `keep_yearly` (and `cleanup --keep-daily` etc.) keep the
  newest backup of each of the last N UTC days, ISO weeks, months and years
  that contain a backup. They combine with `keep_days`/`keep_count` and also
  apply to native PITR chains.
- `storage.s3.object_lock` (`mode: GOVERNANCE|COMPLIANCE`, `days`) requests
  Object Lock retention on every backup object, manifest and evidence record;
  it requires `storage.s3.protect_deletes: true`.
- `protection.record_row_counts` records per-table source row counts in each
  backup manifest when counts fit within the time and size limits. Recovery
  drills record missing tables and count differences as warnings because
  the source counts come from a separate session. Older DBVault releases cannot read manifests with counts.
- Long-running stages show progress in the terminal tab or taskbar (`OSC 9;4`)
  on Windows Terminal, ConEmu, Ghostty, WezTerm and iTerm2 3.6.6+.
  `DBVAULT_TERMINAL_PROGRESS=0` disables it.
- `dbvault status --watch [--interval 30s]` refreshes the status in place until
  Ctrl+C.

### Changed
- MongoDB restores accept `mongorestore` from the source's Database Tools
  100.MINOR series at the same or a newer patch, instead of only the exact
  source version. 100.20.1 images restore backups made with 100.20.0.
- The PostgreSQL client-major mismatch error names the matching image tag.
- Interactive prompts and the backup picker run on Charm Huh v2, Bubble Tea v2
  and Lip Gloss v2. Keys, inline rendering, `NO_COLOR`/`--no-color`,
  `TERM=dumb` fallback and cancellation behave as before; pasting a backup
  name after `/` filters the list immediately.

### Fixed
- Keep the newest whole-database backup when a newer selective backup exists.
  Health, recovery selection and metrics use the configured backup scope.
- Resume interrupted deletion safely for both logical and PITR backups.
  Protect registered incremental dependencies even when their archives are
  temporarily missing.
- Keep recovery and restore history records readable within their size limits.
  Apply the history limit before fetching older records.
- Base PITR freshness on captured log ranges. Native cleanup previews use
  read-only storage, and native health reuses its initial catalog.
- Preserve the previous status frame when a watch refresh fails. Watch requires
  terminal cursor controls.

### Security
- Rebuild MongoDB Database Tools from the 100.20.1 security release
  (`mongodump` path traversal, `mongorestore` crafted collection names,
  secret redaction in errors), with `x/net` 0.63.0 and `x/crypto` 0.59.0.
- Update Go dependencies to current patch/minor releases, including
  `golang.org/x/crypto` v0.59.0 (replacing the v0.9.1 pseudo-version),
  `golang.org/x/net` v0.63.0, the AWS, Google Cloud and MongoDB SDKs, and
  `modernc.org/sqlite` v1.63.0.

## [v0.9.2] - 2026-11-11

### Security
- Update the MySQL 8.4 runtime's glibc packages to the vendor security
  release, resolving the remaining glibc advisories reported for v0.9.1.
- Package PostgreSQL 16 client tools in an updated Alpine 3.24 runtime with
  TLS, LDAP, GSSAPI and compression libraries. Exclude server-only libraries
  and apply the distribution's Kerberos, musl and zlib security updates.
- Rebuild MongoDB Database Tools 100.20.0 from checksum-verified upstream
  source with patched x/net and x/crypto dependencies. Preserve GSSAPI support,
  the source tool version and UID/GID 999 for existing backup compatibility.
- Add CI tests that restore upstream PostgreSQL/MongoDB archives with the
  packaged tools and restore their output with upstream tools on both
  Linux architectures.

## [v0.9.1] - 2026-11-11

### Security
- Update `go-jose/v4` to 4.1.9 for CVE-2026-116585, CVE-2026-116586 and
  CVE-2026-116587. Update `golang.org/x/crypto` to
  `v0.58.1-0.20261009181718-2f1f834330b2`, which removes the unmaintained
  OpenPGP packages reported in GO-2026-5932.
- Remove the unused `gosu` binary from the PostgreSQL, MySQL and MongoDB
  runtime images. Remove MySQL Shell and its bundled `certifi` from the
  MySQL runtime image. The images retain the native tools DBVault uses for
  backup and restore.

## [v0.9.0] - 2026-11-11

### Changed
- Interactive restore lists backups in aligned columns (created, source, type,
  encryption, stored size, name) that fit the terminal width, shows at most ten
  rows and filters with `/`, including full backup names shortened on screen.
  Backup selection reports when storage is loading and keeps the selected
  storage configuration through execution.
- The interactive restore plan uses labeled fields, omits empty selectors and
  highlights `--clean` as a warning.
- Interactive restores into an existing destination require typing the
  destination database name (SQLite: file name) instead of answering yes/no.
  `--confirm` still authorizes restores without a prompt.
- `export`, `inspect`, `verify` and `delete` offer the same backup picker when
  `--target` is omitted in a terminal, and accept `--non-interactive`. A picked
  deletion still requires a yes/no confirmation unless `--confirm` or
  `--dry-run` is given.
- Progress lines show smoothed throughput, and an ETA when the total is known,
  for stages running at least two seconds, and use `█░` bars on Unicode
  terminals.
- Replace the archived `gopkg.in/yaml.v3` with its maintained drop-in fork
  `go.yaml.in/yaml/v3`. Written configuration files are byte-identical.
- Update AWS, Google Cloud, Azure, MongoDB driver, SQLite and other direct
  dependencies with patch and minor upgrades.
- Correct stale documentation: the capability matrix now lists logical
  incremental chains and native `pitr` increments, and the roadmap and README
  describe the current release state.
- Run `govulncheck` in CI, update CI and release workflows to current GitHub
  Actions majors, and enable weekly Dependabot updates for Go modules,
  GitHub Actions and Docker base images.

### Security
- Update dependencies with known vulnerabilities reachable from DBVault:
  `klauspost/compress` 1.20.4, `golang.org/x/net` 0.62.0, `google.golang.org/grpc`
  1.85.0 and `go.opentelemetry.io/otel/sdk` 1.47.0.
- Build with the Go 1.26.11 toolchain instead of Go 1.26.0, picking up
  standard-library security fixes (`crypto/tls`, `crypto/x509`, `net/http`,
  `os`). The minimum `go` version stays 1.26.0.

## [v0.8.0] - 2026-11-09

### Changed
- Add a SQLite backup and restore quickstart.
- Cancel superseded pull request CI runs and keep the installed CLI smoke test offline.
- Use the verified snapshot directly when decompressing unencrypted logical
  backups, saving one stored-artifact-sized temporary copy during restore.

### Fixed
- Preserve backup archives when manifest publication cannot be confirmed.
- Bound logical restore downloads by the manifest's stored size.
- Resume interrupted backup deletions using durable deletion markers.
- Validate PITR retention archives without writing extracted payloads.
- Promote Docker Hub engine aliases only from the latest GitHub release.

## [v0.7.0] - 2026-11-09

### Added
- Opt-in `storage.s3.protect_deletes` to keep backups and manifests visible
  on Object Lock buckets while allowing DBVault operation locks to be released.
- Opt-in PostgreSQL PITR verification fixture against AWS S3 and KMS.

### Fixed
- Stop native capture at the supported chain limit and make interrupted native
  cleanup safe to retry. Logical cleanup verifies each archive once per run.
- Reject destructive cleanup when saving protected S3 schedules, and surface
  storage lock release failures.
- Serve metrics HTTP requests from a background snapshot with a freshness gauge.

### Changed
- Give each logical source a dedicated storage prefix or directory. Existing
  manifests remain readable. See [source isolation](docs/storage.md#isolate-logical-backup-sources).
- Omit `--cleanup` from backup jobs targeting protected S3 prefixes. Use dry-run
  cleanup to preview candidates.

Live AWS S3/KMS/Object Lock recovery remains unverified. See the
[verification procedure](docs/testing.md#release-verification-on-aws).

## [v0.6.0] - 2026-10-06

### Added
- Independent storage-only monitoring guide, read-only monitor profile and a
  freshness probe with JSON/exit codes and missing-probe deployment guidance.
- Native PITR health scope with explicit source identity, chain availability and
  optional read-only stored-byte verification; JSON reports on runtime health
  initialization failures and explicit `--state ""` for independent monitors.
- Native scheduler jobs (`--operation pitr`), automatic source-specific parent
  selection, optional baseline refresh, and verified whole-chain retention via
  `pitr cleanup` or post-backup `--cleanup`, with a shared storage lock.
- `pitr base/capture/list/restore`: instance-wide native baselines, incremental
  WAL/binlog/oplog ranges with pinned source identity and continuity checks,
  exclusive timestamp replay and fresh-target guards. PostgreSQL prepares an
  offline recovery directory; MySQL/MongoDB replay through native tools.
- AWS KMS and Vault Transit wrapping-key providers, authenticated v2 envelopes,
  previous v1 compatibility and remote key rotation support.
- MySQL and MongoDB recovery drills in newly created network-isolated Docker
  servers with fresh credentials, matching preloaded official images, structural
  validation, stopped failure targets and exact-backup recovery evidence.
- Optional client-side AES-256-GCM envelope encryption with authenticated stream
  termination, archive context binding, environment-referenced wrapping key IDs,
  key rotation and `encryption keygen` private key-file generation.
- `backup --type incremental` stores logical dump deltas for all engines,
  verified base identity and reconstructed SHA-256, with a 32-link limit,
  dependency-aware health/retention/deletion and a cross-process storage lock.
- `recovery drill --latest` and saved `schedule add --operation recovery` jobs
  with recurring authorization, unique destinations, success-only cleanup and
  configured recovery notifications. Backup schedules accept `--type incremental`.
- Prometheus `metrics` text output and optional `/metrics` HTTP endpoint,
  with opt-in durable operation outcomes, durations and stored-byte counters.

### Changed
- Project licensing is now Apache-2.0; release images also publish to Docker Hub.
- Restore authenticates and materializes the entire archive/dependency chain
  before preparing a destination. `export --decompress` produces a standalone
  decrypted/reconstructed native dump or SQLite image.
- Doctor checks the active encryption key; backup/inspect show encryption and
  base dependency details; schedule listings distinguish backup/recovery jobs.

Logical increments still scan the complete database. Native `pitr capture`
reads engine logs instead. Native jobs and whole-chain retention are available;
differential backups remain unsupported. See [operator instructions](docs/enhancements.md),
[native PITR](docs/pitr.md) and [managed keys](docs/managed-keys.md).

## [v0.5.0] - 2026-10-02

### Added
- Restore into new destinations with UTC date/time and unique names, explicit
  names via `--database`, read-only dry-run checks and refusal of existing targets.
- Optional full, verified destination backup with `--backup-before-restore`;
  failures abort before restore writes. Backup filters are cleared for this copy.
- Separate restore history with source manifest, destination, selectors, UTC
  timestamps, status, validation and safety backup; read with `dbvault history`.
- `dbvault export` verifies stored bytes before exporting to a new local file,
  optionally removing outer compression while retaining the native engine format.

### Changed
- Restore offers inline keyboard selection in a terminal, a source/destination
  plan, stage progress, post-restore checks and detailed results. JSON, quiet,
  non-terminal and `--non-interactive` invocations never prompt.
- Missing native-tool errors point to `dbvault doctor` and tool configuration.

## [v0.4.0] - 2026-10-02

### Added
- PostgreSQL recovery drills restore verified backups into newly created Docker
  servers with fresh credentials, no external network or host binds, read-only
  catalog/table readability validation, exact-backup health evidence and optional
  owned-container/anonymous-volume cleanup. Requires a preloaded official image
  matching the source major; failed targets are preserved for inspection.
- Tag-triggered GHCR publication for versioned PostgreSQL 16, MySQL 8.4,
  MongoDB 8 and SQLite images on Linux amd64/arm64, with provenance/SBOM.
  CI builds and smoke-tests each runtime on both architectures.

### Changed
- Installation and quick-start documentation distinguish published artifacts
  from checkout capabilities; security support policy uses the latest stable release.

## [v0.3.0] - 2026-10-02

### Added
- Optional `protection.verify_after_backup` reads completed stored artifacts back
  through the shared streaming size/SHA-256 verifier, preserves artifacts on
  verification failure and appends exact-backup immutable evidence consumed by
  Health/Status. Full cloud reads and request/egress costs are documented.
- `dbvault status` aggregates existing health, recent backup metadata, recovery
  evidence, storage type and advisory saved schedules. No archive hashing,
  database connection, restore or recovery drill runs by default.
- `dbvault init` displays OS-specific instructions for setting the configured
  database password environment variable in the current terminal, including
  hidden/masked prompts on macOS/Linux and Windows PowerShell.
- `dbvault init` discovers PostgreSQL, MySQL and MongoDB tools in `PATH` and
  supported known installation directories, validates version commands, and
  saves absolute paths for later doctor/test/backup/restore operations. Adds
  `--native-tool-dir` for explicit complete toolsets; SQLite remains embedded.
- `dbvault recovery drill` for SQLite backups: verified snapshot reuse, exclusively
  created isolated target, structural post-restore validation, dry-run, explicit
  owned-file cleanup, separate recovery records and exact-backup health evidence.
  Native server engines fail closed until safe isolation is implemented/tested.
- `dbvault health` with explicit `health.max_backup_age` policy, latest-backup
  availability/size evidence, stale detection, JSON and monitoring exit status.
  Optional `--verify` checks only the latest matching archive's size/SHA-256;
  default checks never read archive contents. Verify and health --verify results
  are persisted as immutable exact-backup evidence. Saved schedule state is advisory;
  checksum success never implies a passed recovery drill.

## [v0.2.0] - 2026-10-01

### Added
- `dbvault doctor` for secret-safe readiness checks of configuration, authenticated
  database/tool compatibility, storage access and temporary-directory usability.
  Cloud write/delete permissions and Slack delivery are never tested.
- `dbvault update check` for cached checks against the official latest stable
  GitHub release, with safe update instructions and machine-readable output.
- `dbvault init` with optional inline setup, flags-only automation, supported
  database/storage choices, environment password references, configuration review,
  optional database/tool testing and protected atomic YAML creation.

## [v0.1.0] - 2026-10-01

### Added
- Dedicated terminal presentation with cyan accents, concise summaries, responsive
  borderless tables and real stream-byte progress; automation-safe redirected output.
- `--output text|json`, `--quiet` and `--no-color`, including `NO_COLOR` support;
  JSON-mode errors are structured stderr records with secret redaction.
- Go module/VCS version metadata for `go install` and source builds; installation
  acceptance in CI, five-platform builds and validated SemVer release packaging
  with README/LICENSE and a portable `checksums.txt`.
- Official Release Governance, Documentation & Release Hygiene Policy
  (`docs/releasing.md`), establishing SemVer rules, immutable tags, documentation
  gates, repository hygiene, and agent release restrictions.
- MongoDB native archives and collection remapping, with private credential
  files and a real MongoDB 8.0 restore drill for every codec.
- SQLite consistent WAL-aware snapshots and online restore with corruption
  and locked-target cancellation tests.
- Official S3, GCS and Azure streaming providers, conditional publication,
  credential chains and emulator-backed SQLite restore drills for every codec.
- HTTPS Slack completion/failure notifications, redaction and outage isolation.
- Persistent schedule CRUD and a foreground five-field cron daemon with
  timezone support, overlap prevention and shutdown cancellation.
- Windows kill-on-close Job Objects and Unix process groups for descendant
  cancellation; native child-tree tests and engine-specific Docker targets.
- Go module and Cobra CLI with validated YAML/environment/CLI precedence.
- Secure cancellable native runner with bounded diagnostics and secret redaction.
- PostgreSQL custom archive backup/restore and table/schema restore selectors.
- Oracle MySQL 8.x/InnoDB SQL dump/restore, table backup selectors, native TLS,
  version compatibility checks and a real Docker backup-destroy-restore drill.
- Confined local storage, versioned metadata, mandatory SHA-256 verification,
  streaming none/gzip/zstd, retention, verify/inspect/delete/config commands.
- Unit/security/failure-injection tests, benchmarks, PostgreSQL Docker restore
  drill, Make targets, Docker packaging, and cross-platform CI builds.

### Changed
- Grouped root help, command/subcommand workflows and realistic examples;
  corrected configuration-derived defaults and destructive-operation wording.
- Actionable CLI errors with usage/help navigation, typo suggestions and valid
  compression/type/backend values; unknown commands now return failure.
- Clear inherited PostgreSQL host-address/service overrides so configured
  targets remain authoritative during backup, preflight and restore.
- Require Go 1.26+ for the selected dependencies and os.Root confinement.
- Document PostgreSQL custom archives, unique UTC backup filenames, private
  verified restore snapshots, and conservative PostgreSQL version compatibility.
- Reject arbitrary native extra_flags and omit skip-verify. Incremental and
  differential strategies fail explicitly rather than generating full dumps.

### Documentation baseline
- Comprehensive architecture and design blueprint for production-grade database backup CLI.
- Standardized configuration schema (`dbvault.yaml`) supporting environment-driven secret resolution.
- Clean Architecture package boundary specifications and Go interface definitions (`database.Adapter`, `storage.Provider`, `compression.Compressor`).
- Complete documentation suite including:
  - Getting started tutorial and OS installation guides (Linux, macOS, Windows).
  - CLI command reference with flags and exit codes.
  - Backup and restore lifecycle specifications with streaming pipeline designs.
  - Database adapter specifications for PostgreSQL, MySQL, MongoDB, and SQLite.
  - Storage provider documentation covering local filesystems, S3, GCS, and Azure Blob.
  - Security architecture, threat model, and permission enforcement rules.
  - Testing strategy including unit tests, race detection, and disaster recovery drills.
  - Development and extension guides.
  - Troubleshooting diagnostics matrix for operational errors.
  - Multi-phase project roadmap.
  - Architecture Decision Records (ADRs 0001 - 0006).
- Contributor guidelines (`CONTRIBUTING.md`) and Security vulnerability disclosure policy (`SECURITY.md`).
