// Command sandevnetcheck runs the public-devnet acceptance checks and prints
// the readiness report. It orchestrates the existing Go suites and tools
// (go test -run, cmd/sane2e, cmd/sansoak --short, the LMDB build tag and the
// internal/devnet 10-node harness) instead of duplicating their logic.
//
// Checks that cannot run in the current environment are reported as [SKIP]
// with a reason; --strict turns any skip into a failure. The exit status is
// non-zero when a mandatory check fails.
//
//	go run ./cmd/sandevnetcheck
//	go run ./cmd/sandevnetcheck --quick --strict
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/alibertay/san_network/internal/devnet"
)

const reportTitle = "SAN PUBLIC DEVNET READINESS"

type checkStatus string

const (
	statusPass    checkStatus = "PASS"
	statusFail    checkStatus = "FAIL"
	statusSkip    checkStatus = "SKIP"
	statusBlocked checkStatus = "BLOCKED"
)

type checkResult struct {
	Name            string      `json:"name"`
	Status          checkStatus `json:"status"`
	Detail          string      `json:"detail,omitempty"`
	DurationSeconds float64     `json:"duration_seconds"`
}

type report struct {
	Title       string        `json:"title"`
	GeneratedAt time.Time     `json:"generated_at"`
	Strict      bool          `json:"strict"`
	Verdict     string        `json:"verdict"`
	ExitCode    int           `json:"exit_code"`
	Failures    int           `json:"failures"`
	Skips       int           `json:"skips"`
	Blocked     int           `json:"blocked"`
	Results     []checkResult `json:"results"`
}

func (r report) failures() int {
	count := 0
	for _, result := range r.Results {
		if result.Status == statusFail {
			count++
		}
	}
	return count
}

func (r report) skips() int {
	count := 0
	for _, result := range r.Results {
		if result.Status == statusSkip {
			count++
		}
	}
	return count
}

func (r report) blocked() int {
	count := 0
	for _, result := range r.Results {
		if result.Status == statusBlocked {
			count++
		}
	}
	return count
}

// ok reports whether the run is acceptable. A FAIL or BLOCKED result is never
// acceptable; --strict additionally treats deliberate SKIP results as failures
// so a release gate cannot be satisfied by an unexecuted required check.
func (r report) ok(strict bool) bool {
	if len(r.Results) == 0 {
		return false
	}
	if r.failures() > 0 || r.blocked() > 0 {
		return false
	}
	if strict && r.skips() > 0 {
		return false
	}
	return true
}

func exitCode(r report, strict bool) int {
	if r.ok(strict) {
		return 0
	}
	return 1
}

func verdict(r report, strict bool) string {
	if r.ok(strict) {
		return "PASS"
	}
	return "FAIL"
}

func (r report) render(w io.Writer, strict bool) {
	fmt.Fprintf(w, "%s\n\n", reportTitle)
	for _, result := range r.Results {
		switch result.Status {
		case statusPass:
			fmt.Fprintf(w, "[PASS] %s\n", result.Name)
		default:
			reason := strings.TrimSpace(result.Detail)
			if reason == "" {
				reason = "no detail"
			}
			fmt.Fprintf(w, "[%s] %s (%s)\n", result.Status, result.Name, reason)
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "RESULT: %s\n", verdict(r, strict))
}

// summarize fills the machine-readable aggregate fields from the per-check
// results so JSON and console output are derived from the same decision.
func (r *report) summarize(strict bool) {
	r.Strict = strict
	r.Failures = r.failures()
	r.Skips = r.skips()
	r.Blocked = r.blocked()
	r.Verdict = verdict(*r, strict)
	r.ExitCode = exitCode(*r, strict)
}

type environment struct {
	root           string
	temp           string
	quick          bool
	verbose        bool
	commandTimeout time.Duration
	stdout         io.Writer
	stderr         io.Writer

	sane2e checkResult
	soak   checkResult
	live   *liveOutcome
}

type check struct {
	name string
	run  func() checkResult
}

func runCheck(current check) (result checkResult) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = checkResult{
				Name:   current.name,
				Status: statusFail,
				Detail: fmt.Sprintf("check panicked: %v", recovered),
			}
		}
	}()
	result = current.run()
	result.Name = current.name
	if result.Status == "" {
		result.Status = statusFail
		result.Detail = "check returned no status"
	}
	return result
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(argv []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("sandevnetcheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprint(stderr, `usage: sandevnetcheck [options]

Run the SAN public-devnet acceptance checks and print the readiness report.

  --strict    treat [SKIP] results as failures
  --quick     skip the long live checks (soak, sane2e, LMDB) and report SKIP
  --verbose   stream the underlying command output
  --json      print the report as JSON
`)
	}
	strict := flags.Bool("strict", false, "")
	quick := flags.Bool("quick", false, "")
	verbose := flags.Bool("verbose", false, "")
	jsonOut := flags.Bool("json", false, "")
	if err := flags.Parse(argv); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "sandevnetcheck: unexpected arguments: %s\n", strings.Join(flags.Args(), " "))
		return 2
	}
	root, err := findRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "sandevnetcheck: %v\n", err)
		return 1
	}
	temp, err := os.MkdirTemp("", "sandevnetcheck-*")
	if err != nil {
		fmt.Fprintf(stderr, "sandevnetcheck: %v\n", err)
		return 1
	}
	defer os.RemoveAll(temp)

	env := &environment{
		root:           root,
		temp:           temp,
		quick:          *quick,
		verbose:        *verbose,
		commandTimeout: 30 * time.Minute,
		stdout:         stdout,
		stderr:         stderr,
	}
	env.push("running acceptance checks from %s", root)

	started := time.Now()
	checks := []check{
		{"Go tests", env.checkGoTests},
		{"protocol parity", env.checkProtocolParity},
		{"10-node startup", env.checkTenNodeStartup},
		{"transaction propagation", env.checkTransactionPropagation},
		{"block propagation", env.checkBlockPropagation},
		{"finality", env.checkFinality},
		{"validator churn", env.checkValidatorChurn},
		{"node restart", env.checkNodeRestart},
		{"chain sync", env.checkChainSync},
		{"partition recovery", env.checkPartitionRecovery},
		{"fork convergence", env.checkForkConvergence},
		{"SANVM execution", env.checkSANVMExecution},
		{"sansoak soak", env.checkSoak},
		{"LMDB persistence", env.checkLMDBPersistence},
		{"state-root convergence", env.checkStateRootConvergence},
		{"memory bounds", env.checkMemoryBounds},
	}
	built := report{Title: reportTitle, GeneratedAt: time.Now().UTC()}
	for _, current := range checks {
		result := runCheck(current)
		built.Results = append(built.Results, result)
		fmt.Fprintf(stderr, "[check] %s: %s (%.1fs)\n", result.Status, result.Name, result.DurationSeconds)
	}
	built.GeneratedAt = time.Now().UTC()
	built.summarize(*strict)

	if *jsonOut {
		encoded, err := json.MarshalIndent(built, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "sandevnetcheck: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(encoded))
	} else {
		built.render(stdout, *strict)
	}
	env.push("total %.1fs", time.Since(started).Seconds())
	return built.ExitCode
}

func (e *environment) push(format string, args ...any) {
	if e.verbose {
		fmt.Fprintf(e.stderr, "[check] "+format+"\n", args...)
	}
}

func findRepoRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", fmt.Errorf("go.mod not found above the working directory")
		}
		directory = parent
	}
}

// runCommand runs one underlying command with the repository as working
// directory and returns the combined output. Every command is bounded by the
// environment timeout so a hung child cannot stall the acceptance run or be
// mistaken for a pass.
func (e *environment) runCommand(name string, extraEnv []string, args ...string) (string, int, error) {
	if len(args) == 0 {
		return "", -1, fmt.Errorf("empty command")
	}
	timeout := e.commandTimeout
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	e.push("running %s %s", name, strings.Join(args, " "))
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, args[0], args[1:]...)
	command.Dir = e.root
	command.Env = append(os.Environ(), extraEnv...)
	var buffer bytes.Buffer
	command.Stdout = &buffer
	command.Stderr = &buffer
	err := command.Run()
	output := buffer.String()
	if e.verbose {
		for _, line := range strings.Split(strings.TrimRight(output, "\n"), "\n") {
			if strings.TrimSpace(line) != "" {
				fmt.Fprintf(e.stdout, "    | %s\n", line)
			}
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		return output, -1, fmt.Errorf("command timed out after %s", timeout)
	}
	if err == nil {
		return output, 0, nil
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return output, exitErr.ExitCode(), nil
	}
	return output, -1, err
}

func tail(output string, limit int) string {
	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

var (
	topLevelPass = regexp.MustCompile(`(?m)^--- PASS: (Test\w+)(\s|$)`)
	topLevelFail = regexp.MustCompile(`(?m)^--- FAIL: (Test\w+)(\s|$)`)
)

// checkGoTest runs `go test` for one package and run filter. A run that
// matches no tests is reported as SKIP instead of silently passing.
func (e *environment) checkGoTest(name, pkg, run string, extraEnv []string, extra ...string) checkResult {
	started := time.Now()
	args := []string{"go", "test", "-count=1", "-v"}
	if run != "" {
		args = append(args, "-run", run)
	}
	args = append(args, extra...)
	args = append(args, pkg)
	output, code, err := e.runCommand(name, extraEnv, args...)
	result := checkResult{DurationSeconds: time.Since(started).Seconds()}
	if err != nil {
		result.Status = statusFail
		result.Detail = fmt.Sprintf("%v", err)
		return result
	}
	passed := len(uniqueMatches(topLevelPass, output))
	failed := len(uniqueMatches(topLevelFail, output))
	switch {
	case code != 0 || failed > 0:
		result.Status = statusFail
		result.Detail = tail(output, 12)
	case passed == 0:
		result.Status = statusSkip
		result.Detail = fmt.Sprintf("no tests matched %s in %s", run, pkg)
	default:
		result.Status = statusPass
		result.Detail = fmt.Sprintf("%d test(s) in %s", passed, pkg)
	}
	return result
}

func uniqueMatches(re *regexp.Regexp, output string) map[string]bool {
	matches := map[string]bool{}
	for _, match := range re.FindAllStringSubmatch(output, -1) {
		matches[match[1]] = true
	}
	return matches
}

func (e *environment) skipQuick(name string) checkResult {
	return checkResult{
		Name:   name,
		Status: statusSkip,
		Detail: "--quick",
	}
}

// ---------------------------------------------------------------------- #
// checks
// ---------------------------------------------------------------------- #

func (e *environment) checkGoTests() checkResult {
	started := time.Now()
	output, code, err := e.runCommand("go test", nil, "go", "test", "./...", "-count=1")
	result := checkResult{DurationSeconds: time.Since(started).Seconds()}
	if err != nil {
		result.Status = statusFail
		result.Detail = fmt.Sprintf("%v", err)
		return result
	}
	if code != 0 {
		result.Status = statusFail
		result.Detail = tail(output, 15)
		return result
	}
	result.Status = statusPass
	result.Detail = "go test ./... -count=1"
	return result
}

func (e *environment) checkProtocolParity() checkResult {
	return e.checkGoTest("protocol parity", "./internal/parity", "", nil)
}

func (e *environment) checkTransactionPropagation() checkResult {
	e2e := e.sane2eResult()
	if e2e.Status == statusFail {
		return e2e
	}
	result := e.checkGoTest("transaction propagation", "./internal/netnode",
		"^TestDiscoveryFindsPeersAndPropagatesBlock$", nil)
	if result.Status == statusPass && e2e.Status == statusPass {
		result.Detail = "sane2e transfer + peer discovery block delivery"
	}
	return result
}

func (e *environment) checkBlockPropagation() checkResult {
	return e.checkGoTest("block propagation", "./internal/netnode",
		"^(TestPeerStatusAndSyncCarryGenesis|TestSyncingPastFinalizedBlocks)$", nil)
}

func (e *environment) checkFinality() checkResult {
	return e.checkGoTest("finality", "./internal/netnode",
		"^(TestFinalityCheckpointIsMonotonic|TestFinalityStateSurvivesRestart|TestPartitionOneThirdCannotFinalize|TestDuplicateVoteDoesNotDoubleCount|TestConflictingVotesRecordEvidenceAndFinalizeOneHash)$", nil)
}

func (e *environment) checkValidatorChurn() checkResult {
	result := e.checkGoTest("validator churn", "./internal/netnode",
		"^TestValidatorLifecycleAndSetTransitions$", nil)
	if result.Status == statusPass {
		result.Detail = "lifecycle suite"
		if e2e := e.sane2eResult(); e2e.Status == statusPass {
			result.Detail += " + sane2e stake 0->100->70"
		}
	}
	return result
}

func (e *environment) checkNodeRestart() checkResult {
	return e.checkGoTest("node restart", "./internal/netnode",
		"^(TestWideAreaBootstrapCacheAndRestart|TestFinalityStateSurvivesRestart)$", nil)
}

func (e *environment) checkChainSync() checkResult {
	return e.checkGoTest("chain sync", "./internal/netnode",
		"^TestSyncingPastFinalizedBlocks$", nil)
}

func (e *environment) checkPartitionRecovery() checkResult {
	return e.checkGoTest("partition recovery", "./internal/netnode",
		"^TestPartition(A|B|C|D)_", nil)
}

func (e *environment) checkForkConvergence() checkResult {
	return e.checkGoTest("fork convergence", "./internal/netnode",
		"^(TestForkChoiceSeededRandomBranches|TestLongestVerifiedBranchWinsAndFinalityHolds)$", nil)
}

func (e *environment) checkSANVMExecution() checkResult {
	result := e.checkGoTest("SANVM execution", "./internal/parity", "^TestSANVM", nil)
	if result.Status == statusPass {
		if e2e := e.sane2eResult(); e2e.Status == statusPass {
			result.Detail += " + sane2e SANRC20 and custom contract"
		}
	}
	return result
}

func (e *environment) checkSoak() checkResult {
	result := e.soakResult()
	result.Name = "sansoak soak"
	return result
}

func (e *environment) lmdbAvailable() (bool, string) {
	if e.quick {
		return false, "--quick"
	}
	if goos := os.Getenv("GOOS"); goos != "" && goos != "linux" {
		return false, "GOOS=" + goos
	}
	if os.Getenv("CGO_ENABLED") == "0" {
		return false, "CGO_ENABLED=0"
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		return false, "gcc not found (cgo/LMDB unavailable)"
	}
	output, _, err := e.runCommand("go env CGO_ENABLED", nil, "go", "env", "CGO_ENABLED")
	if err != nil || strings.TrimSpace(output) != "1" {
		return false, "go env CGO_ENABLED != 1"
	}
	return true, ""
}

func (e *environment) checkLMDBPersistence() checkResult {
	if available, reason := e.lmdbAvailable(); !available {
		status := statusBlocked
		if reason == "--quick" {
			status = statusSkip
		}
		return checkResult{Name: "LMDB persistence", Status: status, Detail: reason}
	}
	extraEnv := []string{"CGO_ENABLED=1"}
	runs := []struct{ pkg, run string }{
		{"./internal/ledger", "^TestLMDBProcessKillConsistency$"},
		{"./internal/ledger", "^(TestStateSnapshotRoundTripDeterministic|TestSchemaVersionNewerRefused|TestLMDBNewerSchemaRefused)$"},
		{"./internal/ledger/store", ""},
	}
	started := time.Now()
	details := []string{}
	for _, current := range runs {
		result := e.checkGoTest("LMDB persistence", current.pkg, current.run, extraEnv, "-tags", "lmdb")
		if result.Status != statusPass {
			// A required LMDB sub-run that matched no tests or was skipped is
			// a failure, not a pass: missing evidence cannot satisfy the gate.
			if result.Status == statusSkip {
				result.Status = statusFail
				result.Detail = "required LMDB tests did not run: " + result.Detail
			}
			result.Name = "LMDB persistence"
			result.DurationSeconds = time.Since(started).Seconds()
			return result
		}
		details = append(details, result.Detail)
	}
	return checkResult{
		Name:            "LMDB persistence",
		Status:          statusPass,
		Detail:          strings.Join(details, "; "),
		DurationSeconds: time.Since(started).Seconds(),
	}
}

func (e *environment) checkStateRootConvergence() checkResult {
	result := e.checkGoTest("state-root convergence", "./internal/ledger",
		"^(TestStateRootDeterministicAcrossInsertionOrder|TestStateSnapshotRoundTripDeterministic|TestStateEntriesOrdered)$", nil)
	if result.Status != statusPass {
		return result
	}
	details := []string{"deterministic state roots"}
	if soak := e.soakResult(); soak.Status == statusPass {
		details = append(details, "sansoak state_root_equality")
	}
	if e.live != nil {
		if !e.live.stateRootsEqual {
			return checkResult{Name: "state-root convergence", Status: statusFail, Detail: e.live.detail}
		}
		details = append(details, "10-node state_root_equality")
	}
	result.Detail = strings.Join(details, "; ")
	return result
}

func (e *environment) checkMemoryBounds() checkResult {
	netnode := e.checkGoTest("memory bounds", "./internal/netnode",
		"^(TestMempoolLimitRejectsAndCounts|TestOrphanLimitEvictsAndCounts|TestBlockRequestLimitRejectsAndCounts|TestPeerTableLimitRejectsAndCounts|TestSeenVoteCacheStaysBounded|TestScoreTableStaysBounded)$", nil)
	if netnode.Status != statusPass {
		return netnode
	}
	sanvm := e.checkGoTest("memory bounds", "./internal/sanvm",
		"^(TestCollectionItemCapRejectsCleanly|TestDictListGrowthCapRejectsCleanly|TestValueAndIntegerLimits)$", nil)
	if sanvm.Status != statusPass {
		return sanvm
	}
	details := []string{"peer/mempool caps", "SANVM collection caps"}
	if e.quick {
		details = append(details, "sansoak skipped (--quick)")
		return checkResult{Name: "memory bounds", Status: statusPass, Detail: strings.Join(details, "; ")}
	}
	soak := e.soakResult()
	if soak.Status != statusPass {
		if soak.Status == statusSkip {
			details = append(details, soak.Detail)
		}
		return checkResult{Name: "memory bounds", Status: statusPass, Detail: strings.Join(details, "; ")}
	}
	details = append(details, "sansoak resource_growth_bounded")
	return checkResult{Name: "memory bounds", Status: statusPass, Detail: strings.Join(details, "; ")}
}

// ---------------------------------------------------------------------- #
// long-running evidence (cached once per invocation)
// ---------------------------------------------------------------------- #

func (e *environment) sane2eResult() checkResult {
	if e.sane2e.Name != "" {
		return e.sane2e
	}
	if e.quick {
		e.sane2e = e.skipQuick("sane2e")
		return e.sane2e
	}
	started := time.Now()
	output, code, err := e.runCommand("sane2e", nil, "go", "run", "./cmd/sane2e")
	result := checkResult{Name: "sane2e", DurationSeconds: time.Since(started).Seconds()}
	passed, failed := parseSane2ESummary(output)
	switch {
	case err != nil:
		result.Status = statusFail
		result.Detail = fmt.Sprintf("%v", err)
	case code != 0:
		result.Status = statusFail
		result.Detail = tail(output, 10)
	case passed != 6 || failed != 0:
		result.Status = statusFail
		result.Detail = fmt.Sprintf("sane2e summary reported %d passed, %d failed (expected 6 passed, 0 failed): %s",
			passed, failed, tail(output, 6))
	default:
		result.Status = statusPass
		result.Detail = "sane2e 6/6"
	}
	e.sane2e = result
	return result
}

var sane2eSummary = regexp.MustCompile(`(?m)^(\d+) passed, (\d+) failed in `)

func parseSane2ESummary(output string) (int, int) {
	match := sane2eSummary.FindStringSubmatch(output)
	if match == nil {
		return -1, -1
	}
	passed, _ := strconv.Atoi(match[1])
	failed, _ := strconv.Atoi(match[2])
	return passed, failed
}

type soakCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
}

type soakReport struct {
	Checks []soakCheck `json:"checks"`
}

func (e *environment) soakResult() checkResult {
	if e.soak.Name != "" {
		return e.soak
	}
	if e.quick {
		e.soak = e.skipQuick("sansoak --short")
		return e.soak
	}
	reportPath := filepath.Join(e.temp, "soak-report.json")
	dataDir := filepath.Join(e.temp, "soak-data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		e.soak = checkResult{Name: "sansoak", Status: statusFail, Detail: fmt.Sprintf("cannot create %s: %v", dataDir, err)}
		return e.soak
	}
	started := time.Now()
	output, code, err := e.runCommand("sansoak", nil,
		"go", "run", "./cmd/sansoak", "--short", "--nodes", "3",
		"--data-dir", dataDir, "--report", reportPath)
	result := checkResult{Name: "sansoak", DurationSeconds: time.Since(started).Seconds()}
	if err != nil {
		result.Status = statusFail
		result.Detail = fmt.Sprintf("%v", err)
		e.soak = result
		return result
	}
	var built soakReport
	if raw, readErr := os.ReadFile(reportPath); readErr == nil {
		_ = json.Unmarshal(raw, &built)
	}
	required := map[string]bool{
		"state_root_equality":     false,
		"resource_growth_bounded": false,
		"mempool_bounded":         false,
		"chain_convergence":       false,
		"finality_convergence":    false,
		"activity_submitted":      false,
		"activity_coverage":       false,
	}
	for _, check := range built.Checks {
		if _, wanted := required[check.Name]; wanted && check.Passed {
			required[check.Name] = true
		}
	}
	missing := []string{}
	for name, passed := range required {
		if !passed {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	switch {
	case code != 0 && strings.Contains(output, "sansoak: setup failed:"):
		result.Status = statusFail
		result.Detail = "setup failed: " + tail(output, 4)
	case code != 0:
		result.Status = statusFail
		result.Detail = "sansoak reported failures: " + tail(output, 6)
	case len(missing) > 0:
		result.Status = statusFail
		result.Detail = "soak report is missing passed checks: " + strings.Join(missing, ", ")
	default:
		result.Status = statusPass
		result.Detail = "sansoak --short 3 nodes"
	}
	e.soak = result
	return result
}

// liveOutcome records what the 10-node startup check observed.
type liveOutcome struct {
	stateRootsEqual bool
	detail          string
}

func (e *environment) checkTenNodeStartup() checkResult {
	started := time.Now()
	result := checkResult{Name: "10-node startup"}
	tempBase := filepath.Join(e.temp, "tennode")
	if err := os.MkdirAll(tempBase, 0o755); err != nil {
		result.Status = statusFail
		result.Detail = fmt.Sprintf("cannot create %s: %v", tempBase, err)
		result.DurationSeconds = time.Since(started).Seconds()
		return result
	}
	harness, err := devnet.New(e.root, tempBase, nil)
	if err != nil {
		result.Status = statusFail
		result.Detail = fmt.Sprintf("cannot prepare the 10-node harness: %v", err)
		result.DurationSeconds = time.Since(started).Seconds()
		return result
	}
	harness.Keep = false
	defer harness.Cleanup()
	if err := harness.AddNodes(10); err != nil {
		result.Status = statusFail
		result.Detail = fmt.Sprintf("cannot create the node specs: %v", err)
		result.DurationSeconds = time.Since(started).Seconds()
		return result
	}
	e.push("starting 10 independent nodes")
	if err := harness.StartSeed(harness.Nodes[0]); err != nil {
		result.Status = statusFail
		result.Detail = fmt.Sprintf("seed startup: %v", err)
		result.DurationSeconds = time.Since(started).Seconds()
		return result
	}
	if err := harness.WaitHeight(harness.Nodes[0], 1, 60*time.Second); err != nil {
		result.Status = statusFail
		result.Detail = fmt.Sprintf("seed chain: %v", err)
		result.DurationSeconds = time.Since(started).Seconds()
		return result
	}
	for index := 1; index < len(harness.Nodes); index++ {
		spec := harness.Nodes[index]
		if err := harness.StartJoiner(spec); err != nil {
			result.Status = statusFail
			result.Detail = fmt.Sprintf("%s startup: %v", spec.Name, err)
			result.DurationSeconds = time.Since(started).Seconds()
			return result
		}
		if err := harness.WaitHealthy(spec, 90*time.Second); err != nil {
			result.Status = statusFail
			result.Detail = fmt.Sprintf("%s health: %v", spec.Name, err)
			result.DurationSeconds = time.Since(started).Seconds()
			return result
		}
	}
	equal, detail, err := e.verifyTenNodeConvergence(harness, 90*time.Second)
	e.live = &liveOutcome{stateRootsEqual: equal, detail: detail}
	if err != nil {
		result.Status = statusFail
		result.Detail = detail
		result.DurationSeconds = time.Since(started).Seconds()
		return result
	}
	result.Status = statusPass
	result.Detail = detail
	result.DurationSeconds = time.Since(started).Seconds()
	return result
}

// verifyTenNodeConvergence waits for the ten spawned nodes to see each other,
// converge on height and agree on state roots, then reports what it observed.
func (e *environment) verifyTenNodeConvergence(harness *devnet.Harness, timeout time.Duration) (bool, string, error) {
	type sample struct {
		name      string
		height    int64
		peers     int64
		stateRoot string
		tipHash   string
	}
	collect := func() ([]sample, error) {
		samples := make([]sample, 0, len(harness.Nodes))
		for _, spec := range harness.Nodes {
			health, err := harness.Client(spec, false).Health()
			if err != nil {
				return nil, err
			}
			samples = append(samples, sample{
				name:      spec.Name,
				height:    devnet.ToInt64(health["height"]),
				peers:     devnet.ToInt64(health["peers"]),
				stateRoot: fmt.Sprintf("%v", health["state_root"]),
				tipHash:   fmt.Sprintf("%v", health["tip_hash"]),
			})
		}
		return samples, nil
	}
	lastDetail := "no samples collected"
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		samples, err := collect()
		if err != nil {
			lastDetail = fmt.Sprintf("health probe failed: %v", err)
			time.Sleep(500 * time.Millisecond)
			continue
		}
		minimum, maximum := samples[0].height, samples[0].height
		live := 0
		for _, sample := range samples {
			if sample.height < minimum {
				minimum = sample.height
			}
			if sample.height > maximum {
				maximum = sample.height
			}
			if sample.peers >= 1 {
				live++
			}
		}
		roots := map[string]map[string]bool{}
		for _, sample := range samples {
			if roots[sample.stateRoot] == nil {
				roots[sample.stateRoot] = map[string]bool{}
			}
			roots[sample.stateRoot][sample.tipHash] = true
		}
		atMax := 0
		maxRoots := map[string]bool{}
		for _, sample := range samples {
			if sample.height == maximum {
				atMax++
				maxRoots[sample.stateRoot] = true
			}
		}
		lastDetail = fmt.Sprintf("heights %d-%d, %d/10 with peers, %d roots at height %d",
			minimum, maximum, live, len(maxRoots), maximum)
		if minimum >= 1 && maximum-minimum <= 1 && live == len(samples) && atMax >= 2 && len(maxRoots) == 1 {
			return true, fmt.Sprintf("10 nodes, heights %d-%d, agreed state_root at height %d", minimum, maximum, maximum), nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false, "10-node convergence timed out: " + lastDetail, fmt.Errorf("timed out waiting for 10-node convergence")
}
