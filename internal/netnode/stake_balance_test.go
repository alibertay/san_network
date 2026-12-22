package netnode

import (
	"strings"
	"testing"

	"github.com/alibertay/san_network/internal/ledger"
)

func TestStakeDepositValidAndInsufficientFunds(t *testing.T) {
	vs := newValidatorSet(t, 1)
	node := vs.node
	activeBefore := len(node.blockchain.ActiveValidators())

	target := mustIdentity(t)
	targetAddress := identityAddress(t, target)
	funding := transferPayload(t, node, vs.ids[0], 1, targetAddress, "500")
	commitProposal(t, node, vs.ids[0], []any{funding})
	if got := node.blockchain.SAN[targetAddress]; got < 500*ledger.SANBase {
		t.Fatalf("funding failed: balance %d", got)
	}
	balanceBefore := node.blockchain.SAN[targetAddress]

	valid := signTransaction(t, node, target, map[string]any{
		"chain_id": node.chainID,
		"sender":   target.PublicKeyHex(),
		"nonce":    int64(0),
		"validator": map[string]any{
			"command": "deposit",
			"amount":  int64(100) * ledger.SANBase,
		},
	}).Payload
	result, err := node.SubmitTransaction(valid)
	if err != nil {
		t.Fatalf("valid stake deposit rejected: %v", err)
	}
	if status, _ := result["status"].(string); status != "pooled" && status != "committed" {
		t.Fatalf("valid stake deposit status = %v", result["status"])
	}
	if got := node.blockchain.SAN[targetAddress]; got != balanceBefore {
		t.Fatalf("validation mutated balance before commit: got %d want %d", got, balanceBefore)
	}

	unfunded := mustIdentity(t)
	unfundedAddress := identityAddress(t, unfunded)
	insufficient := signTransaction(t, node, unfunded, map[string]any{
		"chain_id": node.chainID,
		"sender":   unfunded.PublicKeyHex(),
		"nonce":    int64(0),
		"validator": map[string]any{
			"command": "deposit",
			"amount":  int64(100) * ledger.SANBase,
		},
	}).Payload
	if _, err := node.SubmitTransaction(insufficient); err == nil || !strings.Contains(err.Error(), "insufficient balance") {
		t.Fatalf("insufficient stake deposit error = %v, want insufficient balance", err)
	}
	if got := node.blockchain.SAN[unfundedAddress]; got != 0 {
		t.Fatalf("insufficient deposit changed balance: %d", got)
	}
	if got := len(node.blockchain.ActiveValidators()); got != activeBefore {
		t.Fatalf("validator set changed: %d -> %d", activeBefore, got)
	}
}
