# SAN Network — Public Devnet Readiness Progress

Statuses: TODO, IN_PROGRESS, BLOCKED, PASS, FAIL. PASS requires evidence; a blocked task is not complete.

## SAN-001 — Inventory and reproducible baseline (P0)

- **Status:** PASS
- **Baseline commit:** `086cf636880a87b08b8d95907a9da61fd59e19c9` (branch `main`, clean tree apart from the untracked review/plan artifacts; `plan/` is now gitignored)
- **Environment:** Windows 11 Home 10.0.26300, AMD64, PowerShell 5.1; Go 1.26.0 windows/amd64 (`CGO_ENABLED=0`), Python 3.13.1, pytest 8.3.4, Ruff 0.16.2, mypy 2.3.1; no `gcc` (LMDB/cgo unavailable on this host).
- **Review artifacts:** `docs/SAN_NETWORK_TEST_RAPORU_TR.md` (supplied functional review, 22 Dec 2026), task plan (ignored under `plan/`).
- **Python VM entry points:** `SANVM/VM.py` (`SANVirtualMachine`), `SANVM/ContractManager.py`, `SANVM/pena_parser.py`, `SANVM/Storage.py`, `SANVM/gas.py`, `SANVM/OpCode.py`, `SANVM/asm.py`; executed through `app/`, `blockchain/`, `network/`, `tests/`.
- **Go VM entry points:** `internal/sanvm/vm.go`, `internal/sanvm/contracts.go`, `internal/sanvm/parser.go`, `internal/sanvm/asm.go`, `internal/sanvm/instructions.go`, `internal/sanvm/gas.go`, `internal/sanvm/storage.go`.
- **Standard contracts:** `PENA/examples/SANRC20/SANRC20.pena`, `PENA/examples/SANRC721/SANRC721.pena`, `PENA/examples/AMM/AMM.pena`.
- **Acceptance harness:** `cmd/sandevnetcheck/main.go` (15 checks, JSON/console report, exit code), `cmd/sane2e`, `cmd/sansoak` + `internal/soak`, `cmd/sanup` + `internal/devnet` (spawned 3/5/10-node topologies), `cmd/sanbench`, `cmd/sanbackup`.
- **Long-run scheduler:** `cmd/sansoak/activity.go` (`soakState.tick`), `cmd/sansoak/state.go` (`randomInt`, `activityCheck`), `.github/workflows/nightly.yml`.
- **Stake setup / LMDB:** `cmd/sansoak/state.go` (`fundAndDeploy`, `depositStake`, `waitBalance`), `internal/ledger/store/lmdb.go` (`-tags lmdb`, cgo), `internal/ledger/lmdb_crash_test.go`.
- **Test configuration:** Go `go test ./... -count=1`; Python `python -m pytest -ra -o addopts= --tb=short` (default `testpaths=["tests"]`, 100 tests, `smoke`/`e2e` marked slow); differential fuzzer `internal/parity/differential_fuzz_test.go` default 128 cases, seed `SAN_PARITY_SEED` default `1`, case count `SAN_PARITY_CASES`; soak seed `--seed` default `1`, short duration 70s, interval 700ms, default duration 24h / interval 3s.
- **Baseline commands and exit codes:**
  - `go test ./... -count=1` → exit **0**, all packages passed (Go 1.26.0, Windows).
  - `python -m pytest -ra -o addopts= --tb=short` → exit **1**, **98 passed / 2 failed**:
    1. `tests/smoke_p2.py`: `key file is 0600 :: 0o666` on Windows (finding 6 / SAN-010).
    2. `tests/e2e_network.py`: `restarted node synced to the network tip` failed (observed flake; re-run in isolated environment required for SAN-011/012).
  - `gcc` absent → LMDB/cgo checks are **BLOCKED** on this Windows host and will be recorded as SKIP by strict acceptance; Linux/WSL execution is required for LMDB evidence.
- **Finding → source map (following the roadmap split):**
  - SAN-002 false PASS reporting: `cmd/sandevnetcheck/main.go:106` (render verdict), `:216` (exit code uses strict), `:750` (10-node equality allows height gap and ignores non-tip roots/hashes), `internal/devnet/devnet.go:322` (port probe race / no network identity), `cmd/sanup/state.go:280` (health probe does not bind to expected process/network).
  - SAN-003 long-run operation selection: `cmd/sansoak/activity.go:58` (actions + index), `cmd/sansoak/state.go:550` (`randomInt` LCG), `cmd/sansoak/state.go:502` (activity counter), `cmd/sansoak/main.go:68` (`--short` overrides `--duration` because durationSet is scanned before Parse), `.github/workflows/nightly.yml:34`.
  - SAN-004 print destination corruption: `internal/sanvm/vm.go:477` (`printTop` leaves value on stack), `SANVM/VM.py:259` (`print_top` leaves value), compiler emissions `internal/sanvm/parser.go:548` / `SANVM/pena_parser.py:412`; `internal/sanvm/parser.go:490` sets destination before evaluating RHS.
  - SAN-005 SANRC721 transfer return: `PENA/examples/SANRC721/SANRC721.pena:107-149` (`_transfer` prints then returns 1; `transferFrom` assigns the call result), receipt path `internal/netnode/node_state.go:1015` (receipt has `success` and logs, not numeric return value).
  - SAN-006 contract identifier boundary: `internal/sanvm/contracts.go:33` (`trimmed <= max256`, accepts `2^256`), `SANVM/ContractManager.py:31` (`trimmed_value < max_256_str`, rejects `2^256`); both define max256 as `2^256`, not `2^256-1`.
  - SAN-007 differential VM regression: `internal/parity/differential_fuzz_test.go`, `internal/parity/sanvm_test.go`, `tools/parity_fixtures.py`, `internal/parity/testdata/foundation.json` (15 programs, 10 contracts, 4 limits, 10 errors, 3 asm; the historical ~18.5k-case corpus is **not present** in the repository and must be reported as missing, not executed).
  - SAN-008 Linux insufficient-balance stake failure: `cmd/sansoak/state.go:189` waits only for the seed's view of the funded balance before submitting stake through `nodes[1]` (`depositStake` at `:195`, `:336`); `cmd/sandevnetcheck/main.go:471` reports shared setup failure under both `state-root convergence` and `memory bounds`.
  - SAN-009 mixed workload: `cmd/sansoak/activity.go` enabled actions, `cmd/sansoak/state.go:502` aggregate counter; no per-category attempted/succeeded/rejected accounting yet.
  - SAN-010 Windows Python permission test: `tests/smoke_p2.py:51` (`os.stat(path).st_mode & 0o777`), `NodeIdentity.save` in `blockchain/identity.py` (POSIX `chmod` semantics).
- **Reproduction commands for all findings:** Go/Python VM print repro via a small PENA contract (`f(){print("ready"); return 7} g(){x=f(); return x}`), `sansoak --nodes 5 --duration 120s --interval 1s`, `sandevnetcheck --strict`, direct `ContractManager` deploy with decimal ID `2^256` and `2^256-1`, and `python tests/smoke_p2.py` on Windows.
- **Remaining risks / blockers:** LMDB/cgo unavailable on this Windows host (no gcc); Linux/WSL evidence for SAN-008/SAN-012/SAN-013 must be collected separately. The reported historical ~18.5k-case parity corpus is absent; only the in-repo differential generator and golden fixtures can be executed. Existing chain data untouched.

## SAN-002 — Fix false PASS reporting (P0)

- **Status:** PASS
- **Baseline commit / tested commit:** `eacf4a7` / same working tree (committed below)
- **Root cause:**
  - `report.render` computed the verdict with `ok(false)` while `run` returned `exitCode(report, *strict)`, so `--strict` with a SKIP printed `RESULT: PASS` and exited 1 (review finding 4a).
  - `runCommand` had no timeout and `exec.Command.Run` errors were not distinguished from hangs; a hung child could stall the run indefinitely.
  - A panicking check could abort the whole process without a machine-readable result.
  - `checkLMDBPersistence` treated skipped/missing required LMDB sub-runs as PASS details.
  - `sane2eResult` trusted only exit code 0 and hardcoded `sane2e 6/6` without checking the actual summary.
  - JSON output had no aggregate verdict/exit-code fields, so it could disagree with console output.
  - `report.ok` accepted an empty result list.
- **Changed files:** `cmd/sandevnetcheck/main.go`, `cmd/sandevnetcheck/main_test.go`.
- **Regression tests:** `TestReportStrictRenderAgreesWithExitCode`, `TestReportBlockedIsNeverAcceptable`, `TestEmptyReportIsNotPass`, `TestRunCheckRecoversPanicAsFailure`, `TestRunCheckRejectsMissingStatus`, `TestRunCommandOutcomes` (success, nonzero exit, timeout, missing-binary exception via helper subprocess), existing report format/skip tests updated for strict-aware render.
- **Commands and exit codes:**
  - `go test ./cmd/sandevnetcheck -count=1 -v` → exit **0** (14 tests pass).
  - `go run ./cmd/sandevnetcheck --quick` → exit **0**, 14 PASS + 1 SKIP (`--quick` LMDB), `RESULT: PASS`.
- **Actual results / evidence paths:** `cmd/sandevnetcheck` self-tests above; quick acceptance log captured in this session (`san002_quick.log`). Statuses are now PASS/FAIL/SKIP/BLOCKED; BLOCKED and FAIL are never acceptable, `--strict` also rejects SKIP, and render/JSON/exit code derive from the same `verdict` decision. Command timeout is 30 minutes default.
- **Compatibility impact:** none to consensus/storage/ABI; acceptance tooling only. Non-quick Windows runs now report `[BLOCKED] LMDB persistence` and `RESULT: FAIL`/exit 1 when gcc is absent instead of a false PASS.
- **Remaining risks / blockers:** The 10-node convergence criterion, concurrent port allocation and health identity checks from review finding 4b/4c are tracked under SAN-011.
- **Next task:** SAN-003.

## SAN-003 — Repair long-run operation selection (P0)

- **Status:** PASS
- **Baseline commit / tested commit:** `560e1be` / working tree below
- **Root cause:** `soakState.randomInt` used `(1103515245*x+12345) mod max`. Since `1103515245` is divisible by both 5 and 7, `intn(5)` always returned 0 (transfer) and `intn(7)` always returned 4 (read) from the third cycle onward; the same LCG also always returned 0 for node selection with 3 nodes. `--short` checked `flags.Visit` before `flags.Parse`, so an explicit `--duration` was always overwritten by 70s. `activityCheck` counted only aggregate accepted/errored, could not detect missing categories, and treated ineligible no-ops as accepted activities.
- **Changed files:** `cmd/sansoak/activity.go`, `cmd/sansoak/main.go`, `cmd/sansoak/state.go`, new `cmd/sansoak/scheduler.go`, new `cmd/sansoak/scheduler_test.go`.
- **Fix:** replaced the LCG with a deterministic SplitMix64 generator with unbiased `intn`; added a round-based seeded-permutation scheduler that selects every enabled category exactly once per round (short mode enables 5 categories, long mode 7, RPC mode read-only); every tick logs seed/cycle/round/operation/eligibility/outcome/detail and updates per-category `selected/eligible/succeeded/rejected/ineligible` counters; added `activity_coverage` check requiring at least one success for every enabled category and `activity_submitted` keeps the failure-rate check while excluding legitimate ineligibility; fixed `flagWasSet` after `Parse` and `resolveMode` so `--short --duration` honors the explicit duration; `send` now treats a transaction `rejected` response as an error.
- **Regression tests:** `TestSchedulerFixedSeedIsReproducible`, `TestSchedulerCoversEveryEnabledCategoryEachRound`, `TestSchedulerMultipleSeedsVaryOrderAndPreserveCoverage`, `TestSchedulerShortAndLongEnabledSets`, `TestDeterministicRNGIsNotPeriodicForSmallModuli`, `TestShortDurationFlagIsNotOverridden`, `TestActivityCoverageFailsWhenRequiredCategoryNeverSucceeds`, `TestActivitySubmittedFailsOnHighErrorRate`.
- **Commands and exit codes:**
  - `go test ./cmd/sansoak -count=1 -v` → exit **0** (8 tests pass).
  - `go run ./cmd/sansoak --short --nodes 3 --duration 20s --interval 1s --data-dir <temp> --report <temp>/report.json` → exit **0**, 18 cycles in 38.1s (explicit 20s duration honored; no 70s override), all 5 short-mode categories succeeded, `activity_submitted` 14/15 accepted (3 ineligible), `activity_coverage` PASS with per-category counts and seed=1.
- **Actual results / evidence paths:** soak log captured in this session (`san003_soak.log`); report JSON written under the disposable temp dir; per-tick lines show seed=1, round, operation, eligibility, outcome and detail. Multiple-seed unit test covers seeds 1..20 over 5 rounds.
- **Compatibility impact:** none to consensus randomness or transaction semantics; soak tooling only. Production CLC consensus untouched.
- **Remaining risks / blockers:** first activity round can observe a just-deployed contract as missing on a not-yet-synced joiner (setup sync issue owned by SAN-008). Long-mode governance expiry branch after withdrawal is unchanged and must be exercised in the long soak (SAN-013).
- **Next task:** SAN-004.
