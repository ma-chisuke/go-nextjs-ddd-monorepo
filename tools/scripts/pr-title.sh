#!/usr/bin/env bash
# Prints the title of a pull request, for lint-pr-title (make/github.mk).
#
# With PR_NUMBER it asks GitHub for the title as it is now. CI passes the
# number: the event of a run holds the title of the time when the run first
# started, so a job that is run again after the title was corrected would
# read the old one. Without a number it prints PR_TITLE.
#
# Usage: PR_NUMBER=12 pr-title.sh
#        PR_TITLE='feat: add orders' pr-title.sh
set -euo pipefail

if [ -n "${PR_NUMBER:-}" ]; then
  case $PR_NUMBER in
    *[!0-9]*)
      echo "pr-title: PR_NUMBER is '$PR_NUMBER', not the number of a pull request" >&2
      exit 2
      ;;
  esac
  if ! title="$(gh api "repos/{owner}/{repo}/pulls/$PR_NUMBER" --jq .title)" || [ -z "$title" ]; then
    echo "pr-title: GitHub did not give the title of the pull request $PR_NUMBER (the message of gh is above); gh needs a token in GH_TOKEN, or a sign-in" >&2
    exit 2
  fi
  printf '%s\n' "$title"
elif [ -n "${PR_TITLE:-}" ]; then
  printf '%s\n' "$PR_TITLE"
else
  echo "pr-title: set PR_NUMBER to the number of the pull request, or PR_TITLE to a title" >&2
  exit 2
fi
