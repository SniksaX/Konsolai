#!/usr/bin/env bash
# One-off cleanup of stale owned active sessions that earlier test runs left in
# the test database (every row of them has an owner and no process behind it).
# It deletes sessions, and by the schema cascade their messages, actions and
# runs. It refuses to run against any database whose name does not end in _test.
#
# usage: scripts/clean-test-sessions.sh [older-than-minutes, default 60]
set -euo pipefail

url="${KONSOLAI_TEST_DATABASE_URL:-postgres://postgres:ktest@localhost:55433/konsolai_test?sslmode=disable}"
minutes="${1:-60}"
[[ "$minutes" =~ ^[0-9]+$ ]] || { echo "older-than-minutes must be a whole number" >&2; exit 2; }

# The database name is the last path segment of the URL, without the query.
path="${url%%\?*}"
db="${path##*/}"
if [[ "$db" != *_test ]]; then
	echo "refusing: database name must end in _test (got '${db}')" >&2
	exit 1
fi

sql="WITH gone AS (
  DELETE FROM sessions
  WHERE status = 'active' AND owner_host <> ''
    AND last_activity_at < now() - make_interval(mins => ${minutes})
  RETURNING 1)
SELECT count(*) FROM gone"

if command -v psql >/dev/null 2>&1; then
	removed="$(psql "$url" -Atq -c "$sql")"
else
	removed="$(docker exec konsolai-pg-test psql -U postgres -d "$db" -Atq -c "$sql")"
fi
echo "removed ${removed} stale owned active sessions from ${db}"
