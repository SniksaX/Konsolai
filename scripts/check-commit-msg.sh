#!/usr/bin/env bash
# Validate the Konsolai commit-message convention on the first line:
#   [TYPE|SIZE] Title in imperative mood
# TYPE:  ADD | UPDATE | FIX | REMOVE | DELETE | MOVE | REFACTOR | DOC
#        (the union of the two lists in the repo rules: AGENTS.md names ADD,
#        UPDATE, FIX, DELETE, MOVE, REFACTOR and the task rules name ADD,
#        UPDATE, FIX, REMOVE, DOC)
# SIZE:  MINOR | MEDIUM | MAJOR
# The title is at most 72 characters.
#
# Hook mode (a new commit, the length cap always applies):
#   ln -sf ../../scripts/check-commit-msg.sh .git/hooks/commit-msg
#   Git then runs it as: .git/hooks/commit-msg <path-to-commit-message-file>
# Range mode (history is never rewritten, so old long titles stay):
#   check-commit-msg.sh --range [<rev-range>]     default: every commit of HEAD
#   The 72 character cap applies only to commits after the base ref, the
#   v0.7.0 tag unless COMMIT_TITLE_CAP_BASE names another ref. The type and
#   size are checked on every commit in the range.
# Do not install the hook automatically.
set -euo pipefail

types='ADD|UPDATE|FIX|REMOVE|DELETE|MOVE|REFACTOR|DOC'
pattern="^\\[(${types})\\|(MINOR|MEDIUM|MAJOR)\\] .+"
limit=72

# check_line <first line> <capped: 1|0>: prints the reason and returns 1 when
# the line breaks the convention.
check_line() {
	local msg=$1 capped=$2 title
	if ! [[ $msg =~ $pattern ]]; then
		echo "invalid commit message: $msg"
		echo "expected: [TYPE|SIZE] Title in imperative mood (TYPE: ${types//|/, })"
		return 1
	fi
	title=${msg#*] }
	if [[ $capped == 1 && ${#title} -gt $limit ]]; then
		echo "commit title is ${#title} characters; the limit is $limit"
		return 1
	fi
	return 0
}

if [[ ${1:-} == --range ]]; then
	range=${2:-HEAD}
	base=${COMMIT_TITLE_CAP_BASE:-v0.7.0}
	if ! git rev-parse --verify --quiet "$base^{commit}" >/dev/null; then
		echo "cap base ref not found: $base" >&2
		exit 2
	fi
	# The commits after the base are the only ones the length cap applies to.
	declare -A after=()
	while read -r hash; do
		after[$hash]=1
	done < <(git rev-list "$base..HEAD")
	checked=0
	failed=0
	while read -r hash subject; do
		checked=$((checked + 1))
		if ! reason=$(check_line "$subject" "${after[$hash]:-0}"); then
			failed=$((failed + 1))
			echo "FAIL ${hash:0:10} $(head -n 1 <<<"$reason")"
		fi
	done < <(git log --format='%H %s' "$range")
	echo "checked $checked commits, $failed failed"
	[[ $failed -eq 0 ]]
	exit
fi

if [[ $# -lt 1 ]]; then
	echo "usage: $0 <commit-message-file> | --range [<rev-range>]" >&2
	exit 2
fi

msg=$(head -n 1 "$1")
if ! reason=$(check_line "$msg" 1); then
	echo "$reason" >&2
	exit 1
fi
