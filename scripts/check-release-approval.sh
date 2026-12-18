#!/usr/bin/env bash
# Release approval gate (ticket P8-7).
#
# Nothing deploys or publishes without a written owner approval in docs/release/approval.md.
# This script checks that the record is approved for the revision being released.
#
# Usage: scripts/check-release-approval.sh [REVISION]
#   REVISION   the commit being released (default: HEAD)
#
# The record must contain:
#   status: approved
#   owner: <repo owner>
#   date: YYYY-MM-DD
#   revision: <commit hash>
# The approved revision must be an ancestor of the released revision, and only release-package
# files (docs/, scripts/, .github/workflows/release.yml, Makefile and README.md) may differ
# between them.
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
RECORD="$ROOT/docs/release/approval.md"
TARGET=${1:-HEAD}

fail() {
	printf 'RELEASE APPROVAL CHECK FAILED: %s\n' "$*" >&2
	exit 1
}

field() {
	sed -n "s/^$1:[[:space:]]*//p" "$RECORD" | head -n 1 | tr -d '\r' | sed 's/[[:space:]]*$//'
}

[ -f "$RECORD" ] || fail "missing $RECORD (required before any release)"

target_full=$(git -C "$ROOT" rev-parse --verify --quiet "${TARGET}^{commit}") || fail "unknown revision: $TARGET"

status=$(field status)
owner=$(field owner)
date=$(field date)
revision=$(field revision)

if [ "$status" != "approved" ]; then
	fail "approval status is '${status:-missing}', not 'approved'. The repo owner must sign docs/release/approval.md before release."
fi
if [ -z "$owner" ] || [ "$owner" = "pending" ]; then
	fail "owner is not named in $RECORD"
fi
if ! printf '%s' "$date" | grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'; then
	fail "approval date is '${date:-missing}', expected YYYY-MM-DD"
fi
if [ -z "$revision" ] || [ "$revision" = "pending" ]; then
	fail "no released revision named in $RECORD"
fi

revision_full=$(git -C "$ROOT" rev-parse --verify --quiet "${revision}^{commit}") || fail "approved revision is not a commit: $revision"

if ! git -C "$ROOT" merge-base --is-ancestor "$revision_full" "$target_full"; then
	fail "approved revision $revision is not an ancestor of the released revision $TARGET"
fi

changed=$(git -C "$ROOT" diff --name-only "$revision_full" "$target_full")
while IFS= read -r path; do
	[ -n "$path" ] || continue
	case "$path" in
	docs/* | scripts/* | .github/workflows/release.yml | Makefile | README.md) ;;
	*) fail "product file changed after the approved revision: $path" ;;
	esac
done <<<"$changed"

printf 'RELEASE APPROVAL CHECK PASSED: owner %s approved revision %s on %s; releasing %s\n' \
	"$owner" "$revision_full" "$date" "$target_full"
