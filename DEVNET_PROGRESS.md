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

## SAN-004 — Fix SANVM print() destination corruption (P0)

- **Status:** PASS
- **Baseline commit / tested commit:** `653d508` / working tree below
- **Reproduction (baseline):** Go `TestPrintDoesNotCorruptAssignmentDestination` failed with `g() = 0, want 7`; Python equivalents failed `assert 0 == 7` and `assert vm.stack == []` for top-level print; logs recorded in `docs/devnet-evidence/SAN-004-*-before.log`.
- **Root cause:** the high-level PENA compilers (`internal/sanvm/parser.go:548` and `SANVM/pena_parser.py:412`) emitted only `PRINT` for a print statement, and `PRINT` is a peek/log opcode that leaves its operand on the stack. When a function called inside an assignment printed before returning, the leaked value sat between the pre-pushed assignment target and the returned value, so `SET` popped the print text as the destination key (`{"ready": 7}`) and the intended key remained on the stack. The same stack leak existed for a `woof` call used as a statement (`CALL_FUNC` result never discarded). The VM opcode/assembly semantics were intentionally left unchanged for bytecode/assembly compatibility.
- **Fix:** high-level compilers now emit `POP` after `PRINT` (print statements) and after statement-level `CALL_FUNC` (`woof`), for both Go and Python. `internal/parity/testdata/foundation.json` `sanvm_programs` regenerated from the Python reference (only this section updated; random-key fixtures in `address`/`identity`/`transaction` were preserved from the prior fixture). `internal/parity/sanvm_test.go` now executes the Go-compiled bytecode rather than the fixture bytecode so stack/logs/gas are verified against the changed compiler output.
- **Changed files:** `internal/sanvm/parser.go`, `SANVM/pena_parser.py`, `internal/sanvm/print_regression_test.go` (new), `tests/test_units.py`, `internal/parity/testdata/foundation.json`, `internal/parity/sanvm_test.go`.
- **Regression tests:** Go `TestPrintDoesNotCorruptAssignmentDestination`, `TestPrintConsecutiveCallsAndConsecutiveEvents`, `TestPrintNestedCallsLocalAndGlobalState`, `TestPrintReturnValueAndStandaloneExpression`, `TestWoofStatementDoesNotLeakReturnValue`, `TestPrintDirectVMStackHasNoResidualValue`; Python equivalents in `tests/test_units.py` (`test_print_*`, `test_woof_statement_does_not_leak_return_value`, `test_top_level_print_leaves_no_stack_residue`).
- **Commands and exit codes:**
  - Baseline: `go test ./internal/sanvm -run 'TestPrint|TestWoof'` → exit **1**; `pytest tests/test_units.py -k 'print or woof'` → exit **1** (5 failures).
  - After fix: same Go command → exit **0** (6 pass); same pytest selection → exit **0** (18 pass, includes existing print/parser tests); `go test ./internal/parity ./internal/sanvm -count=1` → exit **0**; `pytest tests/test_asm.py -q` → exit **0** (23 pass).
- **Actual results / evidence paths:** pre/post logs copied to `docs/devnet-evidence/SAN-004-*.log`; `TestSANVMPrograms` now executes Go bytecode and passes with updated golden compiler output. High-level print gas increases by 1 (`POP` cost) per print; VM opcode gas/log/stack behavior for hand-written assembly is unchanged. Contract ABI unchanged (`transferFrom` return value is fixed as a consequence; covered in SAN-005).
- **Compatibility impact / consensus note:** this is a compiler output change for newly compiled PENA containing print/statement calls (`POP` added, gas +1 per statement). Old stored assembly bytecode remains compatible. Re-executing historical blocks that contain `pena_code` deploys of print-using contracts would compile differently than before, so this must be treated as an intentional consensus-visible fix for a pre-launch devnet; it is documented here and in `DEVNET_FINAL_REPORT.md` (SAN-014). Existing chain data files were not modified, and no migration was applied.
- **Remaining risks / blockers:** historical replay equivalence for pre-fix print-using deployments requires a versioned compiler/VM decision if an already-public network existed; none is launched. `tools/parity_fixtures.py` still emits random keys in unrelated sections, so fixture refresh was applied narrowly.
- **Next task:** SAN-005.

## SAN-005 — Fix SANRC721 transfer return semantics (P0)

- **Status:** PASS
- **Baseline commit / tested commit:** `d21eb68` / working tree below
- **Reproduction and root cause:** direct analysis of `PENA/examples/SANRC721/SANRC721.pena:107-149` showed the contract logic itself was correct (`_transfer` returns 1 after printing `TRANSFER_OK`, `transferFrom` assigns `result = _transfer(...)` and returns it). The observed `0` return and unchanged preview were caused by the SAN-004 compiler stack leak (`print` left `"TRANSFER_OK..."` above the return value); after SAN-004, both Go and Python return 1 and persist the new owner. The on-chain receipt additionally lacked the numeric call return value (`runTxExecution` discarded `CallContractFunction`'s result in Go and Python), which is why the review could only inspect receipt status/logs.
- **Changed files:** `internal/netnode/node_state.go`, `network/Node.py` (preserve and expose `return_value` in contract-run receipts), `internal/sanvm/sanrc721_test.go` (new direct VM tests), `internal/netnode/sanrc721_receipt_test.go` (new on-chain test), `tests/test_units.py` (Python direct and on-chain tests).
- **Regression tests:**
  - Go direct VM: `TestSANRC721TransferFromReturnsSuccessAndUpdatesStateOnce`, `TestSANRC721TransferFromApprovedOperator` (per-token approve and setApprovalForAll operator paths), `TestSANRC721FailedTransfersReturnZeroAndLeaveState` (unauthorized, nonexistent token, empty recipient).
  - Python direct VM: `test_sanrc721_transfer_from_returns_success_and_updates_state_once`, `test_sanrc721_approved_operator_and_operator_for_all`, `test_sanrc721_failed_transfers_return_zero_and_leave_state`.
  - On-chain Go: `TestSANRC721OnChainReceiptAndReturnValue` (receipt status/success, `return_value`, event log, owner/balances/approval via queries, failed transfer result 0 and no state change).
  - On-chain Python: `test_sanrc721_python_onchain_receipt_return_value_and_state` (same successful and unauthorized transfer receipt/state assertions).
- **Commands and exit codes:**
  - `go test ./internal/sanvm -run TestSANRC721 -count=1` → exit **0**; `pytest tests/test_units.py -k sanrc721` → exit **0**.
  - `go test ./internal/netnode -run TestSANRC721OnChainReceiptAndReturnValue -count=1` → exit **0**; `pytest tests/test_units.py -k sanrc721_python_onchain -q` → exit **0**.
  - Regression: `go test ./internal/netnode ./internal/sanvm ./internal/api ./internal/parity -count=1` → exit **0**; `pytest tests/test_units.py tests/test_asm.py -q` → exit **0** (92 tests).
- **Actual results / evidence paths:** `docs/devnet-evidence/SAN-005-*.log` (direct Go/Python, on-chain Go/Python, regression logs). Successful transfer returns 1 in both VMs and on-chain; state changes exactly once; unauthorized/nonexistent/invalid-recipient return 0 with the contract's specified events and no unintended state change (failed calls are contract-level failures, not REVERT-style rollbacks, matching existing SANRC721 error contract).
- **Compatibility impact:** receipt schema gains an optional `return_value` field for contract `run` receipts (absent for transfer/raw-bytecode/deploy/failed receipts); persisted receipt bytes change for new blocks only and receipts are not part of block hashes/state roots. Existing APIs remain backward compatible; contract ABI unchanged.
- **Remaining risks / blockers:** explicit cross-VM differential comparison of contract calls is added in SAN-007. Old SANRC721 deployments compiled before SAN-004 remain affected unless redeployed.
- **Next task:** SAN-006.

## SAN-006 — Contract identifier boundary parity (P0)

- **Status:** PASS
- **Baseline commit / tested commit:** `d1499f3` / working tree below
- **Root cause:** both validators defined the boundary string as `2^256` (…639936); Go used `trimmed <= max256` (acceptance of `2^256`) while Python used `trimmed < max256` (rejection). The correct unsigned 256-bit maximum is `2^256 - 1` (…639935). Python also measured `len(str)` in Unicode code points while Go measured UTF-8 byte length, so non-ASCII identifiers could diverge at the length boundary.
- **Function/ABI analysis:** contract IDs are opaque string keys in `Storage.Contracts` (existing valid IDs include `token`, `kv`, `sanrc20`, `sanrc721`, `hello_contract`), not strictly decimal numbers, so enforcing decimal-only syntax would break existing valid IDs. The chosen consensus rule preserves existing valid strings, fixes the upper bound to `2^256-1`, trims leading ASCII `0` only for the range check without altering the stored key, and compares UTF-8 bytes in both implementations (Python now encodes to UTF-8; Go already compares bytes). Decimal-only validation remains an alternative that would require explicit approval because it is breaking.
- **Changed files:** `internal/sanvm/contracts.go`, `SANVM/ContractManager.py`, `internal/sanvm/contracts_id_test.go` (new), `internal/parity/contract_id_parity_test.go` (new), `tests/test_units.py`.
- **Regression tests:** Go `TestContractIDBoundaryTable` (empty/zero/leading zeros/legacy names/77–78 digits/max/max+1/max+2/leading-zero overflow/UTF-8 byte boundary), `TestContractIDDeployBoundaryAndRawKeyPreservation`; Python `test_contract_id_boundary_matches_256_bit_limit`, `test_contract_deploy_boundary_and_raw_key_preservation`; cross-VM `TestContractIDBoundaryGoPythonParity` compares accept/reject decisions and canonical bytes for all cases by invoking the Python reference.
- **Commands and exit codes:**
  - `go test ./internal/sanvm -run TestContractID -count=1 -v` → exit **0** (18 subtests/tests).
  - `pytest tests/test_units.py -k 'contract_id_boundary or contract_deploy_boundary' -q` → exit **0**.
  - `go test ./internal/parity -run TestContractIDBoundaryGoPythonParity -count=1 -v` → exit **0** (15 parity cases incl. unicode and canonical bytes).
- **Actual results / evidence paths:** logs copied to `docs/devnet-evidence/SAN-006-*.log`; `2^256-1` accepted by both, `2^256` and `2^256+1` rejected by both, legacy named IDs accepted and stored verbatim (no truncation/normalization); canonical bytes identical for all accepted cases.
- **Compatibility impact:** Go now rejects the single identifier exactly equal to `2^256` that it previously accepted (aligning with Python); IDs that were valid in Python but had 78 UTF-8 bytes via multibyte characters are now rejected consistently with Go. No previously valid ASCII identifiers are rejected and stored keys are unchanged.
- **Remaining risks / blockers:** if the protocol later specifies decimal-only contract IDs (rejecting names like `sanrc721`), that is a breaking migration requiring approval; documented here.
- **Next task:** SAN-007.

## SAN-007 — Full differential VM regression (P0)

- **Status:** PASS
- **Baseline commit / tested commit:** `f871d4e` / working tree below
- **Corpus inventory:** repository contains `internal/parity/testdata/foundation.json` (15 SANVM programs, 10 contracts, 4 limits, 10 errors, 3 asm) and the deterministic differential generator `internal/parity/differential_fuzz_test.go` (default 128 cases). The historical ~18.5k-case *stored* corpus is **not present** in the repository, so it cannot be claimed as a supplied corpus; instead the generator was run with `SAN_PARITY_CASES=18500` for seeds 1, 2 and 3 (actual generated counts 18,500 each).
- **New mismatch discovered during differential testing:** Python contract storage kept numeric dict keys as Python `int` (e.g., SANRC721 `owner_of[10]`/`owner_of[2]`), while Go normalized all dict keys to canonical strings (`"10"`, `"2"`). `canonical.dumps` sorted Python int keys numerically (`1,2,10`) but Go sorted strings lexicographically (`1,10,2`), producing different canonical storage bytes and different state roots for the same contract execution. Fixed in `SANVM/Storage.py` (`storage_key` mirrors Go `StorageKey` including bool/None/float handling) and used it in `SANVM/VM.py` `DICT_SET`, `DICT_GET`, `DEFINE_FUNC` and `CALL_FUNC`.
- **Changed files:** `internal/parity/pena_regression_test.go` (new PENA/contract differential suite), `tools/pena_parity_driver.py` (new Python reference driver), `SANVM/Storage.py`, `SANVM/VM.py`, `tests/test_units.py`.
- **New cases added:** high-level PENA programs (`print_assignment`, `woof_print_nested`, `collections_and_loops`, `nested_return_propagation`); contract scenarios (`print_assignment`, `woof_print_nested`, `error_rollback`, `sanrc20`, `sanrc721` with token IDs 1/2/10 success/failure paths, `amm` init/liquidity/swap/remove). Each compares compiled bytecode, return values, errors, logs/events, storage, gas used, and state root (computed with `ledger.StateRoot`/`blockchain.merkle.state_root` over identical empty account state and contract storage), with raw canonical bytes preserved end-to-end (no re-marshal normalization).
- **Commands and exit codes:**
  - `go test ./internal/parity -count=1` → exit **0** (default fuzzer + golden fixtures + SAN-006 id parity + new PENA/contract differential suite).
  - `SAN_PARITY_CASES=18500 SAN_PARITY_SEED=1 go test ./internal/parity -run '^TestDifferentialFuzzGoPythonVM$' -count=1 -v -timeout 30m` → exit **0**, `18500 case(s), 0 mismatch(es), 1387 DICT_KEYS case(s) (559 relaxed), seed 1`.
  - Seed 2 → exit **0**, `18500 case(s), 0 mismatch(es), 1384 DICT_KEYS (518 relaxed)`; seed 3 → exit **0**, `18500 case(s), 0 mismatch(es), 1397 DICT_KEYS (541 relaxed)`.
  - Regression: `go test ./... -count=1` → exit **0** (all packages); `pytest tests/test_units.py tests/test_asm.py -q` → exit **0** (95 tests).
- **Actual results / evidence paths:** `docs/devnet-evidence/SAN-007-*.log` (long parity seeds 1–3, PENA/contract differential raw, full Go and Python unit logs). Zero unexplained parity mismatches and zero regressions; only the documented `DICT_KEYS` insertion-order whitelist remains (Go sorted vs Python insertion, explicitly whitelisted with test `TestDictKeysOrderDeviationIsWhitelisted`).
- **Compatibility impact:** Python VM contract storage now stores dict keys as canonical strings, matching Go and canonical JSON; this is a consensus-visible fix for pre-launch devnet (state roots for contracts using numeric dict keys become identical across VMs). Existing string-keyed contracts are unaffected. Historical Python-generated states with int-keyed nested dicts should be replayed/verified as part of SAN-014 migration assessment.
- **Remaining risks / blockers:** the historical ~18.5k-case corpus file is missing and explicitly not claimed; generated 18.5k-case runs are a reproducible substitute for seeds 1–3. `DICT_KEYS` ordering deviation remains intentional and documented in `docs/chaos-limited-consensus.md`.
- **Next task:** SAN-008.

## SAN-008 — Diagnose Linux insufficient-balance stake failure (P0)

- **Status:** PASS
- **Baseline commit / tested commit:** `83ee555` / working tree below (tested on native Windows 11 and WSL2 Ubuntu-26.04 Linux, Go 1.26.0 linux/amd64, gcc 15.2.0)
- **Reproduction on baseline (WSL2 Linux):** `go run ./cmd/sansoak --short --nodes 3 --duration 15s --interval 1s` → exit **1**, exact error `sansoak: setup failed: stake N1: POST /transaction failed: {'detail': 'insufficient balance'}` (log `docs/devnet-evidence/SAN-008-baseline-wsl.log`). Root cause confirmed: `fundAndDeploy` funded joiners and then waited only for the **seed's** view of N1's balance (`waitBalance(seed, ...)`), then immediately submitted the 100 SAN deposit through **N1**. N1 had not yet applied the funding block on its own node, so its mempool validation saw a 0 balance and rejected the transaction. This is a test-fixture/asynchronous-setup race, not a production staking rule defect; no balances or validation rules were changed.
- **Fix:** added `waitStakeReady` that polls the target node's own `/health` (status ok and height >= 1) and `/account/{address}` balance until the exact node that will submit the stake transaction sees the funded balance; used it for every funded joiner and again as an explicit precondition for the second-validator stake. `waitContract` now waits until every node advertises a deployed contract so the activity phase does not start before joiners sync contract deployments. Added explicit log of the stake submission result (`status`, `tx`, `block`) and raised activation timeout to 120s for slow CI/WSL hosts while keeping the real error when activation fails.
- **Separate acceptance reporting:** added a dedicated `sansoak soak` check to `cmd/sandevnetcheck`; setup failures are formatted as `setup failed: ...` and are no longer repeated by `state-root convergence` and `memory bounds` (those checks only include soak evidence when the soak check passed; the overall report still fails via the separate soak check).
- **Changed files:** `cmd/sansoak/state.go`, `cmd/sansoak/state_test.go` (new), `cmd/sandevnetcheck/main.go`, `cmd/sandevnetcheck/main_test.go`, `internal/netnode/stake_balance_test.go` (new).
- **Regression tests:** `TestWaitStakeReadyRequiresNodeBalanceAndHeight` (synthetic node reports height/balance separately; function must wait until both are ready), `TestWaitStakeReadyTimesOutForUnfundedWallet` (timeout includes observed height/balance/required units), `TestStakeDepositValidAndInsufficientFunds` (valid deposit is accepted without mutating balance before commit; unfunded deposit fails with `insufficient balance`, zero balance change and unchanged validator set), `TestSoakIsReportedAsSeparateCheck` and updated acceptance-format test for 16 checks.
- **Commands and exit codes:**
  - `go test ./cmd/sansoak ./cmd/sandevnetcheck ./internal/netnode -count=1` → exit **0** (all targeted tests pass).
  - WSL2 Linux repeated setup after fix: `go run ./cmd/sansoak --short --nodes 3 --duration 1s --interval 1s --keep --data-dir /tmp/san008log{1,2,3}` → setup succeeded 3/3 (stake N1 accepted, `status=pooled`, then active validator; devnet ready in ~70–77s each; logs `docs/devnet-evidence/SAN-008-wsl-stake-setup.log`).
  - Windows after fix: `sansoak --short --nodes 3 --duration 20s --interval 1s` → exit **0**, all 5 short-mode categories succeeded (see SAN-003 evidence).
  - Full WSL short run `--duration 50s --interval 2s --settle 20s` → setup succeeded and activity/coverage passed; the run failed only `chain_convergence - height spread 5 exceeds tolerance 3` (observed sync lag on slow WSL, tracked under SAN-011/SAN-012, not a staking failure; log `docs/devnet-evidence/SAN-008-wsl-full-soak.log`).
- **Actual results / evidence paths:** `docs/devnet-evidence/SAN-008-baseline-wsl.log`, `docs/devnet-evidence/SAN-008-wsl-stake-setup.log`, `docs/devnet-evidence/SAN-008-wsl-full-soak.log`, `docs/devnet-evidence/SAN-008-tests.log`. Valid stake setup passes repeatedly on Linux (WSL2) and Windows; intentionally insufficient funds still fails with `insufficient balance` and no balance/validator-set change.
- **Compatibility impact:** none to consensus/staking rules or production balances; test harness scheduling and acceptance reporting only. `sansoak` logs add selection/submission evidence lines.
- **Remaining risks / blockers:** slow WSL hosts can still show a transient height spread above the soak tolerance during a short run after activity; that is a network catch-up issue to investigate/verify in SAN-011/SAN-012, not a stake setup failure. Full Linux acceptance and 24h soak remain for later tasks.
- **Next task:** SAN-009.

## SAN-009 — Meaningful mixed-workload integration (P0)

- **Status:** PASS
- **Baseline commit / tested commit:** `3d3c153` / working tree below
- **Root cause of the gap:** the soak workload only exercised SAN transfers, SANRC20 transfer, KV write/read, stake, read, governance and churn. SANRC721 and AMM were not exercised at all, and activity accounting only recorded aggregate accepted/error counts plus selected categories; there was no submitted/receipt-verified/expected-rejected/unexpected-failed breakdown and no state-invariant verification for token ownership, balances or AMM reserves.
- **Changed files:** `cmd/sansoak/scheduler.go`, `cmd/sansoak/activity.go`, `cmd/sansoak/state.go`, `cmd/sansoak/scheduler_test.go`, new `cmd/sansoak/activity_test.go`, `cmd/sandevnetcheck/main.go` (soak gate now also requires `activity_submitted` and `activity_coverage` passed).
- **Workload expansion:** `deployContracts` now also deploys/initializes SANRC721 and AMM using the funded seed fixture. New enabled categories: `sanrc721_transfer` (mint + authorized transferFrom, verifying return 1, `TRANSFER_OK` event, ownerOf and balance conservation before/after), `sanrc721_rejected` (deliberate unauthorized transferFrom: verifies return 0, `NOT_AUTHORIZED` event, unchanged owner/balance; counted as expected rejection, not failure), `amm` (first addLiquidity 1000/1000, alternating add/remove liquidity ratio and LP-share checks, swap0For1 and swap1For0 with expected output formula, reserve updates and constant-product fee invariant). Existing transfer now always uses two distinct wallets; SANRC20 verifies return value, event and recipient balance +1; KV verifies receipt and get value; stake, governance, churn and read verify receipts/outcomes where applicable. Every transaction submission waits for and verifies its receipt before counting as succeeded (`waitReceipt`/`sendAndReceipt`).
- **Accounting:** per category stats now record `selected`, `eligible`, `submitted`, `verified`, `succeeded`, `expected_rejected`, `unexpected_failed`, `ineligible`, last outcome and detail; the coverage check fails if any enabled category has neither a verified success nor a verified expected rejection; high unexpected-failure rate still fails `activity_submitted`; RPC mode remains read-only.
- **Regression tests:** `TestAMMAmountOutMatchesSpecification`, `TestSchedulerShortAndLongEnabledSets` (8 short categories, 10 long categories), `TestSchedulerCoversEveryEnabledCategoryEachRound`, `TestSchedulerMultipleSeedsVaryOrderAndPreserveCoverage`, updated `TestActivityCoverageFailsWhenRequiredCategoryNeverSucceeds` (expected rejection satisfies coverage; unexpected failure does not).
- **Commands and exit codes:**
  - `go test ./cmd/sansoak -count=1 -v` → exit **0** (9 tests).
  - `go run ./cmd/sansoak --short --nodes 3 --duration 40s --interval 1s --data-dir <temp> --report <temp>/report.json` on Windows 11 → exit **0**, 40 cycles / 54 transactions in 65.1s; all 8 short categories exercised: transfer 5/5, sanrc20_transfer 5/5, sanrc721_transfer 5/5 (10 submitted txs), sanrc721_rejected 5 expected rejections / 5 verified (10 submitted txs, 0 unexpected failures), amm 5/5 (7 submitted txs), kv_set_get 5/5, stake 1/1 (4 legitimate short-mode ineligibles), read 5/5; `activity_submitted` 36/36 eligible accepted; `state_root_equality`, money conservation, mempool and resource checks all PASS; height spread 0.
- **Actual results / evidence paths:** `docs/devnet-evidence/SAN-009-windows-mixed-soak.log`, `docs/devnet-evidence/SAN-009-unit-tests.log`. Zero unexpected failed operations and zero invariant violations in the required run; expected invalid transactions are distinguished from infrastructure/protocol failures (`expected_rejected` vs `unexpected_failed`).
- **Compatibility impact:** soak tooling and acceptance gate only; no consensus, contract ABI or storage change. Receipt verification uses the SAN-005 `return_value` field for contract calls.
- **Remaining risks / blockers:** full Linux mixed-workload/network-matrix evidence is part of SAN-011/SAN-012/SAN-013; long-mode governance-withdraw cycle and churn require longer runs (short mode intentionally disables them).
- **Next task:** SAN-010.

## SAN-010 — Windows Python permission test (P1)

- **Status:** PASS
- **Baseline commit / tested commit:** `47cda76` / working tree below (tested native Windows 11 Python 3.13.1 and WSL2 Ubuntu-26.04 Linux Python 3.14.4 venv)
- **Root cause:** `tests/smoke_p2.py` asserted `os.stat(path).st_mode & 0o777 == 0o600`. Windows does not implement POSIX permission bits (Python reports `0o666` for normal files); the real Windows security property is the file's DACL. This was a POSIX-assumption test defect, not an access-control bug: `Get-Acl` on the saved file showed only `NT AUTHORITY\SYSTEM=FullControl`, `BUILTIN\Administrators=FullControl`, `OWNER RIGHTS=FullControl`. Additionally `NodeIdentity.from_file` emitted a misleading POSIX chmod warning on Windows.
- **Fix:** `tests/smoke_p2.py` now uses platform-appropriate assertions: POSIX verifies exact `0o600` mode bits and denied read via `0o000`; Windows verifies the ACL contains only owner/SYSTEM/Administrators/Owner Rights allow ACEs (via `Get-Acl` JSON), and verifies denied read by adding a temporary `icacls /deny <owner>:(R)` ACE to a test-owned copy and confirming `NodeIdentity.from_file` raises `IdentityError` (deny removed and file deleted in `finally`). `blockchain/identity.py` skips the POSIX group/others warning on Windows and creates the key directory with mode `0o700` where supported. Both allowed (`from_file` roundtrip) and denied paths are tested; only test-owned temporary files are touched.
- **Changed files:** `tests/smoke_p2.py`, `blockchain/identity.py`.
- **Commands and exit codes:**
  - Windows: `python tests/smoke_p2.py` → exit **0**, ALL CHECKS PASSED; key ACL check PASS (SYSTEM/Administrators/OWNER RIGHTS), denied unprivileged read PASS; TLS skipped only because `openssl` is not installed on this Windows host (existing narrow environment skip, not a permission skip).
  - Linux (WSL2 Ubuntu-26.04): `SAN_API_PORT=28000 SAN_P2P_PORT=28675 SAN_PEER_PORT=28770 SAN_CONTROLLER_PORT=28679 python tests/smoke_p2.py` → exit **0**, ALL CHECKS PASSED; `key file is 0600 :: 0o600`, `key file denies unreadable access`, TLS checks PASS (the alternate ports avoid a pre-existing unrelated `sanup` service on default ports 8769/8770/8765; that service was not stopped or modified).
- **Actual results / evidence paths:** `docs/devnet-evidence/SAN-010-smoke-p2-windows.log`, `docs/devnet-evidence/SAN-010-smoke-p2-linux.log`. Original review failure `key file is 0600 :: 0o666` is resolved; both platforms have equivalent security-property coverage with no unconditional skip. (Linux run's pre-existing service port conflict is recorded as an environment condition; rerun with alternate ports.)
- **Compatibility impact:** test and logging/directory-mode only; no consensus, storage or key format change.
- **Remaining risks / blockers:** Windows ACL relies on inherited private ACLs from the parent directory (verified in temp profile); on a directory with broad inherited ACL this test would fail as intended unless the operator chooses a private directory. Full `pytest` run on both platforms is part of SAN-014.
- **Next task:** SAN-011.
