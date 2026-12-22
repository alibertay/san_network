package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func synthetic(results ...checkResult) report {
	return report{Title: reportTitle, Results: results}
}

func TestReportPassAndExitCodes(t *testing.T) {
	passed := synthetic(
		checkResult{Name: "Go tests", Status: statusPass},
		checkResult{Name: "10-node startup", Status: statusPass},
	)
	if !passed.ok(false) || !passed.ok(true) {
		t.Fatal("an all-PASS report must be accepted with and without --strict")
	}
	if code := exitCode(passed, false); code != 0 {
		t.Fatalf("exitCode(all PASS) = %d, want 0", code)
	}
	if passed.failures() != 0 || passed.skips() != 0 {
		t.Fatalf("counters = %d failures, %d skips", passed.failures(), passed.skips())
	}
}

func TestReportFailureIsNeverAcceptable(t *testing.T) {
	failed := synthetic(
		checkResult{Name: "finality", Status: statusPass},
		checkResult{Name: "chain sync", Status: statusFail, Detail: "timed out"},
	)
	if failed.ok(false) || failed.ok(true) {
		t.Fatal("a FAIL result must make the report unacceptable")
	}
	if code := exitCode(failed, false); code == 0 {
		t.Fatal("exitCode(report with FAIL) = 0, want non-zero")
	}
	var out bytes.Buffer
	failed.render(&out, false)
	rendered := out.String()
	if !strings.Contains(rendered, "[FAIL] chain sync (timed out)") {
		t.Fatalf("render does not show the failure:\n%s", rendered)
	}
	if !strings.Contains(rendered, "RESULT: FAIL") {
		t.Fatalf("render does not show RESULT: FAIL:\n%s", rendered)
	}
}

func TestReportSkipCountsOnlyInStrictMode(t *testing.T) {
	skipped := synthetic(
		checkResult{Name: "Go tests", Status: statusPass},
		checkResult{Name: "LMDB persistence", Status: statusSkip, Detail: "gcc not found"},
	)
	if !skipped.ok(false) {
		t.Fatal("a SKIP must not fail the default run")
	}
	if skipped.ok(true) {
		t.Fatal("--strict must treat SKIP as a failure")
	}
	if code := exitCode(skipped, false); code != 0 {
		t.Fatalf("exitCode(skip, non-strict) = %d, want 0", code)
	}
	if code := exitCode(skipped, true); code != 1 {
		t.Fatalf("exitCode(skip, strict) = %d, want 1", code)
	}
	var out bytes.Buffer
	skipped.render(&out, false)
	rendered := out.String()
	if !strings.Contains(rendered, "[SKIP] LMDB persistence (gcc not found)") {
		t.Fatalf("render does not show the skip reason:\n%s", rendered)
	}
	if !strings.Contains(rendered, "RESULT: PASS") {
		t.Fatalf("default render must still say PASS with skips:\n%s", rendered)
	}
}

func TestReportRenderHeader(t *testing.T) {
	var out bytes.Buffer
	synthetic(checkResult{Name: "Go tests", Status: statusPass}).render(&out, false)
	rendered := out.String()
	if !strings.HasPrefix(rendered, reportTitle+"\n\n") {
		t.Fatalf("report header = %q", rendered)
	}
}

func TestReportRendersExactAcceptanceFormat(t *testing.T) {
	results := []checkResult{}
	for _, name := range []string{
		"Go tests",
		"protocol parity",
		"10-node startup",
		"transaction propagation",
		"block propagation",
		"finality",
		"validator churn",
		"node restart",
		"chain sync",
		"partition recovery",
		"fork convergence",
		"SANVM execution",
		"sansoak soak",
		"LMDB persistence",
		"state-root convergence",
		"memory bounds",
	} {
		results = append(results, checkResult{Name: name, Status: statusPass, Detail: "hidden"})
	}
	var out bytes.Buffer
	synthetic(results...).render(&out, false)
	want := reportTitle + "\n\n" +
		"[PASS] Go tests\n" +
		"[PASS] protocol parity\n" +
		"[PASS] 10-node startup\n" +
		"[PASS] transaction propagation\n" +
		"[PASS] block propagation\n" +
		"[PASS] finality\n" +
		"[PASS] validator churn\n" +
		"[PASS] node restart\n" +
		"[PASS] chain sync\n" +
		"[PASS] partition recovery\n" +
		"[PASS] fork convergence\n" +
		"[PASS] SANVM execution\n" +
		"[PASS] sansoak soak\n" +
		"[PASS] LMDB persistence\n" +
		"[PASS] state-root convergence\n" +
		"[PASS] memory bounds\n" +
		"\nRESULT: PASS\n"
	if got := out.String(); got != want {
		t.Fatalf("rendered report does not match the acceptance format:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestCheckGoTestDistinguishesMissingTests(t *testing.T) {
	output := "ok  \tgithub.com/alibertay/san_network/internal/ledger\t0.02s\n"
	if count := len(uniqueMatches(topLevelPass, output)); count != 0 {
		t.Fatalf("uniqueMatches found %d passes in a no-test output", count)
	}
	passing := "=== RUN   TestAlpha\n--- PASS: TestAlpha (0.00s)\n=== RUN   TestBeta/sub\n--- PASS: TestBeta (0.00s)\n    --- PASS: TestBeta/sub (0.00s)\n"
	if count := len(uniqueMatches(topLevelPass, passing)); count != 2 {
		t.Fatalf("uniqueMatches found %d top-level passes, want 2", count)
	}
	failing := "--- FAIL: TestGamma (0.01s)\n"
	if count := len(uniqueMatches(topLevelFail, failing)); count != 1 {
		t.Fatalf("uniqueMatches found %d failures, want 1", count)
	}
}

func TestTailKeepsLastLines(t *testing.T) {
	output := "1\n2\n3\n4\n5\n"
	if got := tail(output, 2); got != "4\n5" {
		t.Fatalf("tail = %q, want the last two lines", got)
	}
}

func TestReportStrictRenderAgreesWithExitCode(t *testing.T) {
	skipped := synthetic(
		checkResult{Name: "Go tests", Status: statusPass},
		checkResult{Name: "LMDB persistence", Status: statusSkip, Detail: "--quick"},
	)
	if code := exitCode(skipped, true); code != 1 {
		t.Fatalf("exitCode(strict skip) = %d, want 1", code)
	}
	var out bytes.Buffer
	skipped.render(&out, true)
	if !strings.Contains(out.String(), "RESULT: FAIL") {
		t.Fatalf("strict render must not print PASS when the exit code is non-zero:\n%s", out.String())
	}
	skipped.summarize(true)
	if skipped.Verdict != "FAIL" || skipped.ExitCode != 1 || skipped.Skips != 1 || skipped.Strict != true {
		t.Fatalf("summarize(strict skip) = %+v", skipped)
	}
	encoded, err := json.Marshal(skipped)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["verdict"] != "FAIL" || decoded["exit_code"].(float64) != 1 || decoded["strict"] != true {
		t.Fatalf("JSON aggregate disagrees with render/exit code: %s", encoded)
	}
}

func TestReportBlockedIsNeverAcceptable(t *testing.T) {
	blocked := synthetic(
		checkResult{Name: "Go tests", Status: statusPass},
		checkResult{Name: "LMDB persistence", Status: statusBlocked, Detail: "gcc not found"},
	)
	if blocked.ok(false) || blocked.ok(true) {
		t.Fatal("BLOCKED must not be acceptable in either mode")
	}
	if code := exitCode(blocked, false); code == 0 {
		t.Fatal("exitCode(BLOCKED) = 0, want non-zero")
	}
	var out bytes.Buffer
	blocked.render(&out, false)
	if !strings.Contains(out.String(), "[BLOCKED] LMDB persistence (gcc not found)") {
		t.Fatalf("render does not show the blocked reason:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "RESULT: FAIL") {
		t.Fatalf("render does not show RESULT: FAIL:\n%s", out.String())
	}
	blocked.summarize(false)
	if blocked.Blocked != 1 || blocked.Verdict != "FAIL" || blocked.ExitCode != 1 {
		t.Fatalf("summarize(blocked) = %+v", blocked)
	}
}

func TestSoakIsReportedAsSeparateCheck(t *testing.T) {
	env := &environment{quick: true}
	result := env.checkSoak()
	if result.Name != "sansoak soak" || result.Status != statusSkip {
		t.Fatalf("checkSoak(quick) = %+v", result)
	}
	failed := &environment{soak: checkResult{Status: statusFail, Detail: "setup failed: stake N1"}}
	result = failed.checkSoak()
	if result.Name != "sansoak soak" || result.Status != statusFail {
		t.Fatalf("checkSoak(failure) = %+v", result)
	}
}

func TestEmptyReportIsNotPass(t *testing.T) {
	if synthetic().ok(false) || synthetic().ok(true) {
		t.Fatal("a report with no check results must not pass")
	}
}

func TestRunCheckRecoversPanicAsFailure(t *testing.T) {
	result := runCheck(check{name: "panicking", run: func() checkResult {
		panic("boom")
	}})
	if result.Status != statusFail || !strings.Contains(result.Detail, "boom") {
		t.Fatalf("runCheck panic = %+v", result)
	}
}

func TestRunCheckRejectsMissingStatus(t *testing.T) {
	result := runCheck(check{name: "empty", run: func() checkResult { return checkResult{} }})
	if result.Status != statusFail {
		t.Fatalf("runCheck empty status = %+v", result)
	}
}

func TestRunCommandOutcomes(t *testing.T) {
	env := &environment{
		root:           t.TempDir(),
		commandTimeout: 5 * time.Second,
		stdout:         io.Discard,
		stderr:         io.Discard,
	}
	helper := func(mode string, timeout time.Duration) (string, int, error) {
		env.commandTimeout = timeout
		return env.runCommand("helper", []string{
			"GO_WANT_HELPER_PROCESS=1",
			"HELPER_MODE=" + mode,
		}, os.Args[0], "-test.run=^TestHelperProcess$")
	}

	output, code, err := helper("ok", 5*time.Second)
	if err != nil || code != 0 || !strings.Contains(output, "helper-ok") {
		t.Fatalf("success: code=%d err=%v output=%q", code, err, output)
	}
	output, code, err = helper("exit3", 5*time.Second)
	if err != nil || code != 3 || !strings.Contains(output, "helper-boom") {
		t.Fatalf("nonzero: code=%d err=%v output=%q", code, err, output)
	}
	output, code, err = helper("sleep", 150*time.Millisecond)
	if err == nil || code != -1 || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timeout: code=%d err=%v output=%q", code, err, output)
	}
	_, code, err = env.runCommand("missing", nil, "san-definitely-missing-binary-xyz")
	if err == nil || code != -1 {
		t.Fatalf("exception: code=%d err=%v", code, err)
	}
}

func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	switch os.Getenv("HELPER_MODE") {
	case "ok":
		fmt.Println("helper-ok")
		os.Exit(0)
	case "exit3":
		fmt.Println("helper-boom")
		os.Exit(3)
	case "sleep":
		time.Sleep(10 * time.Second)
		os.Exit(0)
	default:
		os.Exit(2)
	}
}
