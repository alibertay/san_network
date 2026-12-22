# SAN Network Devnet Operations Runbook

**Status: NO-GO for public devnet launch.** This runbook documents how to run
isolated local acceptance nodes, monitor them, restart/recover them and handle
incidents. It is not authorization to expose a public devnet; see
`DEVNET_FINAL_REPORT.md` for the current blockers.

## 1. Safety Rules

- Use disposable test chains and temporary data directories only. Never delete,
  overwrite, or point tests at existing chain data.
- Stop only nodes started by your test run (prefer `sanup --stop` with the
  matching `--data-dir`; never kill an unrelated node on a shared port).
- Use isolated ports. On WSL, a pre-existing service may occupy defaults
  `8000/8765/8769/8770`; use alternate ports or the isolated harness allocator.
  Set `SAN_DISCOVERY_PROBE=0` for isolated tests so unrelated local nodes cannot
  pollute peer discovery.
- Do not set `SAN_ALLOW_INSECURE_PUBLIC=1` / `--allow-insecure-public` on any
  public node. It is a local-test-only override.
- Never copy private keys, tokens or TLS keys into logs, tickets or reports.
  Handle secrets per `docs/secrets.md`.

## 2. Environment and Build Checks

Run from the repository root.

```bash
gofmt -l .                 # must print nothing
go build ./...
go vet ./...
go test ./... -count=1
```

Python reference tests:

```bash
# Windows
python -m pytest -ra -o addopts= --tb=short

# WSL/Linux isolated venv, using alternate ports
SAN_API_PORT=28000 SAN_P2P_PORT=28675 SAN_PEER_PORT=28770 SAN_CONTROLLER_PORT=28679 \
  ~/sanvenv/bin/python -m pytest -ra -o addopts= --tb=short
```

Linux-only LMDB and race checks (requires gcc/cgo; not available on a native
Windows host without gcc):

```bash
CGO_ENABLED=1 go test -tags lmdb ./internal/ledger/... -count=1
CGO_ENABLED=1 go test -race ./internal/netnode ./internal/ledger ./internal/api ./internal/sdk -count=1
```

If using the WSL repo copy, sync the current tree first (exclude `.git`, data
and caches) and run from that copy:

```bash
cd ~/san_network_work
```

## 3. Isolated Node Setup

### 3.1 Automated single-command acceptance (recommended)

```bash
# Windows native quick acceptance (skips soak/LMDB)
go run ./cmd/sandevnetcheck --quick

# 3-node end-to-end check (auto-discovery, transfers, SANRC20, contract, stake, faucet)
go run ./cmd/sane2e

# Linux/WSL full strict acceptance (currently fails SAN-013/SAN-014 soak convergence; see report)
CGO_ENABLED=1 go run ./cmd/sandevnetcheck --strict
```

`sandevnetcheck` starts and cleans up its own disposable nodes. Do not run it
concurrently against the same default ports if you need stable timing.

### 3.2 Isolated manual single node

```bash
go run ./cmd/sanup --data-dir /tmp/san-run/n0 --network san-devnet-1 \
  --api-port 18400 --p2p-port 18401 --peer-port 18402 --controller-port 18403 \
  --seed=true --no-registry
```

On Windows use a disposable temp path such as
`C:\Users\<user>\AppData\Local\Temp\san-run\n0`.

Inspect and stop that exact node:

```bash
go run ./cmd/sanup --data-dir /tmp/san-run/n0 --status --json
go run ./cmd/sanup --data-dir /tmp/san-run/n0 --stop
```

`--no-registry` prevents same-machine registry pollution. Use the automated
harness for multi-node devnets rather than hand-wiring bootstraps.

### 3.3 Isolated multi-node networks

```bash
# Disposable short mixed soak (spawns and cleans up its own nodes)
go run ./cmd/sansoak --short --nodes 3 --duration 40s --interval 1s \
  --settle 10s --data-dir /tmp/san-soak/data --report /tmp/san-soak/report.json

# 10-node short smoke
go run ./cmd/sansoak --short --nodes 10 --duration 40s --interval 2s \
  --settle 10s --data-dir /tmp/san-soak10/data --report /tmp/san-soak10/report.json
```

Create the parent `--data-dir` first if it does not exist. Use `--keep` only
when you need to inspect node logs/data after a failure. `sansoak` supports up
to 10 nodes and writes a JSON report whose `checks` list contains pass/fail
entries and details.

Long-duration commands required before launch (not yet executed):

```bash
go run ./cmd/sansoak --nodes 10 --duration 2h --interval 3s --json --report soak-2h-report.json
go run ./cmd/sansoak --nodes 10 --duration 24h --interval 3s --json --report soak-24h-report.json
```

The existing 10-node topology helper (single-machine dry run, no shared data
directories):

```bash
go build -o bin/sanup ./cmd/sanup
deploy/bootstrap-10.sh --nodes 10 --seeds 3 --base-dir /tmp/san-topology --force
SANUP=$(pwd)/bin/sanup /tmp/san-topology/start.sh
/tmp/san-topology/status.sh
SANUP=$(pwd)/bin/sanup /tmp/san-topology/stop.sh
```

See `docs/public-devnet.md`, `docs/public-devnet-topology.md` and
`docs/DEVNET_CHECKLIST.md` for the multi-host/VPS topology and pre-launch
checklist. Public-profile startup requires the pinned genesis, LMDB backend,
API token/loopback policy, controllers and TLS; see `deploy/san.env.example`.

## 4. Monitoring

For each node, use its assigned API port:

```bash
curl -s http://127.0.0.1:<api>/health
curl -s http://127.0.0.1:<api>/ready
curl -s http://127.0.0.1:<api>/metrics
go run ./cmd/sanup --data-dir <dir> --status --json
```

Track at minimum:

- **Progress:** height, finalized height/hash, state root at the common
  finalized height, block time and round/proposer changes.
- **Convergence:** height spread, finality spread, and identical block hash and
  state root for all nodes at the same finalized height (do not compare
  arbitrary live tips).
- **Network:** peer counts, inbound/outbound connectivity, handshake rejections.
- **Mempool/execution:** mempool size, accepted/rejected transactions,
  activity categories and expected-rejected vs unexpected-failed counts.
- **Resources:** goroutines, heap/RSS, CPU seconds and data-directory disk
  growth. `sansoak` defaults: `--max-rss-growth 6.0` (end/start ratio per node)
  and `--max-disk-growth-mb 512`; set explicit budgets for long runs.
- **Logs:** node process logs under each node data directory; enable structured
  redacted logging with `SAN_LOG_FORMAT=json` and `SAN_LOG_LEVEL=<level>` when
  needed.

Soak reports show `checkpoint_convergence` and final checks; treat any FAIL,
unexpected process exit, invariant failure, or unexplained stall as release
blocking. Do not ignore a red check merely because summary exit code or console
text disagrees; SAN-002 makes console, JSON and exit status derive from one
verdict.

## 5. Restart and Recovery

Graceful stop/start preserves persisted finalized state:

```bash
go run ./cmd/sanup --data-dir <dir> --stop
go run ./cmd/sanup --data-dir <dir> --seed=true --no-registry ... # same network/ports
```

Verify after restart:

- `/health` reports the same `chain_id`, `public_key` and genesis fingerprint.
- Finalized height/hash and tip are restored from disk.
- The node catches up to peers and re-joins finalized convergence.
- Re-submitting the same transaction is rejected and does not duplicate state.

Offline backup/restore (`sanbackup`) requires the node to be stopped first;
follow `docs/backup-restore.md` and `docs/storage-migration.md`. Never restore a
backup over a running node. LMDB persistence/crash consistency is validated on
Linux/WSL with `CGO_ENABLED=1 -tags lmdb`; do not claim native Windows LMDB
coverage when gcc is absent.

For network fault tests, use the existing partition/fault-model tests and soak
harness on disposable nodes; do not simulate partitions against a live network.

## 6. Incident Escalation

Treat the following as **incident/blocker** conditions:

- Same-height nodes report different finalized block hashes or state roots, or
  checkpoints show divergent state roots at the same height.
- Finality or block production stalls beyond the configured tolerance without an
  explained partition/recovery scenario.
- Any node crashes unexpectedly, loses finalized state, or reports a storage
  schema/corruption error.
- Resource use breaches agreed budgets (RSS/disk) or logs show repeated
  authentication/genesis/handshake rejection storms.
- Suspected secret exposure or unauthorized API exposure.

First response:

1. Stop only the affected nodes started by your run (`sanup --stop` with their
   data directories); leave unrelated services untouched.
2. Preserve evidence before cleanup: copy the JSON soak/acceptance report,
   `/health`, `/ready`, `/metrics`, `sanup --status --json` output, relevant
   node logs and the exact commit SHA/command/environment. Use `--keep` if the
   soak run cleans up automatically.
3. Do not delete or overwrite chain data; if backup/restore is required, take a
   copy of the stopped data directory and follow `docs/backup-restore.md`.
4. Record node identities, ports, heights/finalized heights/hashes/roots, time
   of first divergence, and recent transactions/restarts.
5. Escalate to the devnet maintainer/operator with the preserved evidence and
   current NO-GO status. For security/secrets issues, follow `docs/secrets.md`
   and the internal review in `docs/security-review.md`; do not paste private
   keys or tokens into tickets.

## 7. Rollback and Upgrade Limitations

- **No automatic chain rollback.** Do not attempt to rewind or patch live chain
  data. Use disposable chains for experiments; restore only from a validated
  offline backup per `docs/backup-restore.md`.
- **Consensus-visible changes cannot be toggled off.** The SAN-004 compiler
  `POP`/gas change, SAN-006 contract-ID boundary, SAN-007 Python dict-key
  canonicalization and SAN-005 receipt field are code-level behavior. If any
  prior chain data exists, operator approval and a replay/migration plan are
  required before adopting it; none is performed by this runbook.
- **Rolling upgrade is documented but not exercised on a multi-host devnet.**
  Follow `docs/rolling-upgrade.md`; the protocol/software handshake gate rejects
  incompatible peers. `SAN_ALLOW_LEGACY_HANDSHAKE=1` is only for trusted local
  interop/migration windows and is refused by the public-devnet profile.
- **Operational gaps remain.** No formal verification, no signed view-change
  certificate, no timeout slashing, no independent external audit, no live
  snapshot backup, and mixed-OS networking is blocked on the current WSL2 host.
  Do not launch publicly until the blockers in `DEVNET_FINAL_REPORT.md` are
  closed and the operator approves the launch.
