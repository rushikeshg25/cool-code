# Benchmarks

## Android companion

[Mobile measurements and test coverage](benchmarks/mobile.md) cover update size, reconnection and the Android device checks.

## CLI speed and token use

[Agent efficiency](benchmarks/agent-efficiency.md) measures repository mapping, repeated reads, search and streaming. Two live tasks used 27.7% and 17.8% fewer input tokens than the v2.13.0 development build. The report includes the [local samples](benchmarks/agent-efficiency.txt) and [all 13 live runs](benchmarks/agent-efficiency.jsonl), including retries.

[Provider checks and harness comparison](benchmarks/provider-audit.md) covers 24 trials on UUID and Hugo, with results for both Cool-Code tool menus, OpenCode and Claude Code. Compact mode reduced median input tokens by 54% on UUID and 32% on Hugo. The [individual trials](benchmarks/harness-runs.jsonl) include request counts and cache reads. [Recompute the table](benchmarks/summarize.py) offline.

## Initial desktop builds on Linux

The [Gio desktop](desktop.md) opened a new thread in under 200 ms at the median on both branches. Typing landed just above the 30 ms p95 goal. Treat these as local observations from 30 December 2026. Hardware, the compositor and project size matter.

| Measured on a new thread | main | dev |
| --- | ---: | ---: |
| Launch to focused window with composer visible, median | 191 ms | 173 ms |
| Idle proportional memory, median | 65.6 MiB | 64.9 MiB |
| Idle CPU, median share of one core | 1.00% | 0.83% |
| Keypress to visible composer change, median | 28.0 ms | 28.1 ms |
| Keypress to visible composer change, p95 | 30.7 ms | 30.8 ms |

[Recorded desktop samples](benchmarks/desktop-smoke.json) include all six launches per branch. We alternated the order of the builds each round. Each stripped binary opened the same small Git project in a 1140 × 760 window with an isolated home, no saved threads and no credentials. The filesystem cache stayed warm. The agent ran in process. Neither build contacted a provider.

The driver focused the window on a private Xwayland display and watched for the composer placeholder. After a 700 ms settling period it sampled process CPU over three seconds and recorded proportional set size (PSS), which apportions shared memory across processes. A three-second CPU sample resolves roughly 0.33 percentage points. The focused editor stayed active, and the main result was at the 1% boundary. Small differences between branches are within normal run-to-run variation.

For each launch the driver sent 20 alternating XTest letter and Backspace events. It polled a region of the placeholder outside the caret about every millisecond until the displayed pixels changed. The p95 is the nearest rank across 120 samples per build. This checks the empty composer. Large threads, output under load, provider latency and physical display latency need separate measurements.

## Opening a long conversation

The desktop now prepares the most recent 75 messages for display, with a 1 MiB text budget. A single larger message stays intact so paging always advances. A summary appears with the oldest page. This follows [T3 Code’s bounded history approach](https://github.com/pingdotgg/t3code/pull/24589). Forking uses the original agent history, including unloaded pages, an edge case [OpenCode also addressed](https://github.com/anomalyco/opencode/pull/75053).

The [local benchmark](../desktop/interaction_test.go) reopens a saved 10,000-message conversation on an already cached processor. It includes checking the saved file and preparing the display rows. It excludes first-time agent restore, window drawing and provider requests. These numbers describe a worker operation, not a click-to-screen measurement.

| Median per reopen on main | Before paging | With paging |
| --- | ---: | ---: |
| Messages prepared for display | 10,000 | 75 |
| Bytes allocated | 3,112,282 | 1,360,078 |
| Allocations | 10,024 | 98 |
| Worker time, separate runs | 4.12 ms | 1.94 ms |

[Recorded samples](benchmarks/history-open.txt) include three runs of eight iterations before and after paging on the same laptop. Timing varies with system load. A separate run during compilation measured 4.26 ms with paging. Row counts and allocation reductions were consistent. Cold opens still parse the saved session and restore the full agent context.

From the checkout root with the [Gio dependencies](desktop.md#build-on-linux) installed, repeat the current measurement with the following command.

~~~sh
(cd desktop && go test -run '^$' -bench '^BenchmarkHistoryOpen$' -benchtime=8x -count=3 .)
~~~

## Phase 0 framework comparison

**Why Gio** — It gave the fastest measured typing response in the prototype and lets the desktop use the Go agent directly. GPUI used substantially less CPU during the replay and started faster. Wails exceeded the idle memory target on this machine and needed a WebKit sandbox exception to run the offline fixture.

These three **prototypes** shared a separate Go core process and synthetic workloads. Their memory figures include that process. The window, rendering path and input probe differ from the current desktop measurements above.

| Metric | Gio 0.10.3 | GPUI 0.3.0 | Wails 3.0.0 |
| --- | ---: | ---: | ---: |
| Warm launch, median | 244 ms | 209 ms | 396 ms |
| Executables and fixture evicted, median | 275 ms | 219 ms | 410 ms |
| Idle PSS, median | 119 MiB | 116 MiB | 275 MiB |
| PSS after replay, median | 175 MiB | 118 MiB | 304 MiB |
| Idle CPU, median share of one core | Below resolution | 0.66% | 0.66% |
| Active CPU, mean share of one core | 64.6% | 23.2% | 95.8% |
| Typing, median | 21.0 ms | 29.4 ms | 35.5 ms |
| Typing, p95 | 28.3 ms | 40.7 ms | 46.6 ms |
| Full session switch, median | 153.1 ms | 155.5 ms | 156.5 ms |
| Full session switch, p95 | 171.6 ms | 172.3 ms | 174.9 ms |
| Return to retained session, median | 28.2 ms | 43.0 ms | 43.3 ms |
| Return to retained session, p95 | 43.8 ms | 56.1 ms | 60.0 ms |

Targets were 500 ms warm startup, 1 s file-cold startup, 200 MiB idle PSS, under 1% idle CPU, 30 ms p95 typing and 100 ms to change threads. The file-cold launch evicted the two executables and fixture, with zero resident pages verified. System libraries, graphics caches and the operating system remained warm.

### Rendering under load

Median distinct updates per second observed at a requested 59.85 Hz, with 120 attempted updates per workload per round.

| Workload | Gio | GPUI | Wails |
| --- | ---: | ---: | ---: |
| Scroll 10,000 chat messages | 59.32 | 59.44 | 58.96 |
| Scroll a 5,000-line diff | 59.09 | 59.07 | 58.44 |
| Scroll 3,000 lines of fenced code | 58.34 | 59.41 | 57.28 |
| Browse 24,110 file paths | 59.36 | 59.08 | 59.00 |
| Stream generated text | 59.32 | 59.41 | 58.64 |
| Append 100,000 terminal lines | 58.58 | 59.39 | 58.86 |
| Total distinct updates out of 2,160 | 2,138 | 2,140 | 2,134 |

The display capped throughput. Differences of a fraction of an update per second have little practical significance. The log workload rendered lines of text. The benchmark did not exercise a PTY, full Markdown parsing, syntax highlighting, Git computation, file indexing, a live model or a 120 Hz display.

### Why keep two threads in memory?

In 30 offline samples the real agent took a median **109.9 ms** to restore 10,000 messages, before drawing even one row. Taking a snapshot took 0.45 ms and extracting and JSON-encoding text took 2.86 ms. The complete restore includes redaction. Its individual steps were not separately timed.

The prototype kept independent agent processors for two threads and sent the whole transcript on each switch. Every framework then met the repeat-switch goal. The desktop [keeps the current and previous processors](../desktop/engine.go), checks the saved revision on reuse and isolates permissions per processor. It still reads the saved file and performs a full restore on cache misses. The prototype switch timings do not establish a latency guarantee for that path.

### Test setup and limits

- Ubuntu 24.04.5, Intel Core i7-1370P, Intel graphics, 31 GiB RAM and AC power. The physical panel ran at 59.88 Hz, the private Xwayland display at 59.85 Hz. Other desktop applications stayed open.
- Three release builds showed the same 1000 × 680 layout and 24 visible monospaced rows. Gio and GPUI used native widgets. Wails reused DOM rows in WebKit. The offline Go agent used [Cool-Code 646bd7c](https://github.com/rushikeshg25/cool-code/commit/646bd7cbc2d5042f27d43a45a1ff4af261dfe3b8). File paths came from a [pinned Kubernetes tree](https://github.com/kubernetes/kubernetes/tree/39f7fe0f4c2ef29e5d0afc054cdd81a1394a5fbf).
- Six cold/warm launch pairs per framework and three rounds with rotating order. Each round included three seconds idle, 40 synthetic keystrokes, 16 full switches and the six workloads. A separate trial measured three first visits and 60 repeat switches. [Phase 0 summary data](benchmarks/phase0.json) includes sample counts, percentiles and per-workload results.
- A changed pixel marker indicated readiness or an update. CPU and PSS include the UI, core and descendants, including WebKit helpers. They exclude the probe, display server and dedicated GPU memory. Post-replay PSS was sampled roughly 450 ms after the last update. CPU is a utilization measure, not an energy reading.
- Ubuntu denied WebKit’s Bubblewrap UID mapping. Only the offline Wails child ran with its WebKit sandbox disabled, using bundled assets. The host policy stayed unchanged. Retest with sandboxing enabled before drawing conclusions about a packaged Wails release.

For separate model and tool measurements on Django and Kubernetes, see [agent replays](agent-replays.md).
