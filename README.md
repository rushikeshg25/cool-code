<a name="cool-code"></a>

<h1 align="center">
  <img src="docs/cool-code.svg" width="100%" alt="Cool-Code, a coding agent for your terminal">
</h1>

<p align="center">
  <a href="https://github.com/rushikeshg25/cool-code/actions/workflows/ci.yml"><img src="https://github.com/rushikeshg25/cool-code/actions/workflows/ci.yml/badge.svg?branch=dev" alt="CI on dev"></a>
  <a href="https://github.com/rushikeshg25/cool-code/releases/latest"><img src="https://img.shields.io/github/v/release/rushikeshg25/cool-code?color=20655e" alt="Latest stable release"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%2B-087e9b" alt="Go 1.27.5 or newer"></a>
  <a href="SECURITY.md"><img src="https://img.shields.io/badge/security-policy-465478" alt="Security policy"></a>
</p>

<p align="center">
  <a href="#quickstart"><strong>Quickstart</strong></a> ·
  <a href="docs/desktop.md">Desktop</a> ·
  <a href="docs/benchmarks.md">Benchmarks</a> ·
  <a href="#modes">Modes</a> ·
  <a href="#providers">Providers</a> ·
  <a href="#scripting">Scripting</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#development">Development</a>
</p>

**Cool-Code** helps you trace a bug, plan a fix and run the tests from your
terminal. It searches files as it works, so you can start in any project
without building an index. Use the interactive terminal for a conversation
or run a single prompt from a script.

Prefer a window? [Build the native Gio desktop](docs/desktop.md) to use the same agent, review changes beside your chat and resume saved threads. You can also [run read-only subagents](docs/desktop.md#subagents) and [test a page in isolated Chrome](docs/desktop.md#integrated-browser). See [desktop and framework benchmarks](docs/benchmarks.md).

## Quickstart

This is the **dev branch**. It adds [CLI proxy support](#cli-proxy) and
[usage logs](#dev-token-metering) to Cool-Code 2.11.0. The
[stable downloads](https://github.com/rushikeshg25/cool-code/releases/latest)
use separate provider settings.

Build with [Go 1.27.5 or newer](go.mod). These examples use `cool-code-dev`
so you can keep the stable `cool-code` command. Put `~/.local/bin` on your
`PATH` if needed.

```sh
git clone --branch dev https://github.com/rushikeshg25/cool-code.git
cd cool-code
mkdir -p ~/.local/bin
go build -trimpath -o ~/.local/bin/cool-code-dev .
cool-code-dev --version
```

From your project root, try a local scan. It lists detected languages,
frameworks, entry points and scripts without contacting a model. By default,
it caches the result in `.coolcode.scan.json`. Use `--refresh` after changes.

```sh
cool-code-dev scan --refresh
```

Start a read-only session for your first question.

```sh
cool-code-dev --read-only
```

1. If you need to connect, press **Enter** or type `/connect`, choose a [provider](#providers) and enter its API key. If you already typed a question, it stays in the composer until you send it.
2. Use `/model` to choose a model that supports tool calls.
3. Ask **“Where does this project parse user input? Show the entry point and the test that covers it.”**

On the start screen, **Shift+Tab** changes modes. Once connected, press
**Tab** to insert the example for that mode. Edit it before pressing **Enter**.

Cool-Code sends your prompt and the context it reads to your provider.
Review the [trust model](SECURITY.md#trust-model) before opening sensitive code.

## Modes

| Mode | Start from the shell | Switch in a session | What it can do |
| --- | --- | --- | --- |
| Agent | `cool-code-dev` | `/agent` | Answer questions, investigate, or implement and verify requested changes. This is the default. |
| Plan | `cool-code-dev --mode plan` | `/plan` | Inspect the project with read-only tools and propose a plan for review. |

In Agent, ask “Why does the parser reject this input?” for an explanation.
Ask “Fix it and add a regression test” to request edits. For a proposal
before any edits, switch to Plan. After reviewing the plan, choose
**Start implementation** in the terminal to send it back to Agent.
**Shift+Tab** switches between Agent and Plan between turns. Use **Esc**
to cancel an active turn. You can queue ordinary follow-ups while it runs.

**Read only** is a separate permission. Start with `--read-only` or use
`/permissions read-only on` to block edits, commands and interactive browser
actions. The setting survives switching modes, forking and resuming the thread.
Use `/permissions read-only off` to restore Agent permissions. Plan always
stays read-only. Reasoning effort is independent of both settings.

Older `/ask` and `--mode ask` commands select Agent with Read only enabled.
`/impl` still selects Agent. Switching to Agent never removes the restriction.

Use `/permissions` to check which actions need your approval. In Agent,
`/yolo on` skips command and edit approvals for this run. Read only and
explicit tool denials still apply. Use `/yolo off` to restore the original settings.

Agent can apply edits without asking by default. To request approval when
an edit preview is available, set this preference before starting a session.

```sh
cool-code-dev config set features.confirmEdits true
```

For a proposed edit, new file or patch, use **↑/↓** or **PgUp/PgDn** to
scroll and **Home/End** to jump to either end. In a multi-file patch,
**Tab** and **Shift+Tab** cycle through files. **Y** or **Enter** approves
the entire change. **N** or **Esc** declines it. The preview shows the
proposed text with common credentials redacted. A file deletion shows the
target path.

Arbitrary shell commands, project code execution and Git commits require
approval by default. Review the command and its working directory before
approving. See the [security policy](SECURITY.md) for limits and reporting.

### Working in the terminal

Type `/` to open the command palette and **Tab** to complete an entry.
Use **Alt+Enter** or **Ctrl+J** for a new line. Press **Esc** or **Ctrl+C**
during a turn to cancel it.

While tools run, the terminal shows active operations, elapsed time and
file paths for file tools. For a batch, it shows how many tools have finished
and how many failed. The final transcript lists results in request order.

| Goal | Commands |
| --- | --- |
| Keep a file in context | `/pin` and `/unpin` |
| Review the next request and manage history | `/context` and `/compact preview`, `draft`, `apply`, `undo` |
| Check edits automatically | `/checks` |
| Review local changes | `/review [working\|staged\|commit REF\|base REF]` |
| Inspect or reduce the tool list | `/tools`, `/tools compact`, `/tools all` |
| Attach a project screenshot | `/image PATH QUESTION` |
| Review or reverse the latest structured edits | `/checkpoint` |
| Check task progress | `/tasks` |
| Check command and edit approvals | `/permissions` |
| Adjust reasoning effort or see estimated spend when available | `/effort` and `/cost` |
| Find a saved conversation | `/sessions` or `/sessions parser` |
| Quit | `/exit` (alias `/quit`) |

See [context, checkpoints and automatic checks](docs/context-and-checks.md) for limits and examples.

`/compact` summarizes complete older turns and keeps recent conversation verbatim.
Large tool results retain their beginning and end. If the older turns exceed the
input budget, only the portion that fits is compacted. A summary that denies known
requirements in common English phrases gets one retry, which can incur another
model charge. If the retry also fails validation, history stays unchanged.

Use `/effort` to pick a level, or enter `/effort high` directly. The setting
is saved for the project. Use `/effort default` to leave the choice to the
provider. The OpenAI-compatible and OpenRouter adapters send the selected
level. Each model decides which levels it supports. The Google and Anthropic
adapters currently omit it and the terminal flags this when a level is set.

`/sessions` lists all chats saved for this directory, newest first. Press
**/** to search by the first prompt preview or session ID. Use **↑/↓** or
**PgUp/PgDn** to move, **Enter** to resume and **Esc** to cancel. Outside
search, **1–9** open the corresponding numbered chat directly.

Sessions live in `~/.coolcode/sessions/`. From the same directory, run
`cool-code-dev --continue` for the latest chat or `cool-code-dev --resume <id>`
with the full ID or the eight characters shown in `/sessions`. If two chats
share a short ID, choose one in `/sessions`. A resumed chat can restore its
previous mode and Read only setting. Pass `--read-only` to reopen it read-only.

## Providers

`/connect` saves the API key in `~/.coolcode/credentials-dev.json` and the
provider and model in `~/.coolcode/settings-dev.json`. For a shell or CI job,
set `llm.provider` and `llm.model` with `cool-code-dev config set` and supply
the matching key through the environment.

| Provider | Environment variable |
| --- | --- |
| Google Gemini (default) | `GOOGLE_GENERATIVE_AI_API_KEY` |
| OpenAI | `OPENAI_API_KEY` |
| Anthropic | `ANTHROPIC_API_KEY` |
| OpenRouter | `OPENROUTER_API_KEY` |
| CLI proxy | `CLIPROXY_API_KEY` |

### CLI proxy

Start your existing CLIProxyAPI instance with its accounts already connected.
In `/connect`, select **Subscriptions via CLI proxy (dev)** and enter the
proxy client key. The default endpoint is `http://127.0.0.1:8317/v1`.
Cool-Code uses the model list and inference API. Account management stays
with the proxy.

```sh
cool-code-dev models
```

Use `/model` to choose an available model. Switching models keeps the proxy
selected, including for model IDs that look like direct API models. Choose
another provider with `/connect` to leave the proxy.

For shell use, set `llm.provider` to `cliproxy`, set `llm.model` to a model
your proxy lists and supply `CLIPROXY_API_KEY`. For a custom proxy, set
`llm.baseUrl` or `CLIPROXY_BASE_URL` and explicitly set `llm.apiKeyEnv` to
your proxy key variable. Stored default credentials stay on the default
endpoint. Use HTTPS for remote endpoints.

Dev and stable share project preferences, skills and chat history. Dev uses
its own global settings and credentials. Proxy sessions show token counts
when available. Set `llm.contextWindow` if you know the context size.

## Scripting

`--print` takes a prompt as an argument or from standard input. `--json`
implies `--print`. Both examples require a configured provider.

```sh
cool-code-dev --read-only --print "How do I run just the parser tests?"
printf '%s\n' "Which tests cover invalid input?" | cool-code-dev --read-only --json
```

JSON output includes `result`, `mode`, `read_only`, `model`, `messages` and `tools`, plus
`cost_usd` when pricing is available. Use `--verbose` for progress on standard
error. Print mode declines confirmation requests by default. Use `--read-only` when
a script should only read the project. The `read_only` field is true in Plan
or when the permission is on. Legacy `--mode ask` still reports `"mode": "ask"`.

For structured data, `scan` inspects the local project and `task` asks the
model for a plan with steps, assumptions and risks.

```sh
cool-code-dev scan --refresh --json
cool-code-dev task "Add regression tests for the request size limit" --json
```

## Dev token metering

Use `/usage` to see usage, recent tool timings and the log path.
Tool discovery appears as `tool_search` with its own status and duration.
Dev defaults to metadata only. `/usage off` stops disk logging. `/usage full`
enables detailed redacted payloads for up to 100 events. They can contain
private source or conversations. Use `/usage metadata` to stop detailed
tracing early. Logs are private, capped at 4 MiB per run, and remain in the
project's logs directory. Keep them out of version control. [Trace details](README-v1.md#dev-token-metering).

## Configuration

| File | Purpose |
| --- | --- |
| `COOLCODE.md` | Project instructions such as build steps and test conventions. Falls back to `~/.coolcode/COOLCODE.md`. |
| `.coolcode/skills/<name>/SKILL.md` | A reusable workflow the model can load. Put personal skills in `~/.coolcode/skills/`. |
| `.coolcode.json` | Project preferences such as scan caching and conversation compaction. |
| `~/.coolcode/settings-dev.json` | User settings including provider, model, endpoint, credential selection and approvals. |

To disable the scan cache for this project and check your current model,
run these commands from the project root.

```sh
cool-code-dev config set features.scanCache false
cool-code-dev config get llm.model
```

`config set` writes global-only options to your user settings automatically.
A repository cannot change these options. It can add patterns that block
file reads.

## Development

Build the current source with [Go 1.27.5 or newer](go.mod) and Make.

```sh
git clone --branch dev https://github.com/rushikeshg25/cool-code.git
cd cool-code
make build VERSION=2.7.0-dev.1
./cool-code --version
make test
make vet
```

### How a turn works

1. [CLI commands](cmd/) load the project settings and start the
   [Bubble Tea interface](internal/tui/) or a [single turn](cmd/print.go).
2. The [agent](internal/agent/processor.go) prepares context and sends a
   request through a [provider adapter](internal/llm/).
3. The agent checks the requested tools against the current mode and
   [workspace restrictions](internal/security/). Independent reads can run
   in parallel. Read-only [subagents](internal/agent/subagent.go) can
   investigate separate parts of a project.
4. [Tool results](internal/tools/registry.go) return to the model for the next
   step. Interactive conversations can be [saved and resumed](internal/session/).

See [file matching](docs/glob-pages.md), [text search](docs/grep-controls.md)
and [verification](docs/harness-reliability.md) for tool behavior and examples.

## Changelog

See the [previous README](README-v1.md) for [earlier releases](README-v1.md#changelog).

<!-- The release workflow extracts notes under a heading of the form ### X.Y.Z: Title. -->

### 2.11.0-dev.1: Cool-Code Desktop and simpler modes

Cool-Code Desktop brings the agent, your saved conversations and approval prompts into a native window.

This development build keeps CLI proxy support and usage logging separate from the stable release.

**What changed**

- Ask questions and request changes in **Agent**, the new desktop default. Use **Plan** to investigate and propose steps without editing.
- Enable **Read only** in Permissions or pass `--read-only`. The setting survives mode changes and session restores. Existing `/ask` and `/impl` commands still work.
- Review diffs alongside chat, switch between drafts, search threads and load earlier messages on demand.
- Run read-only subagents, stop one without cancelling the others and inspect their reports.
- Share an isolated Chrome page with the agent under the same approval rules. Customize colors, adjust zoom and use keyboard shortcuts.

### 2.10.1-dev.1: Read-only tool discovery in Ask mode

- Ask mode can now use the full set of permitted read-only tools. With `/tools compact`, it can find tools such as `dependency_graph` using `tool_search`. With `/tools all`, it can call them directly.
- File edits and shell commands remain blocked in Ask mode. Discovery respects `/permissions` rules.
- See `tool_search` by name in `/usage`, including its status and duration. Dev retains CLI proxy support and separate credentials.

### 2.10.0-dev.1: Better test evidence and code navigation

- Preserve passing tests across read-only Go formatting checks and invalidate them after possible writes. See failed Go tests, subtests and focused rerun suggestions.
- Search retained command output without repeating a long run. Wait for an owned process to signal readiness or exit.
- Find Go definitions, references, implementations and diagnostics with an explicitly enabled language server. Inspect direct importers and likely affected tests.
- Review working changes, staged edits, commits or a base branch with `/review`. Inspect file history and blame.
- Try `/tools compact` for on-demand tools or attach a selected PNG or JPEG with `/image`.
- Read the [tool guide](docs/agent-tools.md) and [Kubernetes and Django results](docs/agent-replays.md).
- Keep the CLI proxy, its credentials, model discovery and usage tracing on dev.

### 2.9.1-dev.1: One exit command in the menu

- Show `/exit` once in autocomplete and `/help`. You can still type `/quit` to exit.
- Keep both commands local during an active turn, including when you press **Alt+S** to send a follow-up.

### 2.9.0-dev.1: Verified edits, scoped test approvals and clearer terminal feedback

- Use `/checks verify COMMAND` in Agent mode to run a final check after structured edits. A failed check withholds the proposed success message and shows diagnostics. Without a final check, Cool-Code reports whether it observed a passing test after the last edit.
- Get more focused regression suggestions for boundary values, missing inputs, duplicate matches and precedence.
- Press **S** at an eligible test prompt to approve the exact command, directory and timeout for this session. Use **Y** for one run or `/permissions clear-tests` to revoke saved approvals. Only remember tests in trusted projects.
- See mixed edit policies and scoped test approvals in the terminal and inspect them with `/permissions`.
- Avoid duplicate automatic tests and let the agent include a conditional summary with a final test or completed task list when independent verification is configured.
- Keep the sidebar steady during approvals, group repeated successful tool results and preserve streamed replies when you queue a message.
- This dev build retains CLI proxy support, separate credentials and the `/usage` command.

### 2.8.0-dev.1: Context budgets, reversible handoffs and edit checks

- Budget every model round, preserve exact user statements and preview or undo compaction.
- Focus large project maps on relevant paths and symbols, and bound parallel reads and explorers.
- Ask or deny by tool, inspect the last edit batch, and opt into tests and Go diagnostics after edits.
- Save sessions with atomic replacement and surface persistence errors.

- Keep CLI proxy support on dev and default to metadata-only usage logs.

### 2.7.0-dev.1: Clearer approvals, safer mode switching and better errors (2026-12-29)

- Keep CLI proxy model selection, separate credentials and `/usage` on dev.
- Use `/permissions` to see which commands and edits need approval. The
  terminal shows the current policy, confirms declines and cancels pending
  approvals when you press **Ctrl+C**.
- Ask and Plan now offer only read-only actions. Switch mode, model or
  effort between turns. Local commands stay out of queued prompts.
- Use `/effort default` to restore the provider default. The terminal flags
  adapters that do not send the selected effort level.
- Keep the mode visible in narrow terminals and read long messages as the
  task sidebar and edit previews open and close.
- See clearer test results and recovery steps for blocked commands, missing
  tools, rate limits, rejected requests and empty provider streams.
- Get more focused responses that report what changed, which tests ran and
  what remains unverified.

### 2.6.0-dev.1: Searchable chats, live tools and CLI proxy support (2026-12-29)

- Bring the 2.6.0 changes to dev while keeping CLI proxy model selection,
  separate credentials and `/usage` for live and completed tools.
- Search saved chats in the current directory with `/sessions <query>`.
  Use `cool-code-dev --resume <id>` with a full ID or a unique eight-character ID.
- Keep your draft while connecting a provider. On the start screen, press
  **Shift+Tab** to change modes and **Tab** to try an example prompt.
- See which tools are running, how long they have run and which files they
  are working on. Track completed and failed operations in a batch.
- Enable `cool-code-dev config set features.confirmEdits true` to review edits
  before applying them. Scroll through long previews and use **Tab** to
  inspect each file in a patch before approving or declining the whole patch.
- Detect Astro projects more reliably and refresh invalid or copied scan
  caches. Keep file searches inside the workspace and stop cancelled searches
  sooner.
- Update terminal dependencies and release uploads. Building from source
  now requires Go 1.27.5 or newer.

### 2.5.0: Safer file tools and reliable verification (2026-12-10)

- Preserve command results and incomplete tool calls across context compaction.
- Add continuation ranges for file reads, literal and case-insensitive search,
  sorted glob pages and read-only patch validation.
- Refuse accidental overwrites and ambiguous edits, preserve CRLF line endings
  and handle large command timeouts safely.
- Fix gitignore matching for nested directories and patterns with `**`.
- Update the release toolchain and dependencies while keeping CLI commands compatible.
