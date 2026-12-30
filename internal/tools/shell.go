package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rushikeshg25/cool-code/internal/security"
)

type shellResult struct {
	gap       bool
	stdout    string
	stderr    string
	exitCode  int
	success   bool
	errMsg    string
	timedOut  bool
	cancelled bool
}

// execCommand runs a shell command via `bash -c` in dir (or root) with a
// timeout, capturing stdout/stderr. The parent context cancels the command
// early when the turn is aborted.
//
// The command string is interpreted by bash, so this may only be used for
// commands the user has confirmed. Anything assembled from model- or
// repository-controlled values must go through execArgv instead.
func execCommand(parent context.Context, command, dir string, timeout time.Duration) shellResult {
	return execute(parent, dir, timeout, true, "bash", "-c", command)
}

// execArgv runs a program directly, with no shell in between, so caller
// supplied arguments can never be reinterpreted as shell syntax.
func execArgv(parent context.Context, dir string, timeout time.Duration, name string, args ...string) shellResult {
	return runCommand(parent, dir, timeout, name, args...)
}

func runCommand(parent context.Context, dir string, timeout time.Duration, name string, args ...string) shellResult {
	res := runCommandRaw(parent, dir, timeout, name, args...)
	res.stdout = security.Redact(res.stdout)
	res.stderr = security.Redact(res.stderr)
	return res
}

// runCommandRaw also supports internal NUL-delimited filename enumeration.
// Raw metadata must be validated before use and never returned to the model.
func runCommandRaw(parent context.Context, dir string, timeout time.Duration, name string, args ...string) shellResult {
	return execute(parent, dir, timeout, false, name, args...)
}

func execute(parent context.Context, dir string, timeout time.Duration, bounded bool, name string, args ...string) shellResult {
	if timeout <= 0 {
		timeout = defaultCommandTimeout
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = safeCommandEnv()
	if dir != "" {
		cmd.Dir, _ = filepath.Abs(dir)
	}
	var stdout, stderr bytes.Buffer
	var out, errOut capture
	if bounded {
		cmd.Stdout = &out
		cmd.Stderr = &errOut
	} else {
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
	}
	cmd.WaitDelay = 2 * time.Second

	err := cmd.Run()
	res := shellResult{
		stdout: stdout.String(),
		stderr: stderr.String(),
	}
	if bounded {
		var g1, g2 bool
		res.stdout, g1 = out.text()
		res.stderr, g2 = errOut.text()
		res.gap = g1 || g2
		res.stdout = security.Redact(res.stdout)
		res.stderr = security.Redact(res.stderr)
	}
	if ctx.Err() == context.DeadlineExceeded {
		res.exitCode = -1
		res.success = false
		res.timedOut = true
		res.errMsg = "Command timed out after " + timeout.String()
		return res
	}
	if ctx.Err() == context.Canceled {
		res.exitCode = -1
		res.success = false
		res.cancelled = true
		res.errMsg = "Command cancelled"
		return res
	}
	if err != nil {
		res.success = false
		if exitErr, ok := err.(*exec.ExitError); ok {
			res.exitCode = exitErr.ExitCode()
		} else {
			res.exitCode = -1
		}
		res.errMsg = err.Error()
		return res
	}
	res.success = true
	res.exitCode = 0
	return res
}

func safeCommandEnv() []string {
	allowed := map[string]bool{
		"PATH": true, "HOME": true, "TMPDIR": true, "TMP": true, "TEMP": true,
		"USER": true, "LOGNAME": true, "SHELL": true, "LANG": true, "TERM": true,
		"COLORTERM": true, "CI": true, "GOPATH": true, "GOROOT": true,
		"GOMODCACHE": true, "GOCACHE": true, "GOENV": true, "CARGO_HOME": true,
		"RUSTUP_HOME": true, "PNPM_HOME": true, "BUN_INSTALL": true,
		"PYENV_ROOT": true, "VIRTUAL_ENV": true, "GIT_AUTHOR_NAME": true,
		"GIT_AUTHOR_EMAIL": true, "GIT_COMMITTER_NAME": true, "GIT_COMMITTER_EMAIL": true,
	}
	var env []string
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		if allowed[name] || strings.HasPrefix(name, "LC_") {
			env = append(env, item)
		}
	}
	return env
}

// combined merges stdout with a STDERR section, matching the TS git tools.
func (r shellResult) combined() string {
	out := r.stdout
	if r.stderr != "" {
		out += "\nSTDERR:\n" + r.stderr
	}
	return out
}

// Command timeouts. The default stays short so a hung command does not stall a
// turn, but it used to be the only option: shell_command always passed 0, so
// 30 seconds was a hard ceiling and builds, installs and long test runs were
// simply impossible.
const (
	defaultCommandTimeout = 30 * time.Second
	maxCommandTimeout     = 30 * time.Minute
)

// commandTimeout converts a caller-supplied number of seconds into a bounded
// duration. Zero or less selects the default.
func commandTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		return defaultCommandTimeout
	}
	if seconds > int(maxCommandTimeout/time.Second) {
		return maxCommandTimeout
	}
	return time.Duration(seconds) * time.Second
}

// evidence is the model-facing execution record. The host label describes where
// the command was launched; a command may itself invoke Docker or a remote host.
func (r shellResult) evidence(command, dir string) string {
	return r.record(command, dir, nil, nil)
}

func (r shellResult) record(command, dir string, store *OutputStore, report *testReport) string {
	out, errOut := security.Redact(r.stdout), security.Redact(r.stderr)
	truncated := r.gap || len(out) > previewLimit || len(errOut) > previewLimit
	record := map[string]any{
		"command": security.Redact(command), "cwd": security.Redact(dir),
		"execution_environment": "harness host", "success": r.success, "exit_code": r.exitCode,
		"timed_out": r.timedOut, "cancelled": r.cancelled,
		"output_truncated": truncated, "capture_gap": r.gap,
		"stdout": preview(out), "stderr": preview(errOut),
	}
	if r.errMsg != "" {
		record["error"] = security.Redact(r.errMsg)
	}
	if truncated && store != nil {
		record["output_id"] = store.put(out, errOut, r.gap)
	}
	if report != nil {
		record["tests"] = report
	}
	raw, _ := json.Marshal(record)
	return string(raw)
}

// Keep arbitrary command output in the model evidence. Only lift a bounded
// test count into the transcript, never a raw command, secret or stderr line.
var goTestFailure = regexp.MustCompile(`(?m)^--- FAIL: Test[^[:space:]]+ [(]`)
var testCount = regexp.MustCompile(`(?m)^Ran ([0-9]{1,9}) tests? in [0-9.]+s[\r]?$`)

func (r shellResult) summary(label string) string {
	if r.timedOut || r.cancelled {
		return r.errMsg
	}
	if r.exitCode < 0 {
		return label + " could not start · " + security.SanitizeLine(security.Redact(r.errMsg))
	}
	result := label + " passed"
	if label == "Command" {
		result = "Command completed"
	}
	if !r.success {
		result = label + " failed · exit " + strconv.Itoa(r.exitCode)
		switch r.exitCode {
		case 126:
			result += " · check execute permissions"
		case 127:
			result += " · check the command name and PATH"
		}
	}
	if !r.success {
		// Go indents subtest failures. Count only the top-level failures.
		n := len(goTestFailure.FindAllStringIndex(r.stdout, 100))
		switch {
		case n == 1:
			return result + " · 1 failing Go test"
		case n == 100:
			return result + " · 100+ failing Go tests"
		case n > 1:
			return result + " · " + strconv.Itoa(n) + " failing Go tests"
		}
	}
	for _, out := range []string{r.stderr, r.stdout} {
		if match := testCount.FindStringSubmatch(out); match != nil {
			if match[1] == "1" {
				return result + " · 1 test run"
			}
			return result + " · " + match[1] + " tests run"
		}
	}
	return result
}
