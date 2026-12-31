# Search controls

Use `filesOnly` to locate a definition across a large project before asking for
specific lines. The tool stops at the first match in each file and returns
each matching path once. The limit counts files in this mode and matching
lines otherwise. It defaults to 100 and accepts 1–200. The `include` filter
is a regular expression over file basenames.

```json
{"pattern":"user[id]","literal":true,"ignoreCase":true,"filesOnly":true,"limit":20}
```

`literal`, `ignoreCase` and `filesOnly` default to false.

Each matching line is shortened to 1,000 UTF-8-safe bytes. Result and line
truncation are marked explicitly. Narrow path, include or pattern when results
are truncated. Privacy and ignore rules still apply. File reads stop after the
result cap is reached, though directory traversal may still continue.
