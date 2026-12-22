package main

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"github.com/alibertay/san_network/internal/bench"
	"github.com/alibertay/san_network/internal/devnet"
	"github.com/alibertay/san_network/internal/ledger"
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
	started := time.Now()
	result := s.runActivity(kind)
	elapsedMs := float64(time.Since(started).Microseconds()) / 1000.0
	s.recordActivity(cycles, round, kind, result, elapsedMs)
}

func (s *soakState) nextToken() int64 {
	tokenID := s.nextTokenID
	s.nextTokenID++
	return tokenID
}

func (s *soakState) queryValue(node *runnerNode, contractID, function string, params []any) (any, error) {
	if params == nil {
		params = []any{}
	}
	return s.harness.Client(node.spec, false).ContractQuery(contractID, function, params)
}

func (s *soakState) queryInt(node *runnerNode, contractID, function string, params []any) (int64, error) {
	value, err := s.queryValue(node, contractID, function, params)
	if err != nil {
		return 0, err
	}
	return parseIntValue(value), nil
}

func receiptLastLog(receipt map[string]any) string {
	logs, _ := receipt["logs"].([]any)
	if len(logs) == 0 {
		return ""
	}
	entry, _ := logs[len(logs)-1].(map[string]any)
	text, _ := entry["value"].(string)
	return text
}

// actionTransfer moves 1 SAN between two distinct node wallets.
func (s *soakState) actionTransfer() activityResult {
	if len(s.nodes) < 2 {
		return activityIneligible("fewer than two nodes")
	}
	fromIndex := s.randomInt(len(s.nodes))
	toIndex := s.randomInt(len(s.nodes) - 1)
	if toIndex >= fromIndex {
		toIndex++
	}
	from := s.nodes[fromIndex]
	to := s.nodes[toIndex]
	if from.wallet == "" || to.wallet == "" {
		return activityIneligible("missing node wallet")
	}
	_, receipt, err := s.sendAndReceipt(from, map[string]any{"receiver": to.wallet, "value": "1"})
	if err != nil {
		return activityFailure(err)
	}
	if status, _ := receipt["status"].(string); status != "success" {
		return activityFailure(fmt.Errorf("transfer receipt status %q", status))
	}
	return activitySuccessVerified(fmt.Sprintf("%s->%s 1 SAN", from.name, to.name), 1)
}

// actionSANRC20 transfers SANRC20 tokens between node wallets and verifies the
// returned value, event and recipient balance.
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
	before, err := s.queryInt(source, "sanrc20", "balanceOf", []any{target.wallet})
	if err != nil {
		return activityFailure(fmt.Errorf("sanrc20 balanceOf before: %w", err))
	}
	_, receipt, err := s.sendAndReceipt(source, contractCallFields("sanrc20", "transfer",
		[]any{source.wallet, target.wallet, int64(1)}))
	if err != nil {
		return activityFailure(err)
	}
	if got := parseIntValue(receipt["return_value"]); got != 1 {
		return activityFailure(fmt.Errorf("sanrc20 transfer returned %d, want 1", got))
	}
	if last := receiptLastLog(receipt); last == "" || !containsText(last, "TRANSFER_OK") {
		return activityFailure(fmt.Errorf("sanrc20 transfer event = %q, want TRANSFER_OK", last))
	}
	after, err := s.queryInt(source, "sanrc20", "balanceOf", []any{target.wallet})
	if err != nil {
		return activityFailure(fmt.Errorf("sanrc20 balanceOf after: %w", err))
	}
	if after != before+1 {
		return activityFailure(fmt.Errorf("sanrc20 balance conservation failed: %s %d -> %d", target.name, before, after))
	}
	return activitySuccessVerified(fmt.Sprintf("%s->%s 1 SANRC20", source.name, target.name), 1)
}

// actionSANRC721 mints a token and performs an authorized transfer, verifying
// ownership and balance conservation in the same operation.
func (s *soakState) actionSANRC721() activityResult {
	if !s.deployed["sanrc721"] {
		return activityIneligible("sanrc721 contract not deployed")
	}
	if len(s.nodes) < 2 {
		return activityIneligible("fewer than two nodes")
	}
	seed := s.nodes[0]
	fromIndex := 1 + s.randomInt(len(s.nodes)-1)
	toIndex := s.randomInt(len(s.nodes))
	if toIndex == fromIndex {
		toIndex = (toIndex + 1) % len(s.nodes)
	}
	from := s.nodes[fromIndex]
	to := s.nodes[toIndex]
	if seed.wallet == "" || from.wallet == "" || to.wallet == "" {
		return activityIneligible("missing node wallet")
	}
	tokenID := s.nextToken()
	fromBefore, err := s.queryInt(seed, "sanrc721", "balanceOf", []any{from.wallet})
	if err != nil {
		return activityFailure(fmt.Errorf("sanrc721 balanceOf before: %w", err))
	}
	toBefore, err := s.queryInt(seed, "sanrc721", "balanceOf", []any{to.wallet})
	if err != nil {
		return activityFailure(fmt.Errorf("sanrc721 recipient balanceOf before: %w", err))
	}
	_, mintReceipt, err := s.sendAndReceipt(seed, contractCallFields("sanrc721", "mint",
		[]any{seed.wallet, from.wallet, tokenID}))
	if err != nil {
		return activityFailure(err)
	}
	if got := parseIntValue(mintReceipt["return_value"]); got != 1 {
		return activityFailure(fmt.Errorf("sanrc721 mint returned %d, want 1", got))
	}
	owner, err := s.queryValue(seed, "sanrc721", "ownerOf", []any{tokenID})
	if err != nil || owner != from.wallet {
		return activityFailure(fmt.Errorf("sanrc721 ownerOf(%d) after mint = %v, %v; want %s", tokenID, owner, err, from.wallet))
	}
	fromAfterMint, err := s.queryInt(seed, "sanrc721", "balanceOf", []any{from.wallet})
	if err != nil || fromAfterMint != fromBefore+1 {
		return activityFailure(fmt.Errorf("sanrc721 mint balance %s %d -> %d (%v)", from.name, fromBefore, fromAfterMint, err))
	}
	_, transferReceipt, err := s.sendAndReceipt(seed, contractCallFields("sanrc721", "transferFrom",
		[]any{from.wallet, from.wallet, to.wallet, tokenID}))
	if err != nil {
		return activityFailure(err)
	}
	if got := parseIntValue(transferReceipt["return_value"]); got != 1 {
		return activityFailure(fmt.Errorf("sanrc721 transferFrom returned %d, want 1", got))
	}
	if last := receiptLastLog(transferReceipt); last == "" || !containsText(last, "TRANSFER_OK") {
		return activityFailure(fmt.Errorf("sanrc721 transfer event = %q, want TRANSFER_OK", last))
	}
	owner, err = s.queryValue(seed, "sanrc721", "ownerOf", []any{tokenID})
	if err != nil || owner != to.wallet {
		return activityFailure(fmt.Errorf("sanrc721 ownerOf(%d) after transfer = %v, %v; want %s", tokenID, owner, err, to.wallet))
	}
	fromAfter, err := s.queryInt(seed, "sanrc721", "balanceOf", []any{from.wallet})
	if err != nil || fromAfter != fromBefore {
		return activityFailure(fmt.Errorf("sanrc721 sender balance %s %d -> %d (%v)", from.name, fromBefore, fromAfter, err))
	}
	toAfter, err := s.queryInt(seed, "sanrc721", "balanceOf", []any{to.wallet})
	if err != nil || toAfter != toBefore+1 {
		return activityFailure(fmt.Errorf("sanrc721 recipient balance %s %d -> %d (%v)", to.name, toBefore, toAfter, err))
	}
	return activitySuccessVerified(fmt.Sprintf("token %d %s->%s", tokenID, from.name, to.name), 2)
}

// actionSANRC721Invalid deliberately sends an unauthorized transferFrom and
// verifies that the contract's specified error contract (event + return 0 +
// unchanged owner/balances) is followed; this is an expected rejection, not a
// protocol failure.
func (s *soakState) actionSANRC721Invalid() activityResult {
	if !s.deployed["sanrc721"] {
		return activityIneligible("sanrc721 contract not deployed")
	}
	if len(s.nodes) < 2 {
		return activityIneligible("fewer than two nodes")
	}
	seed := s.nodes[0]
	spender := s.nodes[1]
	if seed.wallet == "" || spender.wallet == "" {
		return activityIneligible("missing node wallet")
	}
	tokenID := s.nextToken()
	_, mintReceipt, err := s.sendAndReceipt(seed, contractCallFields("sanrc721", "mint",
		[]any{seed.wallet, seed.wallet, tokenID}))
	if err != nil {
		return activityFailure(err)
	}
	if got := parseIntValue(mintReceipt["return_value"]); got != 1 {
		return activityFailure(fmt.Errorf("sanrc721 invalid-test mint returned %d, want 1", got))
	}
	ownerBalance, err := s.queryInt(seed, "sanrc721", "balanceOf", []any{seed.wallet})
	if err != nil {
		return activityFailure(fmt.Errorf("sanrc721 invalid-test balance: %w", err))
	}
	_, receipt, err := s.sendAndReceipt(seed, contractCallFields("sanrc721", "transferFrom",
		[]any{spender.wallet, seed.wallet, spender.wallet, tokenID}))
	if err != nil {
		return activityFailure(err)
	}
	if got := parseIntValue(receipt["return_value"]); got != 0 {
		return activityFailure(fmt.Errorf("unauthorized sanrc721 transfer returned %d, want 0", got))
	}
	if last := receiptLastLog(receipt); last == "" || !containsText(last, "NOT_AUTHORIZED") {
		return activityFailure(fmt.Errorf("unauthorized sanrc721 event = %q, want NOT_AUTHORIZED", last))
	}
	owner, err := s.queryValue(seed, "sanrc721", "ownerOf", []any{tokenID})
	if err != nil || owner != seed.wallet {
		return activityFailure(fmt.Errorf("unauthorized transfer changed owner: %v, %v", owner, err))
	}
	afterBalance, err := s.queryInt(seed, "sanrc721", "balanceOf", []any{seed.wallet})
	if err != nil || afterBalance != ownerBalance {
		return activityFailure(fmt.Errorf("unauthorized transfer changed balance: %d -> %d (%v)", ownerBalance, afterBalance, err))
	}
	return activityExpectedRejection(fmt.Sprintf("token %d unauthorized transfer rejected", tokenID), 2)
}

func ammAmountOut(amountIn, reserveIn, reserveOut int64, feeBps int64) int64 {
	if amountIn <= 0 || reserveIn <= 0 || reserveOut <= 0 {
		return 0
	}
	feeDen := int64(10000)
	feeNum := feeDen - feeBps
	amountInWithFee := amountIn * feeNum
	numerator := amountInWithFee * reserveOut
	denominator := reserveIn*feeDen + amountInWithFee
	if denominator == 0 {
		return 0
	}
	return numerator / denominator
}

func productAtLeast(r0, r1, n0, n1 int64) bool {
	oldProduct := new(big.Int).Mul(big.NewInt(r0), big.NewInt(r1))
	newProduct := new(big.Int).Mul(big.NewInt(n0), big.NewInt(n1))
	return newProduct.Cmp(oldProduct) >= 0
}

// actionAMM exercises add/remove liquidity and both swap directions while
// checking reserves, LP shares and the constant-product fee invariant.
func (s *soakState) actionAMM() activityResult {
	if !s.deployed["amm"] {
		return activityIneligible("amm contract not deployed")
	}
	seed := s.nodes[0]
	if seed.wallet == "" {
		return activityIneligible("missing seed wallet")
	}
	r0, err := s.queryInt(seed, "amm", "getReserves0", nil)
	if err != nil {
		return activityFailure(fmt.Errorf("amm reserves0: %w", err))
	}
	r1, err := s.queryInt(seed, "amm", "getReserves1", nil)
	if err != nil {
		return activityFailure(fmt.Errorf("amm reserves1: %w", err))
	}
	if r0 == 0 || r1 == 0 {
		_, receipt, err := s.sendAndReceipt(seed, contractCallFields("amm", "addLiquidity",
			[]any{seed.wallet, int64(1000), int64(1000)}))
		if err != nil {
			return activityFailure(err)
		}
		if got := parseIntValue(receipt["return_value"]); got != 2000 {
			return activityFailure(fmt.Errorf("amm first addLiquidity returned %d, want 2000", got))
		}
		if last := receiptLastLog(receipt); last != "ADD_LIQUIDITY_OK: FIRST_PROVIDER" {
			return activityFailure(fmt.Errorf("amm first addLiquidity event = %q", last))
		}
		newR0, err := s.queryInt(seed, "amm", "getReserves0", nil)
		if err != nil || newR0 != 1000 {
			return activityFailure(fmt.Errorf("amm reserve0 after init = %d, %v; want 1000", newR0, err))
		}
		newR1, err := s.queryInt(seed, "amm", "getReserves1", nil)
		if err != nil || newR1 != 1000 {
			return activityFailure(fmt.Errorf("amm reserve1 after init = %d, %v; want 1000", newR1, err))
		}
		lp, err := s.queryInt(seed, "amm", "balanceOfLP", []any{seed.wallet})
		if err != nil || lp != 2000 {
			return activityFailure(fmt.Errorf("amm initial LP = %d, %v; want 2000", lp, err))
		}
		return activitySuccessVerified("amm first liquidity 1000/1000", 1)
	}

	provider := seed.wallet
	if len(s.nodes) > 1 && s.nodes[1].wallet != "" {
		provider = s.nodes[1].wallet
	}
	phase := s.ammPhase
	s.ammPhase++
	switch phase % 3 {
	case 0:
		beforeLP, err := s.queryInt(seed, "amm", "balanceOfLP", []any{provider})
		if err != nil {
			return activityFailure(fmt.Errorf("amm lp before add: %w", err))
		}
		_, addReceipt, err := s.sendAndReceipt(seed, contractCallFields("amm", "addLiquidity",
			[]any{provider, r0, r1}))
		if err != nil {
			return activityFailure(err)
		}
		minted := parseIntValue(addReceipt["return_value"])
		if minted <= 0 {
			return activityFailure(fmt.Errorf("amm addLiquidity minted %d LP", minted))
		}
		addedR0, err := s.queryInt(seed, "amm", "getReserves0", nil)
		if err != nil || addedR0 != r0*2 {
			return activityFailure(fmt.Errorf("amm reserve0 after add = %d, %v; want %d", addedR0, err, r0*2))
		}
		addedR1, err := s.queryInt(seed, "amm", "getReserves1", nil)
		if err != nil || addedR1 != r1*2 {
			return activityFailure(fmt.Errorf("amm reserve1 after add = %d, %v; want %d", addedR1, err, r1*2))
		}
		midLP, err := s.queryInt(seed, "amm", "balanceOfLP", []any{provider})
		if err != nil || midLP != beforeLP+minted {
			return activityFailure(fmt.Errorf("amm LP after add = %d, %v; want %d", midLP, err, beforeLP+minted))
		}
		_, removeReceipt, err := s.sendAndReceipt(seed, contractCallFields("amm", "removeLiquidity",
			[]any{provider, minted}))
		if err != nil {
			return activityFailure(err)
		}
		if out0 := parseIntValue(removeReceipt["return_value"]); out0 != r0 {
			return activityFailure(fmt.Errorf("amm removeLiquidity returned %d, want %d", out0, r0))
		}
		finalR0, err := s.queryInt(seed, "amm", "getReserves0", nil)
		if err != nil || finalR0 != r0 {
			return activityFailure(fmt.Errorf("amm reserve0 after remove = %d, %v; want %d", finalR0, err, r0))
		}
		finalR1, err := s.queryInt(seed, "amm", "getReserves1", nil)
		if err != nil || finalR1 != r1 {
			return activityFailure(fmt.Errorf("amm reserve1 after remove = %d, %v; want %d", finalR1, err, r1))
		}
		finalLP, err := s.queryInt(seed, "amm", "balanceOfLP", []any{provider})
		if err != nil || finalLP != beforeLP {
			return activityFailure(fmt.Errorf("amm LP after remove = %d, %v; want %d", finalLP, err, beforeLP))
		}
		return activitySuccessVerified(fmt.Sprintf("amm add/remove %d/%d", r0, r1), 2)

	case 1:
		amountIn := int64(10)
		expected := ammAmountOut(amountIn, r0, r1, 30)
		if expected <= 0 {
			return activityIneligible("amm swap0For1 output would be zero")
		}
		_, receipt, err := s.sendAndReceipt(seed, contractCallFields("amm", "swap0For1",
			[]any{seed.wallet, amountIn}))
		if err != nil {
			return activityFailure(err)
		}
		if out := parseIntValue(receipt["return_value"]); out != expected {
			return activityFailure(fmt.Errorf("amm swap0For1 returned %d, want %d", out, expected))
		}
		newR0, err := s.queryInt(seed, "amm", "getReserves0", nil)
		if err != nil || newR0 != r0+amountIn {
			return activityFailure(fmt.Errorf("amm reserve0 after swap = %d, %v; want %d", newR0, err, r0+amountIn))
		}
		newR1, err := s.queryInt(seed, "amm", "getReserves1", nil)
		if err != nil || newR1 != r1-expected {
			return activityFailure(fmt.Errorf("amm reserve1 after swap = %d, %v; want %d", newR1, err, r1-expected))
		}
		if !productAtLeast(r0, r1, newR0, newR1) {
			return activityFailure(fmt.Errorf("amm swap0For1 violated constant product: %d*%d < %d*%d", newR0, newR1, r0, r1))
		}
		return activitySuccessVerified(fmt.Sprintf("amm swap0For1 %d->%d", amountIn, expected), 1)

	case 2:
		amountIn := int64(10)
		expected := ammAmountOut(amountIn, r1, r0, 30)
		if expected <= 0 {
			return activityIneligible("amm swap1For0 output would be zero")
		}
		_, receipt, err := s.sendAndReceipt(seed, contractCallFields("amm", "swap1For0",
			[]any{seed.wallet, amountIn}))
		if err != nil {
			return activityFailure(err)
		}
		if out := parseIntValue(receipt["return_value"]); out != expected {
			return activityFailure(fmt.Errorf("amm swap1For0 returned %d, want %d", out, expected))
		}
		newR0, err := s.queryInt(seed, "amm", "getReserves0", nil)
		if err != nil || newR0 != r0-expected {
			return activityFailure(fmt.Errorf("amm reserve0 after swap = %d, %v; want %d", newR0, err, r0-expected))
		}
		newR1, err := s.queryInt(seed, "amm", "getReserves1", nil)
		if err != nil || newR1 != r1+amountIn {
			return activityFailure(fmt.Errorf("amm reserve1 after swap = %d, %v; want %d", newR1, err, r1+amountIn))
		}
		if !productAtLeast(r0, r1, newR0, newR1) {
			return activityFailure(fmt.Errorf("amm swap1For0 violated constant product: %d*%d < %d*%d", newR0, newR1, r0, r1))
		}
		return activitySuccessVerified(fmt.Sprintf("amm swap1For0 %d->%d", amountIn, expected), 1)
	}
	return activityIneligible("amm phase not selected")
}

// actionKVWrite writes and reads the key/value contract through a random node.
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
	_, receipt, err := s.sendAndReceipt(node, contractCallFields("kv", "set", []any{key, value}))
	if err != nil {
		return activityFailure(err)
	}
	if status, _ := receipt["status"].(string); status != "success" {
		return activityFailure(fmt.Errorf("kv set receipt status %q", status))
	}
	got, err := s.queryInt(node, "kv", "get", []any{key})
	if err != nil {
		return activityFailure(fmt.Errorf("kv get: %w", err))
	}
	if got != value {
		return activityFailure(fmt.Errorf("kv get(%s) = %d, want %d", key, got, value))
	}
	return activitySuccessVerified(fmt.Sprintf("%s set %s=%d", node.name, key, value), 1)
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
		units, err := ledger.SanToUnits(100)
		if err != nil {
			return activityFailure(err)
		}
		_, receipt, err := s.sendAndReceipt(node, map[string]any{"validator": map[string]any{
			"command": "deposit",
			"amount":  units,
		}})
		if err != nil {
			return activityFailure(err)
		}
		if status, _ := receipt["status"].(string); status != "success" {
			return activityFailure(fmt.Errorf("stake deposit receipt status %q", status))
		}
		node.stakePhase = 1
		return activitySuccessVerified(fmt.Sprintf("%s deposit 100 SAN", node.name), 1)
	case 1:
		if s.runner.short {
			return activityIneligible(fmt.Sprintf("%s already staked; undelegate disabled in short mode", node.name))
		}
		_, receipt, err := s.sendAndReceipt(node, map[string]any{"validator": map[string]any{"command": "undelegate"}})
		if err != nil {
			return activityFailure(err)
		}
		if status, _ := receipt["status"].(string); status != "success" {
			return activityFailure(fmt.Errorf("undelegate receipt status %q", status))
		}
		node.stakePhase = 2
		node.undelegatedAt = time.Now()
		return activitySuccessVerified(fmt.Sprintf("%s undelegate", node.name), 1)
	case 2:
		if s.runner.short {
			return activityIneligible(fmt.Sprintf("%s unbonding; withdraw disabled in short mode", node.name))
		}
		unbonding := 110.0
		if s.unbondingSeconds > 0 {
			unbonding = s.unbondingSeconds + 10
		}
		if time.Since(node.undelegatedAt).Seconds() < unbonding {
			return activityIneligible(fmt.Sprintf("%s unbonding wait (%.0fs)", node.name, unbonding))
		}
		_, receipt, err := s.sendAndReceipt(node, map[string]any{"validator": map[string]any{"command": "withdraw"}})
		if err != nil {
			return activityFailure(err)
		}
		if status, _ := receipt["status"].(string); status != "success" {
			return activityFailure(fmt.Errorf("withdraw receipt status %q", status))
		}
		node.stakePhase = 0
		return activitySuccessVerified(fmt.Sprintf("%s withdraw", node.name), 1)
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
	_, receipt, err := s.sendAndReceipt(validator, map[string]any{"governance": map[string]any{
		"command":   "set_param",
		"name":      name,
		"value":     value,
		"approvals": []any{approval},
	}})
	if err != nil {
		return activityFailure(fmt.Errorf("governance set_param: %w", err))
	}
	if status, _ := receipt["status"].(string); status != "success" {
		return activityFailure(fmt.Errorf("governance receipt status %q", status))
	}
	s.governanceOK = true
	return activitySuccessVerified(fmt.Sprintf("%s set %s=%d", validator.name, name, value), 1)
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
	return activitySuccessVerified(fmt.Sprintf("restarted %s", node.name), 0)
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
	return activitySuccessVerified(fmt.Sprintf("read %s", node.name), 0)
}

func containsText(haystack, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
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
