# Installation Guide

Install DBVault `v0.10.3` with Go below or download the archive for your platform from GitHub Releases.

Binary/container assets become available after the release workflow succeeds.
For a monitoring host, follow [independent monitoring](independent-monitoring.md):
database tools and producer encryption keys are unnecessary for default health
checks against shared storage. The example Python freshness probe requires
Python 3 and is shipped in the source tree under `scripts/monitor-backups.py`.

This document describes how to install DBVault, configure native database dependencies across supported operating systems, and verify your environment.

The current source requires Go 1.26.0 or later and specifies Go 1.26.12 as its
preferred toolchain. CI reads the toolchain selection from `go.mod`.
Published releases include binary archives. The tag-triggered workflow builds
Linux amd64/arm64, macOS amd64/arm64 and Windows amd64, injecting the real tag,
commit and UTC build time into `dbvault version`. It publishes archives only when
maintainers push a release tag. Native database tools are not included in those
archives. The `v0.10.0` Docker targets provide PostgreSQL 16, 17, or 18
clients, MySQL 8.4 clients, MongoDB Database Tools 100.20.1, or embedded SQLite. Choose the target for your engine.
The MySQL image ships `mysql`, `mysqldump` and `mysqlbinlog` for DBVault's
workflows. As of `v0.9.1`, it omits MySQL Shell (`mysqlsh`). The MongoDB image
uses `mongodump` and `mongorestore` for backup and restore.

## Install with Go

```bash
go install github.com/sungphan/DBVault/cmd/dbvault@v0.10.3
dbvault --help
dbvault version
dbvault update check
```

The new module path applies to tags starting at `v0.10.1`. For `v0.10.0` and
earlier, download an archive from GitHub Releases. `go install` places `dbvault` (Windows:
`dbvault.exe`) in `GOBIN`, or `GOPATH/bin` if unset; add that directory to `PATH`.

`dbvault update check` compares the installed version with GitHub's latest
published stable DBVault release and prints the exact versioned `go install`
command plus the official release page. Prebuilt binary users can use that page
to choose an asset for their platform. The checker reads release metadata only;
it never downloads or replaces a binary. A successful result is cached in the
user cache directory for 24 hours; pass `--force` to check again immediately.

## Prebuilt archives

Published assets are listed at [GitHub Releases](https://github.com/sungphan/DBVault/releases).
The prepared workflow produces `dbvault_vX.Y.Z_OS_ARCH.tar.gz` (Windows `.zip`),
each containing the executable, README.md and LICENSE. Download `checksums.txt`
alongside your archive; from that directory run
`sha256sum -c checksums.txt --ignore-missing`. PowerShell users can compare
`Get-FileHash ARCHIVE -Algorithm SHA256` with the matching manifest entry.
Prebuilt binaries do not require Go; native database tools still apply.

`version` uses explicit release linker metadata when supplied. Module installs
report Go's module version. Source builds report `dev` and available VCS revision,
including `-dirty` for modified checkouts. Without a linker build date, Built is
`unknown`; a commit timestamp is not presented as a build timestamp.

---

## 1. Overview & Architecture Dependency Note

> [!IMPORTANT]
> **Native Tool Dependency:**
> Standalone DBVault binaries use native logical dump/restore tools for PostgreSQL, MySQL and MongoDB. `dbvault init` discovers tools in `PATH` and supported installation locations and saves their absolute paths. SQLite uses the embedded driver and needs no client executable.

---

## 2. System Requirements

- **Supported Operating Systems:**
  - Linux (Ubuntu, Debian, RHEL, CentOS, Alpine)
  - macOS (Apple Silicon & Intel)
  - Windows (Windows 10, 11, Windows Server 2019/2022)
- **Go Version:** Go 1.26 or higher (to compile from source).

---

## 3. Installing Native Database Tools

### 3.1 PostgreSQL Tools (`pg_dump`, `pg_restore`, `psql`)

#### Linux (Debian / Ubuntu):
```bash
sudo apt-get update
sudo apt-get install -y postgresql-client
```

#### Linux (RHEL / Fedora / AlmaLinux):
```bash
sudo dnf install -y postgresql
```

#### macOS (Homebrew):
```bash
brew install libpq
# Add libpq to PATH if keg-only:
echo 'export PATH="/opt/homebrew/opt/libpq/bin:$PATH"' >> ~/.zshrc
source ~/.zshrc
```

#### Windows:
1. Download the official PostgreSQL installer from [postgresql.org](https://www.postgresql.org/download/windows/).
2. During installation, ensure the **Command Line Tools** component is selected.
3. Add the PostgreSQL `bin` directory to your System `Path` environment variable:
   ```text
   C:\Program Files\PostgreSQL\16\bin
   ```
4. Verify in PowerShell:
   ```powershell
   pg_dump --version
   psql --version
   ```

---

### 3.2 MySQL Tools (`mysqldump`, `mysql`)

#### Linux (Debian / Ubuntu):
```bash
sudo apt-get update
sudo apt-get install -y default-mysql-client
```

#### Linux (RHEL / Fedora):
```bash
sudo dnf install -y mysql
```

#### macOS (Homebrew):
```bash
brew install mysql-client
echo 'export PATH="/opt/homebrew/opt/mysql-client/bin:$PATH"' >> ~/.zshrc
source ~/.zshrc
```

#### Windows:
1. Download MySQL Community Server or MySQL Shell from [dev.mysql.com](https://dev.mysql.com/downloads/installer/).
2. Add the MySQL `bin` directory to System `Path`:
   ```text
   C:\Program Files\MySQL\MySQL Server 8.0\bin
   ```
3. Verify in PowerShell:
   ```powershell
   mysqldump --version
   mysql --version
   ```

---

### 3.3 MongoDB Tools (`mongodump`, `mongorestore`)

Install the same Database Tools 100.x version for the local `mongodump` and
`mongorestore` binaries. Starting with DBVault `v0.10.0`, restoring an existing
archive allows the same or a newer patch in the archive's 100.MINOR series.
The published `v0.9.2` requires an exact tools version match.

Installation options:
- **Ubuntu/Debian:** Install the official Database Tools package using
  [MongoDB's installation instructions](https://www.mongodb.com/docs/database-tools/installation/installation/).
- **macOS:** `brew install mongodb-database-tools`
- **Windows:** Download MongoDB Database Tools MSI from mongodb.com.

---

### 3.4 SQLite

The binary embeds a pure Go SQLite driver. No external `sqlite3` installation
is required. Both source and restore destination files must already exist.

### 3.5 Docker targets

`docker build --target postgres -t dbvault:postgres .` builds the default image.
Use `--target mysql`, `mongodb` or `sqlite` for other engines. The current
Dockerfile builds the PostgreSQL and MongoDB client images on Alpine 3.25.
Every base image is pinned by digest; Dependabot proposes digest updates.
PostgreSQL clients come from the official PostgreSQL Alpine image selected by
the `POSTGRES_MAJOR` build argument: 16 (default), 17 or 18, for example
`docker build --target postgres --build-arg POSTGRES_MAJOR=18 -t dbvault:postgres18 .`.
Use the image matching the server's major version: DBVault rejects other
`pg_dump` majors, and a newer `pg_restore` cannot restore into PostgreSQL 16
(it sets `transaction_timeout`, which 16 does not recognize).
MongoDB uses a DBVault rebuild of Database Tools 100.20.1 with patched
x/net and x/crypto dependencies. MySQL uses Oracle MySQL 8.4 clients.
For an existing MongoDB backup, use a restore tool from the same Database Tools
100.MINOR series as its manifest, at the same or a newer patch; 100.20.1 restores
100.20.0 backups. Every runtime uses a non-root user. Mount
a config, private backup directory and any SQLite database with permissions
for that user.
Set credentials by environment variable name or secret injection. The release
workflow publishes Linux amd64/arm64 images to GHCR and Docker Hub after the
binary release succeeds. For local builds, `VERSION`, `COMMIT` and `BUILD_DATE`
are optional and default to development metadata.

To package an already cross-compiled Linux binary, Buildx can override the build
stage with a named context:
`docker build --build-context build=bin/linux-amd64 --target postgres -t dbvault:postgres .`
The context directory must contain the executable named `dbvault` for the image's
architecture. This route was used to smoke-test all four final runtime targets.

#### Container security updates

The current Dockerfile retains UID/GID 999 for PostgreSQL and MongoDB and
includes the four PostgreSQL clients (`pg_dump`, `pg_restore`, `psql`,
`pg_basebackup`) and two MongoDB clients (`mongodump`, `mongorestore`).
PostgreSQL clients keep TLS, LDAP, GSSAPI, gzip, LZ4 and Zstandard support.
MongoDB clients are built with CGO and the upstream `gssapi,failpoints` tags.
Both runtimes include CA certificates and timezone data.

The MongoDB Tools rebuild starts from upstream source commit
`99fd6bc7140e31e0287a9b4ef7e03194d834c7f0` (the 100.20.1 security release),
verified by SHA-256 in the Dockerfile. Its Go dependencies use x/net 0.64.0
and x/crypto 0.60.0. The reported source commit ends with `-dbvault` to
identify the rebuild. CI tests archive restore in both directions with upstream
tools. Images up to v0.9.2 packaged 100.20.0 from commit
`7536fd7f3d67f5115de3eb2e271b327b7ce329b9`.
The runtime includes the Kerberos libraries required by GSSAPI.

PostgreSQL and MongoDB runtime builds require OpenSSL (`libssl3` and
`libcrypto3`) 3.5.10-r0 or newer, musl 1.2.6-r7 or newer and BusyBox/ssl_client
1.38.0-r9 or newer from Alpine 3.25. Moving from Alpine 3.24 clears the Docker
Scout findings for CVE-2026-107891 (musl) and CVE-2026-140044 (BusyBox), which
Scout evaluated against the newer branch's fixed versions. CI checks the
installed versions. See the [OpenSSL advisory](https://openssl-library.org/news/secadv/20261124.txt)
and [Alpine BusyBox advisory](https://security.alpinelinux.org/vuln/CVE-2026-140044).

The MySQL image applies every pending Oracle Linux 9 errata from
`ol9_baseos_latest` (for example zstd, glib2 and the GCC runtime) while
leaving the MySQL packages from the base image unchanged.

Container builds in CI and releases fail when Grype finds a high or critical
vulnerability that already has a fix. A weekly workflow rebuilds the latest
release's images without layer cache and pushes them to the same tags. It uses
the current default-branch SQLite base digest while keeping application code at
the release tag. Pull again to update a deployment.

Release images are signed with Sigstore keyless signing from the GitHub
workflow identity and carry SBOM and provenance attestations. Verify a tag
before deployment:

```bash
cosign verify sungp2708/dbvault:mysql \
  --certificate-identity-regexp '^https://github.com/sungphan/DBVault/\.github/workflows/images\.yml@' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Scan each final image digest because advisory data changes over time.
PostgreSQL 17/18 images and the MongoDB 100.20.1 rebuild start with `v0.10.0`.
See the changelog for the client updates shipped in `v0.9.2`.

Docker Hub provides moving aliases and versioned tags. Check the [Docker Hub tags](https://hub.docker.com/r/sungp2708/dbvault/tags)
for available versions and sizes.

#### Versioned GitHub Container Registry images

Releases published under the new GitHub namespace use the following tag patterns.
For older tags, check Docker Hub availability using the link above.

| Engine | Image tag pattern |
|---|---|
| PostgreSQL 16 | `ghcr.io/sungphan/dbvault:vX.Y.Z-postgres16` |
| PostgreSQL 17 | `ghcr.io/sungphan/dbvault:vX.Y.Z-postgres17` |
| PostgreSQL 18 | `ghcr.io/sungphan/dbvault:vX.Y.Z-postgres18` |
| MySQL 8.4 | `ghcr.io/sungphan/dbvault:vX.Y.Z-mysql8.4` |
| MongoDB 8 | `ghcr.io/sungphan/dbvault:vX.Y.Z-mongodb8` |
| SQLite | `ghcr.io/sungphan/dbvault:vX.Y.Z-sqlite` |

Replace `vX.Y.Z` with an actual published tag. Pin the returned image digest for
repeatable deployments. Maintainers must verify GHCR package visibility/access
after the first push; workflow publication does not itself make a package public.

For a local build, this Bash example mounts a reviewed config and private backup
directory, and passes a password by environment-variable name:

```bash
docker build --target postgres -t dbvault:postgres .
# Set DB_PASSWORD securely in the current environment first.
docker run --rm --env DB_PASSWORD \
  --mount type=bind,src="$PWD/dbvault.yaml",dst=/config/dbvault.yaml,readonly \
  --mount type=bind,src="$PWD/backups",dst=/backups \
  dbvault:postgres backup --config /config/dbvault.yaml
```

Use `/backups` as the local storage path in the mounted config and ensure the
directory is writable by the image's non-root user. The database host must be
reachable from the container; `localhost` refers to the container itself.
For scheduling, use the [CronJob example](scheduling.md#4-kubernetes-cronjob).

#### PostgreSQL recovery drills

Release `v0.4.0` supports drills on the CLI host using a trusted Docker daemon and
a preloaded official `postgres:<source-major>-bookworm` image. No host database
tools or production credentials are used by the drill. Run it on the host;
the published backup images do not include Docker or a mounted Docker socket.

```bash
docker pull postgres:16-bookworm
dbvault recovery drill --target ACTUAL-BACKUP-NAME --recovery-database recovery_check --dry-run
dbvault recovery drill --target ACTUAL-BACKUP-NAME --recovery-database recovery_check --confirm --cleanup
```

The example is for a PostgreSQL 16 backup. Extensions must be present in the
official target image; an unavailable extension makes the drill fail rather than
claiming recoverability. Custom images/hooks and existing-server targets are unsupported.

---

## 4. Building DBVault from Source

Clone the repository and compile using Go:

```bash
# Clone the repository
git clone https://github.com/sungphan/DBVault.git
cd DBVault

# Build the executable
go mod download
go test ./...
go build -ldflags="-s -w" -o bin/dbvault ./cmd/dbvault
```

### Installing Binary into System PATH

#### Linux / macOS:
```bash
sudo install -m 0755 bin/dbvault /usr/local/bin/dbvault
```

#### Windows:
Place `dbvault.exe` into a directory that is in your system `Path` (such as `C:\Windows\System32` or a dedicated `C:\Tools\bin` directory).

---

## 5. Verification

Verify that DBVault is correctly installed and all dependencies are registered:

```bash
# Check version
dbvault version

# Run self-check on database tools
dbvault test --config dbvault.yaml
```
