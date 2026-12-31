# Tool selection, speed and provider checks

31 December 2026 · Linux amd64 · Intel Core i7-1370P · Go 1.27.5

**Start with `--compact-tools` for repository questions.** Cool-Code sent 11 tool definitions instead of 35 and still answered both questions correctly on all six trials by the scoring rule below. Compact mode reduced median input by 54.3% on UUID and 31.8% on Hugo. Median elapsed time fell by 24.7% and 7.7% respectively. The full menu remains the default. A different task might need extra requests to discover tools.

## Results

Each row covers three independent CLI launches. The columns show separate medians across all trials, including misses. [Download all 24 trials](harness-runs.jsonl) or run `python3 docs/benchmarks/summarize.py` from the repository root to rebuild the table offline.

| Project | CLI | Passed | Calls | Bytes | Input | Cache reads | Other input | Output | Wall time |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| uuid | Cool-Code, full | 3/3 | 4 | 115,584 | 21,649 | 20,481 | 1,221 | 220 | 13.980 s |
| uuid | Cool-Code, compact | 3/3 | 3 | 47,925 | 9,899 | 9,163 | 736 | 220 | 10.532 s |
| uuid | OpenCode | 3/3 | 4 | 50,662 | 11,708 | 9,665 | 2,044 | 217 | 17.221 s |
| uuid | Claude Code | 2/3 | 3 | 32,942 | 9,371 | 4,184 | 5,187 | 116 | 8.447 s |
| hugo | Cool-Code, full | 3/3 | 3 | 88,989 | 16,250 | 15,201 | 1,049 | 321 | 12.429 s |
| hugo | Cool-Code, compact | 3/3 | 3 | 53,777 | 11,085 | 10,041 | 1,044 | 315 | 11.478 s |
| hugo | OpenCode | 3/3 | 4 | 52,347 | 12,280 | 9,630 | 2,650 | 309 | 19.747 s |
| hugo | Claude Code | 3/3 | 4 | 82,887 | 22,918 | 13,259 | 9,659 | 274 | 13.257 s |

- **Input** includes tokens served from cache, summed across every model request. **Other input** subtracts reported cache reads in each trial before computing its median. Different columns can have different median trials. On Hugo the median other input changed by only five tokens, despite the much larger change in total input. These are workload measurements. Billing depends on provider rates and caching.
- **Bytes** count outgoing JSON bodies, excluding headers. **Calls** include supporting model requests such as title generation. **Wall time** runs from process launch through exit, including tools and network waits. Clone and config setup are excluded.
- Claude Code was fastest on UUID. One of its three answers named `codec.go` in place of `uuid.go` despite a successful process exit. Cool-Code compact was fastest on Hugo. OpenCode matched the expected markers in all six trials.
- With three repeats, uncontrolled upstream caches, variable network latency and other local test activity, these observations are useful for choosing the next experiment. They cannot establish a general ranking or predict edit quality.

## Conditions

Each launch used `GOMAXPROCS=4`, a new home and a fresh clone of the pinned source. Runs were interleaved serially in the order recorded in the [data file](harness-runs.jsonl). A local relay accepted only the requested model ID `gpt-6-astra` and recorded usage and request sizes. All 83 measured requests returned HTTP 200. The gateway controls how that alias is resolved.

| Client | Configuration |
| --- | --- |
| Cool-Code dev | v2.12.0-dev.1 development build based on `3baa4af` with the [compact CLI change](https://github.com/rushikeshg25/cool-code/commit/134d4e68949ee50b8293f98d36b2dbee6e6740b2). Run `cool-code-dev --json --effort low "$PROMPT"` with and without `--compact-tools`. |
| OpenCode 1.18.4 | `opencode run --format json` with the OpenAI-compatible adapter. Read, glob and grep enabled. Three tools on main calls and zero on auxiliary calls. |
| Claude Code 2.1.358 | `claude -p --bare --effort low --no-session-persistence --tools Read,Grep,Glob --allowedTools Read,Grep,Glob --strict-mcp-config --output-format json` with the same alias via Messages. One tool definition actually appeared on the wire. |
| Codex CLI 0.180.0 | Excluded pilot. The read-only sandbox failed to initialize and the search was denied. The CLI could not inspect the checkout. |

Only Cool-Code's requests exposed a confirmed low reasoning effort field. Different adapters, prompts and tools make this a comparison of the selected client configurations. The most controlled comparison is between the two Cool-Code rows for each project.

The [offline script](summarize.py) sums the provider counters across calls. In the data, `input` is the reported Chat Completions prompt count for Cool-Code and OpenCode. For Messages, the script adds cache reads and writes to the reported input. Missing cache counters appear as `null` and contribute zero. Each record contains counts and a pass flag. No headers, source bodies, generated text or local paths are needed to summarize the runs.

## Tasks and scoring

**[google/uuid v1.6.0](https://github.com/google/uuid/tree/0f11ee6918f41a04c201eceeadf612a377bc7fbc)** · 31 tracked files

> Inspect this checkout without editing. Trace FromBytes for a 7-byte slice. Give both implementation file names and the exact resulting error. Use one line, no explanation.

A pass required the case-sensitive substrings `uuid.go`, `marshal.go` and `invalid UUID (got 7 bytes)`.

**[gohugoio/hugo v0.145.0](https://github.com/gohugoio/hugo/tree/666444f0a52132f9fec9f71cf25b441cc6a4f355)** · 2,354 tracked files

> Inspect this checkout without editing. Find the template alias for CountRunes, its implementation, what it does with markup and spaces, and its unit test. Give the three relative file paths, the alias, both helper names and the test name. One line, no explanation.

A pass required `tpl/strings/init.go`, `tpl/strings/strings.go`, `tpl/strings/strings_test.go`, `countrunes`, `StripHTML`, `IsWhitespace` and `TestCountRunes`. Scoring checked all markers in the final answer. It did not grade formatting, extra claims or the quality of the explanation.

## Provider checks

Catalog discovery confirms access to a model list. The separate streamed test requires a valid tool call, its arguments and the exact value from a synthetic tool on the next response.

| Route | Observed result |
| --- | --- |
| Google Gemini | 39 catalog entries. `gemini-3.1-flash-lite` originally rejected the follow-up with HTTP 400. After preserving the function call signature, the two-request test and the desktop Hugo question passed. |
| OpenRouter | One authenticated catalog request returned 388 entries. Zero generation requests. |
| OpenAI and Anthropic | Both adapters passed a streamed two-request test against compatible gateway endpoints. Direct API accounts were unavailable for verification. |
| Dev gateway | 15 listed IDs, including two image generators excluded from the chat test. Ten of thirteen chat routes passed. Three rejected the initial request with HTTP 401 and returned HTTP 503 with `auth_unavailable` on recheck. A control request still succeeded. |

The following are single two-request checks through the dev gateway. Time and tokens refer to the tool check only. Each passing route also correctly read a separate synthetic PNG containing one word and four digits. These checks establish behavior at the time of the run. A different gateway may route the same IDs differently.

| Requested ID | Tool result | Time | Input | Output |
| --- | --- | ---: | ---: | ---: |
| `gpt-6-astra` | Passed | 5.834 s | 742 | 26 |
| `gpt-5.6-terra` | Auth failed | — | — | — |
| `codex-auto-review` | Passed | 2.744 s | 742 | 26 |
| `gpt-6-sol` | Passed | 3.063 s | 742 | 26 |
| `gpt-6.2-astra` | Passed | 4.544 s | 762 | 26 |
| `gpt-6.1-sol` | Passed | 4.342 s | 742 | 26 |
| `gpt-6-chat-thinking` | Auth failed | — | — | — |
| `gpt-6.3-astra` | Passed | 4.402 s | 742 | 26 |
| `gpt-6.1-terra` | Passed | 3.815 s | 742 | 26 |
| `gpt-5.6-sol` | Auth failed | — | — | — |
| `gpt-5.6-luna` | Passed | 4.248 s | 742 | 26 |
| `gpt-6.2-sol` | Passed | 3.083 s | 762 | 26 |
| `gpt-6-luna` | Passed | 3.736 s | 742 | 26 |

## Desktop and integration checks

- In a disposable UUID checkout, the test changed the expected byte length from 16 to 15 and added a regression test. The native dev desktop used the local gateway to repair the check. After a one-time command approval, the agent ran the tests. An independent `go test -count=1 ./...` passed and tracked files matched upstream.
- The stable desktop used Gemini to identify both helpers inside Hugo's `CountRunes`. Reopening saved replies verified that qualified names no longer generated bogus file actions and tabs rendered as indentation.
- A separate dev desktop image prompt returned the exact text of the selected test card. Reopening it offline preserved the question and kept the internal attachment note out of the title. Other checks covered project switching and paste, terminal focus, settings, search and the side pane. These native Linux window tests used a private X display.
- Real Chrome tests covered navigation, pointer events, shared preview and chat isolation. Go navigation passed with gopls 0.22.0 and 0.25.0. Live dev checks also covered silent command failures, ambiguous edit rejection and compaction with pending requirements.
- Both desktop voice workers ran on CPU with the same synthesized English sentence. Parakeet Unified English misheard one word and Moonshine Tiny misheard two. This checks local inference. Microphone capture and the remaining voice models were outside this run.

## Running the checks

The default [print integration test](../../cmd/provider_integration_test.go) uses a local HTTP server, asks each registered adapter to read a temporary file and checks the tool result on the second request. It needs no API credentials.

~~~sh
go test -count=1 -race ./...
(cd desktop && go test -count=1 -race ./...)
python3 docs/benchmarks/summarize.py
~~~

The [live tests](../../internal/llm/live_test.go) are opt-in. For discovery alone set `COOLCODE_LIVE_CATALOG` to the desired provider and run `go test -count=1 -v ./internal/llm -run '^TestLiveCatalog$'`. It lists models without asking for a completion.

For a **potentially billable** tool test, explicitly set `COOLCODE_LIVE_PROVIDER` and `COOLCODE_LIVE_MODELS` to one provider and a comma-separated list of model IDs. Run `go test -count=1 -v ./internal/llm -run '^TestLiveToolRoundTrip$'`. Each ID gets up to two streamed completions. Only the synthetic lookup tool is offered. Use the provider's own credential, or set the endpoint and key together for a compatible gateway.
