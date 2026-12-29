package tools

import (
	"strings"
	"testing"
)

func TestCommandSummaries(t *testing.T) {
	for _, tc := range []struct {
		res  shellResult
		want string
	}{
		{shellResult{exitCode: 1, stdout: "--- FAIL: TestKnown (0.00s)\n    --- FAIL: TestKnown/nested (0.00s)\n--- FAIL: TestHits (0.00s)\nprivate output"}, "exit 1 · 2 failing Go tests"},
		{shellResult{exitCode: 127, stderr: "private output"}, "check the command name and PATH"},
		{shellResult{exitCode: 126}, "check execute permissions"},
		{shellResult{success: true, stderr: "Ran 1 test in 0.02s\nOK"}, "1 test run"},
		{shellResult{exitCode: 1, stderr: "private output\nRan 24 tests in 0.02s\nFAILED"}, "exit 1 · 24 tests run"},
		{shellResult{timedOut: true, errMsg: "Command timed out after 1s"}, "timed out after 1s"},
		{shellResult{cancelled: true, errMsg: "Command cancelled"}, "cancelled"},
	} {
		got := tc.res.summary("Command")
		if !strings.Contains(got, tc.want) || strings.Contains(got, "private output") {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}
