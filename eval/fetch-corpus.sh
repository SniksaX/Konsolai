#!/usr/bin/env bash
# Fetch the pinned eval corpus. Idempotent: a checkout already at the locked
# commit is reused; anything else is replaced. The script never edits the lock.
set -euo pipefail

# Git hands its own variables to hooks and to what they start. With GIT_DIR set,
# "git -C" below would work on that repository, not on the corpus.
# shellcheck disable=SC2046
unset $(git rev-parse --local-env-vars)

root="$(cd "$(dirname "$0")/.." && pwd)"
lock="$root/eval/corpus.lock"
dir="$root/eval/corpus"

field() {
	sed -n "s/.*\"$1\": *\"\\([^\"]*\\)\".*/\\1/p" "$lock" | head -n1
}
url="$(field url)"
sha="$(field commit)"
if [[ -z "$url" || -z "$sha" ]]; then
	echo "fetch-corpus: corpus.lock is missing url or commit" >&2
	exit 1
fi

if [[ -d "$dir/.git" ]] && [[ "$(git -C "$dir" rev-parse HEAD 2>/dev/null || true)" == "$sha" ]]; then
	echo "corpus already at $sha"
	exit 0
fi

rm -rf "$dir"
mkdir -p "$dir"
git -C "$dir" init -q
git -C "$dir" remote add origin "$url"
git -C "$dir" fetch -q --depth 1 origin "$sha"
git -C "$dir" checkout -q --detach FETCH_HEAD
got="$(git -C "$dir" rev-parse HEAD)"
if [[ "$got" != "$sha" ]]; then
	echo "fetch-corpus: expected $sha, got $got" >&2
	exit 1
fi
echo "corpus checked out at $got"
