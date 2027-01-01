# How Cool-Code works

Cool-Code runs a coding agent on your laptop. You can type into the terminal,
the desktop app or a paired Android phone. The laptop keeps the conversation,
asks a model what to do next and runs the tools you allow.

Imagine asking **“Why does this app reject a file that's exactly 10 MB?”**
The model needs evidence. It might ask to search for the upload limit, read
the matching function, change one comparison and run a test. Cool-Code
supplies the code and test results for each step. This loop is what makes
the conversation useful for work on a real folder.

## Start here

| Question | Read | What you can trace afterward |
| --- | --- | --- |
| What runs where? | [1. The moving parts](01-architecture.md) | Which device owns the code, the model connection and the conversation |
| How does a prompt become a change? | [2. Follow a bug fix](02-flow.md) | How tool requests, approvals, edits and tests fit together |
| Where should I look in the source? | [3. Code map](03-structure.md) | How to find the function responsible for a behavior |
| How do I build and test it? | [4. Run it locally](04-tech-stack.md) | Which parts need Go, Android Studio, a model or a phone |
| Why does it work this way? | [5. Design decisions](05-decisions.md) | Context limits, compaction, tool permissions, retries and stored data |
| What happens when the phone sleeps? | [6. Android from pairing to reconnect](06-android.md) | How USB, Wi-Fi, live updates and background notifications work |

For everyday use, go straight to [terminal setup](../../README.md#quickstart),
[desktop controls](../desktop.md), [phone setup](../mobile.md) or the
[troubleshooting table](06-android.md#when-something-breaks).

This branch also supports the CLI proxy provider. The laptop connects to
the proxy using the dev settings. Provider credentials stay on the laptop.
See [CLI proxy setup](../../README.md#cli-proxy).

## Six words you will see

- A **project** is the folder the laptop opened. This is the starting point for file tools.
- A **session** is a conversation attached to a project. You can return to it later.
- A **turn** starts with one request and includes the work needed to answer it.
  It can involve several calls to a model.
- A **provider** is the service that accepts model requests. The **model** is
  the particular system you select through that service.
- A **tool** is a function Cool-Code can run, such as reading a file or running a test.
- The **harness** is the code around the model. It builds requests, checks
  permissions, runs tools, remembers results and reports progress.

## Try the smallest version first

From a trusted folder with the CLI installed, run `cool-code-dev scan --refresh`.
The scan identifies project information locally and can write a scan cache.
It needs no provider. Next, start `cool-code-dev` and use `/context` to inspect
the space available for the next model request.

When you send a prompt, the provider can receive code, instructions and tool
results. Use the [tiny practice project](02-flow.md#make-a-practice-project)
for your first agent run. Keep real credentials out of that folder.
