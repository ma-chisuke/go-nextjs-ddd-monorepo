# The container image of the frontend, the Next.js app (TPL-0014). The build
# context is the root of the repository, because the frontend is a package of
# the pnpm workspace and installs from the lockfile at the root. `make up`
# and `make images` build it (tools/scripts/stack.sh, images.sh); by hand:
#
#   docker build --file frontend/Dockerfile --tag web \
#     $(tools/scripts/lock-pins.sh pnpm | sed 's/^/--build-arg /') .
#
# frontend/Dockerfile.dockerignore names what enters the build.
#
# The build stage installs the dependencies that pnpm-lock.yaml names, with
# the Node of mise.toml and the pnpm of mise.toml, and runs `next build`,
# whose standalone output is a server with only the files that it needs. The
# image holds that output and nothing else, on distroless Node, and runs it as
# a user other than root (TPL-0024).
#
# Renovate updates the tags and the digests of both images. The Node of both
# must be the Node of mise.toml.

ARG TARGETARCH

# pnpm, the release that mise.toml pins and `make setup` installs on Linux:
# the build arguments carry the file of the release and its SHA-256, as
# mise.lock records them, so an update of pnpm changes this image with it.
# package.json names the same version, and pnpm refuses to install as
# another. One stage for each platform of the image, named after the value of
# TARGETARCH; the stage pnpm is the one of the platform of the build. A build
# without the arguments stops at the first ADD, with the name of the argument
# that is missing. Node no longer ships Corepack.
FROM scratch AS amd64
ARG PNPM_FILE_AMD64
ARG PNPM_SHA256_AMD64
ADD --checksum=${PNPM_SHA256_AMD64:?pass-the-arguments-of-tools/scripts/lock-pins.sh} \
    https://github.com/pnpm/pnpm/releases/download/${PNPM_FILE_AMD64:?pass-the-arguments-of-tools/scripts/lock-pins.sh} /pnpm.tar.gz

FROM scratch AS arm64
ARG PNPM_FILE_ARM64
ARG PNPM_SHA256_ARM64
ADD --checksum=${PNPM_SHA256_ARM64:?pass-the-arguments-of-tools/scripts/lock-pins.sh} \
    https://github.com/pnpm/pnpm/releases/download/${PNPM_FILE_ARM64:?pass-the-arguments-of-tools/scripts/lock-pins.sh} /pnpm.tar.gz

FROM ${TARGETARCH} AS pnpm

FROM docker.io/library/node:26.15.1-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS build

# The release is an archive with the program and the files that it needs
# next to it.
RUN --mount=type=bind,from=pnpm,source=/pnpm.tar.gz,target=/tmp/pnpm.tar.gz \
    mkdir /opt/pnpm \
    && tar --extract --gzip --file /tmp/pnpm.tar.gz --directory /opt/pnpm \
    && ln -s /opt/pnpm/pnpm /usr/local/bin/pnpm

# No usage data leaves the build.
ENV NEXT_TELEMETRY_DISABLED=1 \
    CI=true

WORKDIR /src

# The dependencies first, in a layer of their own, so that a change to the
# code does not install them again. Only the frontend and what it depends on:
# the tools of the root package (textlint, Redocly) stay out. The settings of
# pnpm-workspace.yaml apply here too, such as the refusal of build scripts.
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY frontend/package.json frontend/
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --filter frontend...

COPY frontend/ frontend/

# The standalone server serves the static files of the build only when they
# sit next to it.
WORKDIR /src/frontend
RUN node_modules/.bin/next build \
    && cp -R .next/static .next/standalone/frontend/.next/static

# distroless Node: the runtime, CA certificates, time zone data, and a user
# "nonroot"; no shell and no package manager.
FROM gcr.io/distroless/nodejs26-debian13:nonroot@sha256:1999add58ac3e8267655ac284abb7a518edd4bc39c2d41fa77beb50844421661

LABEL org.opencontainers.image.title="web" \
      org.opencontainers.image.description="The Next.js frontend" \
      org.opencontainers.image.source="https://github.com/ma-chisuke/go-nextjs-ddd-monorepo" \
      org.opencontainers.image.licenses="MIT-0"

WORKDIR /app
COPY --from=build /src/frontend/.next/standalone ./
COPY frontend/healthcheck.mjs ./healthcheck.mjs

# Every address, so that the platform reaches the server, on the port below.
# Next.js adds no span of its own to a call of an API: the client of the API
# adds one, as the conventions of HTTP describe it, and carries the trace on
# (src/lib/telemetry/client.ts).
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    NEXT_OTEL_FETCH_DISABLED=1 \
    HOSTNAME=0.0.0.0 \
    PORT=3000

# The user "nonroot" of distroless, by number, so that a runtime can see that
# it is not root without reading /etc/passwd.
USER 65532:65532

EXPOSE 3000

# Node checks the health of the server, because the image has no shell or
# curl. ECS ignores this instruction; its task definition runs the same
# command.
HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --start-interval=1s --retries=3 \
    CMD ["/nodejs/bin/node", "/app/healthcheck.mjs"]

# The entrypoint of the base image is Node.
CMD ["frontend/server.js"]
