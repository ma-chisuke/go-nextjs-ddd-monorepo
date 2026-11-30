# The container image that prepares the database of an environment at deploy
# time: one ECS task runs it before the services start, and
# infra/modules/database defines that task. db/prepare.sh says what it does.
# The build context is the root of the repository, because the image holds
# db/bootstrap.sql and the schema.sql of every context. `make test-db-image`
# and `make images` build it (tools/scripts/db-image.sh, images.sh); by hand:
#
#   docker build --file db/Dockerfile --tag db \
#     $(tools/scripts/lock-pins.sh pgschema | sed 's/^/--build-arg /') .
#
# db/Dockerfile.dockerignore names what enters the build.
#
# The base is the image of PostgreSQL that compose.yaml runs, for its psql and
# bash; no server starts in it. pgschema is the release that mise.toml pins:
# the build arguments carry the file of the release and its SHA-256, as
# mise.lock records them for Linux, so an update of pgschema in mise.toml
# changes this image with it. A build without the arguments stops at the
# first ADD, with the name of the argument that is missing.
#
# Renovate updates the tag and the digest of the base image; keep them those
# of compose.yaml.

ARG TARGETARCH

# pgschema for each platform of the image, in a stage named after the value of
# TARGETARCH for that platform. The stage pgschema is the one of the platform
# of the build, so a build downloads one binary only.
FROM scratch AS amd64
ARG PGSCHEMA_FILE_AMD64
ARG PGSCHEMA_SHA256_AMD64
ADD --chmod=0755 --checksum=${PGSCHEMA_SHA256_AMD64:?pass-the-arguments-of-tools/scripts/lock-pins.sh} \
    https://github.com/pgplex/pgschema/releases/download/${PGSCHEMA_FILE_AMD64:?pass-the-arguments-of-tools/scripts/lock-pins.sh} /pgschema

FROM scratch AS arm64
ARG PGSCHEMA_FILE_ARM64
ARG PGSCHEMA_SHA256_ARM64
ADD --chmod=0755 --checksum=${PGSCHEMA_SHA256_ARM64:?pass-the-arguments-of-tools/scripts/lock-pins.sh} \
    https://github.com/pgplex/pgschema/releases/download/${PGSCHEMA_FILE_ARM64:?pass-the-arguments-of-tools/scripts/lock-pins.sh} /pgschema

FROM ${TARGETARCH} AS pgschema

FROM docker.io/library/postgres:18.7@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328

LABEL org.opencontainers.image.title="db" \
      org.opencontainers.image.description="Prepares the database: roles, schemas, and the schema of every context" \
      org.opencontainers.image.source="https://github.com/ma-chisuke/go-nextjs-ddd-monorepo" \
      org.opencontainers.image.licenses="MIT-0"

COPY --from=pgschema /pgschema /usr/local/bin/pgschema

# The files at the paths of the repository, as db/prepare.sh expects them:
# the whole build context, which holds db/bootstrap.sql, db/prepare.sh, and
# the schema.sql of each context, and nothing else (db/Dockerfile.dockerignore).
# A repository without a context has no schema.sql yet; the image then runs
# db/bootstrap.sql alone.
WORKDIR /app
COPY . ./

# The user postgres of the base image, by number, so that a runtime can see
# that it is not root without reading /etc/passwd. The script writes no file,
# so the root file system can be read-only.
USER 999:999

# The task runs once and stops; there is no server whose health to check.
HEALTHCHECK NONE

ENTRYPOINT ["/app/db/prepare.sh"]
CMD []
