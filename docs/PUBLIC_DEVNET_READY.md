# Public devnet readiness

**Status: public devnet ready (pending the external gates below). NOT mainnet
ready.** This report covers Batches A–F of the Go hardening work and the exact
evidence that exists on the current revision. Every claim here is backed by a
test, a workflow or an observed command output; anything without one is listed
as PARTIAL or NOT MET in the Definition-of-Done table.

Related reading:

- [DEVNET_CHECKLIST.md](DEVNET_CHECKLIST.md) — the launch gate and the full
  known-limitations list.
- [public-devnet.md](public-devnet.md) — operator/joiner runbook.
- [public-devnet-topology.md](public-devnet-topology.md) — 3 seeds + 7
  validators, per-host commands.
- [benchmarks.md](benchmarks.md) — benchmark methodology and hardware.
- [pq-bandwidth.md](pq-bandwidth.md) — post-quantum bandwidth model.

---

## 1. What changed (Batches A–F)

| Batch | Scope |
| --- | --- |
| A | Consensus invariants: deterministic orphan/reorg handling, fatal finality contradiction, controller dedupe; 53 invariant tests. |
| B | Partition suites (5/5, 7/3, isolated proposer, full split), byzantine suite, peer scoring/eclipse hardening, controller safety, opt-in Go/Python interop harness. |
| C | Crash consistency (memory + LMDB process-kill), resource limits, SANVM fuzz/parity fixes, storage-migration policy, backup/restore tooling. |
| D | `cmd/sansoak` soak and `cmd/sanbench` benchmark tools, PQ bandwidth analysis, metrics/ready/version endpoints, structured logging, deployment hardening. |
| E | Canonical genesis file + fingerprint (`internal/genesis`, `--genesis-file`), protocol/software handshake gates, public-devnet config profile, secret-management runbook. |
| F | 10-node topology doc + `deploy/bootstrap-10.sh`, expanded CI (race/static/fuzz/e2e/LMDB-crash), `cmd/sandevnetcheck` acceptance command, readiness/checklist docs. |

## 2. New and expanded tests and tools

| Item | Where | What it covers |
| --- | --- | --- |
| `cmd/sandevnetcheck` | new command | One acceptance report: Go tests, parity, 10-node startup, propagation, finality, churn, restart, sync, partition, fork convergence, SANVM, LMDB (when cgo), state roots, memory bounds. `--strict`, `--quick`, `--json`. |
| `deploy/bootstrap-10.sh` | new script | Generates N independent node dirs/env files (3 seeds + 7 validators by default) with no shared filesystem, plus `start.sh`/`stop.sh`/`status.sh`. |
| `cmd/sangenesis --in FILE --check` | extended | Validates a canonical genesis file and prints `chain_id` + fingerprint for distribution. |
| Report/exit unit tests | `cmd/sandevnetcheck/main_test.go` | Synthetic PASS/FAIL/SKIP results, exact report format, exit codes. |
| CI jobs | `.github/workflows/ci.yml` | `go-race`, `go-static` (vet + gosec with documented allowlist), `go-fuzz-smoke` (5 targets), `go-e2e` (sane2e + partitions + quick acceptance), `go-lmdb-crash`; Docker smoke tests. |
| Nightly | `.github/workflows/nightly.yml` | 10-minute 5-node soak + `sanbench --full` (schedule + manual dispatch). |

## 3. Reproduce

```bash
# static + unit + parity (Windows or Linux)
gofmt -l .                         # must print nothing
go build ./...
go vet ./...
go test ./... -count=1
python -m pytest tests/test_units.py tests/test_asm.py -q

# end-to-end (3 nodes, transfers, SANRC20, contract, stake, faucet)
go run ./cmd/sane2e

# full acceptance report (15 checks; see section 4)
go run ./cmd/sandevnetcheck
go run ./cmd/sandevnetcheck --strict   # SKIP counts as failure
go run ./cmd/sandevnetcheck --quick    # skip sane2e/soak/LMDB, keep 10-node

# Linux/WSL only, full coverage
CGO_ENABLED=1 go test -race ./internal/netnode ./internal/ledger ./internal/api ./internal/sdk -count=1
CGO_ENABLED=1 go test -tags lmdb ./internal/ledger/... -count=1

# longer evidence
go run ./cmd/sansoak --short --nodes 3
go run ./cmd/sanbench            # default mode
go run ./cmd/sanbench --full     # larger workloads + network lab
```

## 4. Observed acceptance report

Windows 11 (go1.26.0, no gcc → LMDB SKIP), 2026-09-20, 152 s:

```text
SAN PUBLIC DEVNET READINESS

[PASS] Go tests
[PASS] protocol parity
[PASS] 10-node startup
[PASS] transaction propagation
[PASS] block propagation
[PASS] finality
[PASS] validator churn
[PASS] node restart
[PASS] chain sync
[PASS] partition recovery
[PASS] fork convergence
[PASS] SANVM execution
[SKIP] LMDB persistence (gcc not found (cgo/LMDB unavailable))
[PASS] state-root convergence
[PASS] memory bounds

RESULT: PASS
```

WSL2 Ubuntu (go1.26.0, gcc 15.2, `CGO_ENABLED=1`), 2026-09-20, 4 m 38 s:
all 15 checks PASS, including `[PASS] LMDB persistence` (process-kill
consistency, schema refusal, store suite). `go test -race` and
`-tags lmdb ./internal/ledger/...` also pass there. The 3-node
`deploy/bootstrap-10.sh` dry run and the 3-node `sane2e` run pass as well;
`docs/public-devnet-topology.md` section 13 has the captured output.

## 5. Benchmark reference numbers

Single-host reference run (AMD Ryzen 7 8845HS, 32 GB, Windows 11, default
mode): ML-DSA-44 keygen 12,436 ops/s, sign 14,460 ops/s, verify 29,132 ops/s;
transaction sign 4,341 ops/s, validation 18,317 ops/s; block validation
≈ 5,000 tx/s at 10/100/1,000 tx. Transfer wire size 7,611 bytes (dominated by
the hex ML-DSA-44 public key + signature). Local lab: sync 26.4 blocks/s,
block propagation 5.8 ms, transaction commit 7.0 ms. These are single-stream
numbers, not a TPS promise, and exclude consensus/disk I/O; methodology,
hardware and caveats are in [benchmarks.md](benchmarks.md), and the nightly
`sanbench --full` job keeps the larger workloads exercised.

## 6. Definition of Done

| Criterion | Status | Evidence / gap |
| --- | --- | --- |
| Go unit + parity + invariant suites green | MET | `go test ./... -count=1` Windows + WSL; CI `go-test`. |
| Race detector clean on concurrent packages | MET | `go test -race` netnode/ledger/api/sdk (WSL); CI `go-race`. |
| LMDB persistence and crash consistency | MET | `-tags lmdb ./internal/ledger/...` (WSL); CI `go-lmdb` + `go-lmdb-crash`. |
| Static analysis | MET | `go vet ./...` + gosec with documented allowlist; CI `go-static`. |
| Fuzz smoke for parser/assembler/bytecode/VM/contract | MET | Local 3 s/target runs pass; CI `go-fuzz-smoke` runs 20 s/target. |
| 10-node startup with independent dirs/ports | MET | `sandevnetcheck` 10-node check (Windows + WSL); `bootstrap-10.sh` dry run. |
| Propagation, finality, churn, restart, sync | MET | `sandevnetcheck` checks + `sane2e` 6/6. |
| Partition recovery and fork convergence | MET | `TestPartitionA–D`, fork-choice suite; `sandevnetcheck`. |
| SANVM execution, state-root convergence, memory bounds | MET | Parity/SANVM suites, deterministic state roots, soak `resource_growth_bounded`. |
| One-command acceptance report | MET | `cmd/sandevnetcheck` prints the 15-check report; unit tests pin the format. |
| CI green on the target commit | NOT MET | Jobs are defined and locally reproduced; the pushed run must still be confirmed. |
| 3 seeds + 7 validators deployed on VPSs, monitored | NOT MET | Topology documented and locally dry-run; no public VPS deployment yet. |
| Long soak at the agreed duration | NOT MET | `--short` passes and the nightly job runs 10 min / 5 nodes; the 24 h VPS soak has not run. |
| Backup/restore executed on a VPS-style install | PARTIAL | `sanbackup` round-trip/tamper/validate tests pass; the runbook has not been executed on a real VPS. |
| Mixed Go/Python live peering | PARTIAL | Opt-in harness verifies Go↔Go and live Go/Python genesis/handshake/transfer/sync; Python still speaks protocol 2 and needs the trusted-network `SAN_ALLOW_LEGACY_HANDSHAKE=1` window. |
| External independent security audit | NOT MET | Not commissioned; only the internal [security-review.md](security-review.md) exists. |
| Version tag + reproducible/checksummed binaries | NOT MET | No release tag or release artifact pipeline yet. |
| Mainnet readiness | NOT MET | Out of scope; this report is public-devnet only. |

## 7. Remaining known limitations (summary)

The authoritative list with regression-test names is
[DEVNET_CHECKLIST.md](DEVNET_CHECKLIST.md#public-devnet-known-limitations).
The public-devnet blockers to keep in mind:

- No formal verification of the consensus protocol and no signed view-change
  certificate.
- Eclipse/Sybil resistance is simplified; DNS seeds are a centralization
  point and peer reputation is local only.
- No weak-subjectivity/long-range protection.
- No external audit; SANVM/PENA are experimental.
- Crash consistency and soak coverage are strong in CI but not 24 h on real
  hardware.
- Genesis trust follows the transport: use the shared CA; TLS trust equals
  genesis trust.
- Mixed Go/Python policy: the frozen Python reference speaks protocol 2; live
  mixed peering is a trusted-network window, not a public-node mode.

## 8. Launch the 10-node devnet

Single-machine dry run (exactly the topology layout, no shared filesystem):

```bash
go build -o bin/sanup ./cmd/sanup
deploy/bootstrap-10.sh --nodes 10 --seeds 3 --base-dir /tmp/san-topology --force
SANUP=$(pwd)/bin/sanup /tmp/san-topology/start.sh
/tmp/san-topology/status.sh
SANUP=$(pwd)/bin/sanup /tmp/san-topology/stop.sh
```

Public-profile variant (LMDB + token + pinned genesis, one env per node):

```bash
deploy/bootstrap-10.sh --public --genesis deploy/genesis.json \
    --nodes 10 --seeds 3 --base-dir /tmp/san-topology --force
```

VPS rollout (three seeds + seven validators), condensed:

```bash
# 1. CA machine, once; ca.key never leaves it
sanup cert --ca-only --dir /etc/san/ca
# 2. every node: install, then copy ca.crt + this node's node.crt/node.key
sudo bash deploy/install.sh --no-cert --advertise-host seedN.example.com
sanup cert --ca-dir /etc/san/ca --dir /etc/san/certs --advertise-host seedN.example.com
sudo bash deploy/install.sh --no-cert --advertise-host seedN.example.com  # adds SAN_TLS_* to san.env
# 3. edit /etc/san/san.env: SAN_PUBLIC_DEVNET=1, SAN_GENESIS_FILE,
#    SAN_ADVERTISE_HOST, SAN_DNS_SEEDS=seed.example.com, SAN_STAKE=1000
# 4. start seed1 (SAN_SEED=true), then seeds 2-3, then validators one by one
sudo systemctl enable --now san-node
# 5. verify
go run ./cmd/sandevnetcheck --strict
```

The full per-host sequence (DNS records, firewall, genesis distribution,
onboarding/staking, monitoring, backups, rolling upgrades) is in
[public-devnet-topology.md](public-devnet-topology.md).
