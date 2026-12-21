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
