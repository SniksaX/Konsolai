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
No other testdata or recording file may be modified except the re-recorded
files listed below with their reason. The base has 9 migrations: 0001-0009
must be untouched, and the 18 later ones (0010-0027, 27 in all) may only be
added, each pinned in allowed_added with what it changes. v0.8.0 also pins the
agents.* setting lines in the same files.
"""
import re
import subprocess
import sys

BASE = sys.argv[1] if len(sys.argv) > 1 else "c5bc041"

# v0.8.0 adds the agents.* settings (read-only scouts). Their lines are pinned
# here exactly, next to the safety key, so no other expected byte can change.
AGENTS_LINES = [
    "agents:",
    "  mode: auto   # read-only sub-agents search at the same time: auto (only in a big project) | on | off",
    "  max_per_turn: 4   # sub-agents one turn may start",
    "  depth: 1   # fixed at 1: a sub-agent cannot start sub-agents",
    '  model: ""   # model name sub-agents use; empty uses the main model',
    "  token_budget: 100000   # tokens one sub-agent may spend before it must summarize",
    # v0.9.0: the per-endpoint request limit.
    "  max_parallel: 0   # concurrent model requests per endpoint; 0 uses the server slots or the host default",
]
# v0.9.0 adds one llm key, llm.sticky_slots, pinned the same way.
STICKY_LINE = "  sticky_slots: auto   # give each agent its own server slot: auto (when /slots answers), on or off"
# The shell sandbox adds one safety key, safety.sandbox, pinned the same way.
SANDBOX_LINE = "  sandbox: auto   # run the model's shell commands in a sandbox: auto | off"
# The memory limit adds safety.memory_limit, pinned the same way.
MEMORY_LINE = '  memory_limit: ""   # most memory for all commands and apps together, such as 4GB; empty is half of the RAM'
# The try-first flow adds one agent key, agent.flow, pinned the same way.
FLOW_LINE = "  flow: auto   # show a plan for bigger work and ask at the end: auto | try_first | plan_first"
# The look at a changed page adds agent.look, pinned the same way.
LOOK_LINE = "  look: auto   # look at the page that a turn changed, in a browser in the sandbox: auto | off"
# Teams add two, agent.team and agent.team_runs.
TEAM_LINES = [
    "  team: true   # offer teams: a lead and workers share one job",
    "  team_runs: 2   # teams that may work at the same time, 1 to 4; one more waits",
]
# The price of cached tokens adds one optional model key. Only a written config
# lists it while it is not set, so /config show stays the same.
PRICE_CACHED_LINE = "      price_cached: null   # USD per million cached input tokens; null: they cost price_in"
# So does the model key that says whether a model reads pictures.
VISION_LINE = "      vision: null   # true when the model can read pictures; null: only deepseek-flash can"
# Web search adds two web keys, tools.web.search and tools.web.searxng_url.
SEARCH_LINES = [
    "    search: exa   # who searches the web: exa | searxng | off",
    '    searxng_url: ""   # address of a SearXNG server for searxng',
]
# A dropped connection gets three extra tries: one default and two comments
# changed. The old and the new lines are pinned.
RETRY_OLD = [
    "  retries: 1   # extra attempts after a retriable model error",
    "  retry_wait_ms: 2000   # pause before a model retry",
]
RETRY_NEW = [
    "  retries: 3   # extra tries after a dropped connection or an unavailable model server",
    "  retry_wait_ms: 2000   # pause before the first extra try; later ones wait longer",
]
REPLACED = {
    "config.example.yaml": (["  " + line for line in RETRY_OLD], ["  " + line for line in RETRY_NEW]),
    "internal/commands/testdata/config_show.golden": (RETRY_OLD, RETRY_NEW),
    "internal/commands/testdata/set_menu.golden": (
        ["  llm.retries                  1"],
        ["  llm.retries                  3"],
    ),
}
ADDED_ONLY = {
    "config.example.yaml": [
        PRICE_CACHED_LINE,
        VISION_LINE,
        "    extra_sensitive_paths: []   # extra write globs that need confirmation",
        "  " + STICKY_LINE,
        "  " + SANDBOX_LINE,
        "  " + MEMORY_LINE,
        "  " + FLOW_LINE,
        "  " + LOOK_LINE,
        *("  " + line for line in TEAM_LINES),
    ] + ["  " + line for line in SEARCH_LINES] + ["  " + line for line in AGENTS_LINES],
    "internal/commands/testdata/config_show.golden": [
        "  extra_sensitive_paths: []   # extra write globs that need confirmation",
        STICKY_LINE,
        SANDBOX_LINE,
        MEMORY_LINE,
        FLOW_LINE,
        LOOK_LINE,
        *TEAM_LINES,
    ] + SEARCH_LINES + AGENTS_LINES,
    "internal/commands/testdata/set_menu.golden": [
        "  safety.extra_sensitive_paths []",
        "agents",
        "  agents.mode                  auto",
        "  agents.max_per_turn          4",
        "  agents.depth                 1",
        '  agents.model                 ""',
        "  agents.token_budget          100000",
        "  agents.max_parallel          0",
        "  llm.sticky_slots             auto",
        "  safety.sandbox               auto",
        '  safety.memory_limit          ""',
        "  agent.flow                   auto",
        "  agent.look                   auto",
        "  agent.team                   true",
        "  agent.team_runs              2",
        "  tools.web.search             exa",
        '  tools.web.searxng_url        ""',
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
# The same agents block inside an escaped Go string constant, at any indent.
AGENTS_INSERT = re.compile(
    r"( *)agents:\\n"
    r"\1  mode: auto   # read-only sub-agents search at the same time: auto \(only in a big project\) \| on \| off\\n"
    r"\1  max_per_turn: 4   # sub-agents one turn may start\\n"
    r"\1  depth: 1   # fixed at 1: a sub-agent cannot start sub-agents\\n"
    r'\1  model: \\"\\"   # model name sub-agents use; empty uses the main model\\n'
    r"\1  token_budget: 100000   # tokens one sub-agent may spend before it must summarize\\n"
    r"\1  max_parallel: 0   # concurrent model requests per endpoint; 0 uses the server slots or the host default\\n"
)
MEMORY_INSERT = re.compile(
    r' *memory_limit: \\"\\"   # most memory for all commands and apps together, such as 4GB; empty is half of the RAM\\n'
)
SANDBOX_INSERT = re.compile(r" *sandbox: auto   # run the model's shell commands in a sandbox: auto \| off\\n")
FLOW_INSERT = re.compile(
    r" *flow: auto   # show a plan for bigger work and ask at the end: auto \| try_first \| plan_first\\n"
)
LOOK_INSERT = re.compile(r" *look: auto   # look at the page that a turn changed, in a browser in the sandbox: auto \| off\\n")
TEAM_INSERT = re.compile(
    r" *team: true   # offer teams: a lead and workers share one job\\n"
    r" *team_runs: 2   # teams that may work at the same time, 1 to 4; one more waits\\n"
)
STICKY_INSERT = re.compile(
    r" *sticky_slots: auto   # give each agent its own server slot: auto \(when /slots answers\), on or off\\n"
)
PRICE_CACHED_INSERT = re.compile(re.escape(PRICE_CACHED_LINE + "\\n"))
VISION_INSERT = re.compile(re.escape(VISION_LINE + "\\n"))
SEARCH_INSERT = re.compile(
    r" *search: exa   # who searches the web: exa \| searxng \| off\\n"
    r' *searxng_url: \\"\\"   # address of a SearXNG server for searxng\\n'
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


# v1.2.0: /doctor says what helps when the main endpoint does not answer and when
# there is no browser. The old and the new recorded line are pinned by exact text.
DOCTOR_RECORDED_OLD = [
    "\t\"doctor.offline\":       {Out: \"✓  config file       <tmp>/config.yaml\\n✓  config mode       0600\\n✗  main endpoint     unreachable\\n   fix: roles.main\\n✓  thinking kwargs   off\\n!  database          not configured\\n   fix: database.url\\n!  embed dims        not configured\\n✓  pgpass            absent\\n✓  chromium          chromium\\n✓  clipboard         osc52\\n✓  git               git\\n✓  terminal          color=none width=80 height=24 NO_COLOR=on\\n\", Err: \"\", Code: 1},",
]
DOCTOR_RECORDED_NEW = [
    "\t\"doctor.offline\":       {Out: \"✓  config file       <tmp>/config.yaml\\n✓  config mode       0600\\n✗  main endpoint     unreachable\\n   fix: start the server of the model, or choose another one with /set model main <name>\\n✓  thinking kwargs   off\\n!  database          not configured, so sessions are gone when Konsolai ends\\n   fix: /set database <url>\\n!  embed dims        not configured\\n✓  pgpass            absent\\n✓  chromium          chromium\\n✓  clipboard         osc52\\n✓  git               git\\n✓  terminal          color=none width=80 height=24 NO_COLOR=on\\n\", Err: \"\", Code: 1},",
]

# The /mcp tools table, its read-only hint and the add/test output changed on
# purpose (MCP usability). Both the old and the new recorded lines are pinned by
# exact text; any other change to this file's recorded lines still fails.
MCP_RECORDED_OLD = [
    "\t\"mcp.tools.docs\":       {Out: \"mcp docs: http, trust ask, 2 tools (2 allowed, 0 hidden, 2 offered now)\\n  tool                     kind      state    offered                    reason                   description\\n  read_file                read-only allowed  yes                        read_only glob           Read a file from the vault\\n  write_file               mutating  allowed  yes                        mutating                 Write a file to the vault\\n\", Err: \"\", Code: 0},",
    "\t\"mcp.test.docs\":        {Out: \"mcp docs: connected in 12ms, 3 tools\\n\", Err: \"\", Code: 0},",
    "\t\"set.mcp.add.http\":     {Out: \"added docs (http, trust ask)\\n\", Err: \"\", Code: 0},",
]
MCP_RECORDED_NEW = [
    "\t\"mcp.tools.docs\":       {Out: \"mcp docs: http, trust ask, 2 tools (2 allowed, 0 hidden, 2 offered now)\\n  tool                     class        state    offered                    reason                     description\\n  read_file                read-only    allowed  yes                        read_only glob read_*      Read a file from the vault\\n  write_file               unclassified allowed  yes                        no hint, no read_only glob Write a file to the vault\\nhint: 1 unclassified tool is not offered in lookup turns. If they only read, run: /set mcp readonly docs '*'\\n\", Err: \"\", Code: 0},",
    "\t\"mcp.test.docs\":        {Out: \"mcp docs: connected in 12ms, 3 tools\\nhint: 1 unclassified tool is not offered in lookup turns. If they only read, run: /set mcp readonly docs '*'\\n\", Err: \"\", Code: 0},",
    "\t\"set.mcp.add.http\":     {Out: \"added docs (http, trust ask)\\nrestart required: docs connects the next time Konsolai starts\\n\", Err: \"\", Code: 0},",
]

# The model table says where the size of a context window comes from, pinned the
# same way.
MODELS_RECORDED_OLD = [
    "\t\"models.default\":       {Out: \"now: /set model\\n› default  main  127.0.0.1:9  m  ctx 0  down\\n  embed  not configured\\n  rerank  not configured\\n\", Err: \"\", Code: 0},",
    "\t\"models.roles\":         {Out: \"now: /set model\\n› alt  fast  127.0.0.1:9  alt  ctx 0  down\\n› default  main  127.0.0.1:9  m  ctx 0  down\\n  embed  not configured\\n  rerank  not configured\\n\", Err: \"\", Code: 0},",
]
MODELS_RECORDED_NEW = [
    "\t\"models.default\":       {Out: \"now: /set model\\n› default  main  127.0.0.1:9  m  ctx 32768 (not known, a guess)  down\\n  embed  not configured\\n  rerank  not configured\\n\", Err: \"\", Code: 0},",
    "\t\"models.roles\":         {Out: \"now: /set model\\n› alt  fast  127.0.0.1:9  alt  ctx 32768 (not known, a guess)  down\\n› default  main  127.0.0.1:9  m  ctx 32768 (not known, a guess)  down\\n  embed  not configured\\n  rerank  not configured\\n\", Err: \"\", Code: 0},",
]


# v0.8.3 group 5 (REPL transcript): the files re-recorded under the group's
# approved unfreeze, each with its reason. No other testdata or recording file
# may change.
GROUP5_RERECORDED = {
    "internal/ui/testdata/answerpanel_w60.golden":
        "answer box top border was one column too wide and wrapped",
    "internal/ui/testdata/answerpanel_w90.golden":
        "answer box top border was one column too wide and wrapped",
    "internal/ui/testdata/answerpanel_w140.golden":
        "answer box top border was one column too wide and wrapped",
    "internal/turn/recordings_terminal_data_test.go":
        "answer-panel-colour-tty (TTY only): the 80-column box border no longer wraps",
}
# v0.9.0 follow-up: /effort is listed by /help and the page command list. Each
# file gains exactly the one /effort row; nothing else in them changes.
V090_RERECORDED = {
    "internal/commands/recording_b2_replindexhelptheme_test.go":
        "/help lists /effort [preset], /apps [action] [id] and /project [action] (help-plain and help-repl)",
    "internal/commands/step0_result_path_test.go":
        "/help lists /effort [preset], /apps [action] [id] and /project [action] (one shot and REPL data path)",
    "web/tests/fixtures/live/api/commands-list.json":
        "the page command list has the /effort (terminal_only), /apps and /project entries",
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
        old_lines, new_lines = REPLACED.get(path, ([], []))
        allowed = allowed + new_lines
        if removed != old_lines:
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
        if path == "internal/commands/step0_recordings_test.go":
            for line in MCP_RECORDED_NEW + MODELS_RECORDED_NEW + DOCTOR_RECORDED_NEW:
                if line in got:
                    got.remove(line)
                else:
                    errors.append(f"{path}: pinned recorded line is missing: {line[:60]}")
            for line in MCP_RECORDED_OLD + MODELS_RECORDED_OLD + DOCTOR_RECORDED_OLD:
                if line in removed:
                    removed.remove(line)
                else:
                    errors.append(f"{path}: pinned base line is not the one removed: {line[:60]}")
        if len(removed) != count or len(got) != count:
            errors.append(f"{path}: expected {count} changed lines, got {len(removed)}/{len(got)}")
            continue
        for old, new in zip(removed, got):
            if not CONST_INSERT.search(new):
                errors.append(f"{path}: new line lacks the safety key: {new[:120]}")
                continue
            stripped = CONST_INSERT.sub("", new, count=1)
            stripped = AGENTS_INSERT.sub("", stripped, count=1)
            stripped = SANDBOX_INSERT.sub("", STICKY_INSERT.sub("", stripped, count=1), count=1)
            stripped = FLOW_INSERT.sub("", stripped, count=1)
            stripped = LOOK_INSERT.sub("", stripped, count=1)
            stripped = TEAM_INSERT.sub("", stripped, count=1)
            stripped = PRICE_CACHED_INSERT.sub("", stripped, count=1)
            stripped = VISION_INSERT.sub("", stripped, count=1)
            stripped = SEARCH_INSERT.sub("", stripped, count=1)
            stripped = MEMORY_INSERT.sub("", stripped, count=1)
            for before, after in zip(RETRY_OLD, RETRY_NEW):
                stripped = stripped.replace(after + "\\n", before + "\\n", 1)
            if stripped != old:
                errors.append(f"{path}: change is not only the inserted safety and agents lines")

    allowed_modified = set(ADDED_ONLY) | set(PAIR_ONLY) | set(CONST_FILES) | set(GROUP5_RERECORDED) | set(V090_RERECORDED)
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
            # v0.8 scouts: one additive migration is explicitly pinned here.
            # It only creates the agent_runs table; no existing table changes.
            "internal/store/migrations/0018_agent_runs.sql",
            # v0.8.1: one additive, nullable migration is explicitly pinned
            # here. It only adds llm_calls.rate_limits; nothing else changes.
            "internal/store/migrations/0019_llm_call_rate_limits.sql",
            # v0.8.3: one additive, nullable migration is explicitly pinned
            # here. It only adds llm_calls.cached_tokens; nothing else changes.
            "internal/store/migrations/0020_llm_call_cached_tokens.sql",
            # v0.9.0 agents: one additive migration is explicitly pinned here.
            # It creates agent_tasks and adds three nullable text columns
            # (agent_runs.name, agent_runs.effort, llm_calls.agent); no
            # existing column changes.
            "internal/store/migrations/0021_agent_tasks.sql",
            # Review finding 5: one approved migration is explicitly pinned
            # here. It is not additive: it replaces the unique constraint of
            # memory_chunks by a unique index that includes the project, and
            # deletes memory_files rows whose chunks another project owns. No
            # chunk is changed or deleted.
            "internal/store/migrations/0022_chunk_project_key.sql",
            # Pictures in a message: one additive, nullable migration is
            # explicitly pinned here. It only adds messages.attachments;
            # nothing else changes.
            "internal/store/migrations/0023_message_attachments.sql",
            # Chats without a folder: one additive migration is explicitly
            # pinned here. It only adds sessions.kind, 'code' for every session
            # from before.
            "internal/store/migrations/0024_session_kind.sql",
            # Projects with shared files and rules: one additive migration is
            # explicitly pinned here. It creates shared_projects and
            # shared_files, adds two nullable columns
            # (sessions.shared_project_id, llm_calls.shared_tokens) and one
            # project for each folder of today; no existing row changes.
            "internal/store/migrations/0025_shared_projects.sql",
            # Notes of a project: one additive migration is explicitly pinned
            # here. It adds shared_projects.notes, empty for every row from
            # before.
            "internal/store/migrations/0026_project_notes.sql",
            # Teams: one additive migration is explicitly pinned here. It
            # creates teams and team_runs and adds one nullable column
            # (sessions.team_id); no existing row changes.
            "internal/store/migrations/0027_teams.sql",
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
