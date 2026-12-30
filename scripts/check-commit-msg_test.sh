#!/usr/bin/env bash
# Tests for check-commit-msg.sh: merges and Dependabot. Uses a temporary git repository.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
check="$root/scripts/check-commit-msg.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# Git sets GIT_DIR and more for its hooks. With them, "git -C <folder>" works on
# the repository of the hook and not on the one in the folder.
unset $(git rev-parse --local-env-vars)
# The name comes from the environment and the settings of the user are left out, so
# nothing here has to write a config.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=Test GIT_AUTHOR_EMAIL=test@example.test
export GIT_COMMITTER_NAME=Test GIT_COMMITTER_EMAIL=test@example.test
unset PR_AUTHOR

git -C "${tmp:?}" init -q -b master
if [[ "$(git -C "$tmp" rev-parse --absolute-git-dir)" != "$(cd "$tmp" && pwd -P)/.git" ]]; then
	echo "git does not work in the temporary folder" >&2
	exit 1
fi

commit() {
	filename="$1"
	message="$2"
	printf '%s\n' "$message" >"$tmp/$filename"
	git -C "$tmp" add "$filename"
	git -C "$tmp" commit -q -m "$message"
}

failures=0
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; failures=$((failures + 1)); }

commit a.txt "[ADD|MINOR] Add a test file"
base="$(git -C "$tmp" rev-parse HEAD)"

git -C "$tmp" checkout -q -b side
commit side.txt "[UPDATE|MINOR] Change the side file"
git -C "$tmp" checkout -q master

commit main.txt "[UPDATE|MINOR] Change the main file"
git -C "$tmp" merge -q --no-ff side -m "Merge branch side" >/dev/null

if git -C "$tmp" rev-list --parents -n 1 HEAD | awk 'NF > 2 { found=1 } END { exit !found }'; then
	pass "the fixture HEAD is a real merge commit"
else
	fail "the fixture HEAD is not a merge commit"
fi

run_range() {
	(cd "$tmp" && COMMIT_LINE_CAP_BASE="$base" COMMIT_TITLE_CAP_BASE="$base" "$check" --range "$1" 2>&1)
}

if out=$(run_range "$base..HEAD"); then
	if grep -q "skipped 1 merge commit" <<<"$out" && grep -q "checked 2 commits, 0 failed" <<<"$out"; then
		pass "range mode skips a merge commit and checks the real commits"
	else
		fail "range mode output: $out"
	fi
else
	fail "range mode failed on merge commit: $out"
fi

printf 'bad\n' >"$tmp/msg"
git -C "$tmp" add msg
git -C "$tmp" commit -q -m "bad commit message"
run_range() {
	(cd "$tmp" && COMMIT_LINE_CAP_BASE="$base" COMMIT_TITLE_CAP_BASE="$base" "$check" --range "$1" 2>&1)
}

if out=$(run_range "$base..HEAD"); then
	fail "range mode accepted an invalid real commit"
else
	grep -q "FAIL" <<<"$out" && pass "range mode still rejects an invalid real commit" || fail "range mode failure output: $out"
fi

if ! out=$(run_range "$base..$base"); then
	fail "empty range failed: $out"
else
	grep -q "no commits to check" <<<"$out" && pass "empty range exits 0 with a clear message" || fail "empty range output: $out"
fi

printf 'Merge branch side\n\nmerge\n' >"$tmp/merge-msg"
if ! out=$("$check" "$tmp/merge-msg" 2>&1); then
	fail "single-mode merge message failed: $out"
else
	grep -q "skipping merge commit" <<<"$out" && pass "single mode skips a merge message" || fail "single mode merge output: $out"
fi

printf '[ADD|MINOR] Add a valid title\n' >"$tmp/valid-msg"
"$check" "$tmp/valid-msg" && pass "single mode accepts a valid message" || fail "single mode rejected a valid message"

printf 'not a conventional title\n' >"$tmp/invalid-msg"
if "$check" "$tmp/invalid-msg" >/dev/null 2>&1; then
	fail "single mode accepted an invalid message"
else
	pass "single mode rejects an invalid message"
fi

# Titles over 72 characters: only a commit by Dependabot in a pull request that
# Dependabot opened, and the [TYPE|SIZE] rule stays.
bot='dependabot[bot]'
long="[UPDATE|MINOR] bump example.test/a/library/with/a/long/name from 1.8.0 to 1.9.0 in the go group"
try() { # try <pass|fail> <who opened the pull request> <who wrote the commit> <message> <name>
	git -C "$tmp" checkout -q --detach "$base"
	GIT_AUTHOR_NAME="$3" git -C "$tmp" commit -q --allow-empty -m "$4"
	local got=pass out
	out=$(cd "$tmp" && PR_AUTHOR="$2" COMMIT_LINE_CAP_BASE="$base" COMMIT_TITLE_CAP_BASE="$base" "$check" --range "$base..HEAD" 2>&1) || got=fail
	if [[ $got == "$1" ]]; then pass "$5"; else fail "$5: $out"; fi
}
try pass "$bot" "$bot" "$long" "a long title of Dependabot in its own pull request"
try fail "$bot" "$bot" "bump a library" "Dependabot needs [TYPE|SIZE] too"
try fail "$bot" Test "$long" "a long title of somebody else in a pull request of Dependabot"
try fail Test "$bot" "$long" "a long title with a borrowed name in the pull request of somebody else"
try fail "" "$bot" "$long" "a long title with a borrowed name on a push"
try fail dependabot "$bot" "$long" "a user with a similar name"
try fail Test Test "$long" "a long title of somebody else"

if [[ $failures -ne 0 ]]; then
	echo "$failures test(s) failed"
	exit 1
fi
echo "all commit-message tests passed"
