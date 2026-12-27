#!/usr/bin/env bash
set -euo pipefail

name=konsolai-pg-test
# Same digest as compose.yaml and the CI service, so the test schema does not drift.
image='pgvector/pgvector:pg17-trixie@sha256:7a7e9f22015b67edb4bef5c59daeebcd7e74bfa570df6ce60ae01237c8648a84'
export KONSOLAI_TEST_DATABASE_URL="${KONSOLAI_TEST_DATABASE_URL:-postgres://postgres:ktest@localhost:55433/konsolai_test?sslmode=disable}"

usage() {
	echo "usage: scripts/test-db.sh up|down" >&2
	exit 2
}

# The tests read the URL from their own shell, so print it once the database is ready.
hint() {
	echo "export KONSOLAI_TEST_DATABASE_URL=\"${KONSOLAI_TEST_DATABASE_URL}\"" >&2
}

# The password is in this repository, so only this machine may reach the database.
listen='{"5432/tcp":[{"HostIp":"127.0.0.1","HostPort":"55433"}]}'

# Never touch the developer's own database container. Integration tests use this script.
if [[ "${1:-}" != "up" && "${1:-}" != "down" ]]; then
	usage
fi

if [[ "$1" == "down" ]]; then
	docker rm -f "$name" >/dev/null 2>&1 || true
	exit 0
fi

if docker inspect "$name" >/dev/null 2>&1; then
	if [[ "$(docker inspect -f '{{json .HostConfig.PortBindings}}' "$name")" != "$listen" ]]; then
		echo "scripts/test-db.sh: replacing $name, which other computers could reach" >&2
	elif [[ "$(docker inspect -f '{{.State.Running}}' "$name")" == "true" ]]; then
		hint
		exit 0
	fi
	docker rm -f "$name" >/dev/null 2>&1 || true
fi

docker run -d --rm --name "$name" -p 127.0.0.1:55433:5432 \
	-e POSTGRES_PASSWORD=ktest \
	-e POSTGRES_DB=konsolai_test \
	"$image" >/dev/null

for _ in $(seq 1 40); do
	if docker exec "$name" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; then
		hint
		exit 0
	fi
	sleep 0.25
done

echo "scripts/test-db.sh: $name did not become ready" >&2
exit 1
