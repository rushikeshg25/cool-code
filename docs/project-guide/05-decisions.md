# 5. Design decisions

[Guide](README.md) · Previous — [Local builds](04-tech-stack.md) · Next — [Android](06-android.md)

## What fits in one request?

A model reads **tokens**, small pieces of text or code. Its **context window**
limits how much it can process in a request and the associated reply.
Cool-Code also has a local input limit. It reserves room for the reply
before selecting the input.

For example, imagine a model window of 32,000 tokens, an output reserve of
4,000 and a local input limit of 20,000. The model has room for 28,000 input
tokens. The lower local limit wins, leaving at most 20,000 before any
conservative adjustment. A tool menu and previous results use part of that
space before you type the next question.

[Budgeting](../../internal/agent/budget.go) checks the size before each
model round. It can reduce the estimate of what fits when a provider reports
more tokens than expected. Use `/context` to see the current estimate.
Provider-reported usage is the better source for actual consumption.

## Why a repeated read can still be useful

The file may have changed between two calls. Cool-Code can run the read again
and compare the returned text. If eligible large results are identical after
redaction, it can refer back to the earlier copy in the next request.
The stored result remains available. A **provider cache** is separate.
That service may reuse an identical request prefix under its own rules.

The same distinction applies to tools. In the compact menu, the model can
discover more tools as needed. Their current permissions still apply.
Use `/tools` to inspect the menu and `/tools all` to expose all permitted definitions.

## What compaction changes

An older turn may contain thousands of lines of output. Cool-Code can trim
repeatable reads in a private request copy, then summarize whole older turns
while keeping recent conversation and matching tool results together.
If the history changes while a summary is being prepared, the processor checks
the boundary before applying it.

| Command | What to examine |
| --- | --- |
| `/compact preview` | Which older messages would be summarized |
| `/compact draft` | The proposed summary, particularly unresolved failures |
| `/compact apply` | The resulting shorter active history |
| `/compact undo` | The saved history checkpoint when one is available |

A conversation checkpoint restores chat context. An edit checkpoint concerns
files. Before undoing anything, decide which state you mean to restore.
See [context and checkpoints](../context-and-checks.md).

## Why approvals belong to the laptop

A model suggestion can come from tool output, copied text or a file inside a
repository. The laptop checks each requested operation independently.
Repository settings have [limits](../../internal/config/config.go) on what
they can override. Current tool permissions and project paths are checked at
execution. A read-only explorer has an additional restricted dispatcher.

Use the command and edit controls for enforcement. A request like “only make
a plan” tells the model what you want. Permission rules determine which
operations are actually available. Older restricted chats keep their
restrictions when restored. The separate `task` command can generate a
structured plan without changing the operating policy of your chat.

Shell commands can read or write outside the project using your account.
Check the working directory, arguments and any scripts a command launches.
For higher isolation, use a separate environment. Read [security guidance](../../SECURITY.md).

## Why a reconnect never resends a command

Consider a phone sending “run the migration”. The laptop may accept the
request a moment before the link fails. The phone cannot infer whether it
ran just from a missing confirmation. Automatically retrying that action
could run it twice. Cool-Code reconnects the live view and retrieves current
state. Check the chat, tool activity and actual files before retrying.

The mobile host also checks session and turn identifiers. An approval includes
the particular pending prompt ID. If the desktop has already answered it,
the old phone response cannot approve the next command.

## What survives a restart?

| Item | Where to look | What to expect |
| --- | --- | --- |
| Provider settings and saved credentials | `~/.coolcode/settings-dev.json` and `~/.coolcode/credentials-dev.json` | Local files. Treat credentials as secrets and keep them out of Git. |
| Project instructions | `COOLCODE.md` in the project, with a user-level fallback | Instructions can enter the model request. Review them in an unfamiliar project. |
| Saved chats | `~/.coolcode/sessions/` | Use `/sessions` from the same project. A fork starts a separate conversation at an earlier reply. |
| One-turn selected lines | [Selection handling](../../internal/agent/selection.go) | Checked again before sending and attached to a copy of the first request |
| Mobile access | [Live host](../../internal/mobile/host.go) and Android Keystore | A running host accepts its paired device. A new host has a new identity. |

A saved conversation can outlast its network connection. To continue after
a host restart, resume the saved chat on the laptop and pair again.
For performance evidence, see [the measurement guide](../benchmarks.md).
