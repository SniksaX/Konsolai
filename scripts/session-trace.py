#!/usr/bin/env python3
"""Prints what happened in one session: each message with its steps, model calls and cost in tokens.

It only reads. The database is KONSOLAI_DATABASE_URL, or a container with --container and --database.

  scripts/session-trace.py                      the newest session
  scripts/session-trace.py --list               the last sessions
  scripts/session-trace.py --session 883395da   this one, by the start of its id
  scripts/session-trace.py --turn 2 --full      one message, with whole arguments and outputs
  scripts/session-trace.py --calls              each model call too, when Konsolai ran with --trace-full
  scripts/session-trace.py --calls --who writer --full    what one member sent and got, whole

Model calls that failed or were cut off are always shown when they were kept.
"""
import argparse
import json
import os
import subprocess
import sys
from datetime import datetime, timezone
from pathlib import Path

READ_ONLY = "-c default_transaction_read_only=on"


def query(args, sql, **values):
    psql = ["psql", "-X", "-q", "-At", "-v", "ON_ERROR_STOP=1"]
    for name, value in values.items():
        psql += ["-v", f"{name}={value}"]
    env = dict(os.environ, PGOPTIONS=READ_ONLY)
    if args.container:
        command = ["docker", "exec", "-i", "-e", f"PGOPTIONS={READ_ONLY}", args.container, *psql, "-U", args.user, "-d", args.database]
    else:
        # The address can hold a password, so it goes in the environment and not in the command line.
        env["PGDATABASE"] = os.environ.get("KONSOLAI_DATABASE_URL", "")
        if not env["PGDATABASE"]:
            sys.exit("Set KONSOLAI_DATABASE_URL, or give --container and --database.")
        command = psql
    done = subprocess.run(command, input=f"select coalesce(json_agg(q), '[]') from ({sql}) q;", env=env, capture_output=True, text=True)
    if done.returncode != 0:
        sys.exit(done.stderr.strip())
    return json.loads(done.stdout)


def line(text, size):
    text = " ".join(str(text or "").split())
    return text if len(text) <= size else text[:size] + "…"


def clock(stamp):
    return (stamp or "")[11:19] or "--:--:--"


def step(action, full):
    args = action["args"] if isinstance(action["args"], dict) else {}
    about = args.get("description") or args.get("path") or args.get("cmd") or args.get("query") or args.get("url") or ""
    marks = [action["decision"]] if action["decision"] not in ("auto", None) else []
    if action["is_error"]:
        marks.append("FAILED")
    seconds = (action["duration_ms"] or 0) / 1000
    print(f"  {clock(action['created_at'])}  {action['tool']:<12} {seconds:7.1f}s  {line(about, 100)}{'  [' + ', '.join(marks) + ']' if marks else ''}")
    if action["reject_reason"]:
        print(f"            why: {line(action['reject_reason'], 300)}")
    if full:
        print("            in:  " + json.dumps(action["args"], ensure_ascii=False))
        print("            out: " + str(action["output"] or "").replace("\n", "\n                 "))
    elif action["is_error"]:
        print(f"            out: {line(action['output'], 300)}")


def moment(stamp):
    return datetime.fromisoformat(stamp.replace("Z", "+00:00"))


def kept_calls(state, sid):
    """The calls that --trace-full wrote for this session, oldest first."""
    path = Path(state) / "calls" / f"{sid}.jsonl"
    if not path.is_file():
        return None
    calls = []
    with path.open(encoding="utf-8") as lines:
        for text in lines:
            try:
                calls.append(json.loads(text))
            except ValueError:
                continue  # Konsolai ended in the middle of this line
    return sorted(calls, key=lambda one: moment(one["at"]))


def block(name, text):
    print(f"            {name}: " + str(text).replace("\n", "\n                 "))


def show_call(one, full):
    marks = [f"try {one['attempt'] + 1}"] if one["attempt"] else []
    marks.append(f"finish {one['finish']}" if one.get("finish") else "no finish reason")
    about = f"{one.get('sent', 0)} sent, {one.get('written', 0)} written, room for {one.get('max_tokens') or 'any'}"
    at = moment(one["at"]).astimezone(timezone.utc).strftime("%H:%M:%S")
    print(f"  {at}  call {one['who']:<12} {one['ms'] / 1000:7.1f}s  {one['model']}, {about}  [{', '.join(marks)}]")
    if one.get("error"):
        print(f"            error: {one['error'] if full else line(one['error'], 400)}")
    if not full:
        if one.get("content"):
            print(f"            answer: {line(one['content'], 200)}")
        return
    print(f"            sent: {one['same']} messages as before, and {len(one.get('messages') or [])} new")
    for message in one.get("messages") or []:
        block(message.get("role", "?"), message.get("content") or json.dumps(message.get("tool_calls"), ensure_ascii=False))
    for name in ("reasoning", "content"):
        if one.get(name):
            block(name, one[name])
    for call in one.get("tool_calls") or []:
        block("tool", f"{call['function']['name']} {call['function']['arguments']}")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--session", default="", help="the start of its id; without it the newest")
    parser.add_argument("--turn", type=int, help="only this message, counted from 1")
    parser.add_argument("--list", action="store_true", help="the last sessions")
    parser.add_argument("--full", action="store_true", help="whole arguments and outputs")
    parser.add_argument("--calls", action="store_true", help="each model call that --trace-full kept")
    parser.add_argument("--who", help="only the model calls of this member, such as lead or main")
    parser.add_argument("--state", default=str(Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local/state") / "konsolai"), help="the state folder of Konsolai")
    parser.add_argument("--container", help="the container of the database")
    parser.add_argument("--database", default="konsolai")
    parser.add_argument("--user", default="postgres")
    args = parser.parse_args()

    sessions = query(args, "select id, title, status, started_at from sessions where starts_with(id::text, :'id') order by started_at desc limit 20", id=args.session)
    if args.list:
        for one in sessions:
            print(f"{one['id']}  {one['started_at'][:16]}  {one['status']:<10} {line(one['title'], 80)}")
        return
    if not sessions:
        sys.exit("No such session.")
    if args.session and len(sessions) > 1:
        sys.exit("More than one session begins like this. Give more of the id.")
    sid = sessions[0]["id"]
    print(f"{line(sessions[0]['title'], 100)}\n{sid}")

    messages = query(args, "select seq, role, content, created_at from messages where session_id = :'id' and role in ('user', 'assistant', 'system') order by seq", id=sid)
    actions = query(args, "select seq, tool, args, decision, reject_reason, is_error, duration_ms, output, created_at from actions where session_id = :'id' order by seq, id", id=sid)
    calls = query(args, "select turn, coalesce(nullif(agent, ''), 'main') as who, count(*) as calls, sum(prompt_tokens) as sent, sum(cached_tokens) as cached, sum(completion_tokens) as written, sum(duration_ms) / 1000 as seconds from llm_calls where session_id = :'id' group by 1, 2 order by 1, 2", id=sid)
    workers = query(args, "select turn_id, name, agent, status, task, error from agent_runs where session_id = :'id' order by id", id=sid)
    runs = {run["turn_id"]: run for run in query(args, "select turn_id, status from team_runs where session_id = :'id' order by id", id=sid)}

    kept = kept_calls(args.state, sid)
    if kept is None and (args.calls or args.who):
        print("No model calls were kept for this session. Start Konsolai with --trace-full, or give its state folder with --state.")
    kept = [one for one in kept or [] if (args.calls or args.who or one.get("error")) and args.who in (None, one["who"])]

    starts = [message["seq"] for message in messages if message["role"] == "user"]
    times = [moment(message["created_at"]) for message in messages if message["role"] == "user"]
    for index, start in enumerate(starts):
        turn = index + 1
        if args.turn is not None and args.turn != turn:
            continue
        end = starts[index + 1] if turn < len(starts) else float("inf")
        rows = [(m["seq"], 0, m) for m in messages if start <= m["seq"] < end] + [(a["seq"], 1, a) for a in actions if start <= a["seq"] < end]
        print(f"\n== Message {turn}" + (f", the team: {runs[turn]['status']}" if turn in runs else ""))
        for _, kind, row in sorted(rows, key=lambda one: one[:2]):
            if kind == 1:
                step(row, args.full)
            elif (row["content"] or "").strip():
                print(f"  {clock(row['created_at'])}  {row['role']}: {row['content'] if args.full else line(row['content'], 400)}")
        for one in kept:
            at = moment(one["at"])
            if (index == 0 or times[index] <= at) and (turn == len(starts) or at < times[turn]):
                show_call(one, args.full)
        for one in (w for w in workers if w["turn_id"] == turn):
            print(f"  worker {one['name'] or one['agent']}: {one['status']}, {line(one['task'], 120)}" + (f"  ERROR {line(one['error'], 200)}" if one["error"] else ""))
        for one in (c for c in calls if c["turn"] == turn):
            who = "lead" if one["who"] == "main" and turn in runs else one["who"]
            print(f"  {who}: {one['calls']} model calls, {int(one['seconds'] or 0)} s, {one['sent'] or 0} tokens sent ({one['cached'] or 0} from the cache), {one['written'] or 0} written")


if __name__ == "__main__":
    main()
