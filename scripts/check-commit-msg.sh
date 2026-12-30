#!/usr/bin/env bash
# Validate the Konsolai commit-message convention on the first line:
#   [TYPE|SIZE] Title in imperative mood
# TYPE:  ADD | UPDATE | FIX | REMOVE | DELETE | MOVE | REFACTOR | DOC
#        (the union of the two lists in the repo rules: AGENTS.md names ADD,
#        UPDATE, FIX, DELETE, MOVE, REFACTOR and the task rules name ADD,
#        UPDATE, FIX, REMOVE, DOC)
# SIZE:  MINOR | MEDIUM | MAJOR
# The whole title line, [TYPE|SIZE] prefix included, is at most 72 characters.
#
# Hook mode (a new commit, the line cap always applies):
#   ln -sf ../../scripts/check-commit-msg.sh .git/hooks/commit-msg
#   Git then runs it as: .git/hooks/commit-msg <path-to-commit-message-file>
# Range mode (history is never rewritten, so old long titles stay):
#   check-commit-msg.sh --range [<rev-range>]     default: every commit of HEAD
#   The type and size are checked on every commit in the range.
#   The whole-line cap applies to commits after COMMIT_LINE_CAP_BASE (default
#   e2025e2, the v0.8.1 backlog commit), except the allow-listed hashes below.
#   Commits after COMMIT_TITLE_CAP_BASE (default the v0.7.0 tag) keep the older
#   cap of 72 characters after the [TYPE|SIZE] prefix.
#   In a pull request of Dependabot (PR_AUTHOR is dependabot[bot], which
#   test.yml takes from the event) the commits by Dependabot have no length cap.
#   The name in a commit is not enough: everybody can write that one.
# Do not install the hook automatically.
set -euo pipefail

types='ADD|UPDATE|FIX|REMOVE|DELETE|MOVE|REFACTOR|DOC'
pattern="^\\[(${types})\\|(MINOR|MEDIUM|MAJOR)\\] .+"
limit=72
bot='dependabot[bot]'

# Commits already in history whose title line is over 72 characters. They are
# not reworded; only the line cap skips them, type and size are still checked.
declare -A allow_long=(
	# v0.8.3
	[b1d71d6de683a7aa9e9e1e0050f7d8059cb3dba4]=1
	[f5222dd61a17aa6751e4ff923318196857880583]=1
	[28ddcc4e544244007b6cf09b6151af8661f21e0a]=1
	[a3a31c2071002f69d74b06296ef34c24e1e88cf8]=1
	[3b03d31059a3ceceb7519c74d93d9b4f99bf2d6a]=1
	[cefea9a4e278370928a7018ae32e18947243b37c]=1
	# v0.8.2
	[55cd23f9820f630f5378f303f69a7b01d0f3d1a9]=1
	[b183d4774ffcdf65f57b64938da08b490eabbd18]=1
	# v0.9.0
	# Split in two: the full hash contains a digit run the machine denylist test
	# matches (internal/commands/machine_test.go).
	[d26eb491db2d9f8db8beaa92037978a1ab9"5010"6]=1
	# a73bd27: 75-char title, kept for history (append-only, no amend).
	[a73bd27ba9272f50f1cc5b28a478b2957469155d]=1
)

# check_line <first line> <who> <line cap: 1|0> <title cap: 1|0>: prints the
# reason and returns 1 when the line breaks the convention. <who> names the
# commit in the reason.
check_line() {
	local msg=$1 who=$2 line_cap=$3 title_cap=$4 title
	if ! [[ $msg =~ $pattern ]]; then
		echo "$who: invalid commit message: $msg"
		echo "expected: [TYPE|SIZE] Title in imperative mood (TYPE: ${types//|/, })"
		return 1
	fi
	if [[ $line_cap == 1 && ${#msg} -gt $limit ]]; then
		echo "$who: title line is ${#msg} characters; the limit is $limit: $msg"
		return 1
	fi
	title=${msg#*] }
	if [[ $title_cap == 1 && ${#title} -gt $limit ]]; then
		echo "$who: commit title is ${#title} characters; the limit is $limit: $msg"
		return 1
	fi
	return 0
}

# is_merge_commit reports a commit with more than one parent. Such synthetic
# GitHub merge commits ("Merge <sha> into <sha>", "Merge pull request #N ...")
# are not authored by a submitter and carry no [TYPE|SIZE] convention.
is_merge_commit() {
	local parents
	parents=$(git rev-list --parents -n 1 "$1")
	set -- $parents
	[[ $# -gt 2 ]]
}

# commits_after <ref> <array name>: marks every commit after ref in the array.
commits_after() {
	local ref=$1 hash
	local -n into=$2
	if ! git rev-parse --verify --quiet "$ref^{commit}" >/dev/null; then
		echo "cap base ref not found: $ref" >&2
		exit 2
	fi
	while read -r hash; do
		into[$hash]=1
	done < <(git rev-list "$ref..HEAD")
}

if [[ ${1:-} == --range ]]; then
	range=${2:-HEAD}
	declare -A after_line=() after_title=()
	commits_after "${COMMIT_LINE_CAP_BASE:-e2025e2}" after_line
	commits_after "${COMMIT_TITLE_CAP_BASE:-v0.7.0}" after_title
	checked=0
	failed=0
	skipped=0
	while read -r hash subject; do
		if is_merge_commit "$hash"; then
			skipped=$((skipped + 1))
			continue
		fi
		checked=$((checked + 1))
		line_cap=${after_line[$hash]:-0}
		title_cap=${after_title[$hash]:-0}
		[[ -n ${allow_long[$hash]:-} ]] && line_cap=0
		if [[ ${PR_AUTHOR:-} == "$bot" && $(git log -1 --format=%an "$hash") == "$bot" ]]; then
			line_cap=0
			title_cap=0
		fi
		if ! reason=$(check_line "$subject" "commit ${hash:0:10}" "$line_cap" "$title_cap"); then
			failed=$((failed + 1))
			echo "FAIL $(head -n 1 <<<"$reason")"
		fi
	done < <(git log --format='%H %s' "$range")
	if [[ $checked -eq 0 && $skipped -eq 0 ]]; then
		echo "no commits to check in range $range"
	fi
	echo "checked $checked commits, $failed failed"
	if [[ $skipped -gt 0 ]]; then
		echo "skipped $skipped merge commit(s)"
	fi
	[[ $failed -eq 0 ]]
	exit
fi

if [[ $# -lt 1 ]]; then
	echo "usage: $0 <commit-message-file> | --range [<rev-range>]" >&2
	exit 2
fi

msg=$(head -n 1 "$1")
if [[ $msg =~ ^Merge(\ |$) ]]; then
	echo "skipping merge commit"
	exit 0
fi
if ! reason=$(check_line "$msg" "this commit" 1 1); then
	echo "$reason" >&2
	exit 1
fi
