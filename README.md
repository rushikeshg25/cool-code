<a name="cool-code"></a>

<h1 align="center">
  <img src="docs/cool-code.svg" width="100%" alt="Cool-Code, a coding agent for terminal and desktop">
</h1>

<p align="center">
  <a href="https://github.com/rushikeshg25/cool-code/actions/workflows/ci.yml"><img src="https://github.com/rushikeshg25/cool-code/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI on main"></a>
  <a href="https://github.com/rushikeshg25/cool-code/releases/latest"><img src="https://img.shields.io/github/v/release/rushikeshg25/cool-code?color=20655e" alt="Latest release"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%2B-087e9b" alt="Go 1.27.5 or newer"></a>
  <a href="SECURITY.md"><img src="https://img.shields.io/badge/security-policy-465478" alt="Security policy"></a>
</p>

<p align="center">
  <a href="docs/project-guide/README.md"><strong>How it works</strong></a> ·
  <a href="#quickstart"><strong>Quickstart</strong></a> ·
  <a href="#desktop">Desktop</a> ·
  <a href="docs/mobile.md">Android</a> ·
  <a href="docs/benchmarks.md">Benchmarks</a> ·
  <a href="#working-with-the-agent">Working with the agent</a> ·
  <a href="#providers">Providers</a> ·
  <a href="#scripting">Scripting</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#development">Development</a>
</p>

**Cool-Code** is a coding agent for your terminal and desktop. Ask it to
trace a bug, review a change or run a test. It searches your project as it
works, so you can start without building an index. The CLI and native Gio
desktop share saved conversations. You can also [script a single turn](#scripting).

[![Cool-Code Desktop showing a passing test beside the one-line fix for an upload limit](docs/desktop.png)](docs/desktop.md)

*Sample project with a scripted local provider. Cool-Code applied the edit,
ran the Go tests and displayed the Git diff.*

## Quickstart

**Android** · [Pair your phone with a laptop session](docs/mobile.md) to follow live replies, review changes, answer approvals and control agents on the go.

**Desktop** · [Install a package for Ubuntu, macOS or Windows](docs/desktop.md#install-the-desktop).
Open a trusted folder and press **Ctrl+M** (**Cmd+M** on macOS) to [connect a model](docs/desktop.md#first-conversation).

**Terminal** · Download a `cool-code_*.tar.gz` archive from [Releases](https://github.com/rushikeshg25/cool-code/releases/latest)
for Linux or macOS (x64 and Arm64) or Windows (x64). Extract the archive,
rename the executable to `cool-code` (`cool-code.exe` on Windows) and put it
on your `PATH`. Each archive has a SHA-256 checksum, a Sigstore bundle and
an SPDX software bill of materials.

To install with Go, put the directory reported by `go env GOBIN` on your
`PATH`. If that setting is empty, use `$(go env GOPATH)/bin`.

```sh
go install github.com/rushikeshg25/cool-code@latest
cool-code --version
```

From your project root, try a local scan. It lists detected languages,
frameworks, entry points and scripts without contacting a model. By default,
it caches the result in `.coolcode.scan.json`. Use `--refresh` after changes.

```sh
cool-code scan --refresh
```

Start a chat from a trusted project directory.

```sh
cool-code
```

1. If you need to connect, press **Enter** or type `/connect`, choose a [provider](#providers) and enter its API key. If you already typed a question, it stays in the composer until you send it.
2. Use `/model` to choose a model that supports tool calls.
3. Ask **“Where does this project parse user input? Show the entry point and the test that covers it.”**

Once connected, press **Tab** on the start screen to insert an example prompt. Edit it before pressing **Enter**.

Cool-Code sends your prompt and the context it reads to your provider.
Review the [trust model](SECURITY.md#trust-model) before opening sensitive code.

## Desktop

[Download the desktop app](https://github.com/rushikeshg25/cool-code/releases/latest) or build it from source.
To build on Linux, install the [native dependencies](docs/desktop.md#build-on-linux)
and run these commands from the repository root.

```sh
make desktop
./cool-code-desktop .
```

Press **Ctrl+,** to open Settings or **F1** to see your shortcuts. Use **Cmd**
in place of **Ctrl** on macOS.

Click the folder name or press **Ctrl+O** to switch projects in the same
window. Return to a folder to pick up its last chat, draft and terminal.

Press **Ctrl+F** to search loaded messages. If the right pane shows files,
changes or browser page text, search runs there. **Esc** closes search.

Replies render Markdown as they stream. **Copy** keeps the original Markdown.
Use **Copy code** to grab just the code, even while the block is growing.
Tool calls share a compact status line that shimmers while work is running.
Click it to see each call, then select a call to inspect or copy its output.

Click the model beside **Send** or press **Ctrl+M**. Search by display name
or exact model ID. Company logos help you spot familiar models. Choose
**Reasoning** for this chat or toggle **Fast mode** when available.
Fast mode can cost more and turns off when you change models.
Use **Settings → Providers** for credentials and **Settings → Chat → Default
reasoning** to set the starting level for new chats.

| Settings | What you can do |
| --- | --- |
| [Chat](docs/desktop.md#chat-preferences) | Optionally recover unsent drafts and paused follow-ups, preview Markdown as you type, choose the send shortcut, resize images and reopen threads at your last prompt. Choose where file links, side chats and agent reports open. |
| [Projects](docs/desktop.md#projects-and-actions) | Add a folder or pin one from local chat history. Set a name and icon, link checkouts and save actions such as `go test ./...`. Review the command and folder before each run. |
| [Keybindings](docs/desktop.md#keybindings) | Search by action or key, record a second shortcut and choose when it works. Apply changes to one project or all projects. |
| [Voice](docs/desktop.md#voice-dictation) | Choose a local speech model such as Parakeet or Qwen3 ASR. Press **Ctrl+Shift+Space** to dictate, then review the draft before sending. |
| [General](docs/desktop.md#settings-and-navigation) | Adjust zoom, show or hide [context usage](docs/desktop.md#reading-replies), switch themes or open any settings page. |
| [Appearance](docs/desktop.md#themes) | Preview a theme and customize its colors. |

**During a reply**, press **Enter** to queue a follow-up or **Ctrl+Enter** to
steer the current turn at its next model request. These are the defaults.
Change them in **Settings → Chat**.

**To check the work**, press **Ctrl+Alt+B** to open the [right pane](docs/desktop.md#browser-and-terminal-pane).
Review the diff, open a terminal, inspect a [subagent report](docs/desktop.md#subagents)
or test a page in the [integrated browser](docs/desktop.md#integrated-browser).
Hover over a message icon to see its action. Choose **Fork from here** beside
a completed reply to [start a new chat from that point](docs/desktop.md#switching-threads-and-stopping-turns).
To copy the entire chat, choose **… → Fork thread** on the active sidebar row.
When reading older replies, use the down arrow beside Commands to return to the latest one.

## Working with the agent

Ask a question, request a plan, or describe a change in the same chat.
For example, ask “Trace the parser bug and propose a fix. Stop before editing.”
When ready, say “Apply that fix, add a regression test and run it.”
Press **Esc** to cancel. You can queue a follow-up during a turn.

A plan-only request guides the model. Tool permissions still govern execution.
Use `/permissions` to inspect them, `/permissions ask edit_file` to review edits
and `/permissions deny browser` to block the integrated browser.
Use `/permissions reset TOOL` to restore the default for one tool.
`/yolo on` skips default approvals for this run. Explicit ask and deny rules
still apply. Use `/yolo off` to restore the original settings.

**Upgrading from v2.11 or earlier** · The CLI uses one chat for questions,
planning and edits. It rejects `--mode`, `--read-only` and the retired
`/ask`, `/plan`, `/agent`, `/impl` and `/mode` commands. This also applies to
prompts passed through `--print` or `--json`. Use `/model` to select a model.
The JSON output no longer includes `mode` or `read_only`.

Older restricted chats keep their tool denials. Review them with `/permissions`.
For enforced inspection, use a read-only subagent or `/review`.

The agent can apply edits without asking by default. To request approval when
an edit preview is available, set this preference before starting a session.

```sh
cool-code config set features.confirmEdits true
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
| Manage desktop follow-ups | Click the queued count to pause, reorder, edit or remove messages |
| Find code in the desktop | Ctrl+Shift+F to search, or type `@` and press Tab in the composer to pick a file |
| Share a terminal failure once | Use **Find & select**, select the rows and choose **Attach once** |
| Inspect the desktop agent | Open **Activity** for background jobs and the input budget, or **Permissions** for tool rules |
| Collect desktop diff comments | Open `/diff`, select lines, then send **Comments** with your next message |
| Include file lines in one prompt | `/attach @src/parser.go#20-45`, then send your question |
| Find a saved conversation | `/sessions` for titles or `/sessions --text parser` for message text |
| Quit | `/exit` (alias `/quit`) |

See [desktop workflows](docs/desktop-workflows.md) and [context, checkpoints and automatic checks](docs/context-and-checks.md) for limits and examples.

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
`cool-code --continue` for the latest chat or `cool-code --resume <id>`
with the full ID or the eight characters shown in `/sessions`. If two chats
share a short ID, choose one in `/sessions`. Check tool permissions after resuming.

## Providers

`/connect` saves the API key in `~/.coolcode/credentials.json` and the
provider and model in `~/.coolcode/settings.json`. For a shell or CI job,
set `llm.provider` and `llm.model` with `cool-code config set` and supply
the matching key through the environment. Subscription sign-in is unsupported.

| Provider | Environment variable |
| --- | --- |
| Google Gemini (default) | `GOOGLE_GENERATIVE_AI_API_KEY` |
| OpenAI | `OPENAI_API_KEY` |
| Anthropic | `ANTHROPIC_API_KEY` |
| OpenRouter | `OPENROUTER_API_KEY` |

For an OpenAI-compatible gateway, export `GATEWAY_URL` with its API base URL,
`GATEWAY_MODEL` to a model it serves and `GATEWAY_API_KEY` to its credential
in your shell. These commands change settings for all projects.

```sh
cool-code config set llm.provider openai
cool-code config set llm.model "$GATEWAY_MODEL"
cool-code config set llm.baseUrl "$GATEWAY_URL"
cool-code config set llm.apiKeyEnv GATEWAY_API_KEY
```

Custom endpoints need an explicit key. Use HTTPS for remote endpoints.
For temporary configuration, you can supply `COOLCODE_API_BASE_URL` and
`COOLCODE_API_KEY` in the process environment when `llm.baseUrl` and
`llm.apiKeyEnv` are unset. Saved values for those two settings take priority.

## Scripting

`--print` takes a prompt as an argument or from standard input. `--json`
implies `--print`. Both examples require a configured provider.

```sh
cool-code --print "How do I run just the parser tests?"
printf '%s\n' "Which tests cover invalid input?" | cool-code --json
```

Add `--compact-tools` to start with a smaller tool list in an interactive
or scripted run. The agent can discover more tools with `tool_search`.
Permissions stay the same. See the [speed and token measurements](docs/benchmarks/provider-audit.md)
for sample tasks, cache usage and provider checks. The [agent efficiency report](docs/benchmarks/agent-efficiency.md)
covers parallel reads, streaming and repeated tool results. See [context controls](docs/context-and-checks.md)
for ways to keep long sessions small.

JSON output includes `result`, `model`, `messages` and `tools`, plus
`cost_usd` when pricing is available. Use `--verbose` for progress on standard
error. Print mode declines confirmation requests by default. Tools that
do not require confirmation can still run. Use a trusted directory.

For structured data, `scan` inspects the local project and `task` asks the
model for a plan with steps, assumptions and risks.

```sh
cool-code scan --refresh --json
cool-code task "Add regression tests for the request size limit" --json
```

## Configuration

| File | Purpose |
| --- | --- |
| `COOLCODE.md` | Project instructions such as build steps and test conventions. Falls back to `~/.coolcode/COOLCODE.md`. |
| `.coolcode/skills/<name>/SKILL.md` | A reusable workflow the model can load. Put personal skills in `~/.coolcode/skills/`. |
| `~/.coolcode/desktop-*.json` | Desktop preferences for chat, projects, shortcuts, themes, voice and thread organization on this device. |
| `.coolcode.json` | Project preferences such as scan caching and conversation compaction. |
| `~/.coolcode/settings.json` | User settings including provider, model, endpoint, credential selection and approvals. |

To disable the scan cache for this project and check your current model,
run these commands from the project root.

```sh
cool-code config set features.scanCache false
cool-code config get llm.model
```

`config set` writes global-only options to your user settings automatically.
A repository cannot change these options. It can add patterns that block
file reads.

## Development

Build the current source with [Go 1.27.5 or newer](go.mod) and Make.

```sh
git clone https://github.com/rushikeshg25/cool-code.git
cd cool-code
make build
./cool-code --version
make test
make vet
```

Run `make desktop-test` to check the separate [desktop module](desktop/).
See the [benchmarks](docs/benchmarks.md) for the framework comparison.

### How a turn works

1. The [desktop](desktop/main.go), [interactive terminal](internal/tui/) or
   [single prompt](cmd/print.go) starts a turn with the project settings.
2. The [agent](internal/agent/processor.go) prepares context and sends a
   request through a [provider adapter](internal/llm/).
3. The agent checks the requested tools against tool permissions and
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

### 2.15.0: Control a laptop session from Android

- Pair an Android 11 or newer phone with a running terminal or desktop session. You can also run `cool-code mobile` to share a project without opening a window.
- Follow replies as they arrive, send prompts, inspect files and diffs, check subagents and answer approval requests. The laptop runs the tools and keeps your provider credentials.
- Android 0.1.1 adds a more reliable USB connection and retries interrupted connections in the background. Keep the laptop awake. Phone power settings can delay alerts.
- The CLI now catches retired mode commands before they reach the model.

**Android companion**

[Signed APK 0.1.1](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code-0.1.1.apk) · [SHA-256](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code-0.1.1.apk.sha256) · [Pair over Wi-Fi or USB](https://github.com/rushikeshg25/cool-code/blob/v2.15.0/docs/mobile.md)

**Desktop downloads**

| System | Intel / AMD x64 | Arm64 |
| --- | --- | --- |
| Ubuntu 24.04 | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code-desktop_ubuntu_amd64.deb) | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code-desktop_ubuntu_arm64.deb) |
| macOS | [Intel app](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code-desktop_macos_amd64.zip) | [Apple silicon app](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code-desktop_macos_arm64.zip) |
| Windows | [Portable ZIP](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code-desktop_windows_amd64.zip) | — |

The macOS apps are ad-hoc signed and have no Apple notarization. The Windows executable has no Authenticode signature. Your OS may show a warning. See the [installation guide](https://github.com/rushikeshg25/cool-code/blob/v2.15.0/docs/desktop.md#install-the-desktop) for setup and the optional browser driver.

**Terminal downloads**

[Linux x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code_linux_amd64.tar.gz) · [Linux Arm64](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code_linux_arm64.tar.gz) · [macOS Intel](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code_darwin_amd64.tar.gz) · [macOS Apple silicon](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code_darwin_arm64.tar.gz) · [Windows x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.15.0/cool-code_windows_amd64.tar.gz)

Each desktop and terminal download has a SHA-256 checksum, Sigstore bundle and SPDX software bill of materials.

### 2.14.2: Terminal paste and clearer test results

- In the integrated terminal, Ctrl+Shift+V pastes a single line into the shell. On macOS, use Cmd+Shift+V. Press Enter to run it.
- If the clipboard contains multiple lines, control characters or more than 4 KiB, the terminal now shows a warning immediately.
- After a code change, the verification notice explains why a successful shell command can leave edits unverified. Ask the agent to use `run_tests` or configure a final check with `/checks verify`.

**Desktop downloads**

| System | Intel / AMD x64 | Arm64 |
| --- | --- | --- |
| Ubuntu 24.04 | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code-desktop_ubuntu_amd64.deb) | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code-desktop_ubuntu_arm64.deb) |
| macOS | [Intel app](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code-desktop_macos_amd64.zip) | [Apple silicon app](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code-desktop_macos_arm64.zip) |
| Windows | [Portable ZIP](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code-desktop_windows_amd64.zip) | — |

The macOS apps are ad-hoc signed and have no Apple notarization. The Windows executable has no Authenticode signature. Your OS may show a warning. See the [installation guide](https://github.com/rushikeshg25/cool-code/blob/v2.14.2/docs/desktop.md#install-the-desktop) for setup and the optional browser driver.

**Terminal downloads**

[Linux x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code_linux_amd64.tar.gz) · [Linux Arm64](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code_linux_arm64.tar.gz) · [macOS Intel](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code_darwin_amd64.tar.gz) · [macOS Apple silicon](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code_darwin_arm64.tar.gz) · [Windows x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.2/cool-code_windows_amd64.tar.gz)

Each download has a SHA-256 checksum, Sigstore bundle and SPDX software bill of materials.

### 2.14.1: Smoother scrolling and more precise search in Desktop

Cool-Code Desktop keeps your place in long conversations when you zoom, resize the window or open a side panel.

- Find jumps to the matching paragraph, table row or line of code in a reply. You can scroll away with Find still open.
- Scroll from either margin of the chat. With an empty composer focused, Page Up and Page Down move through the conversation. Jump to latest resumes following the reply.
- The integrated terminal keeps the top line in view when possible as you zoom or drag the divider.
- Approval prompts keep long commands readable at higher zoom levels. Chat shows declined actions and marks unanswered prompts when you reopen a conversation.
- Completed file operations use the past tense. Markdown file links have simpler labels.
- On Linux, the desktop now matches EGL to the active X11 or Wayland window before drawing the first frame. This fixes a startup crash when the two display settings disagree.

**Desktop downloads**

| System | Intel / AMD x64 | Arm64 |
| --- | --- | --- |
| Ubuntu 24.04 | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code-desktop_ubuntu_amd64.deb) | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code-desktop_ubuntu_arm64.deb) |
| macOS | [Intel app](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code-desktop_macos_amd64.zip) | [Apple silicon app](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code-desktop_macos_arm64.zip) |
| Windows | [Portable ZIP](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code-desktop_windows_amd64.zip) | — |

The macOS apps are ad-hoc signed and have no Apple notarization. The Windows executable has no Authenticode signature. Your OS may show a warning. See the [installation guide](https://github.com/rushikeshg25/cool-code/blob/v2.14.1/docs/desktop.md#install-the-desktop) for setup and the optional browser driver.

**Terminal downloads**

[Linux x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code_linux_amd64.tar.gz) · [Linux Arm64](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code_linux_arm64.tar.gz) · [macOS Intel](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code_darwin_amd64.tar.gz) · [macOS Apple silicon](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code_darwin_arm64.tar.gz) · [Windows x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.1/cool-code_windows_amd64.tar.gz)

Each download has a SHA-256 checksum, Sigstore bundle and SPDX software bill of materials.

### 2.14.0: Faster repository searches and smaller model requests

Cool-Code now sends less repeated text when an agent explores a project. The agent still runs each read and keeps the original results in the conversation.

- Independent explorer reads run together, with up to four read slots shared across the session.
- The repository map reuses path rankings within a turn and checks source contents before reusing declarations.
- `grep` can return matching paths only. `read_file` accepts project-relative paths and treats two zero line bounds as a request for the first page.
- Compact tool search accepts several keywords at once. New tools appear at the end of the list to keep existing entries in order.
- Streamed replies avoid copying the full text for each fragment. In a local 32 KiB streaming test, total bytes allocated fell by 98.7%.
- For direct Anthropic requests with tools, set `COOLCODE_ANTHROPIC_PROMPT_CACHE=1` to enable automatic prompt caching. It is off by default because cache writes cost extra.

Two live tasks used 27.7% and 17.8% fewer input tokens than the previous development build. Each comparison used one run per build. Cache usage varied, so costs may differ. See the [benchmarks and retry results](https://github.com/rushikeshg25/cool-code/blob/v2.14.0/docs/benchmarks/agent-efficiency.md).

**Desktop downloads**

| System | Intel / AMD x64 | Arm64 |
| --- | --- | --- |
| Ubuntu 24.04 | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code-desktop_ubuntu_amd64.deb) | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code-desktop_ubuntu_arm64.deb) |
| macOS | [Intel app](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code-desktop_macos_amd64.zip) | [Apple silicon app](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code-desktop_macos_arm64.zip) |
| Windows | [Portable ZIP](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code-desktop_windows_amd64.zip) | — |

The macOS apps are ad-hoc signed and have no Apple notarization. The Windows executable has no Authenticode signature. Your OS may show a warning. See the [installation guide](https://github.com/rushikeshg25/cool-code/blob/v2.14.0/docs/desktop.md#install-the-desktop) for setup and the optional browser driver.

**Terminal downloads**

[Linux x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code_linux_amd64.tar.gz) · [Linux Arm64](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code_linux_arm64.tar.gz) · [macOS Intel](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code_darwin_amd64.tar.gz) · [macOS Apple silicon](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code_darwin_arm64.tar.gz) · [Windows x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.14.0/cool-code_windows_amd64.tar.gz)

Each download has a SHA-256 checksum, Sigstore bundle and SPDX software bill of materials.

### 2.13.0: Compact tools and more reliable provider connections

Use `--compact-tools` to start a terminal session or a scripted run with a smaller tool list. The agent can discover more tools as needed. The full list remains the default and permissions stay the same.

- Gemini can continue after a signed tool call, including when you reopen a saved chat. Provider errors now surface during streaming.
- Changing an API key preserves other sign-in data. Custom OpenAI-compatible endpoints can list models with their own naming conventions.
- Token totals now include Gemini thinking tokens and Anthropic cache reads and writes.
- The desktop displays tabs as indentation, distinguishes common file names from code symbols and uses your image question as the chat title.
- Go reference searches work with both older and newer versions of gopls.

On two repository questions, compact mode reduced median total input tokens by 54% on UUID and 32% on Hugo. These figures include cache reads. See the [benchmark report](https://github.com/rushikeshg25/cool-code/blob/v2.13.0/docs/benchmarks/provider-audit.md) for timings, scoring and limitations.

**Upgrading from v2.11 or earlier** · The mode picker, `--mode` and `--read-only` were removed in v2.12. Review `/permissions` before resuming older sessions.

**Desktop downloads**

| System | Intel / AMD x64 | Arm64 |
| --- | --- | --- |
| Ubuntu 24.04 | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code-desktop_ubuntu_amd64.deb) | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code-desktop_ubuntu_arm64.deb) |
| macOS | [Intel app](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code-desktop_macos_amd64.zip) | [Apple silicon app](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code-desktop_macos_arm64.zip) |
| Windows | [Portable ZIP](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code-desktop_windows_amd64.zip) | — |

The macOS apps are ad-hoc signed and have no Apple notarization. The Windows executable has no Authenticode signature. Your OS may show a warning. See the [installation guide](https://github.com/rushikeshg25/cool-code/blob/v2.13.0/docs/desktop.md#install-the-desktop) for setup and the optional browser driver.

**Terminal downloads**

[Linux x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code_linux_amd64.tar.gz) · [Linux Arm64](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code_linux_arm64.tar.gz) · [macOS Intel](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code_darwin_amd64.tar.gz) · [macOS Apple silicon](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code_darwin_arm64.tar.gz) · [Windows x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.13.0/cool-code_windows_amd64.tar.gz)

Each download has a SHA-256 checksum, Sigstore bundle and SPDX software bill of materials.

### 2.12.0: A connected desktop workspace and local dictation

Follow a bug from terminal output to source code and Git diff without leaving the conversation. You can now choose exactly which lines to share with the agent.

**Before upgrading from v2.11.0**

The mode picker, mode commands, `--mode` and `--read-only` have been removed. Scripts that pass those flags will fail at startup. JSON output no longer includes `mode` or `read_only`. Existing restricted chats keep their restrictions as individual tool denials. Check `/permissions` before resuming work. Use `/review` or a read-only subagent when you need enforced inspection.

**What changed**

- **Share a smaller example.** Type `@parser` and press Tab to find a file. Select lines in the preview or use `/attach @src/parser.go#20-45` in the terminal. You can also attach selected rows from terminal output, a project action or the browser console to one prompt.
- **Review changes beside chat.** Search across files, jump between diff hunks and leave local comments for the next turn. Resize the right pane or switch between the terminal, browser, files and agent reports.
- **Keep your place.** Switch projects in one window, preview saved threads, fork a reply and reorder paused follow-ups. Draft recovery is optional. Markdown renders as replies arrive, and tool calls expand on demand.
- **Control the agent.** Choose the model, reasoning effort and optional Fast mode in the composer. Fast mode may cost more. Inspect tool permissions, check context estimates, unpin files or stop a background job.
- **Make the workspace yours.** Customize themes, project actions and keyboard shortcuts. Dictate a draft locally with Parakeet or another supported speech model, then review it before sending.

See [desktop workflows](https://github.com/rushikeshg25/cool-code/blob/v2.12.0/docs/desktop-workflows.md) for examples and [voice setup](https://github.com/rushikeshg25/cool-code/blob/v2.12.0/docs/desktop.md#voice-dictation) for the optional speech engine.

**Desktop downloads**

| System | Intel / AMD x64 | Arm64 |
| --- | --- | --- |
| Ubuntu 24.04 | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code-desktop_ubuntu_amd64.deb) | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code-desktop_ubuntu_arm64.deb) |
| macOS | [Intel app](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code-desktop_macos_amd64.zip) | [Apple silicon app](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code-desktop_macos_arm64.zip) |
| Windows | [Portable ZIP](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code-desktop_windows_amd64.zip) | — |

The macOS apps are ad-hoc signed and have no Apple notarization. The Windows executable has no Authenticode signature. Your OS may show a warning. See the [installation guide](https://github.com/rushikeshg25/cool-code/blob/v2.12.0/docs/desktop.md#install-the-desktop) for setup and the optional browser driver.

**Terminal downloads**

[Linux x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code_linux_amd64.tar.gz) · [Linux Arm64](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code_linux_arm64.tar.gz) · [macOS Intel](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code_darwin_amd64.tar.gz) · [macOS Apple silicon](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code_darwin_arm64.tar.gz) · [Windows x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.12.0/cool-code_windows_amd64.tar.gz)

Each download has a SHA-256 checksum, Sigstore bundle and SPDX software bill of materials.

### 2.11.0: Cool-Code Desktop and simpler modes

Cool-Code Desktop brings the agent, your saved conversations and approval prompts into a native window.

**Desktop downloads**

| System | Intel / AMD x64 | Arm64 |
| --- | --- | --- |
| Ubuntu 24.04 | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code-desktop_ubuntu_amd64.deb) | [Debian package](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code-desktop_ubuntu_arm64.deb) |
| macOS | [Intel app](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code-desktop_macos_amd64.zip) | [Apple silicon app](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code-desktop_macos_arm64.zip) |
| Windows | [Portable ZIP](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code-desktop_windows_amd64.zip) | — |

The macOS apps are ad-hoc signed and have no Apple notarization. The Windows executable has no Authenticode signature. Your OS may show a warning. See the [installation guide](https://github.com/rushikeshg25/cool-code/blob/v2.11.0/docs/desktop.md#install-the-desktop) for setup and the optional browser driver.

**Terminal downloads**

[Linux x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code_linux_amd64.tar.gz) · [Linux Arm64](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code_linux_arm64.tar.gz) · [macOS Intel](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code_darwin_amd64.tar.gz) · [macOS Apple silicon](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code_darwin_arm64.tar.gz) · [Windows x64](https://github.com/rushikeshg25/cool-code/releases/download/v2.11.0/cool-code_windows_amd64.tar.gz)

Each download has a SHA-256 checksum, Sigstore bundle and SPDX software bill of materials.

**What changed**

- Ask questions and request changes in **Agent**, the new desktop default. Use **Plan** to investigate and propose steps without editing.
- Enable **Read only** in Permissions or pass `--read-only`. The setting survives mode changes and session restores. Existing `/ask` and `/impl` commands still work.
- Review diffs alongside chat, switch between drafts, search threads and load earlier messages on demand.
- Run read-only subagents, stop one without cancelling the others and inspect their reports.
- Share an isolated Chrome page with the agent under the same approval rules. Customize colors, adjust zoom and use keyboard shortcuts.

### 2.10.1: Read-only tool discovery in Ask mode

- Ask mode can now use the full set of permitted read-only tools. With `/tools compact`, it can find tools such as `dependency_graph` using `tool_search`. With `/tools all`, it can call them directly.
- File edits and shell commands remain blocked in Ask mode. Discovery respects `/permissions` rules.

### 2.10.0: Better test evidence and code navigation

- Preserve passing tests across read-only Go formatting checks and invalidate them after possible writes. See failed Go tests, subtests and focused rerun suggestions.
- Search retained command output without repeating a long run. Wait for an owned process to signal readiness or exit.
- Find Go definitions, references, implementations and diagnostics with an explicitly enabled language server. Inspect direct importers and likely affected tests.
- Review working changes, staged edits, commits or a base branch with `/review`. Inspect file history and blame.
- Try `/tools compact` for on-demand tools or attach a selected PNG or JPEG with `/image`.
- Read the [tool guide](docs/agent-tools.md) and [Kubernetes and Django results](docs/agent-replays.md).

### 2.9.1: One exit command in the menu

- Show `/exit` once in autocomplete and `/help`. You can still type `/quit` to exit.
- Keep both commands local during an active turn, including when you press **Alt+S** to send a follow-up.

### 2.9.0: Verified edits, scoped test approvals and clearer terminal feedback

- Use `/checks verify COMMAND` in Agent mode to run a final check after structured edits. A failed check withholds the proposed success message and shows diagnostics. Without a final check, Cool-Code reports whether it observed a passing test after the last edit.
- Get more focused regression suggestions for boundary values, missing inputs, duplicate matches and precedence.
- Press **S** at an eligible test prompt to approve the exact command, directory and timeout for this session. Use **Y** for one run or `/permissions clear-tests` to revoke saved approvals. Only remember tests in trusted projects.
- See mixed edit policies and scoped test approvals in the terminal and inspect them with `/permissions`.
- Avoid duplicate automatic tests and let the agent include a conditional summary with a final test or completed task list when independent verification is configured.
- Keep the sidebar steady during approvals, group repeated successful tool results and preserve streamed replies when you queue a message.

### 2.8.0: Context budgets, reversible handoffs and edit checks

- Budget every model round, preserve exact user statements and preview or undo compaction.
- Focus large project maps on relevant paths and symbols, and bound parallel reads and explorers.
- Ask or deny by tool, inspect the last edit batch, and opt into tests and Go diagnostics after edits.
- Save sessions with atomic replacement and surface persistence errors.

### 2.7.0: Clearer approvals, safer mode switching and better errors (2026-12-29)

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

### 2.6.0: Searchable chats, live tool progress and edit previews (2026-12-29)

- Search saved chats in the current directory with `/sessions <query>`.
  Use `cool-code --resume <id>` with a full ID or a unique eight-character ID.
- Keep your draft while connecting a provider. On the start screen, press
  **Shift+Tab** to change modes and **Tab** to try an example prompt.
- See which tools are running, how long they have run and which files they
  are working on. Track completed and failed operations in a batch.
- Enable `cool-code config set features.confirmEdits true` to review edits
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
