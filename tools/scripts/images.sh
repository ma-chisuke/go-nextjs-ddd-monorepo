#!/usr/bin/env bash
# The container images that an environment runs (TPL-0014): one for each
# bounded context, `web` for the frontend, `db`, which prepares the database
# before a deployment, and `collector`, the collector of OpenTelemetry beside
# every process (TPL-0035).
#
# Usage: images.sh list                  the names of the images
#        images.sh tag <image>           the tag of the image
#        images.sh sources <image>       the paths that the image is built from
#        images.sh build <image> <ref>   build the image as <ref>, for linux/amd64;
#                                        the collector must also accept its
#                                        configuration
#        images.sh push <registry>       build and push each image whose tag the
#                                        registry does not hold yet; <registry>
#                                        is <account>.dkr.ecr.<region>.amazonaws.com
#
# Run from the root of the repository.
#
# The tag of an image is a hash of the files that it is built from, as Git
# holds them, and of what mise.lock records for the tool that its build
# installs (tools/scripts/lock-pins.sh): pnpm in the image of the frontend,
# pgschema in the image that prepares the database. A change to one context
# therefore gives a new tag to the image of that context alone, the task
# definitions of the other contexts stay as they are, and a deployment
# restarts only what changed. The paths of a
# context are complete because a context imports nothing of another context
# (`make lint-arch`): its command, its own packages, the platform packages,
# and the module files.
#
# `push` needs Docker, and AWS credentials that may push to Amazon ECR. The
# repositories are immutable, so an existing tag is never built again.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

contexts() {
  local dir
  for dir in backend/cmd/*/; do
    [ -f "${dir}main.go" ] || continue
    dir=${dir%/}
    printf '%s\n' "${dir##*/}"
  done
}

list() {
  contexts
  printf '%s\n' web db collector
}

# grep reads the whole list: with -q it would stop at the first match, and
# the list, still writing, would fail the pipeline (pipefail). That happened
# on a busy runner, for an image that is not the last of the list.
known() {
  list | grep -x -- "$1" > /dev/null || {
    echo "images: no image is named \"$1\"; the images are: $(list | tr '\n' ' ')" >&2
    exit 2
  }
}

sources() {
  local image="$1" file
  case "$image" in
    web)
      printf '%s\n' frontend package.json pnpm-lock.yaml pnpm-workspace.yaml
      ;;
    db)
      printf '%s\n' db
      # Without a context, the pattern stays as it is, and names no file.
      for file in backend/internal/*/internal/adapter/postgres/schema.sql; do
        [ ! -f "$file" ] || printf '%s\n' "$file"
      done
      ;;
    collector)
      printf '%s\n' infra/collector
      ;;
    *)
      printf '%s\n' "backend/cmd/$image" "backend/internal/$image" backend/internal/platform \
        backend/go.mod backend/go.sum backend/Dockerfile backend/.dockerignore
      ;;
  esac
}

# pins <image>: the build arguments that carry the release of the tool that
# the image installs, one NAME=value per line; nothing for an image of a
# context, which installs none.
pins() {
  case "$1" in
    web) tools/scripts/lock-pins.sh pnpm ;;
    db) tools/scripts/lock-pins.sh pgschema ;;
  esac
}

# The names, modes, and contents of the files, as the index of Git has them,
# and the pins.
tag() {
  local image="$1" listed
  listed=$(pins "$image")
  {
    sources "$image" | xargs git ls-files -s --
    printf '%s' "$listed"
  } | git hash-object --stdin | cut -c 1-16
}

build() {
  local image="$1" ref="$2" listed pin
  local args=()
  listed=$(pins "$image")
  while IFS= read -r pin; do
    [ -z "$pin" ] || args+=(--build-arg "$pin")
  done <<< "$listed"
  case "$image" in
    web)
      docker build --platform linux/amd64 "${args[@]}" --file frontend/Dockerfile --tag "$ref" .
      ;;
    db)
      docker build --platform linux/amd64 "${args[@]}" --file db/Dockerfile --tag "$ref" .
      ;;
    collector)
      docker build --platform linux/amd64 --tag "$ref" infra/collector
      validate_collector "$ref"
      ;;
    *)
      docker build --platform linux/amd64 --build-arg "CONTEXT=$image" --tag "$ref" backend
      ;;
  esac
}

# validate_collector <ref>: the collector of the image accepts its
# configuration, with its own command, so that a configuration that it
# refuses is never pushed: in a task, it would stop at once, and its task
# with it. The variables are those that the modules set, the credentials are
# placeholders, which `validate` reads but sends nowhere, and the container
# has no network.
validate_collector() {
  local ref="$1"
  docker run --rm --platform linux/amd64 --network none --read-only --cap-drop ALL \
    --env AWS_REGION=ap-northeast-1 --env AWS_ACCESS_KEY_ID=AKIDVALIDATE --env AWS_SECRET_ACCESS_KEY=validate \
    --env SPANS_LOG_GROUP=/stg/validate --env SPANS_LOG_STREAM=spans \
    "$ref" validate --config /etc/otelcol-contrib/config.yaml || {
      echo "images: the collector of $ref refuses its configuration, infra/collector/config.yaml" >&2
      return 1
    }
}

push() {
  local registry="$1" image ref region dirty
  case "$registry" in
    *.dkr.ecr.*.amazonaws.com) ;;
    *)
      echo "images: \"$registry\" is not a registry of Amazon ECR, such as 111111111111.dkr.ecr.ap-northeast-1.amazonaws.com" >&2
      exit 2
      ;;
  esac
  region=${registry#*.dkr.ecr.}
  region=${region%.amazonaws.com}

  # A tag describes what Git holds; a file that differs from it would be
  # built into an image under the tag of another content.
  dirty=$({
    for image in $(list); do sources "$image"; done
    echo mise.lock
  } | xargs git status --porcelain --)
  if [ -n "$dirty" ]; then
    echo "images: commit or discard the changes to the sources of the images first:" >&2
    printf '%s\n' "$dirty" >&2
    exit 1
  fi

  aws ecr get-login-password --region "$region" \
    | docker login --username AWS --password-stdin "$registry" > /dev/null

  for image in $(list); do
    ref="$registry/$image:$(tag "$image")"
    if aws ecr describe-images --region "$region" --repository-name "$image" \
      --image-ids "imageTag=${ref##*:}" > /dev/null 2>&1; then
      echo "images: $ref is in the registry"
      continue
    fi
    echo "images: building $ref"
    build "$image" "$ref"
    docker push "$ref"
  done
}

case "${1:-}" in
  list)
    list
    ;;
  tag)
    known "${2:?usage: images.sh tag <image>}"
    tag "$2"
    ;;
  sources)
    known "${2:?usage: images.sh sources <image>}"
    sources "$2"
    ;;
  build)
    known "${2:?usage: images.sh build <image> <ref>}"
    build "$2" "${3:?usage: images.sh build <image> <ref>}"
    ;;
  push)
    push "${2:?usage: images.sh push <registry>}"
    ;;
  *)
    echo "usage: images.sh list|tag <image>|sources <image>|build <image> <ref>|push <registry>" >&2
    exit 2
    ;;
esac
