#!/usr/bin/env bash
# SAN Network single-machine topology bootstrap.
#
# Prepares N independent node directories and san.env files that mirror the
# 3-seed + 7-validator public topology (docs/public-devnet-topology.md) on one
# machine. Every node gets its own data directory, key file, peer cache and
# port set; only the local peer registry is shared, and it can be disabled
# with --no-registry so discovery flows through the documented seed path.
#
# It does NOT generate identities or start nodes; sanup does both when each
# env file is used. Typical use:
#
#   deploy/bootstrap-10.sh --nodes 10 --seeds 3 --base-dir /tmp/san-topology
#   SANUP=$(pwd)/bin/sanup /tmp/san-topology/start.sh
#   /tmp/san-topology/status.sh
#   /tmp/san-topology/stop.sh
#
# See docs/public-devnet-topology.md section 11 for the full walkthrough.
set -eu

NODES=10
SEEDS=3
BASE_DIR=${PWD}/data/topology
API_BASE=21000
P2P_BASE=21600
PEER_BASE=21700
CONTROLLER_BASE=21800
CHAIN_ID=san-devnet-1
ADVERTISE_HOST=127.0.0.1
GENESIS_FILE=
PUBLIC=0
STAKE=
TOKEN=
REGISTRY=1
FORCE=0

log() { printf 'bootstrap-10.sh: %s\n' "$*"; }
die() { printf 'bootstrap-10.sh: error: %s\n' "$*" >&2; exit 1; }

usage() {
    cat <<'EOF'
usage: deploy/bootstrap-10.sh [options]

Prepare N node directories and san.env files for a single-machine dry run of
the 10-node public topology. Each node directory contains data/ and env; the
base directory gets start.sh, stop.sh, status.sh and README.md.

  --nodes N               number of nodes (default 10)
  --seeds N               first N nodes are the seed tier (default 3)
  --base-dir DIR          output directory (default ./data/topology)
  --api-base PORT         first REST port (default 21000, +1 per node)
  --p2p-base PORT         first P2P port (default 21600, +1 per node)
  --peer-base PORT        first peer port (default 21700, +1 per node)
  --controller-base PORT  first controller port (default 21800, +1 per node)
  --chain-id ID           chain id written to every env (default san-devnet-1)
  --advertise-host HOST   advertised host for every node (default 127.0.0.1)
  --genesis FILE          pin this genesis file (SAN_GENESIS_FILE) on every node
  --stake SAN             set SAN_STAKE on every node (default: unset)
  --token TOKEN           fixed SAN_API_TOKEN (default: generated with --public)
  --public                write the public-devnet profile (SAN_PUBLIC_DEVNET=1,
                          token, LMDB, genesis required)
  --no-registry           do not share the local peer registry; nodes discover
                          each other via the seed's DNS/bootstrap entry only
  --force                 overwrite an existing base directory
  -h, --help              this help
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --nodes) NODES=$2; shift 2 ;;
        --seeds) SEEDS=$2; shift 2 ;;
        --base-dir) BASE_DIR=$2; shift 2 ;;
        --api-base) API_BASE=$2; shift 2 ;;
        --p2p-base) P2P_BASE=$2; shift 2 ;;
        --peer-base) PEER_BASE=$2; shift 2 ;;
        --controller-base) CONTROLLER_BASE=$2; shift 2 ;;
        --chain-id) CHAIN_ID=$2; shift 2 ;;
        --advertise-host) ADVERTISE_HOST=$2; shift 2 ;;
        --genesis) GENESIS_FILE=$2; shift 2 ;;
        --stake) STAKE=$2; shift 2 ;;
        --token) TOKEN=$2; shift 2 ;;
        --public) PUBLIC=1; shift ;;
        --no-registry) REGISTRY=0; shift ;;
        --force) FORCE=1; shift ;;
        -h|--help) usage; exit 0 ;;
        *) die "unknown option $1 (try --help)" ;;
    esac
done

case "$NODES" in
    ''|*[!0-9]*) die "--nodes must be a positive integer" ;;
esac
case "$SEEDS" in
    ''|*[!0-9]*) die "--seeds must be a non-negative integer" ;;
esac
[ "$NODES" -ge 1 ] || die "--nodes must be >= 1"
[ "$SEEDS" -le "$NODES" ] || die "--seeds cannot exceed --nodes"
if [ "$PUBLIC" = "1" ] && [ -z "$GENESIS_FILE" ]; then
    die "--public requires --genesis FILE (the public profile pins a genesis fingerprint)"
fi
if [ -n "$GENESIS_FILE" ] && [ ! -f "$GENESIS_FILE" ]; then
    die "--genesis file not found: $GENESIS_FILE"
fi

if [ -e "$BASE_DIR" ] && [ "$FORCE" != "1" ] && [ -n "$(ls -A "$BASE_DIR" 2>/dev/null || true)" ]; then
    die "$BASE_DIR is not empty (use --force to overwrite)"
fi
if [ "$FORCE" = "1" ]; then
    rm -rf "$BASE_DIR"
fi
mkdir -p "$BASE_DIR"

if [ "$PUBLIC" = "1" ] && [ -z "$TOKEN" ]; then
    TOKEN=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')
fi

abs() {
    # Portable best-effort absolute path without depending on realpath.
    case "$1" in
        /*) printf '%s' "$1" ;;
        *) printf '%s/%s' "$PWD" "$1" ;;
    esac
}

BASE_ABS=$(abs "$BASE_DIR")
GENESIS_ABS=
[ -n "$GENESIS_FILE" ] && GENESIS_ABS=$(abs "$GENESIS_FILE")
REGISTRY_PATH="$BASE_ABS/peers.json"

seed_api=$((API_BASE + 1))
seed_peer=$((PEER_BASE + 1))
seed_bootstrap="$ADVERTISE_HOST:$seed_api"

# Every seed node is published in SAN_DNS_SEEDS (the public runbook puts the
# same A records behind one DNS name); the peer port is PEER_BASE + index.
seed_list=
index=1
while [ "$index" -le "$SEEDS" ]; do
    entry="$ADVERTISE_HOST:$((PEER_BASE + index))"
    if [ -z "$seed_list" ]; then
        seed_list=$entry
    else
        seed_list="$seed_list,$entry"
    fi
    index=$((index + 1))
done

index=1
while [ "$index" -le "$NODES" ]; do
    node_dir="$BASE_ABS/node$index"
    data_dir="$node_dir/data"
    env_file="$node_dir/env"
    mkdir -p "$data_dir"

    role=validator
    if [ "$index" -le "$SEEDS" ]; then
        role=seed
    fi
    api_port=$((API_BASE + index))
    p2p_port=$((P2P_BASE + index))
    peer_port=$((PEER_BASE + index))
    controller_port=$((CONTROLLER_BASE + index))

    {
        printf '# node%d (%s) — generated by deploy/bootstrap-10.sh\n' "$index" "$role"
        printf '# source this file, then run: sanup --foreground\n'
        printf 'SAN_DATA_DIR=%q\n' "$data_dir"
        printf 'SAN_KEY_FILE=%q\n' "$data_dir/san_key.json"
        printf 'SAN_PEERS_CACHE=%q\n' "$data_dir/peers-cache.json"
        if [ "$REGISTRY" = "1" ]; then
            printf 'SAN_PEER_REGISTRY=%q\n' "$REGISTRY_PATH"
        else
            printf 'SAN_PEER_REGISTRY=%q\n' "$data_dir/peers.json"
        fi
        printf 'SAN_HOST=127.0.0.1\n'
        printf 'SAN_API_HOST=127.0.0.1\n'
        printf 'SAN_ADVERTISE_HOST=%q\n' "$ADVERTISE_HOST"
        printf 'SAN_API_PORT=%s\n' "$api_port"
        printf 'SAN_P2P_PORT=%s\n' "$p2p_port"
        printf 'SAN_PEER_PORT=%s\n' "$peer_port"
        printf 'SAN_CONTROLLER_PORT=%s\n' "$controller_port"
        printf 'SAN_CHAIN_ID=%q\n' "$CHAIN_ID"
        printf 'SAN_LOG_FORMAT=text\n'
        printf 'SAN_LOG_LEVEL=info\n'
        if [ "$index" = "1" ]; then
            printf 'SAN_SEED=true\n'
        else
            printf 'SAN_SEED=false\n'
            printf 'SAN_BOOTSTRAP=%q\n' "$seed_bootstrap"
            printf 'SAN_DNS_SEEDS=%s\n' "$seed_list"
        fi
        if [ -n "$GENESIS_ABS" ]; then
            printf 'SAN_GENESIS_FILE=%q\n' "$GENESIS_ABS"
        fi
        if [ -n "$STAKE" ]; then
            printf 'SAN_STAKE=%q\n' "$STAKE"
        fi
        if [ "$PUBLIC" = "1" ]; then
            printf 'SAN_PUBLIC_DEVNET=1\n'
            printf 'SAN_DB_BACKEND=lmdb\n'
            printf 'SAN_DB_PATH=%q\n' "$data_dir/node.db"
            printf 'SAN_API_TOKEN=%q\n' "$TOKEN"
            printf 'SAN_OUTBOUND_PEERS=8\n'
            printf 'SAN_MAX_ADDR_ENTRIES=1024\n'
            printf 'SAN_RPC_RATE_LIMIT=120\n'
        fi
    } > "$env_file"
    chmod 0640 "$env_file"
    log "node$index ($role): api=$api_port p2p=$p2p_port peer=$peer_port controller=$controller_port"
    index=$((index + 1))
done

cat > "$BASE_DIR/start.sh" <<'EOF'
#!/usr/bin/env bash
# Start every node from the generated env files (detached sanup children).
set -eu
HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
SANUP=${SANUP:-sanup}
command -v "$SANUP" >/dev/null 2>&1 || { echo "start.sh: sanup not found; set SANUP=/path/to/sanup" >&2; exit 1; }
count=0
for env in "$HERE"/node*/env; do
    dir=$(dirname "$env")
    ( set -a; . "$env"; set +a; "$SANUP" --timeout 90 >/dev/null )
    count=$((count + 1))
    echo "started $(basename "$dir")"
done
echo "started $count node(s); run $HERE/status.sh"
EOF
chmod 0755 "$BASE_DIR/start.sh"

cat > "$BASE_DIR/stop.sh" <<'EOF'
#!/usr/bin/env bash
# Stop every node started by start.sh (sanup --stop per data directory).
set -eu
HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
SANUP=${SANUP:-sanup}
for env in "$HERE"/node*/env; do
    ( set -a; . "$env"; set +a; "$SANUP" --stop >/dev/null 2>&1 || true )
    echo "stopped $(basename "$(dirname "$env")")"
done
EOF
chmod 0755 "$BASE_DIR/stop.sh"

cat > "$BASE_DIR/status.sh" <<'EOF'
#!/usr/bin/env bash
# Print one status block per node.
set -eu
HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
SANUP=${SANUP:-sanup}
for env in "$HERE"/node*/env; do
    echo "=== $(basename "$(dirname "$env")") ==="
    ( set -a; . "$env"; set +a; "$SANUP" --status 2>&1 || true )
done
EOF
chmod 0755 "$BASE_DIR/status.sh"

cat > "$BASE_DIR/README.md" <<EOF
# Local SAN topology dry run

Generated by \`deploy/bootstrap-10.sh\` for $NODES node(s), $SEEDS seed(s),
base ports api=$API_BASE p2p=$P2P_BASE peer=$PEER_BASE controller=$CONTROLLER_BASE.

Each \`node<N>/env\` is a complete \`san.env\` for one node (independent data
directory, key file, peer cache and ports). Source it and run \`sanup\`:

\`\`\`bash
export SANUP=\$(pwd)/bin/sanup     # or go build -o bin/sanup ./cmd/sanup
./start.sh                         # starts every node, detached
./status.sh
./stop.sh
\`\`\`

The runbook this mirrors (DNS, CA, genesis, onboarding, monitoring, backups,
rolling upgrades) is \`docs/public-devnet-topology.md\`.
EOF

log "wrote $NODES node(s) under $BASE_DIR"
[ "$PUBLIC" = "1" ] && log "public profile enabled (token written to each env)"
[ -n "$GENESIS_ABS" ] && log "genesis pinned: $GENESIS_ABS"
log "next: SANUP=\$(pwd)/bin/sanup $BASE_DIR/start.sh"
