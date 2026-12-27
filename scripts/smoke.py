#!/usr/bin/env python3
"""Run one release file of Konsolai: --version, /doctor, the page, and one job.

usage: scripts/smoke.py FILE VERSION yes|no

The last word says whether this machine has a sandbox. The model is a script in
this file, so nothing leaves the machine. Home and project are temporary.
"""
import http.server
import json
import os
import re
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request

TEXT = "one\ntwo\n"
# The model looks at the folder, then removes hello.txt. The message says it in
# neutral words: a bigger job would need a plan first.
REMOVE = "Do the second job."


class Model(http.server.BaseHTTPRequestHandler):
    """A server with /v1/models and /v1/chat/completions that plays the job."""

    def log_message(self, *args):
        pass

    def reply(self, body, kind="application/json"):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.reply(b'{"data":[{"id":"script","max_model_len":65536}]}')

    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        text, call = self.server.play(request)
        end = "tool_calls" if call else "stop"
        usage = {"prompt_tokens": 100, "completion_tokens": 10}
        calls = []
        if call:
            self.server.calls += 1
            name, args = call
            calls = [{"id": f"c{self.server.calls}", "type": "function", "function": {"name": name, "arguments": json.dumps(args)}}]
        if not request.get("stream"):
            message = {"role": "assistant", "content": text}
            if calls:
                message["tool_calls"] = calls
            return self.reply(json.dumps({"choices": [{"message": message, "finish_reason": end}], "usage": usage}).encode())
        delta = {"tool_calls": [{"index": 0, **calls[0]}]} if calls else {"content": text}
        frames = [{"choices": [{"delta": delta}]}, {"choices": [{"delta": {}, "finish_reason": end}], "usage": usage}]
        body = "".join(f"data: {json.dumps(f)}\n\n" for f in frames) + "data: [DONE]\n\n"
        self.reply(body.encode(), "text/event-stream")


def job(request):
    """The next step of the job: a plan when one is asked for, a file, a look at it, the end."""
    names = [t["function"]["name"] for t in request.get("tools") or []]
    if "Classify the user" in json.dumps(request["messages"]):
        return json.dumps({"intent": "act", "language": "en", "reason": "script", "reasoning": False, "effort": "low",
                           "task": "other", "continues_session": 0, "needs_memory": False}), None
    calls = [c["function"] for m in request["messages"] for c in m.get("tool_calls") or []]
    done = [c["name"] for c in calls]
    if REMOVE in json.dumps(request["messages"]):
        commands = [json.loads(c["arguments"]).get("command") for c in calls]
        left = [c for c in ("ls", "rm hello.txt") if c not in commands]
        return ("", ("run_shell", {"command": left[0]})) if left and "run_shell" in names else ("Done.", None)
    steps = [
        ("propose_plan", {"summary": "Write hello.txt", "steps": ["write the file"], "files": ["hello.txt"], "commands": ["cat hello.txt"]}),
        ("write_file", {"path": "hello.txt", "content": TEXT}),
        ("run_shell", {"command": "cat hello.txt"}),
        ("finish", {"summary": "hello.txt has two lines."}),
    ]
    if "write_file" in names:
        steps = steps[1:]
    for name, args in steps:
        if name in names and name not in done:
            return "", (name, args)
    return "Done.", None


class Konsolai:
    """One program file with a home, a project and a scripted model of its own."""

    def __init__(self, program, play, config=""):
        self.program = os.path.abspath(program)
        self.dir = tempfile.TemporaryDirectory(prefix="konsolai-smoke-", ignore_cleanup_errors=True)
        # The page opens only folders below the home folder or /tmp.
        self.home = os.path.realpath(self.dir.name)
        self.project = self.home + "/project"
        os.makedirs(self.home + "/.config/konsolai")
        os.makedirs(self.project)
        self.model = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Model)
        self.model.play, self.model.calls = play, 0
        threading.Thread(target=self.model.serve_forever, daemon=True).start()
        self.config = self.home + "/.config/konsolai/config.yaml"
        with open(self.config, "w") as f:
            f.write(f"defaults:\n  models:\n    script:\n      endpoint: http://127.0.0.1:{self.model.server_port}/v1\n      model: script\n  roles:\n    main: script\n" + config)
        os.chmod(self.config, 0o600)
        self.env = {"PATH": os.environ["PATH"], "HOME": self.home, "LANG": "C.UTF-8", "KONSOLAI_CONFIG": self.config}
        self.web = None

    def run(self, *args):
        """The output and exit code of one command."""
        r = subprocess.run([self.program, *args], cwd=self.project, env=self.env, stdin=subprocess.DEVNULL,
                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=120)
        return r.stdout, r.returncode

    def start(self):
        """Start the page and swap the link for the key."""
        log = open(os.path.join(self.dir.name, "web.log"), "w+")
        self.web = subprocess.Popen([self.program, "web", "--no-open"], cwd=self.project, env=self.env, stdout=log, stderr=log)
        for _ in range(300):
            log.seek(0)
            link = re.search(r"(http://127\.0\.0\.1:\d+)/#token=(\S+)", log.read())
            if link:
                break
            time.sleep(0.1)
        else:
            log.seek(0)
            raise SystemExit("konsolai web printed no link:\n" + log.read())
        self.address, self.key = link[1], ""
        self.key = self.api("POST", "/api/key", {"token": link[2]})["key"]

    def api(self, method, path, body=None):
        request = urllib.request.Request(self.address + path, method=method, data=None if body is None else json.dumps(body).encode(),
                                         headers={"X-Konsolai-Key": self.key, "Origin": self.address, "Content-Type": "application/json"})
        with urllib.request.urlopen(request, timeout=60) as answer:
            data = answer.read()
        return json.loads(data) if data[:1] in (b"{", b"[") else data.decode()

    def turn(self, text, answer=lambda question: "", **more):
        """Send a message, say yes to every question, and return the questions."""
        turn = self.api("POST", "/api/turns", {"text": text, "workspace": self.project, "kind": "code", **more})
        questions, seen = [], set()
        for _ in range(1200):
            running = self.api("GET", "/api/turns/active")["turns"]
            if not running:
                self.session = self.api("GET", "/api/sessions/" + turn["session_id"])
                return questions
            question = running[0].get("pending_question")
            if question and question["question_id"] not in seen:
                seen.add(question["question_id"])
                questions.append(question)
                offered = [c["decision"] for c in question["choices"]]
                decision = answer(question) or next(d for d in ("approve", "yes") if d in offered)
                self.api("POST", f"/api/turns/{turn['turn_id']}/answer", {"question_id": question["question_id"], "decision": decision})
            time.sleep(0.05)
        raise SystemExit("the job did not end; questions: " + json.dumps(questions)[:2000])

    def stop(self):
        if self.web:
            self.web.terminate()
            self.web.wait(20)
        self.model.shutdown()
        self.dir.cleanup()


def no_sandbox(k, doctor, asked, check):
    """What the page, the README and docs/install.md say about commands without a sandbox."""
    # Linux asks for every command when its sandbox cannot start. A Mac, a
    # container and a sandbox that is off do not.
    every = not re.search("needs Linux|no inner sandbox|sandbox is off", doctor)
    file = k.project + "/hello.txt"
    if not every:
        check("one yes, and no question for looking at the file", len(asked) == 1, asked)

    questions = k.turn(REMOVE, answer=lambda q: next(c["decision"] for c in q["choices"] if c["decision"] in ("reject", "no")))
    ran = [a["target"] for a in k.session["actions"] if a["tool"] == "run_shell" and not a["is_error"]]
    check("nothing changed without a yes", questions and os.path.exists(file), k.session["actions"])
    if every:
        check("a command that only looks asked too", ran == [], ran)
    else:
        check("a command that only looks ran without asking", ran == ["ls"] and len(questions) == 1, (ran, questions))

    said, code = k.run("--yes", REMOVE)
    if every:
        check("--yes refused the commands", os.path.exists(file), said)
    else:
        check("--yes ran them without a question", not os.path.exists(file) and code == 0, said)


def main():
    program, version, sandbox = sys.argv[1:]
    failed = []

    def check(name, ok, said=""):
        print(("ok    " if ok else "FAIL  ") + name, flush=True)
        if not ok:
            print(str(said)[-3000:])
            failed.append(name)

    k = Konsolai(program, job)
    try:
        said, code = k.run("--version")
        check("--version says " + version, code == 0 and version in said, said)

        said, _ = k.run("/doctor")
        print(said)
        check("/doctor reaches the model", re.search(r"✓\s+main endpoint", said), said)
        if sandbox == "yes":
            check("/doctor says that the sandbox works", re.search(r"✓\s+sandbox", said), said)
        else:
            check("/doctor says that there is no sandbox", re.search(r"[!✗]\s+sandbox\s+(no sandbox: |container, no inner sandbox)", said), said)
        if sys.platform == "darwin":
            check("/doctor says why a Mac has none", "no sandbox: the sandbox needs Linux" in said, said)

        k.start()
        with urllib.request.urlopen(k.address + "/", timeout=60) as page:
            check("the page answers", page.status == 200 and b"<div id=" in page.read())
        for _ in range(300):  # the first look at the sandbox takes a moment
            state = k.api("GET", "/api/bootstrap")
            if "sandbox" in state or "sandbox_on" in state:
                break
            time.sleep(0.1)
        if sandbox == "yes":
            check("the page says that the sandbox works", state.get("sandbox_on") is True, state)
        else:
            check("the page says that there is no sandbox", state.get("sandbox") in ("no sandbox", "container, no inner sandbox"), state)

        asked = [q["kind"] for q in k.turn("Write hello.txt with two lines and show it.")]
        print("asked:", ", ".join(asked))
        with open(k.project + "/hello.txt") as f:
            check("the job wrote its file", f.read() == TEXT)
        ran = [a for a in k.session["actions"] if a["tool"] == "run_shell" and not a["is_error"]]
        check("the job ran its command", ran and TEXT.strip() in ran[0]["output"], k.session["actions"])
        check("the job asked first", asked, asked)
        if sandbox == "no":
            no_sandbox(k, said, asked, check)
    finally:
        k.stop()
    if failed:
        raise SystemExit(f"{len(failed)} failed")


if __name__ == "__main__":
    main()
