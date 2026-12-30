package tools

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

type failedTest struct {
	ID      string   `json:"id"`
	Package string   `json:"package,omitempty"`
	File    string   `json:"file,omitempty"`
	Line    int      `json:"line,omitempty"`
	Rerun   []string `json:"suggested_argv,omitempty"`
}
type testReport struct {
	Runner   string       `json:"runner"`
	Scope    string       `json:"scope"`
	Outcome  string       `json:"outcome"`
	Failed   []failedTest `json:"failures,omitempty"`
	Passed   int          `json:"passed"`
	Failures int          `json:"failed"`
	Skipped  int          `json:"skipped"`
	Packages int          `json:"packages"`
	Partial  bool         `json:"partial_counts"`
}

// Adapters interpret evidence only. Never execute suggested arguments.
type testAdapter func([]string, string, *testReport)

var testAdapters = map[string]testAdapter{"go test": goReport}

func summarizeTests(command string, res shellResult) testReport {
	r := testReport{Runner: "unknown", Scope: "unknown", Outcome: "command_passed", Partial: true}
	if !res.success {
		r.Outcome = "failed"
	}
	argv := strings.Fields(command)
	if len(argv) >= 2 && !strings.ContainsAny(command, ";&|$\n\x60") {
		if parse := testAdapters[strings.Join(argv[:2], " ")]; parse != nil {
			r.Runner = argv[0]
			parse(argv, res.stdout+"\n"+res.stderr, &r)
		}
	}
	if res.gap {
		r.Partial = true
	}
	switch {
	case res.cancelled:
		r.Outcome = "cancelled"
	case res.timedOut:
		r.Outcome = "timed_out"
	case res.exitCode < 0:
		r.Outcome = "could_not_start"
	}
	return r
}

var (
	testEvent   = regexp.MustCompile(`^--- (FAIL|SKIP|PASS): ([^ ]+)`)
	goLocation  = regexp.MustCompile(`^(.+\.go):(\d+):`)
	safePackage = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_./~-]*$")
)

func goReport(argv []string, output string, r *testReport) {
	r.Scope = "packages"
	for _, arg := range argv[2:] {
		switch strings.SplitN(arg, "=", 2)[0] {
		case "-run", "-test.run", "-bench", "-skip", "-short", "-fuzz", "-list", "-c":
			r.Scope = "focused"
		case "-json", "-v":
			r.Partial = false
		}
	}
	var noTests, build, passed bool
	for _, arg := range argv[2:] {
		if arg == "-c" || arg == "-list" || strings.HasPrefix(arg, "-list=") {
			noTests = true
		}
	}
	active, start := -1, 0
	locations := map[string]failedTest{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		var e struct{ Action, Package, Test, Output string }
		if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &e) == nil && e.Action != "" {
			key := e.Package + "\x00" + e.Test
			switch e.Action {
			case "output", "build-output":
				msg := strings.TrimSpace(e.Output)
				if m := goLocation.FindStringSubmatch(msg); m != nil && len(locations) < 512 {
					n, _ := strconv.Atoi(m[2])
					locations[key] = failedTest{File: m[1], Line: n}
				}
				if strings.Contains(msg, "[no test") || strings.Contains(msg, "no tests to run") {
					noTests = true
				}
				if strings.Contains(msg, "[build failed]") {
					build = true
				}
			case "build-fail":
				build = true
			case "fail", "pass", "skip":
				if e.Test == "" {
					r.Packages++
					noTests = noTests || e.Action == "skip"
					continue
				}
				switch e.Action {
				case "pass":
					r.Passed++
				case "skip":
					r.Skipped++
				case "fail":
					f := locations[key]
					f.ID = e.Test
					f.Package = e.Package
					r.addFailure(f)
				}
			}
			continue
		}
		if strings.Contains(line, "[build failed]") || strings.Contains(line, "[setup failed]") {
			build = true
		}
		if strings.Contains(line, "[no test") || strings.Contains(line, "no tests to run") {
			noTests = true
		}
		if m := testEvent.FindStringSubmatch(line); m != nil {
			active = -1
			switch m[1] {
			case "PASS":
				r.Passed++
			case "SKIP":
				r.Skipped++
			case "FAIL":
				r.addFailure(failedTest{ID: m[2]})
				if len(r.Failed) == r.Failures {
					active = len(r.Failed) - 1
				}
			}
			continue
		}
		if active >= 0 && r.Failed[active].File == "" {
			if m := goLocation.FindStringSubmatch(line); m != nil {
				r.Failed[active].File = m[1]
				r.Failed[active].Line, _ = strconv.Atoi(m[2])
			}
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && (fields[0] == "FAIL" || fields[0] == "ok" || fields[0] == "?") {
			r.Packages++
			if fields[0] == "ok" && !strings.Contains(line, "[no test") {
				passed = true
			}
			for j := start; j < len(r.Failed); j++ {
				r.Failed[j].Package = fields[1]
			}
			start = len(r.Failed)
			active = -1
		}
	}
	for i, f := range r.Failed {
		if safePackage.MatchString(f.Package) && strings.HasPrefix(f.ID, "Test") {
			parts := strings.Split(f.ID, "/")
			for k, s := range parts {
				parts[k] = "^" + regexp.QuoteMeta(s) + "$"
			}
			r.Failed[i].Rerun = []string{"go", "test", "-count=1", "-run", strings.Join(parts, "/"), f.Package}
		}
	}
	switch {
	case build:
		r.Outcome = "build_failed"
	case r.Outcome == "failed" || r.Failures > 0:
		r.Outcome = "failed"
	case r.Skipped > 0 && r.Passed == 0:
		r.Outcome = "skipped"
	case noTests && !passed && r.Passed == 0:
		r.Outcome = "no_tests"
	case r.Passed > 0 || passed:
		r.Outcome = "passed"
	}
}
func (r *testReport) addFailure(f failedTest) {
	r.Failures++
	if len(r.Failed) < 32 && len(f.ID) <= 512 {
		r.Failed = append(r.Failed, f)
	} else {
		r.Partial = true
	}
}
