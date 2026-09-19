# Public devnet topology: 3 seeds + 7 validators

This is the operator-ready topology for the first public SAN devnet: ten
independent VPSs, three of them seeds (always-on discovery + genesis/REST
endpoints) and seven validator nodes. It complements the general runbook in
[public-devnet.md](public-devnet.md) with per-host roles, concrete records and
commands, and a single-machine dry run that exercises the same env files.

Related reading:

- [public-devnet.md](public-devnet.md) — joiner runbook, shared CA, faucet, security notes.
- [gossip.md](gossip.md) — discovery, addrman, DNS seeds, peer scoring.
- [protocol.md](protocol.md) — HELLO/genesis/protocol gates.
- [secrets.md](secrets.md) — key, token and CA handling.
- [backup-restore.md](backup-restore.md) — backup/restore runbook.
- [rolling-upgrade.md](rolling-upgrade.md) — version X → X+1 procedure.
- [DEVNET_CHECKLIST.md](DEVNET_CHECKLIST.md#public-devnet-known-limitations) — known limitations.

---

## 1. Roles and sizing

| Role | Count | Purpose | Suggested size |
|------|-------|---------|----------------|
| Seed 1 | 1 | Founder: creates the chain from the frozen genesis, serves `/genesis`; also a validator | 2 vCPU / 4 GB / 40 GB |
| Seeds 2–3 | 2 | Always-on DNS seed targets, REST `/genesis` mirrors, peer discovery anchors; also validators | 2 vCPU / 4 GB / 40 GB |
| Validators 1–7 | 7 | Propose/vote; earn block rewards once staked | 2 vCPU / 4 GB / 40 GB |

One machine (seed1) is also the CA machine: `ca.key` never leaves it.
Validators may run without a public REST port (`SAN_API_HOST=127.0.0.1`), but
their P2P ports must be reachable for inbound peers and controller votes.

Example addressing (replace with your own; RFC 5737 documentation range):

```text
seed1.example.com    203.0.113.10   founder + CA machine
seed2.example.com    203.0.113.11
seed3.example.com    203.0.113.12
val1.example.com     203.0.113.21
...
val7.example.com     203.0.113.27
seed.example.com     -> 203.0.113.10, .11, .12   (DNS seed name)
chain id:            san-devnet-1
```

## 2. DNS seed records

Publish one name with an A/AAAA record per seed (low TTL for fast failover):

```dns
seed.example.com.   300  IN  A      203.0.113.10
seed.example.com.   300  IN  A      203.0.113.11
seed.example.com.   300  IN  A      203.0.113.12
seed1.example.com.  300  IN  A      203.0.113.10
seed2.example.com.  300  IN  A      203.0.113.11
seed3.example.com.  300  IN  A      203.0.113.12
; optional IPv6
seed.example.com.   300  IN  AAAA   2001:db8::10
```

Nodes resolve `SAN_DNS_SEEDS=seed.example.com` at startup and every 5 minutes
(`internal/netnode/discovery.go` + `dnsseed.go`), treating every A/AAAA record
as a candidate on the peer port (`SAN_PEER_PORT`, default 8770). A `host:port`
entry overrides the port. DNS is a centralization point: keep `SAN_BOOTSTRAP`
(explicit `host:port`) and the persisted peer cache as backups, and monitor the
zone.

## 3. Firewall and NAT

| Port | Default | Purpose | Exposure |
|------|---------|---------|----------|
| `p2p` | 8765 | block gossip, paged sync, status | public on all 10 nodes |
| `peer` | 8770 | peer sessions, peer-list exchange | public on all 10 nodes |
| `controller` | 8769 | signed block-vote requests | public on all 10 nodes |
| `api` | 8000 | REST: `/genesis`, `/health`, `/ready`, `/metrics`, `/faucet` | seeds reachable by joiners; token or reverse proxy everywhere else |

```bash
# ufw on every node
sudo ufw allow 8765:8770/tcp
sudo ufw allow from <operator-cidr> to any port 8000 proto tcp   # seeds only
# nftables equivalent
sudo nft add rule inet filter input tcp dport 8765-8770 accept
```

Behind NAT/cloud security groups, forward the same ports and set
`SAN_ADVERTISE_HOST` to the public DNS name (peers dial the advertised host).
See [public-devnet.md](public-devnet.md) section 3 for the full table.

## 4. Shared-CA TLS distribution

One CA signs all ten node certificates. The CA key stays on seed1.

```bash
# on seed1 (CA machine), once
sanup cert --ca-only --dir /etc/san/ca
#   /etc/san/ca/ca.crt 0644  -> copy to all ten nodes (SAN_TLS_CA)
#   /etc/san/ca/ca.key 0600  -> never leaves this machine

# per node, on seed1, then copy node.crt/node.key to that node only
sanup cert --ca-dir /etc/san/ca --dir /etc/san/certs \
    --advertise-host seed2.example.com
scp /etc/san/certs/node.crt /etc/san/certs/node.key root@seed2:/etc/san/certs/
scp /etc/san/ca/ca.crt root@seed2:/etc/san/certs/ca.crt
```

Rules: `node.key` is 0600 and unique per node; `ca.crt` goes everywhere;
`ca.key` never leaves the CA machine. Publish the SHA-256 of `ca.crt` with the
seed list so joiners can verify it. Full details in
[public-devnet.md](public-devnet.md) section 2 and [secrets.md](secrets.md).

## 5. Genesis file and fingerprint distribution

The chain is defined by one frozen file. Freeze it **before** distributing:

```bash
# on the operator machine: add the founder allocation if a premine is wanted,
# then validate the file and print the fingerprint (cmd/sangenesis)
go run ./cmd/sangenesis --in deploy/genesis.json --check
# -> chain_id=san-devnet-1 fingerprint=<64 hex>
git add deploy/genesis.json && git commit   # or publish the file + fingerprint
```

Distribute `deploy/genesis.json` to `/etc/san/genesis.json` on every node
(`deploy/install.sh` installs it) and set on every node:

```ini
SAN_PUBLIC_DEVNET=1
SAN_GENESIS_FILE=/etc/san/genesis.json
```

`sanup` verifies file ↔ fingerprint at startup, and the node repeats the check
in HELLO, in peer records and before every sync. A hand-edited file whose
declared fingerprint no longer matches is rejected (`internal/genesis`).
`SAN_GENESIS_FINGERPRINT` pins the fingerprint without the file (the file also
carries the allocations/parameters, so prefer `SAN_GENESIS_FILE`).
Publish `chain_id`, the fingerprint and `GET /genesis` from a seed alongside
`ca.crt`.

## 6. Install every node

```bash
git clone <repo> san_network && cd san_network
sudo bash deploy/install.sh --no-cert \
    --advertise-host seed1.example.com
sudo install -d -m 0750 /etc/san/certs
sudo install -m 0644 ca.crt            /etc/san/certs/ca.crt
sudo install -m 0644 node.crt          /etc/san/certs/node.crt
sudo install -m 0600 node.key          /etc/san/certs/node.key
sudo chown -R san:san /etc/san/certs
```

`deploy/install.sh` builds with LMDB (`CGO_ENABLED=1 -tags lmdb` when gcc is
present), writes `/etc/san/san.env` from `deploy/san.env.example`, installs
`/etc/san/genesis.json`, and installs and starts the hardened systemd unit.
The first start has no TLS (the certificates are copied afterwards); re-run the
installer once `ca.crt`/`node.crt`/`node.key` are in place — it is idempotent
and appends the `SAN_TLS_*` lines to `/etc/san/san.env` — then
`sudo systemctl restart san-node`. Set the per-node values in
`/etc/san/san.env` (the table below) before that restart.

## 7. Launch/stop commands per node type

All nodes share the base set; role differences are bolded.

### Seed 1 (founder + CA machine)

```bash
sudo tee /etc/san/san.env >/dev/null <<'EOF'
SAN_PUBLIC_DEVNET=1
SAN_GENESIS_FILE=/etc/san/genesis.json
SAN_CHAIN_ID=san-devnet-1
SAN_DATA_DIR=/var/lib/san
SAN_HOST=0.0.0.0
SAN_API_HOST=127.0.0.1
SAN_API_PORT=8000
SAN_ADVERTISE_HOST=seed1.example.com
SAN_SEED=true
SAN_DNS_SEEDS=
SAN_STAKE=1000
SAN_DB_BACKEND=lmdb
SAN_DB_PATH=/var/lib/san/node.db
SAN_API_TOKEN=<long-random-token>
SAN_TLS_CERT=/etc/san/certs/node.crt
SAN_TLS_KEY=/etc/san/certs/node.key
SAN_TLS_CA=/etc/san/certs/ca.crt
SAN_LOG_FORMAT=json
EOF
sudo systemctl enable --now san-node        # first seed founds the chain
```

### Seeds 2–3

Same file, with `SAN_SEED=false`, `SAN_DNS_SEEDS=seed.example.com`,
`SAN_BOOTSTRAP=seed1.example.com:8000` and `SAN_ADVERTISE_HOST=seed2|3...`.

### Validators 1–7

Same file, with `SAN_SEED=false`, `SAN_DNS_SEEDS=seed.example.com`,
`SAN_ADVERTISE_HOST=valN.example.com`, no `SAN_BOOTSTRAP` (the DNS seed list is
enough), and `SAN_STAKE=1000` once the wallet is funded (section 8).

### Start / stop / status

```bash
# start (systemd)
sudo systemctl enable --now san-node
# start manually (no systemd)
sudo -u san sanup --foreground --data-dir /var/lib/san

# stop (graceful SIGTERM; sanup waits, then SIGKILL)
sudo systemctl stop san-node
sanup --data-dir /var/lib/san --stop

# status / JSON / logs
sanup --data-dir /var/lib/san --status
sanup --data-dir /var/lib/san --json --status
journalctl -u san-node -f
curl -s http://127.0.0.1:8000/ready
```

Start order: seed1 first (watch `height` climb), then seeds 2–3, then the seven
validators one at a time. Joiners without `SAN_BOOTSTRAP` discover seed1 via
the DNS seed (peer port 8770) and fetch the genesis over REST.

## 8. Validator onboarding and staking

1. **Certificate + env** — sections 4–7; `node.crt` includes the advertised
   host in its SANs.
2. **Find the network** — start with `SAN_SEED=false` and
   `SAN_DNS_SEEDS=seed.example.com`; confirm `peers >= 1` and a climbing
   height (`sanup --status`).
3. **Fund the wallet** — validator addresses look like
   `0x...` in `sanup --status`; the operator sends SAN from the founder or
   faucet, or the validator first earns block rewards as a 0-stake bootstrap
   node and then stakes.
4. **Stake** — set `SAN_STAKE=1000` (or run
   `sanup --data-dir /var/lib/san --stake 1000`); `sanup` reconciles the
   on-chain stake through the ordinary signed-transaction API. The node only
   votes once `stake >= SAN_MIN_VALIDATOR_STAKE`.
5. **Verify** — `sanup --status` shows `stake`; `GET /validators` lists the
   address; `san_validators`/`san_total_stake_units` move on the seeds.
6. **Undelegate/withdraw** — set `SAN_STAKE=0` (reconcile down) or submit the
   validator transactions; the unbonding period
   (`unbonding_period` in the genesis parameters, default 100 blocks)
   applies before withdrawal.

Validator churn (join, stake, undelegate, withdraw, slash) is regression
tested (`TestValidatorLifecycleAndSetTransitions`).

## 9. Peer discovery

- **DNS seeds** — `SAN_DNS_SEEDS=seed.example.com` resolves to the three seed
  IPs; peers dial the peer port.
- **Bootstrap REST** — a bare `--seeds host`/`SAN_BOOTSTRAP` also means REST
  `host:8000` for the genesis fetch and `/bootstrap` peer list.
- **Address cache** — `<data-dir>/peers-cache.json` persists discovered
  addresses with scores; a restart reconnects from the cache even if DNS is
  briefly unavailable.
- **Subnet caps and scoring** — per-IP/subnet inbound caps, outbound slot
  diversity, temporary bans and persisted scores are on by default in the
  public profile (`docs/gossip.md`).

Verify from a live node:

```bash
curl -s http://127.0.0.1:8000/health   | python3 -m json.tool | grep -E 'peers|height'
curl -s http://127.0.0.1:8000/metrics  | grep -E '^san_peers'
```

## 10. Monitoring and alerts

Scrape `GET /metrics` (Prometheus text format) from every node and
`GET /health`/`GET /ready` for liveness/readiness. Suggested alerts:

| Alert | Condition |
|-------|-----------|
| height stalled | `san_height` unchanged for > 2 min |
| no peers | `san_peers == 0` for > 5 min |
| finality stalled | `san_finalized_height` unchanged for > 5 min (health for a quorum issue) |
| validator offline | `san_validators` below the expected set |
| disk pressure | > 80% used on the data directory (`SAN_DB_PATH`) |
| restart loop | systemd unit restarts > 2 in 10 min |
| handshake/sync errors | `san_handshakes_failed`, `san_sync_failures` climbing |
| API abuse | `san_api_rate_limited` climbing |

Logs are structured (`SAN_LOG_FORMAT=json`) and redact keys/tokens
([sanlog tests](../internal/sanlog)). Keep `journalctl -u san-node` retention
long enough to cover the longest incident.

## 11. Backups and restore

Follow [backup-restore.md](backup-restore.md): stop the node gracefully
(`systemctl stop san-node`), run
`sanbackup backup --data /var/lib/san --out /var/backups/san-$(date +%F)`,
copy the backup off the machine, then restart. `sanbackup restore` +
`sanbackup validate` verify hashes, chain, state root and finality before the
node starts again; peer resynchronization is the fallback (the identity key is
the only irreplaceable file). Back up all ten nodes on the same schedule and
test a restore on one non-seed node before the devnet launch.

## 12. Rolling upgrades

Follow [rolling-upgrade.md](rolling-upgrade.md): one node at a time,
non-validators first, then validators by ascending stake, watching `/ready`
and height convergence before touching the next node. Never restart two
validators simultaneously while finality must hold (2/3 stake quorum), and
never bump `ProtocolVersion` in a rolling upgrade — a breaking change is a
coordinated stop-the-world restart. The protocol/software/genesis gates are in
[protocol.md](protocol.md).

## 13. Single-machine dry run (`deploy/bootstrap-10.sh`)

`deploy/bootstrap-10.sh` generates the same per-node layout on one machine:
one directory per node with an independent data dir, key file, peer cache and
port set, plus `start.sh`/`stop.sh`/`status.sh`. It is how the topology was
verified locally before the VPS rollout.

```bash
# prepare 10 node directories (3 seeds) under ./data/topology
deploy/bootstrap-10.sh --nodes 10 --seeds 3

# build and start them all
go build -o bin/sanup ./cmd/sanup
SANUP=$(pwd)/bin/sanup ./data/topology/start.sh
./data/topology/status.sh

# stop
SANUP=$(pwd)/bin/sanup ./data/topology/stop.sh
```

Public-profile variant (same files a VPS would use, LMDB + token + genesis):

```bash
deploy/bootstrap-10.sh --public \
    --genesis deploy/genesis.json \
    --base-dir /tmp/san-topology --force
```

The generated env files are source-compatible with systemd
`EnvironmentFile=`/`sanup`, so the dry run exercises the same variables as the
production nodes. Verified locally in WSL (2026-09-20) with three generated
env files on ports 21001–21003:

```text
started node1
started node2
started node3
started 3 node(s); run /tmp/san-topo3/status.sh

=== node1 ===
[sanup] node is running (pid 715) at http://127.0.0.1:21001
  chain            : san-devnet-1
  genesis          : 0c191c09dbba2a1270471183cb192d437625d65c349b02792c066db640d9b229
  height           : 1 (finalized 0)
  peers            : 2 (validators 0)
=== node2 ===
  height           : 1 (finalized 0)
  peers            : 1 (validators 0)
=== node3 ===
  height           : 1 (finalized 0)
  peers            : 2 (validators 0)
--- stop
stopped node1
stopped node2
stopped node3
```

All three nodes shared one genesis fingerprint (`0c191c09…`), converged on the
same height, connected to each other with independent ports and data
directories, and shut down cleanly via `sanup --stop`. The acceptance command
(`go run ./cmd/sandevnetcheck`) re-runs a 10-node startup check on every
invocation.

## 14. Ten-node acceptance

Before announcing the devnet, run the acceptance report on a machine that can
reach the devnet (or locally for the automated subset):

```bash
go run ./cmd/sandevnetcheck            # automated checks, SKIP for unavailable bits
go run ./cmd/sandevnetcheck --strict   # treat SKIP as failure
```

See [PUBLIC_DEVNET_READY.md](PUBLIC_DEVNET_READY.md) for the current status and
[DEVNET_CHECKLIST.md](DEVNET_CHECKLIST.md) for the launch gate and known
limitations.
