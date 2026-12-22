# SAN Network Public Devnet Readiness - Final Acceptance Report

**Decision: NO-GO for public devnet launch.** The public devnet was **not launched**.
This report covers the SAN-001 through SAN-014 roadmap work only. Mainnet is out
of scope, and passing local checks is not a substitute for an independent
security/threat-model assessment.

- **Date:** 2026-12-22
- **Tested code commit:** `9cb064c70f515a448ef055e0de55a37571c0c90a` (`9cb064c`; includes the SAN-013 commit `51708c8` and the gossip retry hardening)
- **Working tree:** documentation-only changes for SAN-014 after the tested commit
- **Scope:** local/disposable devnet chains and tests on Windows 11 and WSL2 Ubuntu-26.04; no existing chain data was modified; no public service was started.
- **Baseline reference:** commit `086cf636880a87b08b8d95907a9da61fd59e19c9`, Windows Go full suite pass, Python baseline 98 passed / 2 failed (100 collected), Windows has no gcc/LMDB.

## 1. Release Gate Summary

| Gate | Outcome | Actual evidence / gap |
|---|---|---|
| G1 - Harness | **PASS** | SAN-002 fixed verdict/exit-code divergence, timeouts, panics, missing statuses, strict SKIP handling and JSON/console agreement; regression tests in `cmd/sandevnetcheck/main_test.go`; SAN-008 separated soak failures from state-root/memory checks. |
| G2 - Correctness | **PASS** | All seven original review findings are mapped to fixes, regression tests and evidence in section 3. |
| G3 - VM parity | **PASS** | 18,500 generated differential cases with zero unexplained mismatches on seeds 1, 2 and 3; seed 1 rerun on the tested commit (`18500 case(s), 0 mismatch(es)`, 1387 DICT_KEYS / 559 relaxed). Historical stored ~18.5k corpus is absent and is not claimed as executed. |
| G4 - Platform | **FAIL / BLOCKED** | Windows and Linux suites pass individually, but full Linux strict acceptance fails its soak check, and mixed-OS networking is blocked by WSL2 NAT/firewall. |
| G5 - Consensus | **FAIL** | Windows 10-node convergence passes, but Linux/WSL multi-validator runs observe same-height different state roots at periodic checkpoints and, in a 3-node run, at final convergence. Root cause is unresolved. |
| G6 - Recovery | **PASS** | LMDB crash/persistence, race checks, repeated restart, partition/reorg, offline catch-up and no-duplicate-application tests pass (WSL LMDB/race; Windows restart regression). |
| G7 - Soak | **BLOCKED** | Required 2-hour mixed and 24-hour final 10-node soaks were not executed. Windows 10-node 40s smoke passes; WSL short soak fails transient checkpoint convergence. |
| G8 - Compatibility | **OPERATOR SIGN-OFF REQUIRED** | Consensus-visible fixes are documented in section 4 (pre-launch compiler/gas, contract-ID boundary, Python dict-key canonicalization, receipt field). No public chain exists to migrate, but these changes must be accepted by the operator before any launch; no ad-hoc migration was performed. |

**Overall:** **NO-GO**. A required FAIL, BLOCKED or unexecuted gate prevents a GO
recommendation (G4, G5 and G7 are not satisfied; G8 needs explicit operator
acknowledgement).

## 2. Environment Matrix

| Environment | Details |
|---|---|
| Windows 11 Home 10.0.26300, AMD64, PowerShell 5.1 | AMD Ryzen 7 8845HS (8 cores / 16 logical CPUs); Go 1.26.0 windows/amd64 (`CGO_ENABLED=0`); Python 3.13.1, pytest 8.3.4; no `gcc` (LMDB/cgo unavailable on this host). |
| WSL2 Ubuntu-26.04 Linux | Go 1.26.0 linux/amd64 with `CGO_ENABLED=1`; gcc 15.2.0; Python 3.14.4 in isolated `~/sanvenv`, pytest 9.1.1; isolated repo copy under `~/san_network_work`. |

A pre-existing unrelated `sanup` service was present on WSL default ports
(8000/8765/8769/8770); it was not stopped or modified. Isolated tests use
alternate/allocated ports and disposable temp directories.

## 3. Commands, Actual Counts, Durations and Exit Codes

All logs are committed under `docs/devnet-evidence/`.

### Windows 11 (tested commit `9cb064c`)

| Command | Actual result | Duration | Exit code | Evidence |
|---|---|---|---|---|
| `go test ./... -count=1` | 21 test packages passed, 7 packages with no test files, 0 failures | 9.0 s wall | 0 | [SAN-014-go-full-windows.log](docs/devnet-evidence/SAN-014-go-full-windows.log) |
| `python -m pytest -ra -o addopts= --tb=short` | **113 passed**, 0 failed/skipped | 130.82 s | 0 | [SAN-014-pytest-windows.log](docs/devnet-evidence/SAN-014-pytest-windows.log) |
| `SAN_PARITY_CASES=18500 SAN_PARITY_SEED=1 go test ./internal/parity -run '^TestDifferentialFuzzGoPythonVM$' -count=1 -v -timeout 30m` | 18,500 cases, 0 mismatches; 1,387 DICT_KEYS (559 relaxed) | 9.19 s test, 10.184 s package | 0 | [SAN-014-parity-18500-seed1.log](docs/devnet-evidence/SAN-014-parity-18500-seed1.log) |
| `go run ./cmd/sane2e` | 6/6 checks passed (discovery, transfers, SANRC20, custom contract, stake 0->100->70, faucet) | 14.4 s | 0 | [SAN-014-windows-3node-e2e.log](docs/devnet-evidence/SAN-014-windows-3node-e2e.log) |
| `go run ./cmd/sandevnetcheck --quick` | 14 PASS, 2 SKIP (soak/LMDB by `--quick`), `RESULT: PASS`; includes 10-node startup, offline NFT transfer/restart and finalized hash/root convergence | per-check sum ~64.8 s (10-node 32.7 s) | 0 | [SAN-014-windows-acceptance-quick.log](docs/devnet-evidence/SAN-014-windows-acceptance-quick.log) |
| `go run ./cmd/sansoak --short --nodes 10 --duration 40s --interval 2s --settle 10s ...` (SAN-013 evidence, tested code `51708c8`, before the gossip retry commit) | 10 nodes, 20 cycles, 43 transactions, **0 failures**; all 8 categories, 4 checkpoint samples converged, spread 0 | 96.5 s | 0 | [SAN-013-windows-10node-smoke.log](docs/devnet-evidence/SAN-013-windows-10node-smoke.log) |

Baseline comparison for Python counts: the original baseline collected 100
tests (98 passed / 2 failed). The current 113-test suite includes the new
regression cases added during SAN-002 through SAN-012, so totals are not
expected to match the baseline.

### Linux/WSL2 (tested commit `9cb064c` unless noted)

| Command | Actual result | Duration | Exit code | Evidence |
|---|---|---|---|---|
| `CGO_ENABLED=1 go run ./cmd/sandevnetcheck --strict` | 15 PASS, 1 FAIL (`sansoak soak`), `RESULT: FAIL`; Go tests 6.4 s, protocol parity 0.6 s, 10-node startup 21.1 s, LMDB persistence 5.7 s, soak check 124.9 s | per-check sum ~201.1 s | 1 | [SAN-014-linux-devnetcheck-strict.log](docs/devnet-evidence/SAN-014-linux-devnetcheck-strict.log) |
| `CGO_ENABLED=1 go run ./cmd/sansoak --short --nodes 3 --data-dir ... --report ...` | 3 nodes, 9 cycles, 21 transactions; final checks pass (including final `state_root_equality`), but **checkpoint_convergence fails**: `checkpoint 1: state_root_equality: height 29: N0 root 92d2042c0248 != N1 root 32c0543c0726`; 1 failure | 124.1 s | 1 | [SAN-014-linux-sansoak-direct.log](docs/devnet-evidence/SAN-014-linux-sansoak-direct.log) |
| `CGO_ENABLED=1 go run ./cmd/sansoak --short --nodes 3 --duration 30s --interval 2s --settle 15s ...` | 3 nodes, 7 cycles, 18 transactions; **final `state_root_equality` fails at height 28** (`N0 a661e3566ab8 != N1 285beb1d5da1`); `activity_coverage` fails because 7 cycles cannot cover all 8 categories (short-run configuration artifact); finality spread 1 | 116.2 s | 1 | [SAN-014-linux-soak3-failure.log](docs/devnet-evidence/SAN-014-linux-soak3-failure.log) |
| `CGO_ENABLED=1 go test -race ./internal/netnode ./internal/ledger ./internal/api ./internal/sdk -count=1` | all 4 packages pass, no race reports (netnode 12.271 s, ledger 1.192 s, api 1.210 s, sdk 1.057 s) | package times in log | 0 | [SAN-014-linux-race-lmdb.log](docs/devnet-evidence/SAN-014-linux-race-lmdb.log) |
| `CGO_ENABLED=1 go test -tags lmdb ./internal/ledger/... -count=1` | `internal/ledger` pass 2.792 s; `internal/ledger/store` pass 0.007 s (includes process-kill/crash/schema tests) | package times in log | 0 | [SAN-014-linux-race-lmdb.log](docs/devnet-evidence/SAN-014-linux-race-lmdb.log) |
| `python -m pytest -ra -o addopts= --tb=short` (alternate ports) | **113 passed**, 0 failed/skipped | 116.92 s | 0 | [SAN-014-pytest-linux.log](docs/devnet-evidence/SAN-014-pytest-linux.log) |

Earlier Linux evidence retained from prior tasks includes the 3-node E2E
(6/6), 5-node soak, 10-node quick acceptance, and SAN-012 targeted recovery/race
runs (`docs/devnet-evidence/SAN-011-*`, `SAN-012-*`). The strict acceptance
failure is reproducible on the final tested commit and is the same transient
multi-validator fork/convergence issue observed at checkpoint 2 / height 40 in
the first strict run on `51708c8`.

### Evidence consistency notes

- Every command above has a matching log and exit code; no required failure was
  converted to PASS. `--quick` SKIPs are marked SKIP, not PASS.
- The final strict Linux report's console/JSON verdict and exit code are
  consistent: `RESULT: FAIL`, exit 1, caused by the `sansoak soak` check.
- The Linux 3-node 30-second soak's `activity_coverage` failure is due to the
  run duration producing only 7 cycles for 8 required categories; the
  independent final state-root failure is the actionable blocker.
- Windows 10-node smoke evidence was produced on `51708c8`; the only later code
  change is bounded per-peer gossip timeout plus one retry in
  `internal/netnode/node_sync.go` and `node_consensus.go` (unit test log
  [SAN-014-netnode-retry-test.log](docs/devnet-evidence/SAN-014-netnode-retry-test.log)).
  The later Windows quick acceptance, parity, and Linux suites ran on `9cb064c`.

## 4. Original Seven Findings - Resolution Links

| Original finding | Root task | Fix summary | Regression test(s) | Evidence |
|---|---|---|---|---|
| 1. False PASS reporting / unreliable exit codes | SAN-002 | Single verdict used for console, JSON and exit; timeout/panic/missing-status handling; strict SKIP; separate soak failure reporting | `TestReportStrictRenderAgreesWithExitCode`, `TestReportBlockedIsNeverAcceptable`, `TestEmptyReportIsNotPass`, `TestRunCheckRecoversPanicAsFailure`, `TestRunCheckRejectsMissingStatus`, `TestRunCommandOutcomes`, `TestSoakIsReportedAsSeparateCheck` | `docs/devnet-evidence/SAN-002-devnetcheck-quick.log` |
| 2. Long-run operation selection starvation | SAN-003 | Replaced modulo-LCG with deterministic SplitMix64 + seeded per-round category permutation; fixed `--short --duration` precedence; per-category eligibility/outcome accounting | `TestSchedulerFixedSeedIsReproducible`, `TestSchedulerCoversEveryEnabledCategoryEachRound`, `TestSchedulerMultipleSeedsVaryOrderAndPreserveCoverage`, `TestSchedulerShortAndLongEnabledSets`, `TestDeterministicRNGIsNotPeriodicForSmallModuli`, `TestShortDurationFlagIsNotOverridden` | `docs/devnet-evidence/SAN-003-scheduler-tests.log`, `SAN-003-soak-short.log` |
| 3. SANVM `print()`/statement-call stack corruption | SAN-004 | Compilers emit `POP` after high-level `PRINT` and statement-level `CALL_FUNC`/`woof`; Go/Python matching; assembly/VM opcode semantics unchanged | `TestPrintDoesNotCorruptAssignmentDestination`, `TestPrintConsecutiveCallsAndConsecutiveEvents`, `TestPrintNestedCallsLocalAndGlobalState`, `TestPrintReturnValueAndStandaloneExpression`, `TestWoofStatementDoesNotLeakReturnValue`, Python `test_print_*` / `test_woof_*` | `docs/devnet-evidence/SAN-004-*.log`, `SAN-004-parity-programs.log` |
| 4. SANRC721 transfer return/receipt result | SAN-005 | Confirmed contract logic; fixed by SAN-004 compiler fix; receipts now expose optional `return_value` for contract calls; direct/on-chain and failed-transfer checks | `TestSANRC721TransferFromReturnsSuccessAndUpdatesStateOnce`, `TestSANRC721TransferFromApprovedOperator`, `TestSANRC721FailedTransfersReturnZeroAndLeaveState`, `TestSANRC721OnChainReceiptAndReturnValue`, Python on-chain/direct SANRC721 tests | `docs/devnet-evidence/SAN-005-*.log` |
| 5. Contract identifier boundary parity | SAN-006 | Upper bound is `2^256-1`, UTF-8 byte comparison in both VMs; existing named IDs preserved verbatim | `TestContractIDBoundaryTable`, `TestContractIDDeployBoundaryAndRawKeyPreservation`, `TestContractIDBoundaryGoPythonParity`, Python boundary tests | `docs/devnet-evidence/SAN-006-*.log` |
| 6. Linux insufficient-balance stake failure | SAN-008 | Setup waited only for seed's view of balance; `waitStakeReady` now waits for target node height and delivered balance; wait for all nodes to expose contracts | `TestWaitStakeReadyRequiresNodeBalanceAndHeight`, `TestWaitStakeReadyTimesOutForUnfundedWallet`, `TestStakeDepositValidAndInsufficientFunds` | `docs/devnet-evidence/SAN-008-baseline-wsl.log`, `SAN-008-wsl-stake-setup.log`, `SAN-008-tests.log` |
| 7. Windows Python permission test | SAN-010 | POSIX mode assertion replaced with platform-appropriate Windows DACL allow-list + denied-read check; POSIX keeps exact `0600`/denied check; key directory handling cleaned up | `tests/smoke_p2.py` ACL/deny assertions, Windows/Linux permission runs | `docs/devnet-evidence/SAN-010-smoke-p2-windows.log`, `SAN-010-smoke-p2-linux.log` |

Additional roadmap work beyond the seven findings:
SAN-007 differential regression (18,500 generated cases per seed, zero
unexplained mismatches), SAN-009 mixed workload/accounting invariant coverage,
SAN-011 Windows/Linux network matrix, SAN-012 persistence/restart/recovery, and
SAN-013 soak/resource observability. SAN-013 full-duration acceptance remains
blocked.

## 5. Compatibility Assessment

No existing chain data was modified. Because no public network has launched,
the following are documented pre-launch, consensus-visible changes that require
operator acknowledgement before launch (and a migration/replay plan if any
prior chain data is ever promoted):

1. **Compiler output (SAN-004):** high-level `PRINT` and statement `woof`
   calls now emit `POP`, adding 1 gas per such statement. Existing stored
   assembly bytecode remains compatible. Re-compiling historical `pena_code`
   deploy blocks containing print/statement calls would produce different
   bytecode than before; no public chain exists here.
2. **Contract IDs (SAN-006):** both VMs enforce `2^256-1` and UTF-8 byte length;
   Go now rejects the previously accepted exact `2^256` identifier. Existing
   valid ASCII/named IDs remain accepted and stored without normalization.
3. **Python VM storage keys (SAN-007):** Python dict keys are canonicalized to
   strings like Go, eliminating numeric-vs-string key/order state-root
   divergence. Historical Python states with int-keyed nested dicts require
   replay/verification before migration.
4. **Receipts (SAN-005):** contract-run receipts gain optional `return_value`;
   receipts are not included in block hashes or state roots and existing API
   consumers remain compatible.
5. **Networking/tooling:** mempool anti-entropy queries all known peers (bounded
   and deduped); block/tx gossip fan-out is concurrent with bounded timeout and
   one retry; health responses include `public_key`; harness ports are
   allocated under a lock with identity checks. No consensus rule, wire
   encoding, or state-root algorithm was changed by these reliability/tooling
   changes.

## 6. Unresolved Risks and Blockers

1. **Full-duration soak not executed (G7 BLOCKED).** Required commands remain:
   - `go run ./cmd/sansoak --nodes 10 --duration 2h --interval 3s --json --report soak-2h-report.json`
   - `go run ./cmd/sansoak --nodes 10 --duration 24h --interval 3s --json --report soak-24h-report.json`
   Shorter runs are not substitutes, and the 2h/24h runs must include controlled
   restart/catch-up and checkpoint convergence on agreed hardware/budgets.
2. **Linux/WSL transient fork / same-height state-root mismatch (G5 FAIL).**
   Final strict acceptance fails `sansoak soak` on `checkpoint_convergence`
   (latest direct run: checkpoint 1, height 29, N0 vs N1 different roots); a
   3-node 30s run also failed final `state_root_equality` at height 28. The
   Windows 10-node/10-node quick paths converge, and the gossip retry reduced
   but did not eliminate the Linux issue. This needs a root-cause fix and
   repeated Linux convergence soaks before public devnet approval.
3. **Mixed-OS network matrix blocked (G4).** WSL2 NAT/firewall blocks
   WSL->Windows inbound gRPC on the test ports; the mixed-OS attempt is recorded
   as BLOCKED, not PASS.
4. **Native Windows LMDB/cgo unavailable.** No gcc on this host; LMDB crash and
   race evidence comes from WSL2 Linux. This is a platform limitation recorded
   explicitly.
5. **Historical ~18.5k stored parity corpus absent.** The in-repo generator was
   run for 18,500 cases on seeds 1-3 with zero unexplained mismatches; the
   missing historical file is not claimed as executed. The documented
   `DICT_KEYS` insertion-vs-sort whitelist remains intentional.
6. **Pre-existing operational gates not satisfied here:** independent external
   security audit, confirmed CI green on the target commit, VPS-style
   backup/restore execution, public topology deployment, dashboards/alerts,
   release tagging/checksummed binaries, and multi-host rolling-upgrade
   exercise remain outside or unverified by this acceptance package. Public
   exposure still requires operator approval and a separate security/threat-model
   assessment.

## 7. GO / NO-GO Recommendation

**NO-GO for public devnet at this time.** Do not launch. Re-open the decision
only after:

- Linux/WSL multi-validator checkpoint and final state-root convergence passes
  repeatedly (including strict acceptance and a 10-node short soak);
- the required 2h and 24h 10-node soaks complete with zero unexpected crashes,
  invariant failures, finalized-state mismatches or unexplained stalls;
- mixed-OS networking is either validated in a firewall-permitting environment
  or formally waived by the operator;
- the operator explicitly accepts/approves the documented pre-launch
  compatibility changes and completes the separate security/ops gates.

SAN-014 itself is **FAIL / NO-GO** for release recommendation, with the
deliverables in this file and `DEVNET_RUNBOOK.md` complete and evidence linked.

## 8. Post-Report CI Follow-up (2026-12-22)

After the original SAN-014 evidence capture, the main-branch CI run exposed
three failures that were fixed in a follow-up commit:

- **gosec G303**: the devnet port cursor is now written atomically via
  `os.CreateTemp` + chmod 0600 + rename (`internal/devnet/devnet.go`).
- **ruff I001**: import order in `tools/pena_parity_driver.py` fixed.
- **Linux short-soak checkpoint convergence**: the round clock is now derived
  from the parent tip timestamp rather than each node's local first-seen time
  (Go + Python), vote locking prevents a validator from voting on a conflicting
  branch across heights, and the isolated devnet harness runs its anti-entropy
  peer-health loop every 2s (production default unchanged).

Re-verification on this follow-up change:

- WSL2 Linux two consecutive `sansoak --short --nodes 3` runs: 0 failures
  each (62 and 65 cycles; 7 and 8 checkpoint samples converged; final state
  roots equal, height/finality spread 0).
- WSL2 Linux `CGO_ENABLED=1 go run ./cmd/sandevnetcheck --strict`: **16/16
  checks PASS**, including `sansoak soak`, LMDB persistence and 10-node startup.
- WSL2 Linux `CGO_ENABLED=1 go run ./cmd/sandevnetcheck --quick`: **PASS**
  (14 PASS / 2 quick SKIPs); WSL2 Linux `go run ./cmd/sane2e`: **6/6 PASS**.
- Windows `go test ./... -count=1`, `go vet ./...`, `gofmt -l .`, gosec
  allowlist run, `ruff check .`, `mypy`, Python unit/asm/smoke tests and WSL
  race checks all pass.
- WSL2 Linux `-race ./internal/netnode ./internal/ledger ./internal/api
  ./internal/sdk` passes.

The recommendation remains **NO-GO** because SAN-013's required 2h/24h soaks
are still unexecuted (G7 BLOCKED), mixed-OS networking remains blocked by the
WSL2 firewall/NAT (G4 BLOCKED), and operator compatibility/security sign-off is
still required. The transient Linux checkpoint convergence blocker is now
resolved in repeated local evidence; it should still be re-confirmed in the
full-duration soak before launch.
