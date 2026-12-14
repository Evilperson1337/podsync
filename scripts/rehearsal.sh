#!/usr/bin/env bash
# Migration and recovery rehearsal (ticket P8-6), on synthetic fixtures only.
#
# Steps, each checked before the next runs:
#   1. Configuration import: a TOML fixture is imported into a new management store at startup.
#   2. Store migration with rollback: a store written by an older Podsync (BASE_REV) is migrated to
#      the current schema, rolled back from the pre-migration backup, checked, and migrated again.
#   3. Backup restore into an isolated directory: --backup, --rehearse-backup, and the documented
#      stopped-Podsync restore extracted into a separate directory, with live data checked unchanged.
#   4. Storage migration: local storage to a disposable S3-compatible server (RustFS in Docker,
#      the server the repo's opt-in real-S3 tests use), preview then --apply.
#
# Everything is created in a new mktemp -d directory. Nothing else is read or written apart from
# the Go build cache and one RustFS container, which is removed on exit. The first failed check
# stops the run and names the step.
#
# Usage: scripts/rehearsal.sh [LOG_FILE]
#   LOG_FILE     where to copy the log (default: the log stays in the work directory)
#   BASE_REV     revision of the older Podsync for step 2 (default 31fd03a, store schema 14)
#   S3_IMAGE     S3-compatible server image (default rustfs/rustfs:latest)
#   KEEP_WORK=1  keep the work directory after a passing run (a failed run always keeps it)
#
# Needs: go, git, sqlite3, curl, jq, docker, yt-dlp (Podsync checks for it at startup).
set -euo pipefail

BASE_REV=${BASE_REV:-31fd03a}
S3_IMAGE=${S3_IMAGE:-rustfs/rustfs:latest}
S3_USER=podsync-test
S3_SECRET=podsync-test-secret
REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
OUT_LOG=${1:-}

WORK=$(mktemp -d -t podsync-rehearsal.XXXXXX)
LOG=$WORK/rehearsal.log
STEP=setup
SERVER_PID=
CONTAINER=
PASSED=0

log() { printf '%s %s\n' "$(date -u +%H:%M:%SZ)" "$*" | tee -a "$LOG"; }

# run CMD... runs a command and logs it with its exit code, its standard output (| lines) and its
# standard error (! lines). It sets RC and OUTPUT, which holds standard output only.
run() {
	log "\$ $*"
	set +e
	OUTPUT=$("$@" 2>"$WORK/stderr")
	RC=$?
	set -e
	if [ -n "$OUTPUT" ]; then sed 's/^/    | /' <<<"$OUTPUT" | tee -a "$LOG"; fi
	sed 's/^/    ! /' "$WORK/stderr" | tee -a "$LOG"
	log "  exit $RC"
}

pass() { log "  PASS: $1"; }
fail() {
	log "  FAIL: $1"
	log "STOPPED at step $STEP. Work directory kept: $WORK"
	exit 1
}
expect() { # expect DESCRIPTION ACTUAL EXPECTED; a multi-line value is logged as its line count and digest
	local shown=$2
	if [ "$(wc -l <<<"$2")" -gt 1 ]; then shown="$(wc -l <<<"$2") lines, sha256 $(sha256sum <<<"$2" | cut -c1-16)"; fi
	if [ "$2" == "$3" ]; then pass "$1 ($shown)"; else fail "$1: got '$2', want '$3'"; fi
}
expect_contains() { # expect_contains DESCRIPTION TEXT NEEDLE
	if grep -qF -- "$3" <<<"$2"; then pass "$1"; else fail "$1: output lacks '$3'"; fi
}

cleanup() {
	if [ -n "$SERVER_PID" ]; then kill "$SERVER_PID" 2>/dev/null || true; fi
	if [ -n "$CONTAINER" ]; then docker rm -f "$CONTAINER" >/dev/null 2>&1 || true; fi
	if [ -n "$OUT_LOG" ]; then cp "$LOG" "$OUT_LOG"; fi
	if [ "$PASSED" == 1 ] && [ "${KEEP_WORK:-}" != 1 ]; then rm -rf "$WORK"; fi
}
trap cleanup EXIT

free_port() {
	local port
	while :; do
		port=$((20000 + RANDOM % 20000))
		if ! (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
			echo "$port"
			return
		fi
	done
}

sql() { sqlite3 -batch -noheader "$@"; }

# store_rows DB [REFERENCE_DB] prints the rows that carry the imported configuration. Only the
# columns REFERENCE_DB (default DB) has are printed, so rows from an older schema compare with
# the same rows after migrations added columns. Missing tables print nothing.
store_rows() {
	local table columns
	for table in feeds feed_import_records import_runs management_settings; do
		columns=$(sql "${2:-$1}" "SELECT group_concat(name, ',') FROM pragma_table_info('$table')")
		if [ -n "$columns" ]; then
			echo "== $table ($columns)"
			sql "$1" "SELECT $columns FROM $table ORDER BY 1"
		fi
	done
}

tree_hashes() { # path and SHA-256 of every regular file under $1, excluding $2 if given
	(cd "$1" && find . -type f ${2:+-not -path "./$2/*"} -print0 | sort -z | xargs -0 -r sha256sum)
}

# write_config DIR PORT [recovery] writes DIR/config.toml for a deployment rooted at DIR.
write_config() {
	mkdir -p "$1/media" "$1/db"
	cat >"$1/config.toml" <<EOF
# Synthetic rehearsal fixture. Every value is invented.
[server]
hostname = "https://pods.example.test"
port = $2
bind_address = "127.0.0.1"

[storage]
type = "local"

[storage.local]
data_dir = "$1/media"

[database]
dir = "$1/db/episodes"
management_file = "$1/db/management.sqlite"

[tokens]
youtube = "synthetic-youtube-key"

[downloader]
self_update = false

[cleanup]
keep_last = 5

# An explicit cron_schedule stops the first-start update, so nothing is fetched.
[feeds.rehearsal-one]
url = "https://www.youtube.com/channel/SYNTHETIC-REHEARSAL-1"
cron_schedule = "0 0 1 1 *"
format = "audio"

[feeds.rehearsal-two]
url = "https://www.youtube.com/channel/SYNTHETIC-REHEARSAL-2"
cron_schedule = "0 0 1 1 *"
page_size = 12

[feeds.rehearsal-two.custom]
title = "Rehearsal Two"
author = "Synthetic Author"

[feeds.rehearsal-three]
url = "https://www.youtube.com/playlist?list=SYNTHETIC-REHEARSAL-3"
cron_schedule = "0 0 1 1 *"

[feeds.rehearsal-three.clean]
keep_last = 2
EOF
	if [ "${3:-}" == recovery ]; then
		cat >>"$1/config.toml" <<EOF

[recovery]
directory = "$WORK/vault"
recipient = "$RECIPIENT"
identity_file = "$WORK/keys/identity.txt"
EOF
	fi
}

# start_and_stop BINARY CONFIG PORT starts Podsync, waits until it serves HTTP (the startup
# import has run by then), and stops it with SIGTERM.
start_and_stop() {
	local i
	log "\$ $1 --config $2 --no-banner --no-config-watch &   (stopped with SIGTERM once it serves HTTP)"
	"$1" --config "$2" --no-banner --no-config-watch >"$2.server.log" 2>&1 &
	SERVER_PID=$!
	for i in $(seq 1 120); do
		if curl -s -o /dev/null "http://127.0.0.1:$3/"; then break; fi
		if ! kill -0 "$SERVER_PID" 2>/dev/null; then break; fi
		sleep 0.5
	done
	kill -TERM "$SERVER_PID" 2>/dev/null || true
	set +e
	wait "$SERVER_PID"
	RC=$?
	set -e
	SERVER_PID=
	sed 's/^/    | /' "$2.server.log" | tee -a "$LOG"
	log "  exit $RC"
}

log "Podsync migration and recovery rehearsal"
log "date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
log "revision: $(git -C "$REPO" rev-parse HEAD)$(test -z "$(git -C "$REPO" status --porcelain --untracked-files=no)" || echo ' (with uncommitted changes)')"
log "base revision for the migration: $(git -C "$REPO" rev-parse "$BASE_REV")"
log "work directory: $WORK"

# ---------------------------------------------------------------------------------------------
STEP="0 (build and fixtures)"
log "== Step $STEP"
mkdir -p "$WORK/bin" "$WORK/base-src" "$WORK/keys" "$WORK/vault"
chmod 700 "$WORK/keys" "$WORK/vault"
cd "$REPO"
run go build -trimpath -o "$WORK/bin/podsync" ./cmd/podsync
[ "$RC" == 0 ] || fail "build current Podsync"
run go build -o "$WORK/bin/agetool" ./scripts/rehearsal/agetool
[ "$RC" == 0 ] || fail "build agetool"
git -C "$REPO" archive "$BASE_REV" | tar -x -C "$WORK/base-src"
run go -C "$WORK/base-src" build -trimpath -o "$WORK/bin/podsync-base" ./cmd/podsync
[ "$RC" == 0 ] || fail "build base Podsync at $BASE_REV"
CURRENT_SCHEMA=$(find "$REPO/pkg/mgmtstore/migrations" -name '*.sql' | wc -l)
BASE_SCHEMA=$(find "$WORK/base-src/pkg/mgmtstore/migrations" -name '*.sql' | wc -l)
log "store schema: base $BASE_SCHEMA, current $CURRENT_SCHEMA"
[ "$BASE_SCHEMA" -lt "$CURRENT_SCHEMA" ] || fail "BASE_REV must have an older store schema"
RECIPIENT=$("$WORK/bin/agetool" keygen "$WORK/keys/identity.txt")
log "generated a throwaway age key; recipient $RECIPIENT"
FEEDS="rehearsal-one,rehearsal-three,rehearsal-two"

# ---------------------------------------------------------------------------------------------
STEP="1 (configuration import)"
log "== Step $STEP"
LIVE=$WORK/live
LIVE_PORT=$(free_port)
write_config "$LIVE" "$LIVE_PORT" recovery
mkdir -p "$LIVE/media/rehearsal-one" "$LIVE/media/rehearsal-two"
printf 'synthetic audio one' >"$LIVE/media/rehearsal-one/episode one.mp3"
head -c 300000 /dev/urandom >"$LIVE/media/rehearsal-two/episode-two.m4a"
printf '<rss>rehearsal two</rss>' >"$LIVE/media/rehearsal-two.xml"
: >"$LIVE/media/rehearsal-one/empty.mp3"
LIVE_DB=$LIVE/db/management.sqlite
cp "$LIVE/config.toml" "$WORK/fixture.toml"
start_and_stop "$WORK/bin/podsync" "$LIVE/config.toml" "$LIVE_PORT"
expect "Podsync started and stopped cleanly" "$RC" 0
expect "store is at the current schema" "$(sql "$LIVE_DB" 'PRAGMA user_version')" "$CURRENT_SCHEMA"
expect "imported feeds" "$(sql "$LIVE_DB" "SELECT group_concat(id) FROM (SELECT id FROM feeds ORDER BY id)")" "$FEEDS"
expect "one import run recorded" "$(sql "$LIVE_DB" "SELECT kind || ':' || feed_count FROM import_runs")" "import:3"
expect_contains "custom title kept" "$(sql "$LIVE_DB" "SELECT settings FROM feeds WHERE id='rehearsal-two'")" "Rehearsal Two"
expect_contains "feed cleanup kept" "$(sql "$LIVE_DB" "SELECT settings FROM feeds WHERE id='rehearsal-three'")" "keep_last = 2"
run "$WORK/bin/podsync" --config "$LIVE/config.toml" --reimport
expect "re-import preview exit code" "$RC" 0
expect_contains "file and store agree after the import" "$OUTPUT" "Unchanged feeds: 3"
expect_contains "nothing to apply" "$OUTPUT" "Nothing to apply."
expect "configuration file untouched by the import" "$(sha256sum <"$LIVE/config.toml")" "$(sha256sum <"$WORK/fixture.toml")"

# ---------------------------------------------------------------------------------------------
STEP="2 (store migration with rollback)"
log "== Step $STEP"
UP=$WORK/upgrade
UP_PORT=$(free_port)
write_config "$UP" "$UP_PORT"
UP_DB=$UP/db/management.sqlite
start_and_stop "$WORK/bin/podsync-base" "$UP/config.toml" "$UP_PORT"
expect "base Podsync started and stopped cleanly" "$RC" 0
expect "store written by the base revision" "$(sql "$UP_DB" 'PRAGMA user_version')" "$BASE_SCHEMA"
expect "base revision imported the fixture" "$(sql "$UP_DB" "SELECT group_concat(id) FROM (SELECT id FROM feeds ORDER BY id)")" "$FEEDS"
sql "$UP_DB" .dump >"$WORK/pre-migration.dump"
store_rows "$UP_DB" >"$WORK/pre-migration.rows"
log "pre-migration state: schema $BASE_SCHEMA, dump sha256 $(sha256sum <"$WORK/pre-migration.dump" | cut -c1-16), $(sql "$UP_DB" "SELECT count(*) FROM sqlite_master WHERE type='table'") tables"

log "-- migrate: the current binary opens the store, which applies migrations $((BASE_SCHEMA + 1))..$CURRENT_SCHEMA"
run "$WORK/bin/podsync" --config "$UP/config.toml" --reimport
expect "migrating open exit code" "$RC" 0
expect "migrated schema" "$(sql "$UP_DB" 'PRAGMA user_version')" "$CURRENT_SCHEMA"
expect "one pre-migration backup per migration" "$(find "$UP/db" -name 'management.sqlite.pre-v*.bak' | wc -l)" "$((CURRENT_SCHEMA - BASE_SCHEMA))"
expect "integrity after migration" "$(sql "$UP_DB" 'PRAGMA integrity_check')" ok
PRE_BAK=$(find "$UP/db" -name "management.sqlite.pre-v$(printf %04d $((BASE_SCHEMA + 1))).*.bak")
[ -f "$PRE_BAK" ] || fail "pre-migration backup for v$((BASE_SCHEMA + 1)) is missing"
pass "pre-migration backup $(basename "$PRE_BAK")"
expect "imported rows survive the migration" "$(store_rows "$UP_DB" "$PRE_BAK" | sha256sum)" "$(sha256sum <"$WORK/pre-migration.rows")"
expect_contains "migrated store still matches the file" "$OUTPUT" "Unchanged feeds: 3"
run "$WORK/bin/podsync-base" --config "$UP/config.toml" --reimport
expect "base binary refuses the migrated store" "$RC" 1
expect_contains "refusal names the newer schema" "$OUTPUT" "newer than this version of Podsync understands"

log "-- rollback: restore the backup taken before migration $((BASE_SCHEMA + 1)) (Podsync stopped)"
ROLLED=$UP/db/rolled-back
mkdir -p "$ROLLED"
for f in "$UP_DB" "$UP_DB-wal" "$UP_DB-shm"; do
	if [ -e "$f" ]; then run mv "$f" "$ROLLED/"; fi
done
run cp "$PRE_BAK" "$UP_DB"
expect "rollback restored the base schema" "$(sql "$UP_DB" 'PRAGMA user_version')" "$BASE_SCHEMA"
expect "integrity after rollback" "$(sql "$UP_DB" 'PRAGMA integrity_check')" ok
expect "foreign keys after rollback" "$(sql "$UP_DB" 'PRAGMA foreign_key_check' | wc -l)" 0
expect "no tables from newer migrations" "$(sql "$UP_DB" "SELECT count(*) FROM sqlite_master WHERE name='storage_migration_objects'")" 0
if diff -u "$WORK/pre-migration.dump" <(sql "$UP_DB" .dump) >"$WORK/rollback.diff"; then
	pass "full dump after rollback is identical to the pre-migration dump"
else
	sed 's/^/    | /' "$WORK/rollback.diff" | tee -a "$LOG"
	fail "rollback dump differs from the pre-migration dump"
fi
run "$WORK/bin/podsync-base" --config "$UP/config.toml" --reimport
expect "base binary opens the rolled-back store" "$RC" 0
expect_contains "rolled-back store matches the file" "$OUTPUT" "Unchanged feeds: 3"
log "ROLLBACK RECORD: migrated v$BASE_SCHEMA -> v$CURRENT_SCHEMA, restored $(basename "$PRE_BAK"), store back at v$BASE_SCHEMA with an identical dump; the migrated files were kept in $ROLLED"

log "-- roll forward again from the rolled-back store"
run "$WORK/bin/podsync" --config "$UP/config.toml" --reimport
expect "second migration exit code" "$RC" 0
expect "second migration reaches the current schema" "$(sql "$UP_DB" 'PRAGMA user_version')" "$CURRENT_SCHEMA"
expect "imported rows survive the second migration" "$(store_rows "$UP_DB" "$PRE_BAK" | sha256sum)" "$(sha256sum <"$WORK/pre-migration.rows")"

# ---------------------------------------------------------------------------------------------
STEP="3 (backup restore into an isolated directory)"
log "== Step $STEP"
run "$WORK/bin/podsync" --config "$LIVE/config.toml" --backup
expect "backup exit code" "$RC" 0
BACKUP_ID=$(jq -r .id <<<"$OUTPUT")
[ -f "$WORK/vault/$BACKUP_ID" ] || fail "backup $BACKUP_ID is not in the vault"
pass "backup $BACKUP_ID written to the vault"
LIVE_BEFORE=$(tree_hashes "$LIVE")
run "$WORK/bin/podsync" --config "$LIVE/config.toml" --rehearse-backup "$BACKUP_ID"
expect "rehearsal exit code" "$RC" 0
expect_contains "rehearsal passed" "$OUTPUT" "Rehearsal passed in a separate private directory"
REPORT=$(head -n1 <<<"$OUTPUT")
expect "rehearsal checked the current schema" "$(jq -r .schema_version <<<"$REPORT")" "$CURRENT_SCHEMA"
expect "rehearsal checked every media object" "$(jq -r .media_objects <<<"$REPORT")" "$(find "$LIVE/media" -type f | wc -l)"
REHEARSAL_DIR=$WORK/vault/$(jq -r .id <<<"$REPORT")
expect "rehearsal directory keeps only its report" "$(ls -A "$REHEARSAL_DIR")" report.json
expect "live data unchanged by the rehearsal" "$(tree_hashes "$LIVE")" "$LIVE_BEFORE"

log "-- restore the backup into an isolated directory (admin.md stopped-Podsync restore, steps 2 and 4, aimed away from live data)"
ISO=$WORK/restore-isolated
mkdir -p "$ISO/db"
log "\$ agetool decrypt identity.txt <vault/$BACKUP_ID | tar -x -C $ISO/db management.sqlite manifest.json"
"$WORK/bin/agetool" decrypt "$WORK/keys/identity.txt" <"$WORK/vault/$BACKUP_ID" | tar -x -C "$ISO/db" management.sqlite manifest.json
expect "restored database checksum matches the manifest" "$(sha256sum <"$ISO/db/management.sqlite" | cut -d' ' -f1)" "$(jq -r .database_sha256 "$ISO/db/manifest.json")"
expect "restored integrity" "$(sql "$ISO/db/management.sqlite" 'PRAGMA integrity_check')" ok
expect "restored schema" "$(sql "$ISO/db/management.sqlite" 'PRAGMA user_version')" "$CURRENT_SCHEMA"
expect "restored rows equal live rows" "$(store_rows "$ISO/db/management.sqlite" | sha256sum)" "$(store_rows "$LIVE_DB" | sha256sum)"
ISO_PORT=$(free_port)
write_config "$ISO" "$ISO_PORT"
run "$WORK/bin/podsync" --config "$ISO/config.toml" --reimport
expect "Podsync opens the restored store" "$RC" 0
expect_contains "restored store matches the fixture" "$OUTPUT" "Unchanged feeds: 3"
expect "live data unchanged by the isolated restore" "$(tree_hashes "$LIVE")" "$LIVE_BEFORE"

# ---------------------------------------------------------------------------------------------
STEP="4 (storage migration, local to S3-compatible)"
log "== Step $STEP"
S3_PORT=$(free_port)
CONTAINER=podsync-rehearsal-$$
run docker run -d --name "$CONTAINER" -p "127.0.0.1:$S3_PORT:9000" -e RUSTFS_ACCESS_KEY=$S3_USER -e RUSTFS_SECRET_KEY=$S3_SECRET "$S3_IMAGE"
[ "$RC" == 0 ] || fail "start the S3-compatible server"
ENDPOINT=http://127.0.0.1:$S3_PORT
BUCKET=podsync-rehearsal
s3() { curl -s --aws-sigv4 aws:amz:us-east-1:s3 --user "$S3_USER:$S3_SECRET" "$@"; }
for _ in $(seq 1 60); do
	if s3 -o /dev/null -X PUT "$ENDPOINT/$BUCKET" -w '%{http_code}' | grep -q 200; then break; fi
	sleep 1
done
expect "bucket created" "$(s3 -o /dev/null -w '%{http_code}' -I "$ENDPOINT/$BUCKET")" 200
cat >"$WORK/destination.toml" <<EOF
[server]
hostname = "https://pods.example.test"

[storage]
type = "s3"

[storage.s3]
bucket = "$BUCKET"
region = "us-east-1"
endpoint_url = "$ENDPOINT"
prefix = "rehearsal"
serve = "podsync"
force_path_style = true
EOF
export AWS_ACCESS_KEY_ID=$S3_USER AWS_SECRET_ACCESS_KEY=$S3_SECRET AWS_EC2_METADATA_DISABLED=true
SOURCE_BEFORE=$(tree_hashes "$LIVE/media")
run "$WORK/bin/podsync" --config "$LIVE/config.toml" --migrate-storage "$WORK/destination.toml"
expect "preview exit code" "$RC" 0
expect "preview uploads nothing" "$(s3 "$ENDPOINT/$BUCKET?list-type=2" | grep -c '<Key>' || true)" 0
grep -Eq "^type *= *[\"']local[\"']" "$LIVE/config.toml" && pass "preview leaves storage on local" || fail "preview switched storage"
run "$WORK/bin/podsync" --config "$LIVE/config.toml" --migrate-storage "$WORK/destination.toml" --apply
expect "apply exit code" "$RC" 0
grep -Eq "^type *= *[\"']s3[\"']" "$LIVE/config.toml" && pass "configuration switched to s3" || fail "configuration was not switched"
compgen -G "$LIVE/config.toml.bak.storage-*" >/dev/null && pass "configuration backup written" || fail "no configuration backup"
expect "source files kept unchanged" "$(tree_hashes "$LIVE/media")" "$SOURCE_BEFORE"
while read -r hash name; do
	name=${name#./}
	expect "s3 copy of $name" "$(s3 "$ENDPOINT/$BUCKET/rehearsal/$(jq -rn --arg n "$name" '$n|@uri' | sed 's/%2F/\//g')" | sha256sum | cut -d' ' -f1)" "$hash"
done <<<"$SOURCE_BEFORE"
expect "verified checkpoints in the store" "$(sql "$LIVE_DB" "SELECT count(*) || ':' || sum(verified) FROM storage_migration_objects")" "4:4"
run "$WORK/bin/podsync" --config "$LIVE/config.toml" --check-config
expect "switched configuration validates" "$RC" 0

STEP=done
PASSED=1
log "== All steps passed"
