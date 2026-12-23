# PostgreSQL client major packaged by the postgres target: 16, 17 or 18.
# Each must match the server major it backs up, so releases publish one image per major.
ARG POSTGRES_MAJOR=16

FROM --platform=$BUILDPLATFORM golang:1.26.12-bookworm@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build -p 2 -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" -o /dbvault ./cmd/dbvault

FROM mysql:8.4@sha256:32e5836cf9530d670b55a27114f647c7d6bca27efacb87b47f83b41e7362c378 AS mysql-native-tools
# Preserve the minimal image's clients while adding its matching signed binlog tool.
RUN microdnf --disablerepo='*' --enablerepo=ol9_baseos_latest install -y cpio \
    && microdnf clean all \
    && mkdir /tmp/dbvault-client \
    && cd /tmp/dbvault-client \
    && curl --connect-timeout 15 --max-time 120 -fL \
       "https://repo.mysql.com/yum/mysql-8.4-community/el/9/$(uname -m)/mysql-community-client-${MYSQL_VERSION}.$(uname -m).rpm" \
       -o client.rpm \
    && rpm --import /etc/pki/rpm-gpg/RPM-GPG-KEY-mysql \
    && rpm --checksig client.rpm \
    && rpm2cpio client.rpm | cpio -id ./usr/bin/mysqlbinlog \
    && install -m 0755 /tmp/dbvault-client/usr/bin/mysqlbinlog /usr/bin/mysqlbinlog \
    && rm -rf /tmp/dbvault-client \
    && mysqlbinlog --version

FROM mysql:8.4@sha256:32e5836cf9530d670b55a27114f647c7d6bca27efacb87b47f83b41e7362c378 AS mysql
# DBVault runs as mysql directly and uses the classic clients. Apply every
# pending Oracle Linux errata (glibc, zstd, glib2, gcc runtime, ...); the MySQL
# repositories stay disabled so the server and client packages do not move.
# The minimum versions (ELSA-2026-111466, ELSA-2026-111400, ELSA-2026-119875)
# fail the build on a stale mirror; raising them also invalidates the cached upgrade layer.
RUN microdnf --disablerepo='*' --enablerepo=ol9_baseos_latest upgrade -y \
    && microdnf --disablerepo='*' --enablerepo=ol9_baseos_latest install -y \
        'openssl >= 1:3.5.10-1.0.1.el9_9' 'openssl-libs >= 1:3.5.10-1.0.1.el9_9' \
        'rpm >= 4.16.1.3-45.el9_9' 'rpm-libs >= 4.16.1.3-45.el9_9' \
        'gnutls >= 3.8.10-10.el9_9' \
        'glibc >= 2.34-284.0.1.el9_8.4' 'glibc-common >= 2.34-284.0.1.el9_8.4' \
        'glibc-minimal-langpack >= 2.34-284.0.1.el9_8.4' \
    && microdnf clean all \
    && rpm -e mysql-shell \
    && rm -rf /usr/lib/mysqlsh /usr/libexec/mysqlsh /usr/share/mysqlsh /root/.mysqlsh \
    && rm -f /usr/local/bin/gosu
COPY --from=mysql-native-tools /usr/bin/mysqlbinlog /usr/bin/mysqlbinlog
COPY --from=build /dbvault /usr/local/bin/dbvault
USER mysql
WORKDIR /var/lib/mysql
ENTRYPOINT ["dbvault"]

FROM golang:1.26.12-alpine3.25@sha256:e48d0fb2a2d1aa6959b08cc4424ac6ec0f166af3812b6beec13b56dfc401c674 AS mongodb-tools
RUN apk add --no-cache build-base krb5-dev curl
WORKDIR /tools
# 100.20.1 security release; its archive format matches existing 100.20.0 backups.
RUN curl --fail --location --retry 3 \
        https://codeload.github.com/mongodb/mongo-tools/tar.gz/99fd6bc7140e31e0287a9b4ef7e03194d834c7f0 \
        -o source.tar.gz \
    && echo "f7cf82a58c73bbf5ebe80a1fba787dc0b75d481c6e8b31a81e30cce10efc4086  source.tar.gz" | sha256sum -c - \
    && tar -xzf source.tar.gz --strip-components=1 \
    && rm source.tar.gz
ENV GOFLAGS=-mod=mod
RUN set -eu; \
    go get golang.org/x/net@v0.64.0 golang.org/x/crypto@v0.60.0 \
    && for tool in mongodump mongorestore; do \
        CGO_ENABLED=1 go build -p 2 -trimpath -buildmode=pie -tags=gssapi,failpoints \
            -ldflags "-s -w -X main.VersionStr=100.20.1 -X main.GitCommit=99fd6bc7140e31e0287a9b4ef7e03194d834c7f0-dbvault" \
            -o /out/$tool ./$tool/main/$tool.go; \
       done

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS mongodb
RUN apk upgrade --no-cache \
    && apk add --no-cache ca-certificates krb5-libs tzdata \
        'libssl3>=3.5.10-r0' 'libcrypto3>=3.5.10-r0' 'musl>=1.2.6-r7' \
        'busybox>=1.38.0-r9' 'ssl_client>=1.38.0-r9' \
    && delgroup ping \
    && addgroup -g 999 -S mongodb \
    && adduser -u 999 -S -D -H -G mongodb -h /data/db mongodb \
    && mkdir -p /data/db \
    && chown mongodb:mongodb /data/db
COPY --from=mongodb-tools /out/mongodump /out/mongorestore /usr/bin/
COPY --from=mongodb-tools /tools/LICENSE.md /usr/share/licenses/mongodb-tools/LICENSE.md
COPY --from=build /dbvault /usr/local/bin/dbvault
ENV HOME=/data/db
USER mongodb
WORKDIR /data/db
ENTRYPOINT ["dbvault"]

# Keep the image reference literal for Dependabot; scheduled refreshes override this stage.
FROM gcr.io/distroless/static:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS sqlite-base
FROM sqlite-base AS sqlite
COPY --from=build /dbvault /usr/local/bin/dbvault
WORKDIR /tmp
ENTRYPOINT ["/usr/local/bin/dbvault"]

# Client major must match the backup server major under DBVault's policy.
# pg_restore 17+ emits SET transaction_timeout, which PostgreSQL 16 rejects.
# One pinned stage per major keeps every digest visible to Dependabot; BuildKit
# builds only the stage that POSTGRES_MAJOR selects.
FROM postgres:16-alpine3.25@sha256:8b1bbf3ac5d470303d7527c747efb286ceda32b3eded14a0af0f5be860c1f8c6 AS postgres-tools-16
FROM postgres:17-alpine3.25@sha256:6317944d81b1119052f9ebacec92ed738d545f44a543ab7898d083f9591db5e5 AS postgres-tools-17
FROM postgres:18-alpine3.25@sha256:28d7b78a525431923d3d0131e6c35b0daea76c6f05d764fecfadc72f6203e607 AS postgres-tools-18
FROM postgres-tools-${POSTGRES_MAJOR} AS postgres-tools

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS postgres
ARG POSTGRES_MAJOR
LABEL io.dbvault.postgres-major=${POSTGRES_MAJOR}
RUN apk upgrade --no-cache \
    && apk add --no-cache ca-certificates krb5-libs libldap libedit \
        'libssl3>=3.5.10-r0' 'libcrypto3>=3.5.10-r0' 'musl>=1.2.6-r7' \
        'busybox>=1.38.0-r9' 'ssl_client>=1.38.0-r9' \
        lz4-libs zstd-libs zlib tzdata \
    && delgroup ping \
    && addgroup -g 999 -S postgres \
    && adduser -u 999 -S -D -H -G postgres -h /var/lib/postgresql postgres \
    && mkdir -p /var/lib/postgresql /var/run/postgresql \
    && chown postgres:postgres /var/lib/postgresql /var/run/postgresql
COPY --from=postgres-tools /usr/local/bin/pg_dump /usr/local/bin/pg_restore /usr/local/bin/psql /usr/local/bin/pg_basebackup /usr/local/bin/
COPY --from=postgres-tools /usr/local/lib/libpq.so* /usr/local/lib/
COPY --from=build /dbvault /usr/local/bin/dbvault
ENV HOME=/var/lib/postgresql
USER postgres
WORKDIR /var/lib/postgresql
ENTRYPOINT ["dbvault"]
