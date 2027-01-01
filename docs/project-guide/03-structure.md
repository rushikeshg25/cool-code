# 3. Code map

[Guide](README.md) · Previous — [Follow a bug fix](02-flow.md) · Next — [Run it locally](04-tech-stack.md)

To understand a behavior, start with the component that owns it. A missing
result can mean the tool never ran, the host never forwarded its result or
the screen never drew it. Check those boundaries in that order.

## Entry points

| Starting point | First files to open | Follow the request |
| --- | --- | --- |
| Interactive CLI | [main.go](../../main.go) → [cmd/root.go](../../cmd/root.go) | `Execute` selects the command. `runInteractive` sets up the working directory, configuration and processor. |
| One-shot CLI | [cmd/print.go](../../cmd/print.go) | `runPrint` accepts arguments or standard input and formats a single answer for scripts. |
| Terminal UI | [run.go](../../internal/tui/run.go) → [update.go](../../internal/tui/update.go) | Look at `Update`, the [command dispatcher](../../internal/tui/dispatch.go), [queue](../../internal/tui/queue.go) and [view](../../internal/tui/view.go). |
| Desktop | [desktop/main.go](../../desktop/main.go) → [engine.go](../../desktop/engine.go) | Follow the [events](../../desktop/events.go) between the workspace and the [window](../../desktop/window.go). |
| Android | [MainActivity.kt](../../android/app/src/main/java/dev/coolcode/mobile/MainActivity.kt) → [Session.kt](../../android/app/src/main/java/dev/coolcode/mobile/Session.kt) | `Session.act` sends actions. `Session.connect` receives the live view. [Workspace.kt](../../android/app/src/main/java/dev/coolcode/mobile/Workspace.kt) draws the project tools. |

## Follow the processor

All paths below are relative to the repository root. Search by function name
so that the tour still works when line numbers change.

1. [`internal/agent/processor.go`](../../internal/agent/processor.go) — find
   `New`, `ProcessQuery` and `processPrompt`. Start with the main loop and
   follow one model response through to its tool results.
2. [`internal/agent/budget.go`](../../internal/agent/budget.go) — `nextRequest`
   decides what fits before each call. [context.go](../../internal/agent/context.go)
   owns the messages. [selection.go](../../internal/agent/selection.go)
   checks selected lines before delivery.
3. [`internal/llm/llm.go`](../../internal/llm/llm.go) — find the model request,
   response and provider interfaces. Compare the [OpenAI](../../internal/llm/openai.go),
   [Google](../../internal/llm/google.go) and [Anthropic](../../internal/llm/anthropic.go)
   adapters. Shared connection behavior lives in [http.go](../../internal/llm/http.go).
4. [`internal/agent/discovery.go`](../../internal/agent/discovery.go) —
   `availableTools` builds the model's menu. Compare it with `gate` in the
   processor, [controls](../../internal/agent/controls.go) and
   [approval handling](../../internal/agent/approvals.go).
5. [`internal/tools/registry.go`](../../internal/tools/registry.go) — `Run`
   dispatches a tool. Compare `RunReadOnly` to see what a
   [subagent](../../internal/agent/subagent.go) is allowed to execute.
6. [`internal/agent/verification.go`](../../internal/agent/verification.go) —
   `checkedAnswer` decides what test evidence accompanies an edited result.
7. [`internal/app/session.go`](../../internal/app/session.go) — `SaveThrough`
   also handles forks. `Restore` reconstructs saved messages and restrictions.
   [session.go](../../internal/session/session.go) handles the files.

## Find the owner of a feature

| If you're investigating… | Look here |
| --- | --- |
| Why a file is missing from search | [Git ignore rules](../../internal/project/gitignore.go), [search](../../internal/tools/search_tools.go), [path safety](../../internal/tools/safety.go) |
| What an edit will change | [File tools](../../internal/tools/fs_tools.go), [patch validation](../../internal/tools/validate_patch.go), [patch application](../../internal/tools/patch.go) |
| Command execution and long jobs | [Shell tools](../../internal/tools/shell_tools.go), [shell runner](../../internal/tools/shell.go), [background jobs](../../internal/tools/background.go) |
| How a project is detected | [Scan command](../../cmd/scan.go), [project scan](../../internal/project/scan.go), [project instructions](../../internal/memory/memory.go) |
| Provider setup and secret handling | [Settings](../../internal/config/config.go), [credentials](../../internal/creds/creds.go), [redaction](../../internal/security/redact.go) |
| History, forks and compaction | [Compaction](../../internal/agent/compaction.go), [checkpoints](../../internal/agent/checkpoint.go), [saved chat search](../../internal/session/search.go) |
| Desktop chat layout and navigation | [Rendering](../../desktop/markdown.go), [scrolling](../../desktop/chat_scroll.go), [activity](../../desktop/tool_activity.go), [shortcuts](../../desktop/shortcuts.go) |
| Browser, terminal and voice | [Dock](../../desktop/dock.go), [browser](../../desktop/browser.go), [terminal](../../desktop/terminal_session.go), [dictation](../../desktop/voice.go) |
| Pairing and remote permissions | [Listener](../../internal/mobile/host.go), [actions](../../internal/mobile/actions.go), [state snapshots](../../internal/mobile/state.go) |
| Which host receives a phone action | Terminal [`fromPhone`](../../internal/tui/mobile.go) or desktop [`fromPhone`](../../desktop/mobile.go) |
| Phone loses an update | [Transport](../../android/app/src/main/java/dev/coolcode/mobile/Transport.kt), [USB](../../android/app/src/main/java/dev/coolcode/mobile/UsbSocketFactory.kt), [alerts](../../android/app/src/main/java/dev/coolcode/mobile/LiveService.kt) |

## Practice tracing one event

Run these searches from the repository root with ripgrep installed.

```sh
rg -n 'func .*processPrompt|nextRequest\(|checkedAnswer\(' internal/agent
rg -n 'Name:.*"run_tests"|func .*observe\(' internal/tools internal/agent
rg -n 'fromPhone\(|\.Begin\(|\.End\(' internal/tui/mobile.go desktop/mobile.go
rg -n 'onMessage\(|alertText\(|identityRejected\(' android/app/src
```

For each result, identify the input, the state it changes and the next
consumer. For example, the host calls `End`, which sets a final status and
changes the turn ID. A later Android snapshot can therefore identify a
completed turn even if the network dropped before the first fragment.
