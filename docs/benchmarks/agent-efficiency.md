# Agent efficiency on 31 December 2026

The biggest savings came from keeping one full copy of identical observations, reusing repository rankings during a turn and buffering streamed text. In two live tasks the optimized development build used 27.7% and 17.8% fewer input tokens. Each endpoint of that comparison has one run per task. Use the local benchmarks to measure the code paths independently of model speed.

## Live tasks

We ran the installed [v2.13.0-dev.1 build](https://github.com/rushikeshg25/cool-code/commit/3a07dea) and [optimized dev build](https://github.com/rushikeshg25/cool-code/commit/1cf8cb2) on the same laptop through the same local gateway, with model alias `gpt-6-astra`. Each invocation started a fresh conversation. All four runs in this table passed the answer checks and had zero failed tool calls.

| Task and build | Requests | Tools | Input | Cached part of input | Output | Elapsed |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Four files, baseline | 2 | 4 | 8,064 | 2,712 | 191 | 11.492 s |
| Four files, optimized | 2 | 4 | 5,832 | 2,221 | 127 | 7.487 s |
| UUID, baseline | 3 | 3 | 9,616 | 8,872 | 195 | 34.877 s |
| UUID, optimized | 3 | 3 | 7,900 | 7,010 | 155 | 10.803 s |

Counts sum provider-reported usage across all requests. Input includes cache reads. On UUID the uncached portion actually rose from 744 to 890 tokens. Cache warmth, model choices and network time varied. These trials cannot establish a billing reduction or a general speedup. Elapsed time includes launch, tools and provider waits.

[All 13 runs](agent-efficiency.jsonl) include nine intermediate checks. The first optimization used fewer input tokens on both tasks but ran slightly slower on the four files. After shortening the prompt, one run failed all four reads and missed the answer. Its original arguments were unavailable. Two traced repeats succeeded. After adding relative paths, two runs retried all four reads. A trace showed the model filling both optional line numbers with zero. Treating that exact pair as the bounded first page removed the retry in the final run. One-sided zero, missing and negative bounds still fail. Diagnostic builds recorded tool arguments on these disposable fixtures only.

### Reproduce the live tasks

Run each command from the corresponding fixture directory with a configured development build. A live run sends fixture content to the selected model and may incur charges.

```sh
GOMAXPROCS=4 cool-code-dev --compact-tools --effort low --json "$PROMPT"
```

- **Four files.** Generate `a.txt` through `d.txt`. Each contains 120 lines numbered 000 through 119 using `row %03d verified`, then `seal: copper` except for `c.txt`, which ends in `seal: bronze`. Terminate each line with LF. Check for both `c.txt` and `bronze`. The model requested four reads.
- **UUID.** Copy the root Go files, including tests, from [google/uuid v1.6.0](https://github.com/google/uuid/tree/v1.6.0). Check for `uuid.go`, `marshal.go` and `invalid UUID (got 7 bytes)`. The model used grep and two reads.

> Read a.txt, b.txt, c.txt and d.txt completely in one parallel batch of four read_file calls. No other tools or edits. Which file has a different seal and what is it? Answer only as filename and seal.

> Inspect this checkout without editing. Trace FromBytes for a 7-byte slice. Give both implementation file names and the exact resulting error. Use one line, no explanation.

## Local measurements

[Raw Go output](agent-efficiency.txt) contains five 500 ms samples per workload per build, with the median shown below. We ran Linux amd64 on an Intel Core i7-1370P with Go 1.27.5 and `GOMAXPROCS=8`. The baseline was [v2.13.0](https://github.com/rushikeshg25/cool-code/commit/58ec235) with the same benchmark functions. The optimized code was [5d17369](https://github.com/rushikeshg25/cool-code/commit/5d17369). These tests require no provider credentials.

| Operation | Before | After | What the test exercises |
| --- | ---: | ---: | --- |
| Pinned context | 3.431 ms | 0.140 ms | 40 messages and a 22 KiB pin of repeated comments. Few credential markers favor the fast path. |
| Focused map | 7.589 ms | 0.582 ms | Repeat requests in one turn, 20,000 indexed paths, 16 real source files. Excludes initial indexing. |
| Tool budget | 324.14 µs | 2.13 µs | Estimate a full menu with precomputed schema sizes. Excludes process startup. |
| Eight identical reads | 1.84 µs | 6.13 µs | Prepare the request copy. Estimated input falls from 26,908 to 3,689 tokens. |
| Explorer batch | 44.40 ms | 12.01 ms | Eight independent grep calls with 5 ms simulated delay each, sharing four read slots. |
| Grep, absent prefix | 4.734 ms | 0.678 ms | Missing literal prefix in 100,000 lines. The file still has to be read. |
| Grep, dense hits | 0.870 ms | 0.740 ms | Limit one with a 4 MiB file. Timings varied across runs. |
| Stream assembly | 12.105 ms | 3.050 ms | Loopback HTTP response with 2,048 fragments of 16 bytes. |

The repeat test uses eight identical 13,312-byte tool outputs. Exact comparisons add about 4 µs and save 86.3% of estimated input in this deliberately repetitive case. Unique results get no such savings. The stream benchmark allocated 483,963 bytes per response, down from 36,051,351. This measures cumulative allocation during the operation. Peak process memory and the time to generate a real model response are separate measurements.

```sh
export GOMAXPROCS=8
go test ./internal/agent ./internal/tools -p 1 -run '^$' \
  -bench '^Benchmark(FocusedMap|ToolBudget|RepeatReads|ExplorerBatch|GrepAbsentPrefix|GrepDenseLines|RequestContext)$' \
  -benchmem -benchtime=500ms -count=5
go test ./internal/llm -run '^$' -bench '^BenchmarkLongStream$' \
  -benchmem -benchtime=500ms -count=5
```

To rerun the baseline, copy [performance_test.go](../../internal/agent/performance_test.go) into its agent package and add just the new benchmark functions from [grep_controls_test.go](../../internal/tools/grep_controls_test.go) and [stream_test.go](../../internal/llm/stream_test.go) to their respective test files.

## Design choices

- [Codex's agent loop](https://openai.com/index/unrolling-the-codex-agent-loop/) and [OpenAI's caching guidance](https://developers.openai.com/api/docs/guides/prompt-caching/) explain why prefix stability matters. Cool-Code keeps path rankings stable during a turn and appends discovered tools in order. It still checks access and source contents before reusing declarations. Changed tools or content can invalidate part of a cached prefix.
- [Anthropic's tool search](https://www.anthropic.com/engineering/advanced-tool-use) informed the compact menu. A single search can now discover several tools. Leave the full menu enabled for tasks that frequently need uncommon tools.
- [Context engineering guidance](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents) motivated smaller observations. The agent can request matching paths, read ranges and reference earlier identical results before requesting a summary. The stored tool history remains intact during this step.
- [Anthropic automatic prompt caching](https://platform.claude.com/docs/en/build-with-claude/prompt-caching) is [opt-in](../context-and-checks.md#spend-less-context-on-routine-work). Local request tests cover the flag. These trials did not measure direct Anthropic cache hits.
