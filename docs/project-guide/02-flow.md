# 2. Follow a bug fix

[Guide](README.md) · Previous — [Architecture](01-architecture.md) · Next — [Code map](03-structure.md)

Suppose uploads up to and including 10,000,000 bytes should work. A user
says the app rejects a file of exactly that size. You can reproduce the
whole investigation with two small Go files and no real uploads.

## Make a practice project

Run these commands in a Linux or macOS shell with Go installed. They create
a new temporary folder. Keep the same terminal open for the next step.

```sh
work=$(mktemp -d) && cd "$work" || exit 1
go mod init example.com/upload
cat > upload.go <<'GO'
package upload

func Accept(n int) bool {
    return n < 10_000_000
}
GO
cat > upload_test.go <<'GO'
package upload

import "testing"

func TestLimit(t *testing.T) {
    for _, c := range []struct {
        n int
        want bool
    }{{9_999_999, true}, {10_000_000, true}, {10_000_001, false}} {
        if got := Accept(c.n); got != c.want {
            t.Errorf("Accept(%d) = %v, want %v", c.n, got, c.want)
        }
    }
}
GO
gofmt -w upload.go upload_test.go
go test ./...
```

You should see `Accept(10000000) = false, want true`. The test also checks
one byte below and above the boundary. The function uses `<`, which excludes
the exact limit. The intended comparison is `<=`.

If you want to finish locally without a model, change that one operator
and rerun `go test ./...`. To watch the agent instead, leave the bug in place.
Start `cool-code-dev` in this folder, connect a provider and send this prompt.

> Uploads of exactly 10,000,000 bytes should work. Reproduce the failure,
> make the smallest fix and run the tests again. Keep the existing test cases.

## Trace the turn

The following is one possible sequence. The model chooses the individual
tools, so you might see a different order.

```mermaid
sequenceDiagram
    participant You
    participant Host as Cool-Code on laptop
    participant Model as Model provider
    participant Project as Local project
    You->>Host: Send the upload bug
    Host->>Model: Instructions, question, tools
    Model-->>Host: Read upload.go and upload_test.go
    Host->>Project: Read permitted files
    Host->>Model: File contents
    Model-->>Host: Run the tests
    opt A rule requires approval
        Host-->>You: Review the exact command
        You->>Host: Allow once
    end
    Host->>Project: go test ./...
    Host->>Model: Failure at 10000000
    Model-->>Host: Change the comparison
    Host->>Project: Apply the permitted edit
    Host->>Project: Run the requested tests again
    Project-->>Host: Exit code and output
    Host-->>You: Result and verification status
```

### 1. The host receives your request

The terminal or desktop owns the current chat, its input queue and the
cancellation signal. A phone request first passes through the mobile host
and joins that same event loop. The host hands the question to
[`processPrompt`](../../internal/agent/processor.go).

### 2. Cool-Code builds a request

The processor appends your message and prepares the first model request.
It includes instructions, recent messages, relevant project information
and available tool definitions. A definition describes what a tool does
and which arguments it accepts. It does not contain the contents of every file.

Use `/context` to inspect the estimate. [Budgeting](05-decisions.md#what-fits-in-one-request)
explains what can change before the request goes out.

### 3. The model asks for evidence

A tool request is structured data. For example, a normalized request to
read the implementation can look like this.

```json
{"name":"read_file","arguments":{"path":"upload.go"}}
```

The [provider adapter](../../internal/llm/) translates the provider's format.
The [processor](../../internal/agent/processor.go) checks tool permissions.
The [registry](../../internal/tools/registry.go) dispatches the name to the
[file reader](../../internal/tools/fs_tools.go). The result goes back with
the matching tool call ID. That ID keeps two simultaneous reads distinct.

### 4. The host decides what can run

The model can request an edit or a command. The host checks the effective
rules and requests confirmation when required. Review the actual command,
folder and proposed changes. A test command can execute code in that project.

A refusal becomes feedback for the agent. If you reject the test run, the
agent can still explain the suspected bug, but it lacks that test result.

### 5. The edit changes what counts as evidence

The first failure establishes the bug. Once `upload.go` changes, a test
from before the edit cannot verify the new code. The
[verification logic](../../internal/agent/verification.go) tracks structured
edits and subsequent checks. A successful unrelated shell command does not
erase a failed check. If a configured independent check fails, Cool-Code
withholds the ordinary completion message.

Check the result yourself with `go test -count=1 ./...`. Read `upload.go` and
confirm that the limit stayed the same. The expected change is one operator.
The three boundary cases should still be present.

## What happens if you interrupt?

A **follow-up** may wait in the host's queue. **Interrupt** asks the current
run to stop so a replacement can take its place. **Stop** requests cancellation.
An earlier edit may already be on disk. Inspect the changed files before
starting another attempt.

The processor closes unfinished tool calls with an interruption result so
the next model request has a consistent history. If the phone alone loses
connectivity, the laptop can continue the turn. [Reconnect](06-android.md#how-reconnect-works)
to see the outcome before sending a second request.
