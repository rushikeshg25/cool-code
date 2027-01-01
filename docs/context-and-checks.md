# Working with long sessions

Use `/context` to see the estimated next request, tool schemas, output reserve and requested reasoning effort. The estimate can differ from billing. The CLI accounts for a known model window and adjusts conservatively when the provider reports more input than estimated. For an unknown window, set `llm.contextWindow` to the actual capacity.

## Spend less context on routine work

- Start with `--compact-tools` or switch with `/tools compact` when a small set of tools covers the task. Use `/tools all` when repeated discovery costs extra turns.
- Pin only files needed throughout the conversation. Pins are reread on every request. The focused repository map ranks paths at the start of a turn and after an index refresh. It checks access and reads up to 16 KiB per selected source file again before reusing extracted declarations.
- Ask for matching paths first and read only the relevant lines. Use `read_tool_output` to search retained output before rerunning a long command.
- For direct Anthropic requests that include tools, set `COOLCODE_ANTHROPIC_PROMPT_CACHE=1` in the launching shell to request [automatic prefix caching](https://platform.claude.com/docs/en/build-with-claude/prompt-caching). The default lifetime is five minutes. Cache writes cost extra and short prompts may miss the cache. Leave it unset to disable this option. A configured custom base URL bypasses it.

## When history gets large

The preflight runs on each main model round, including rounds after tools. It aims for 85% of the input budget. On a private request copy, Cool-Code keeps the first full copy of a large read or search result and refers back to it when the same tool returns identical redacted text. Each call still runs. Only eligible results of at least 1 KiB qualify. When that saves too little space, older reads can be shortened and any references are rebuilt. It preserves stored output, tool IDs, failures and active user instructions. Older turns can then be summarized. A confirmed provider context overflow permits one smaller retry before any output. A turn too large to send safely produces an error.

`features.maxContextTokens` caps input. `features.compactAfter` still controls post-turn summarization when message history still exceeds half the budget after identical results are counted once plus references. Zero disables automatic summaries. Manual compaction keeps the most recent 20 messages aligned to a user boundary. Automatic pressure relief chooses a boundary by estimated size.

| Command | Effect |
| --- | --- |
| `/compact preview` | Inspect the cut and exact instructions locally. |
| `/compact draft` | Request a proposed summary. This uses the provider. |
| `/compact apply` | Accept the draft if conversation history still matches. |
| `/compact` | Request and immediately apply a validated summary. |
| `/compact undo` | Restore the previous prefix and summary, including after resume. Keep later turns. |
| `/compact forget` | Discard the one saved undo point. The active instruction record remains. |

Earlier user statements and declines carry original entry numbers. Later corrections take precedence. A summary never authorizes tools. Common English denials of requirements trigger one corrective request. Check the draft for other errors. A checkpoint can contain sensitive history. It is stored with the session under the user's private session directory. The handoff includes the six most recent recorded command results. These come from matching shell, test and lint tool calls and their structured replies. One undo delta is retained, with an 8 MiB ceiling and 48,000 bytes for quoted evidence. If a safe record would exceed these bounds the CLI keeps the original messages.

Large projects receive a bounded directory overview, ranked path matches from recent requests and tool paths, and selected declaration names. This is a lexical map. Use glob, grep and targeted reads for deeper discovery. Pins share a 32 KiB content budget. Read-only tools use up to four workers. Two explorers may run concurrently. Mutations remain sequential.

## Control tools and verify edits

- `/permissions deny git_commit` blocks Git commits through that tool. Use `/permissions ask edit_file` for individual previews and `/permissions reset edit_file` to restore the original policy. An explicit deny wins over YOLO. Tool rules govern named tools only. A shell can perform similar operations, so inspect command rules separately. Use `/review` for a restricted review.
- `/checks test go test ./...` explicitly authorizes this exact command in the project root after each successful structured edit batch. Use a narrower command when possible. Project tests can run arbitrary code. Only enable this in trusted projects.
- `/checks gopls /absolute/path/to/gopls` enables Go navigation and diagnostics on touched Go files via an installed, trusted Go language server. It runs without a shell. The CLI never installs a language server. A zero exit with diagnostics still reports issues.
- `/checks` shows the active checks. `/checks off` clears them. Failed automatic checks show the command, directory and up to three lines of redacted output. Review the failure and any side effects before retrying. Checks begin disabled and reset when permissions, working scope or session changes. Configuration from a cloned project cannot enable them.
- `/checkpoint` previews the latest successful batch of edit_file, new_file and apply_patch operations. `/checkpoint restore` explicitly requests reversal. The CLI rechecks paths and file contents. It refuses conflicting writes. `/checkpoint forget` drops the in-memory record. This covers up to 4 MiB of before and after content and expires on restart. Shell operations, other tools, directories and external effects are outside its scope.

### Verify a fix before accepting it

Run `/checks verify go test -count=1 ./path/to/package` with a command you trust. For an independent check, choose tests the agent won't edit. The command runs at the project root after the agent finishes a turn with edits or possible writes, before the final answer appears. A failed check withholds the proposed success message and shows the failure. Use `/checks off` to disable automatic checks.

Without a final check, the answer reports whether the agent used `run_tests` successfully after the latest change. Running the same tests through `shell_command` can show a pass in the terminal while the edits remain unverified. Ask the agent to rerun them with `run_tests`. A failed test remains unresolved until the same command passes or a new edit starts a fresh round of checks. Exit status alone cannot establish test coverage or correctness. Shell commands and agent browser actions invalidate earlier passes. A browser-only turn still runs any configured final check, but opening or clicking a page by itself does not produce an “Unverified edits” warning. Use the read-only `check_format` for Go files. [Agent tools](agent-tools.md) describes the scope of each check.

The agent gets suggestions for boundary cases, combinations and conflicting matches based on the request. These are prompts for selecting tests. If the only remaining action is a final `run_tests`, the model can provide a conditional `finishSummary`. If the tests already passed, a clean format check or the final completed task list can carry the summary without running the tests again. The CLI can skip a further model request when the tests and configured final check pass and no user follow-up is waiting.

### Repeat a test with permission

At an eligible test prompt, press **Y** to allow once or **S** to approve that exact command, project root and timeout for this session. A repeated command can execute changed project code. Choose **S** only in a trusted checkout. Explicit ask or deny rules for tests or shell commands prevent session grants. The permission display distinguishes mixed edit rules from the global default.

Use `/permissions` to inspect grants and `/permissions clear-tests` to revoke them. Changes to permissions, workspace scope or session clear approvals. Consecutive matching successful tool rows can share a count in the terminal. Individual results remain in the conversation history.
