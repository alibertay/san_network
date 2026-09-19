package main

import (
	"bytes"
	"strings"
	"testing"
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
	failed.render(&out)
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
	skipped.render(&out)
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
	synthetic(checkResult{Name: "Go tests", Status: statusPass}).render(&out)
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
		"LMDB persistence",
		"state-root convergence",
		"memory bounds",
	} {
		results = append(results, checkResult{Name: name, Status: statusPass, Detail: "hidden"})
	}
	var out bytes.Buffer
	synthetic(results...).render(&out)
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
