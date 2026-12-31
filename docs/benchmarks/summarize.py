"""Summarize the checked-in harness runs offline. Requires only Python 3."""

import json
from pathlib import Path
from statistics import median


APPS = {
    "cool": "Cool-Code, full",
    "cool-compact": "Cool-Code, compact",
    "opencode": "OpenCode",
    "claude": "Claude Code",
}


def totals(run):
    calls = run["calls"]
    reads = sum(c["read"] or 0 for c in calls)
    writes = sum(c["write"] or 0 for c in calls)
    gross = sum(c["input"] for c in calls)
    # Messages usage excludes cache reads and writes. Chat Completions
    # already includes cached tokens in prompt_tokens.
    if run["app"] == "claude":
        gross += reads + writes
    return {
        "requests": len(calls),
        "bytes": sum(c["bytes"] for c in calls),
        "input": gross,
        "read": reads,
        "other": gross - reads,
        "output": sum(c["output"] for c in calls),
        "ms": run["elapsed_ms"],
    }


def main():
    path = Path(__file__).with_name("harness-runs.jsonl")
    runs = [json.loads(line) for line in path.read_text().splitlines()]
    expected = {(t, a, i) for t in ("uuid", "hugo") for a in APPS for i in (1, 2, 3)}
    keys = {(r["task"], r["app"], r["run"]) for r in runs}
    if keys != expected or len(runs) != len(keys):
        raise ValueError("Missing, extra or duplicate trial")
    print("| Project | CLI | Passed | Calls | Bytes | Input | Cache reads | Other input | Output | Wall time |")
    print("| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
    for task in ("uuid", "hugo"):
        for app, name in APPS.items():
            group = [r for r in runs if r["app"] == app and r["task"] == task]
            values = [totals(r) for r in group]
            passed = sum(r["passed"] for r in group)
            med = {k: median(v[k] for v in values) for k in values[0]}
            cells = [f"{med[k]:,}" for k in ("requests", "bytes", "input", "read", "other", "output")]
            cells.append(f"{med['ms'] / 1000:.3f} s")
            print(f"| {task} | {name} | {passed}/3 | " + " | ".join(cells) + " |")


if __name__ == "__main__":
    main()
