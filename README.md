<h1 align="center">
  <img src="docs/assets/konsolai-header.svg" alt="Konsolai" width="420">
</h1>

<p align="center">
  <a href="https://github.com/SniksaX/Konsolai/releases/latest"><img alt="version" src="https://img.shields.io/github/v/release/SniksaX/Konsolai?label=version&color=blue"></a>
  <a href="https://github.com/SniksaX/Konsolai/actions/workflows/test.yml"><img alt="tests" src="https://github.com/SniksaX/Konsolai/actions/workflows/test.yml/badge.svg?branch=prod"></a>
  <a href="LICENSE"><img alt="license" src="https://img.shields.io/github/license/SniksaX/Konsolai?color=green"></a>
</p>

**It tries in a sealed copy. You approve what already works.**

Konsolai is a coding agent for your own computer, in the browser or in the terminal. You choose the model: one on your machine, or one with an API key. One agent does the job, or a team shares it.

![The question at the end: what changed, whether the check passed, and how the page looks on a phone and on a desktop](docs/assets/screens/chat.png)

On Linux the model edits and tests in a copy of your project, without network and without your home folder. At the end you see every change and the last check, and answer once. Until then your files stay as they are. Commands that need the network or the rest of your machine ask first, apart from a few that only look, such as ps.

## Install

On Linux, install the sandbox and git first:

```sh
sudo apt update && sudo apt install bubblewrap git curl    # Ubuntu, Debian
sudo dnf install bubblewrap git                            # Fedora
sudo pacman -S bubblewrap git                              # Arch
```

Then Konsolai. On ARM, write `arm64` in place of `amd64`.

```sh
curl -fsSLO https://github.com/SniksaX/Konsolai/releases/latest/download/konsolai-linux-amd64
curl -fsSLO https://github.com/SniksaX/Konsolai/releases/latest/download/SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing
install -D -m 0755 konsolai-linux-amd64 ~/.local/bin/konsolai
export PATH="$HOME/.local/bin:$PATH"
```

Ubuntu 24.04 blocks the sandbox until you allow it once. `konsolai /doctor` says so and shows the command.

[macOS](#macos), Docker, building from source and updating are in [docs/install.md](docs/install.md). There is no Windows version; use WSL.

## Start

```sh
cd your-project
konsolai web
```

The page opens in your browser. If it does not, open the link from the terminal; it works once. Without `web` you get the same agent in the terminal.

## Connect a model

- **On your machine.** Start Ollama, llama.cpp or vLLM. The page finds it: pick a model, press Test model, then Save.
- **With an API key.** In the terminal, before `konsolai web`:

  ```sh
  konsolai /set model add gpt --provider openai    # or openrouter, groq, together, mistral, deepseek, gemini, anthropic
  konsolai /set model id gpt MODEL-ID              # the name of the model at the provider
  konsolai /set key gpt                            # hidden input, kept in ~/.config/konsolai/secrets
  konsolai /set model main gpt
  ```

  Your messages and the files that the model reads then go to that provider. Konsolai asks first: the page once in each chat or, if you choose so, never again for a host; the terminal once after each start.

## A team for one job

A lead splits the job, up to eight workers do the parts at the same time, each in a sealed copy of its own, and you are asked at the end, or earlier for a page that is ready. You see who works and who waits, and you can write to one of them.

![A team at work: who does what, who waits for whom, and what it costs](docs/assets/screens/team.png)

**Teams is in beta: it works, and it is still being worked on.** A team costs more than one agent, because every member reads and writes on its own. For a small job use a normal session. Teams need Linux with the sandbox, and in the page a [database](docs/install.md#keep-your-sessions). [How teams work](docs/teams.md)

## What else it does

- Shows a short plan first when the work is new or big. You build it, change it or stop. [More](docs/configuration.md#work-first-or-plan-first)
- Lists every change with its diff, and takes the last turn back with Undo. [Picture](docs/web.md#changes)
- Starts the app that it built, beside the chat. Click an element, and its file and line go with your message. [Picture](docs/web.md#the-app-beside-the-chat)
- Counts tokens and cost for each project, and stops at a daily limit that you set. [Picture](docs/web.md#consumption)
- Searches the web, reads pictures if the model can, and talks to [MCP servers](docs/mcp.md).
- Groups sessions into projects that share files and rules, also PDF files. [More](docs/projects.md)
- Looks at the page that it changed, as wide as a phone and as a desktop, before it asks you. [More](docs/safety.md#looking-at-the-page)
- Keeps your sessions in Postgres. Without it they are gone when Konsolai ends. [Set it up](docs/install.md#keep-your-sessions)

![A project: its sessions, and the rules and files that every one of them knows](docs/assets/screens/project.png)

## macOS

There is no sandbox on macOS. Nothing is tried in a copy, and nothing enforces the plan from outside. Commands run on your Mac, with your rights and with network. Unless you skip the questions, nothing changes without your yes, to the plan or to the command. Commands that only look do not ask. `--yes` answers for you: then commands change things on your Mac without a question. There is no memory limit either. The full tests run on Linux only; macOS gets a short check. The program is not signed. [Install on macOS](docs/install.md#macos)

## Limits you should know

The sandbox shares the Linux kernel; it is not a virtual machine. It cannot tell good code from bad code, so read the diffs before you run what you kept. What it protects and what it does not is in [docs/safety.md](docs/safety.md).

## Documentation

[Install and update](docs/install.md) · [The page](docs/web.md) · [Commands](docs/commands.md) · [Teams](docs/teams.md) · [Configuration](docs/configuration.md) · [Safety](docs/safety.md) · [MCP](docs/mcp.md) · [Known issues](docs/known-issues.md) · [Development](docs/development.md) · [Changelog](CHANGELOG.md)

MIT, see [LICENSE](LICENSE).
