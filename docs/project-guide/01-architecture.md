# 1. The moving parts

[Guide](README.md) · Next step — [Follow a bug fix](02-flow.md)

The laptop runs the agent. The terminal and desktop each know how to host a
conversation. A paired phone controls one of those live conversations. A
standalone mobile host runs the terminal's event loop without drawing the terminal.

```mermaid
flowchart LR
    Phone[Android phone] <-->|Encrypted actions and live updates| Share[Mobile host]
    Share <--> Owner
    Keyboard[Your keyboard] --> Owner
    subgraph Laptop
        Share
        Owner[Terminal or desktop session] <--> Agent[Agent processor]
        Agent <--> Context[Context and history]
        Agent --> Rules{Tool allowed?}
        Rules -->|Ask first| Owner
        Rules -->|Yes| Tools[Local tools]
        Tools --> Project[Files, Git and processes]
        Tools -->|Result| Agent
        Agent <--> Adapter[Provider adapter]
    end
    Adapter <-->|Model requests and responses| Provider[Configured provider]
```

Read the diagram along one path. For a phone request, start at Android.
For a terminal request, start at the keyboard. Both reach the same agent
implementation. Each live host has its own state. Two independent windows
can open the same folder without sharing a live turn.

## What each piece owns

### The interface

The terminal uses Bubble Tea. It receives events such as a key press, a
model text fragment or a completed tool. The desktop uses Gio to draw the
chat and workspace. Its engine does the longer work outside the drawing
loop. Both translate input into agent calls and render progress as it arrives.

Android uses Kotlin and Compose. It has its own view of the current chat.
It sends actions to the laptop and receives updates. A disconnected phone
can miss part of the display while the laptop continues working.

### The agent

The [processor](../../internal/agent/processor.go) owns the work for a turn.
For each model round it chooses relevant context and the tool descriptions
available to the model. The provider can stream text and return structured
requests to call tools. The processor checks each request, runs permitted
operations and supplies their results to the next round.

A **subagent** is a separate, bounded investigation. For example, one can
trace the upload endpoint while another looks for tests. The read-only
executor rejects changes and shell commands. The parent receives reports
and handles any edits. See [the explorer](../../internal/agent/subagent.go).

### The provider

An adapter translates the common request into the provider's API format and
translates streamed responses back into text, tool calls and usage reports.
The laptop stores the provider configuration. A phone can choose a supported
model or effort for the current chat without receiving the API key.

The provider can see what the laptop sends. A local file becomes visible to
the model when its content enters the request. Review the
[trust model](../../SECURITY.md#trust-model) before using a sensitive project.

### Model, reasoning and speed

Start with the provider you have access to. The model determines which
inputs and tools the provider accepts. Reasoning effort is a request for
how much work the model should spend on a response. **Default** lets the
provider decide. A higher setting can take longer and use more tokens.
Neither a higher effort nor a faster service tier changes your tool permissions.

In Desktop, open the [model menu](../desktop.md#model-and-reasoning) with
**Ctrl+M** or **Cmd+M**. A missing option can mean the selected provider
or model lacks that capability. To compare settings, try the same task in
two fresh chats on the same starting files. Record time, token usage and
whether the same test passes. Treat one fast answer as one observation.

### The tools

A tool has a name, an input format and an implementation. For example,
`read_file` needs a path. The registry looks up its implementation on the
laptop. File tools check workspace constraints. Commands and tests can run
project code with the privileges of your laptop account.

The browser and terminal panes in Desktop are user interfaces. Opening a pane
and granting permission for an agent action are different events. The agent
uses the tools exposed to its current session and their permission checks.
See [desktop workflows](../desktop-workflows.md).

### Which parts of the workspace reach the model?

A terminal can show thousands of lines in its scrollback. To share a
specific failure, select the relevant range and [attach the output once](../desktop.md#attach-output-once).
The selected evidence goes in the next request. An agent's own tool calls
also return results through the processor.

The [integrated browser](../desktop.md#integrated-browser) can provide page
information for a web task. Browser actions can change page state. Check the
target and the proposed interaction just as you would check a shell command.
[Desktop dictation](../desktop.md#voice-dictation) turns speech into an
editable draft. Review the transcript before sending it. The Android
microphone uses the phone's speech recognizer.

## Where the data goes

| Data | Where it lives | Lifetime |
| --- | --- | --- |
| Source files and Git changes | Laptop project | Until edited, reverted or removed |
| Current run, queue and approval callbacks | Host process | Until resolved or the process ends |
| Saved interactive chat, summary and pinned file references | Laptop session files | Can be reopened across launches |
| Model input | Configured provider | Provider handling depends on your service and account |
| Pairing invitation | Laptop host and your pairing screen | One use, up to five minutes |
| Saved phone credential | App storage, encrypted with an Android Keystore key | Until forgotten or revoked locally. The host must still accept it |
| Live transcript on the phone | App memory | A fresh snapshot restores the active view after reconnect |

**Closing the phone view**, **stopping a turn** and **closing the laptop host**
do different things. The first changes what you see. Stop asks the host to
cancel work. Closing the host ends remote access. None of these automatically
undoes a file edit.
