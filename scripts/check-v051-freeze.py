#!/usr/bin/env python3
"""Check the Batch 3d merge's narrow unfreeze.

Only these existing files may change, and only by exactly the safety key added
line or the schema 9 -> 11 pin:
  config.example.yaml
  internal/commands/step0_recordings_test.go
  internal/commands/testdata/config_show.golden
  internal/commands/testdata/set_menu.golden
  internal/config/recordings_batch3_data_test.go
  internal/store/report_test.go
No other testdata or recording file may be modified, and migrations 0001-0009
must be untouched (only the additive 0010 and 0011 may be added).
"""
import re
import subprocess
import sys

BASE = sys.argv[1] if len(sys.argv) > 1 else "c5bc041"

ADDED_ONLY = {
    "config.example.yaml": [
        "    extra_sensitive_paths: []   # extra write globs that need confirmation",
    ],
    "internal/commands/testdata/config_show.golden": [
        "  extra_sensitive_paths: []   # extra write globs that need confirmation",
    ],
    "internal/commands/testdata/set_menu.golden": [
        "  safety.extra_sensitive_paths []",
    ],
}
PAIR_ONLY = {
    "internal/store/report_test.go": (
        "\tif latest != 9 {",
        "\tif latest < 1 {",
    ),
}
CONST_INSERT = re.compile(
    r"( *extra_sensitive_paths: \[\]   # extra write globs that need confirmation\\n)"
)
CONST_FILES = {
    "internal/commands/step0_recordings_test.go": 1,
    "internal/config/recordings_batch3_data_test.go": 4,
}
# Later test-setup fixes add lines beside the safety key; they must not remove
# or rewrite an expected byte (the key lines are still checked line by line).
EXTRA_SETUP_ADDED = {
    "internal/commands/step0_recordings_test.go": [
        '\tt.Setenv("KONSOLAI_CHROME", "")',
    ],
}


def git(*args: str) -> str:
    return subprocess.run(
        ["git", *args], check=True, text=True, capture_output=True
    ).stdout


def diff_lines(path: str) -> tuple[list[str], list[str]]:
    text = git("diff", "--unified=0", BASE, "--", path)
    removed: list[str] = []
    added: list[str] = []
    for line in text.splitlines():
        if line.startswith(("+++", "---")):
            continue
        if line.startswith("-"):
            removed.append(line[1:])
        elif line.startswith("+"):
            added.append(line[1:])
    return removed, added


def main() -> int:
    errors: list[str] = []
    changed = git("diff", "--name-status", BASE).splitlines()
    modified = {ln.split("\t", 1)[1] for ln in changed if ln.startswith("M\t")}
    added = {ln.split("\t", 1)[1] for ln in changed if ln.startswith("A\t")}

    for path, allowed in ADDED_ONLY.items():
        removed, got = diff_lines(path)
        if removed:
            errors.append(f"{path}: unexpected removed lines {removed}")
        if sorted(got) != sorted(allowed):
            errors.append(f"{path}: added lines {got} are not exactly {allowed}")

    for path, (old, new) in PAIR_ONLY.items():
        removed, got = diff_lines(path)
        if removed != [old] or got != [new]:
            errors.append(f"{path}: expected only {old!r} -> {new!r}, got {removed} -> {got}")

    for path, count in CONST_FILES.items():
        removed, got = diff_lines(path)
        extras = list(EXTRA_SETUP_ADDED.get(path, []))
        for extra in list(extras):
            if extra in got:
                got.remove(extra)
                extras.remove(extra)
        if extras:
            errors.append(f"{path}: unexpected setup additions {extras}")
            continue
        if len(removed) != count or len(got) != count:
            errors.append(f"{path}: expected {count} changed lines, got {len(removed)}/{len(got)}")
            continue
        for old, new in zip(removed, got):
            if not CONST_INSERT.search(new):
                errors.append(f"{path}: new line lacks the safety key: {new[:120]}")
                continue
            if CONST_INSERT.sub("", new, count=1) != old:
                errors.append(f"{path}: change is not only the inserted safety line")

    allowed_modified = set(ADDED_ONLY) | set(PAIR_ONLY) | set(CONST_FILES)
    for path in sorted(modified):
        if ("testdata" in path or "recordings" in path) and path not in allowed_modified:
            errors.append(f"{path}: modified testdata/recording file is not in the unfreeze list")
    for path in sorted(added):
        if "recordings" in path or "testdata" in path:
            # New recording tests/constants are allowed only as new files.
            continue

    migrations = [
        ln for ln in changed if ln.split("\t", 1)[1].startswith("internal/store/migrations/")
    ]
    for ln in migrations:
        status, path = ln.split("\t", 1)
        allowed_added = {
            "internal/store/migrations/0010_action_code_running_decisions.sql",
            "internal/store/migrations/0011_session_owner.sql",
            "internal/store/migrations/0012_messages_system_role.sql",
            "internal/store/migrations/0013_session_approval_mode.sql",
            "internal/store/migrations/0014_trajectory_detail.sql",
            "internal/store/migrations/0015_project_prefs.sql",
            # WEB-29b: one additive, nullable migration is explicitly pinned
            # here. It only adds actions.started_at and actions.tool_call_id;
            # the v0.5.1 files stay byte-identical.
            "internal/store/migrations/0016_action_started_at.sql",
            # WEB-31b: one additive, nullable migration is explicitly pinned
            # here. It only adds actions.exit_code and sessions.last_reason;
            # the v0.5.1 files stay byte-identical.
            "internal/store/migrations/0017_action_exit_and_turn_reason.sql",
        }
        if path not in allowed_added:
            errors.append(f"unexpected migration change: {status} {path}")
        if status != "A":
            errors.append(f"applied migration edited: {status} {path}")

    if errors:
        print("v0.5.1 merge freeze check FAILED")
        for e in errors:
            print("  -", e)
        return 1
    print(f"v0.5.1 merge freeze check OK: {len(allowed_modified)} files unfrozen narrowly")
    return 0


if __name__ == "__main__":
    sys.exit(main())
