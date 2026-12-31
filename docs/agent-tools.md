# Agent tools

## Fix and verify a Go bug

In a trusted checkout, check permissions with `/permissions`. Run `/checks verify go test -count=1 ./...` if you want that exact command to run before accepting an edited turn. Choose a separate test suite you control when you need independent evidence.

> Add a regression test for the missing port. Show it failing before editing production code. Run the same two packages afterward and check the changed Go files with check_format.

- `run_tests` keeps the command, cwd, exit status and termination reason. Its Go adapter reads plain and JSON events. It reports package counts and observed test and subtest events, IDs, locations when printed, and suggested argument lists for focused reruns. Plain non-verbose output often omits successful test names. Check `partial_counts`. A focused pass only covers the selected cases. No-match and all-skipped reports are inconclusive when the runner identifies them. Other commands keep their exit status with unknown coverage. Suggestions never execute automatically. Changing the test command, timeout or directory requires new approval under the normal approval policy.
- `check_format` reads up to 32 project Go files of at most 2 MiB each. Syntax errors and files needing formatting are separate. The check runs in process. A clean result can carry a conditional final answer after a passing test. An enabled final verification still runs. A pending follow-up prevents the shortcut.
- `format_file` runs an external formatter under the existing action policy. Edits, bulk replacements, renames, script and module creation, and opaque commands invalidate earlier passes. Even a shell spelling of a formatting check is treated conservatively. The edit checkpoint still covers only the structured operations described in [context and checks](context-and-checks.md).
- `read_tool_output` searches or pages retained, redacted output from long commands. For example, ask to search the previous stderr for `panic:` without rerunning. The model supplies an opaque `id`, `stream`, optional literal `search`, and byte `offset`. Use `next_offset` to continue. A page defaults to 4,096 bytes and accepts up to 12,000. Head and tail capture holds up to 256 KiB of input per stream. A gap marker means the middle or a cut line is unavailable. The session evicts old entries above 4 MiB or 64 runs and clears them on reset, restore or exit. Preview text and returned pages can still appear in conversation history. Treat output as untrusted.

## Navigate and review

Ask the agent to locate files with [grep](grep-controls.md) using `filesOnly`, then read relevant ranges. Independent read-only calls can run together. Explorers and their parent share four read slots and return results in call order. `read_file` accepts a project-relative `path` or an absolute path for an added directory. Previous calls using `absolutePath` still work. For a range, supply positive, one-based `startLine` and `endLine`. Omitting both or passing two zeros requests the first page. Each page is limited to 2,000 lines or 64 KiB. Follow the continuation hint for the next page.

`find_symbol` uses labeled lexical search by default. `/checks gopls /absolute/path/to/gopls` authorizes an existing executable outside the workspace for automatic checks, navigation and diagnostics. A language server can run project tooling. Only opt in for trusted projects. Cool-Code never installs it. Use `/checks off` to revoke it. Reauthorize after changing permissions, roots, session or the executable.

For a Go definition, reference or implementation, supply `action` (`definition`, `references`, `implementation`), `filePath`, the exact identifier as `pattern`, and its one-based `line` and byte `column`. The references adapter uses the gopls `-pos` interface tested with v0.25.0. Read-only explorers use lexical search only. `diagnostics` accepts a project Go file. Results include a file, range, source, severity and message. Severity can be unknown if the server omits it and cannot filter errors. Navigation discards results if the queried file changes during the call. Partial results may omit excluded or out-of-project locations.

For another language, add a position and output adapter alongside [the Go implementation](../internal/tools/language.go). Keep the same operator opt-in, bounded execution, path filtering, stale-file checks and dispatch restrictions. New test parsers register in [testAdapters](../internal/tools/test_report.go) and must preserve process status.

`dependency_graph` scans the nearest Go module without loading project code. It uses import declarations to identify direct importers and likely tests in those packages. Scans stop at 30,000 entries or a 32 MiB source budget and cap each list at 100 results. Exclusions, nested modules, parse failures and limits can make the result partial. Build constraints, generated code and transitive dependencies can affect coverage. Keep any suite the user requested.

| Command | Read-only scope |
| --- | --- |
| `/review` or `/review working` | Unstaged changes to tracked files |
| `/review staged` | Index changes |
| `/review commit HEAD` | One commit against its first parent, or a root commit |
| `/review base main` | Merge base of the named local revision and HEAD through HEAD |

The reviewer uses a separate read-only conversation with the configured model. It can read permitted project files and request local diffs. It cannot run project commands, write changes or post a review. Large diffs may require targeted follow-up reads. `git_history` accepts a project file and a local ref for `log`, `blame` or `show`. It does not follow renames.

## Session controls

- `/tools` shows advertised names, serialized size and a rough token estimate. `/tools compact` starts with a smaller set. One `tool_search` can combine up to six comma-separated keywords such as `history, dependency, web`. It appends up to six permitted matches for the next model request, keeping existing tools in order. `/tools all` restores the default list. Discovery changes visibility only. Permission checks apply at dispatch. Saved `open_file_at` calls still work. Deny wins over ask, and ask wins over the default for either file-reading name.
- `background_process` accepts `action=wait` with an owned job ID. Give a literal `signal` to wait for matching complete log lines, or omit it to wait for exit. The default is 15 seconds and the maximum is 120. Check both the wait result and the process state or exit code. A wait timeout or cancellation leaves the job running. A log match alone cannot prove service health.
- `/image ui/error.png Explain the overlap` sends one selected PNG or JPEG to the configured model. Use a project path without spaces. Inspect and crop private pixels first. The file must pass project exclusions and fit 4 MiB, 12 megapixels and 8,192 pixels per side. Re-encoding strips metadata. Only the first request receives the image. Session JSON excludes the bytes. The provider receives the pixels and the response may describe them. Cool-Code never captures the desktop. Unknown models get a text-only suggestion before any upload. `/permissions deny view_image` blocks attachments. A restrictive file-reading rule also blocks them.

## Integrated browser

The agent shares the desktop’s isolated Chrome page. Install [the browser driver](desktop.md#browser-setup) first. When the session is closed, only `navigate` with an HTTP(S) `url` is advertised. While it is open, the agent can use these actions.

| Action | Input |
| --- | --- |
| `snapshot`, `controls`, `find` | Use `text` for literal case-insensitive search. Add `boxes: true` for viewport bounds in CSS pixels. Use the returned line `offset` for another page. |
| `click`, `dblclick`, `hover`, `check`, `uncheck` | Use a current `ref` such as `e12`. For a right-click, use `click` with `button: "right"`. |
| `fill`, `select`, `drag` | Supply `ref` and `text` for a field or option. Drag from `ref` to another reference in `to`. |
| `move`, `point`, `swipe` | Start at `x` 0–1279 and `y` 0–719. A point clicks. A swipe drags by `dx` and `dy` within the viewport. |
| `scroll`, `type`, `press` | Scroll by signed pixel deltas `dx` and `dy` at the pointer or the supplied `x` and `y`. Type `text` into the focused field or press a supported navigation or editing `key`. |
| `back`, `forward`, `reload`, `console`, `network`, `close` | Use a line `offset` to page through long console or network results. |

The agent receives untrusted text. A page carries about 4 KiB of content. Updates can report just changed lines, a removal count or unchanged text. Request a fresh snapshot after reordering or a stale reference. A local preview never enters the model request. A visually changed canvas can have unchanged accessibility text.
