# Agent replay results for 2.10

All eight measured runs reproduced a failure before the production edit, passed the same command after the fix and passed an additional check in a fresh checkout containing only the production change. Each used one session approval and two agent test calls. Both Kubernetes candidate runs also checked the three changed Go files in process.

For desktop responsiveness, memory and startup times, see the [desktop benchmarks](benchmarks.md).

## Method

The baseline was 2.9.1-dev.1 (`80549c2`). The candidate was a development build of 2.10.0-dev.1 before final permission and output handling refinements. Both used the same configured CLI proxy on dev, gpt-6-astra, high effort and Agent mode. An isolated Go test driver ran the actual processor with a fixed tool policy. Each round started from a fresh copy. The Go build cache was warm. Model responses and cache hits varied.

The prompt for each project required a failing regression test, a production fix, the exact same command after the change and a conditional summary. The command was explicitly delimited for both builds. A separate pilot was excluded after the model took a trailing period as another package and the approval policy refused it. An interrupted baseline was restarted in a fresh copy. Only the exact project command was eligible for a remembered approval. Arbitrary shell requests were denied. A separate operator check ran the same suite before completion. The held-out checks below ran outside the agent.

- [Django 5.2](https://github.com/django/django/tree/9e7cc2b628fe8fd3895986af9b7fc9525034c1b0), 6,885 tracked files. A seeded change rejected 13-digit base36 strings. The task required accepting the boundary and preserving the longer-input rejection. A fresh copy ran the original 46 HTTP utility tests plus 11 independent valid and invalid inputs.
- [Kubernetes](https://github.com/kubernetes/kubernetes/tree/39f7fe0f4c2ef29e5d0afc054cdd81a1394a5fbf), 24,110 tracked files. The task required named-port lookup for sidecars in init containers, regular container precedence and the existing error on missing ports. Fresh copies ran both packages with [the upstream regression test](https://github.com/kubernetes/kubernetes/blob/7a810c6bb6591c4d617b585144d8f54ebaaed334/staging/src/k8s.io/kubectl/pkg/util/pod_port_test.go) and six independent cases covering conflicts, unrelated ports, empty lists, duplicates and missing ports. No live cluster was involved.

```sh
python3 tests/runtests.py utils_tests.test_http --parallel 1 -v 0
go test -count=1 ./staging/src/k8s.io/kubectl/pkg/util ./staging/src/k8s.io/kubectl/pkg/cmd/portforward
```

## Observations

Tools include requested task updates. Tests count agent calls only. Cached input is a subset of provider input tokens. Seconds and maximum resident memory come from GNU time around the driver, including local test subprocesses. The separately running provider is outside that measurement.

| Project | Build and run | Requests | Tools | Tests | Approvals | Input | Cached input | Output | Seconds | Peak MiB |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Django | Baseline 1 | 8 | 14 | 2 | 1 | 54,815 | 45,736 | 2,175 | 66.33 | 48.4 |
| Django | Baseline 2 | 10 | 17 | 2 | 1 | 75,779 | 65,434 | 2,724 | 78.72 | 48.5 |
| Django | Candidate 1 | 9 | 14 | 2 | 1 | 62,558 | 57,213 | 1,964 | 57.86 | 48.4 |
| Django | Candidate 2 | 7 | 15 | 2 | 1 | 44,454 | 39,548 | 2,438 | 65.74 | 48.6 |
| Kubernetes | Baseline 1 | 9 | 16 | 2 | 1 | 98,448 | 82,652 | 3,844 | 132.24 | 729.5 |
| Kubernetes | Baseline 2 | 8 | 16 | 2 | 1 | 83,847 | 68,716 | 3,943 | 153.82 | 728.7 |
| Kubernetes | Candidate 1 | 9 | 17 | 2 | 1 | 95,436 | 83,564 | 3,762 | 131.98 | 729.6 |
| Kubernetes | Candidate 2 | 19 | 19 | 2 | 1 | 165,544 | 155,582 | 4,198 | 148.59 | 728.4 |

The second Kubernetes candidate run used 19 requests. Each request asked for one tool. The first candidate grouped independent reads and used one patch for the regression tests. The second issued five individual test edits and separate task updates. Both ran the suite twice. The extra requests and input tokens show a real cost of sequential edits in this sample. Two repetitions per build cannot establish a general speed or memory improvement.

## Tool definition size

In an unrestricted Agent session the baseline exposed 31 definitions in 16,345 JSON bytes. The final full menu exposes 35 in 18,701 bytes. The optional compact menu starts with 11 in 6,909 bytes, about 63% fewer bytes than the full menu. Cool-Code estimates 4,676 and 1,728 schema tokens respectively using four bytes per token. These figures exclude provider wrapping and may differ from billed tokens. The live comparison used the normal menu with the same permission restrictions across builds. It did not measure compact mode latency.
