package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/alibertay/san_network/internal/ledger"
	"github.com/alibertay/san_network/internal/netnode"
)

type statusReport struct {
	Running            bool   `json:"running"`
	PID                int    `json:"pid,omitempty"`
	Address            string `json:"address,omitempty"`
	API                string `json:"api,omitempty"`
	DataDir            string `json:"data_dir,omitempty"`
	ChainID            string `json:"chain_id,omitempty"`
	GenesisHash        string `json:"genesis_hash,omitempty"`
	GenesisFingerprint string `json:"genesis_fingerprint,omitempty"`
	Height             int64  `json:"height"`
	FinalizedHeight    int64  `json:"finalized_height"`
	Peers              int64  `json:"peers"`
	Validators         int64  `json:"validators"`
	Balance            string `json:"balance,omitempty"`
	BalanceUnits       int64  `json:"balance_units"`
	Stake              string `json:"stake,omitempty"`
	StakeUnits         int64  `json:"stake_units"`
	ActiveValidator    bool   `json:"active_validator"`
}

// printStatus reports the node recorded in the data directory. It returns a
// non-zero code only for JSON encoding failures.
func printStatus(state nodeState, wallet string, stdout, stderr io.Writer, asJSON bool, token string) int {
	if state.TLS {
		localAPITLS = true
	}
	host := connectHost(state.Host)
	running := false
	if state.PID > 0 && processAlive(state.PID) {
		healthy, _ := nodeHealthyIdentity(host, state.APIPort, 1500*time.Millisecond, token,
			state.ChainID, state.PublicKey)
		running = healthy
	}

	report := statusReport{
		Running: running,
		PID:     state.PID,
		Address: wallet,
	}
	if state.APIPort > 0 {
		report.API = apiURL(host, state.APIPort)
	}
	if running {
		client := newClient(report.API, nil, 5*time.Second, token)
		if health, err := client.Health(); err == nil {
			report.Height = anyToInt64(health["height"])
			report.FinalizedHeight = anyToInt64(health["finalized_height"])
			report.Peers = anyToInt64(health["peers"])
			report.Validators = anyToInt64(health["validators"])
		}
		if genesis, err := client.Genesis(); err == nil {
			report.ChainID = anyToString(genesis["chain_id"])
			report.GenesisHash = anyToString(genesis["genesis_hash"])
			report.GenesisFingerprint = anyToString(genesis["genesis_fingerprint"])
		}
		if report.ChainID == "" {
			report.ChainID = state.ChainID
		}
		if wallet != "" {
			if account, err := client.Account(wallet); err == nil {
				report.BalanceUnits = anyToInt64(account["balance_units"])
				if text, ok := account["balance"].(string); ok {
					report.Balance = text
				} else {
					report.Balance = ledger.UnitsToSAN(report.BalanceUnits)
				}
			}
			record, err := client.Stake(wallet)
			if err == nil {
				report.StakeUnits = anyToInt64(record["stake_units"])
				report.Stake = ledger.UnitsToSAN(report.StakeUnits)
			}
			if validators, err := client.Validators(); err == nil {
				if records, ok := validators["validators"].([]any); ok {
					for _, raw := range records {
						if record, ok := raw.(map[string]any); ok && anyToString(record["address"]) == wallet {
							report.ActiveValidator = true
						}
					}
				}
			}
		}
	}

	if asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			fmt.Fprintf(stderr, "[sanup] cannot encode the status: %v\n", err)
			return 1
		}
		return 0
	}

	if !running {
		logf(stdout, "node is not running")
		if wallet != "" {
			logf(stdout, "wallet : %s", wallet)
			if state.APIPort > 0 {
				logf(stdout, "start it with: go run ./cmd/sanup --wallet %s", wallet)
			}
		}
		return 0
	}
	logf(stdout, "node is running (pid %d) at %s", state.PID, report.API)
	fmt.Fprintf(stdout, "  wallet           : %s\n", report.Address)
	if report.ChainID != "" {
		fmt.Fprintf(stdout, "  chain            : %s\n", report.ChainID)
	}
	if report.GenesisFingerprint != "" {
		fmt.Fprintf(stdout, "  genesis          : %s\n", report.GenesisFingerprint)
	}
	if report.GenesisHash != "" {
		fmt.Fprintf(stdout, "  genesis hash     : %s\n", report.GenesisHash)
	}
	fmt.Fprintf(stdout, "  height           : %d (finalized %d)\n", report.Height, report.FinalizedHeight)
	fmt.Fprintf(stdout, "  peers            : %d (validators %d)\n", report.Peers, report.Validators)
	fmt.Fprintf(stdout, "  balance          : %s SAN\n", report.Balance)
	if report.ActiveValidator {
		fmt.Fprintf(stdout, "  stake            : %s SAN (%d units) [active validator]\n", report.Stake, report.StakeUnits)
	} else {
		fmt.Fprintf(stdout, "  stake            : %s SAN (%d units)\n", report.Stake, report.StakeUnits)
	}
	if state.LogFile != "" {
		fmt.Fprintf(stdout, "  log              : %s\n", state.LogFile)
	}
	return 0
}

func runStatus(opts options, stdout, stderr io.Writer) int {
	dataDir, _, _, stateAddress, code := resolveIdentity(opts, stdout, stderr, false)
	if code >= 0 {
		return code
	}
	state := readState(dataDir)
	if state.Host == "" {
		state.Host = opts.host
	}
	if state.APIPort == 0 {
		state.APIPort = opts.apiPort
	}
	wallet := state.Address
	if stateAddress != "" {
		wallet = stateAddress
	}
	return printStatus(state, wallet, stdout, stderr, opts.json, opts.apiToken)
}

func runStop(opts options, stdout, stderr io.Writer) int {
	dataDir, err := filepath.Abs(opts.dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "[sanup] invalid --data-dir: %v\n", err)
		return 2
	}
	state := readState(dataDir)
	switch {
	case state.PID <= 0 || !processAlive(state.PID):
		logf(stdout, "no running node found for %s", dataDir)
	case !isNodeProcess(state.PID):
		logf(stdout, "refusing to stop pid %d: it is not a sanup node process (stale %s?)",
			state.PID, stateFileName)
		return 1
	default:
		pid := state.PID
		killProcess(pid)
		if !waitProcessExit(pid, stopGracePeriod) {
			logf(stdout, "node pid %d did not exit within %s; sending SIGKILL", pid, stopGracePeriod)
			forceKillProcess(pid)
			if !waitProcessExit(pid, stopKillWait) {
				fmt.Fprintf(stderr,
					"[sanup] error: pid %d is still alive after SIGKILL; not touching its pid file\n", pid)
				return 1
			}
		}
		logf(stdout, "stopped the node (pid %d, peer cache flushed)", pid)
	}
	removeRegistryEntry(state)
	state.PID = 0
	_ = saveState(dataDir, state)
	return 0
}

const (
	// stopGracePeriod is how long SIGTERM gets to flush the peer cache and
	// remove the registry entry before SIGKILL is sent.
	stopGracePeriod = 15 * time.Second
	// stopKillWait bounds the wait after SIGKILL.
	stopKillWait = 5 * time.Second
)

// isNodeProcess reports whether pid belongs to a sanup node executable: the
// staged child (data-dir/sanup-node[.exe]) or this launcher itself. A stale or
// tampered pid file must not let --stop kill an arbitrary process.
func isNodeProcess(pid int) bool {
	name := filepath.Base(processImageName(pid))
	if name == "" {
		return false
	}
	if strings.EqualFold(name, "sanup-node") || strings.EqualFold(name, "sanup-node.exe") {
		return true
	}
	executable, err := os.Executable()
	return err == nil && strings.EqualFold(filepath.Base(executable), name)
}

// removeRegistryEntry drops this node's record after a forced stop, since a
// killed process cannot clean up after itself.
func removeRegistryEntry(state nodeState) {
	path := netnode.DefaultPeerRegistryPath()
	if path == "" || (state.PublicKey == "" && state.APIPort == 0) {
		return
	}
	host := state.Host
	if host == "" {
		host = "127.0.0.1"
	}
	_ = netnode.RemovePeerRegistryEntry(path, state.PublicKey, host, int64(state.APIPort))
}
