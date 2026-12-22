package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/alibertay/san_network/internal/bench"
	"github.com/alibertay/san_network/internal/devnet"
)

// kvContractSource is the simple storage contract used for write/read
// activity (the same source cmd/sane2e deploys).
const kvContractSource = `data := {}
counter := 0

function set(k, v) {
  data[k] = v
}
function get(k) {
  return data[k]
}
function inc() {
  counter = counter + 1
  return counter
}
function count() {
  return counter
}
`

// readContractSource loads a PENA example from the repository.
func readContractSource(directory, name string) (string, error) {
	root, err := bench.RepoRoot()
	if err != nil {
		return "", err
	}
	if directory == "" {
		return kvContractSource, nil
	}
	data, err := os.ReadFile(filepath.Join(root, "PENA", "examples", directory, name))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// tick runs one activity step. Activity is sequential by design: it keeps
// the RNG deterministic, avoids nonce races and lets sampling observe a
// quiescent-enough chain. The scheduler rotates through a seeded permutation
// of every enabled category so each category is selected once per round.
func (s *soakState) tick(cycles int64) {
	kind, round := s.scheduler.Next()
	result := s.runActivity(kind)
	s.recordActivity(cycles, round, kind, result)
}

// actionTransfer moves 1 SAN between two node wallets.
func (s *soakState) actionTransfer() activityResult {
	if len(s.nodes) < 2 {
		return activityIneligible("fewer than two nodes")
	}
	from := s.nodes[s.randomInt(len(s.nodes))]
	to := s.nodes[s.randomInt(len(s.nodes))]
	if from == to {
		to = s.nodes[(s.randomInt(len(s.nodes)))%len(s.nodes)]
	}
	if from.wallet == "" || to.wallet == "" {
		return activityIneligible("missing node wallet")
	}
	_, err := s.send(from, map[string]any{"receiver": to.wallet, "value": "1"})
	if err != nil {
		return activityFailure(err)
	}
	return activitySuccess(fmt.Sprintf("%s->%s 1 SAN", from.name, to.name))
}

// actionSANRC20 transfers SANRC20 tokens between node wallets.
func (s *soakState) actionSANRC20() activityResult {
	if !s.deployed["sanrc20"] {
		return activityIneligible("sanrc20 contract not deployed")
	}
	if len(s.nodes) < 2 {
		return activityIneligible("fewer than two nodes")
	}
	source := s.nodes[0]
	target := s.nodes[1+s.randomInt(len(s.nodes)-1)]
	if source.wallet == "" || target.wallet == "" {
		return activityIneligible("missing node wallet")
	}
	_, err := s.send(source, contractCallFields("sanrc20", "transfer",
		[]any{source.wallet, target.wallet, int64(1)}))
	if err == nil {
		_, err = s.harness.Client(source.spec, false).ContractQuery("sanrc20", "balanceOf", []any{target.wallet})
	}
	if err != nil {
		return activityFailure(err)
	}
	return activitySuccess(fmt.Sprintf("%s->%s 1 SANRC20", source.name, target.name))
}

// actionKVWrite writes and reads the key/value contract.
func (s *soakState) actionKVWrite() activityResult {
	if !s.deployed["kv"] {
		return activityIneligible("kv contract not deployed")
	}
	node := s.nodes[s.randomInt(len(s.nodes))]
	if node.wallet == "" {
		return activityIneligible("missing node wallet")
	}
	key := fmt.Sprintf("k%d", s.randomInt(1000))
	value := int64(s.randomInt(100000))
	_, err := s.send(node, contractCallFields("kv", "set", []any{key, value}))
	if err == nil {
		_, err = s.harness.Client(node.spec, false).ContractQuery("kv", "get", []any{key})
	}
	if err != nil {
		return activityFailure(err)
	}
	return activitySuccess(fmt.Sprintf("%s set %s=%d", node.name, key, value))
}

// actionStake advances the staking lifecycle on a joiner wallet: deposit,
// then (long mode only) undelegate after a delay and withdraw once the
// unbonding period elapsed.
func (s *soakState) actionStake() activityResult {
	if len(s.nodes) < 2 {
		return activityIneligible("fewer than two nodes")
	}
	node := s.nodes[1+s.randomInt(len(s.nodes)-1)]
	if node.wallet == "" {
		return activityIneligible("missing node wallet")
	}
	switch node.stakePhase {
	case 0:
		account, err := s.harness.Client(node.spec, false).Account(node.wallet)
		if err != nil {
			return activityFailure(fmt.Errorf("read balance for %s: %w", node.name, err))
		}
		if devnet.ToInt64(account["balance_units"]) < 150*int64(1e8) {
			return activityIneligible(fmt.Sprintf("%s balance below 150 SAN", node.name))
		}
		if _, err := s.depositStake(node, 100); err != nil {
			return activityFailure(err)
		}
		node.stakePhase = 1
		return activitySuccess(fmt.Sprintf("%s deposit 100 SAN", node.name))
	case 1:
		if s.runner.short {
			return activityIneligible(fmt.Sprintf("%s already staked; undelegate disabled in short mode", node.name))
		}
		if _, err := s.send(node, map[string]any{"validator": map[string]any{"command": "undelegate"}}); err != nil {
			return activityFailure(err)
		}
		node.stakePhase = 2
		node.undelegatedAt = time.Now()
		return activitySuccess(fmt.Sprintf("%s undelegate", node.name))
	case 2:
		if s.runner.short {
			return activityIneligible(fmt.Sprintf("%s unbonding; withdraw disabled in short mode", node.name))
		}
		// The unbonding period is measured in blocks; the devnet produces
		// roughly one block per second, so wait that many seconds plus slack.
		unbonding := 110.0
		if s.unbondingSeconds > 0 {
			unbonding = s.unbondingSeconds + 10
		}
		if time.Since(node.undelegatedAt).Seconds() < unbonding {
			return activityIneligible(fmt.Sprintf("%s unbonding wait (%.0fs)", node.name, unbonding))
		}
		if _, err := s.send(node, map[string]any{"validator": map[string]any{"command": "withdraw"}}); err != nil {
			return activityFailure(err)
		}
		node.stakePhase = 0
		return activitySuccess(fmt.Sprintf("%s withdraw", node.name))
	default:
		return activityIneligible(fmt.Sprintf("%s unknown stake phase %d", node.name, node.stakePhase))
	}
}

// actionGovernance submits one safe no-op parameter change (same value as the
// genesis parameter) approved by the staked validator.
func (s *soakState) actionGovernance() activityResult {
	if s.governanceOK {
		return activityIneligible("governance set_param already applied")
	}
	validator := s.stakedNode()
	if validator == nil {
		return activityIneligible("no staked validator available")
	}
	name := "min_block_interval_ms"
	value := s.genesisParameter(name)
	if value == 0 {
		return activityIneligible("genesis parameter unavailable")
	}
	client := s.harness.Client(validator.spec, true)
	approval, err := client.GovernanceApproval(name, value, &validator.localNonce)
	if err != nil {
		return activityFailure(fmt.Errorf("governance approval: %w", err))
	}
	_, err = s.send(validator, map[string]any{"governance": map[string]any{
		"command":   "set_param",
		"name":      name,
		"value":     value,
		"approvals": []any{approval},
	}})
	if err != nil {
		return activityFailure(fmt.Errorf("governance set_param: %w", err))
	}
	s.governanceOK = true
	return activitySuccess(fmt.Sprintf("%s set %s=%d", validator.name, name, value))
}

// actionChurn restarts a random joiner after a cooldown, which exercises
// catch-up, reconnection and the readiness transitions.
func (s *soakState) actionChurn() activityResult {
	if len(s.nodes) < 2 {
		return activityIneligible("fewer than two nodes")
	}
	if !s.lastRestart.IsZero() && time.Since(s.lastRestart) < 45*time.Second {
		return activityIneligible("restart cooldown active")
	}
	node := s.nodes[1+s.randomInt(len(s.nodes)-1)]
	s.lastRestart = time.Now()
	s.runner.logf("churn: restarting %s", node.name)
	if err := s.harness.StopNode(node.spec); err != nil {
		s.runner.logf("churn: stop %s: %v", node.name, err)
	}
	time.Sleep(2 * time.Second)
	if err := s.harness.StartJoiner(node.spec); err != nil {
		return activityFailure(fmt.Errorf("churn restart: %w", err))
	}
	if err := s.harness.WaitHealthy(node.spec, 60*time.Second); err != nil {
		return activityFailure(fmt.Errorf("churn healthy: %w", err))
	}
	if err := s.harness.WaitSynced(node.spec, 60*time.Second); err != nil {
		return activityFailure(fmt.Errorf("churn sync: %w", err))
	}
	return activitySuccess(fmt.Sprintf("restarted %s", node.name))
}

// actionRead queries state without submitting anything.
func (s *soakState) actionRead() activityResult {
	node := s.nodes[s.randomInt(len(s.nodes))]
	client := s.harness.Client(node.spec, false)
	performed := false
	if s.deployed["kv"] {
		if _, err := client.ContractQuery("kv", "count", nil); err != nil {
			return activityFailure(fmt.Errorf("contract read: %w", err))
		}
		performed = true
	}
	if node.wallet != "" {
		if _, err := client.Account(node.wallet); err != nil {
			return activityFailure(fmt.Errorf("account read: %w", err))
		}
		performed = true
	}
	if !performed {
		return activityIneligible("no readable wallet or contract")
	}
	return activitySuccess(fmt.Sprintf("read %s", node.name))
}

// stakedNode returns a validator wallet that can approve governance changes.
func (s *soakState) stakedNode() *runnerNode {
	for _, node := range s.nodes {
		if node.stakePhase == 1 {
			return node
		}
	}
	return nil
}

// genesisParameter returns a genesis parameter in base units.
func (s *soakState) genesisParameter(name string) int64 {
	genesis, err := s.harness.Client(s.nodes[0].spec, false).Genesis()
	if err != nil {
		return 0
	}
	parameters, _ := genesis["parameters"].(map[string]any)
	return parseIntValue(parameters[name])
}

// unbondingSeconds caches the unbonding period (in blocks, ~= seconds).
func (s *soakState) setupUnbonding() {
	validators, err := s.harness.Client(s.nodes[0].spec, false).Validators()
	if err != nil {
		return
	}
	period := devnet.ToInt64(validators["unbonding_period"])
	if period > 0 {
		s.unbondingSeconds = float64(period)
	}
}
