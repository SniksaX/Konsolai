#!/usr/bin/env bash
# Build the four files of a release into dist/. release.yml and the check of the
# release files both use this, so the check runs what a release publishes.
set -euo pipefail

version=${1:?usage: scripts/release-files.sh VERSION}
cd "$(dirname "$0")/.."
mkdir -p dist
for target in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
	CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-} go build -trimpath \
		-ldflags "-s -w -X main.version=${version}" -o "dist/konsolai-${target}" ./cmd/konsolai
done
