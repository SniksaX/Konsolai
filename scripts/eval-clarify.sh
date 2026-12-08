#!/usr/bin/env bash
# v0.8.2 clarifying question eval. Runs every prompt of testdata/eval/clarify.txt
# through the one-shot CLI as an act turn and counts, per label (clear or
# ambiguous), how many runs printed "question skipped (non-interactive)", that
# is how often the model chose to ask. A good model asks for most ambiguous
# prompts and almost no clear ones.
#
# Each prompt runs in its own empty temporary directory, without --yes, so a
# run cannot change this repository (writes are refused non-interactively).
# The CLI uses your normal config; set KONSOLAI_EVAL_PROFILE to pick a profile.
#
# usage: scripts/eval-clarify.sh            (builds the CLI from this checkout)
#        KONSOLAI_BIN=konsolai scripts/eval-clarify.sh
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
prompts="$root/testdata/eval/clarify.txt"
limit="${KONSOLAI_EVAL_TIMEOUT:-300}"
marker="question skipped (non-interactive)"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

bin="${KONSOLAI_BIN:-}"
if [[ -z "$bin" ]]; then
	(cd "$root" && go build -o "$work/konsolai" ./cmd/konsolai)
	bin="$work/konsolai"
fi

args=(--plain --intent act)
if [[ -n "${KONSOLAI_EVAL_PROFILE:-}" ]]; then
	args+=(--profile "$KONSOLAI_EVAL_PROFILE")
fi

declare -A total=() asked=()
n=0
while IFS= read -r line || [[ -n "$line" ]]; do
	[[ -z "${line// /}" || "$line" == \#* ]] && continue
	label="${line%%:*}"
	prompt="${line#*:}"
	prompt="${prompt# }"
	if [[ "$label" != "clear" && "$label" != "ambiguous" ]]; then
		echo "eval-clarify: bad label in line: $line" >&2
		exit 2
	fi
	n=$((n + 1))
	dir="$work/run-$n"
	mkdir -p "$dir"
	out="$(cd "$dir" && timeout "$limit" "$bin" "${args[@]}" "$prompt" </dev/null 2>&1 || true)"
	total[$label]=$(( ${total[$label]:-0} + 1 ))
	hit="no"
	if grep -qF "$marker" <<<"$out"; then
		asked[$label]=$(( ${asked[$label]:-0} + 1 ))
		hit="asked"
	fi
	printf '%-9s %-5s %s\n' "$label" "$hit" "$prompt"
done <"$prompts"

echo
for label in clear ambiguous; do
	printf '%-9s %d/%d printed "%s"\n' "$label" "${asked[$label]:-0}" "${total[$label]:-0}" "$marker"
done
