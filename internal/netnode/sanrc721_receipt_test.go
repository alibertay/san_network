package netnode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sanrc721Source(t *testing.T) string {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "..", "PENA", "examples", "SANRC721", "SANRC721.pena"))
	if err != nil {
		t.Fatalf("read SANRC721 source: %v", err)
	}
	return string(source)
}

func TestSANRC721OnChainReceiptAndReturnValue(t *testing.T) {
	vs := newValidatorSet(t, 1)
	node := vs.node
	identity := vs.ids[0]
	nonce := int64(1)
	contractTx := func(function string, params []any) map[string]any {
		payload := map[string]any{
			"chain_id":  node.chainID,
			"sender":    identity.PublicKeyHex(),
			"nonce":     nonce,
			"gas_limit": int64(2_000_000),
			"gas_price": int64(1),
			"contract_code": map[string]any{
				"command":       "run",
				"contract_id":   "sanrc721",
				"function_name": function,
				"params":        params,
			},
		}
		nonce++
		return signTransaction(t, node, identity, payload).Payload
	}

	deploy := signTransaction(t, node, identity, map[string]any{
		"chain_id":  node.chainID,
		"sender":    identity.PublicKeyHex(),
		"nonce":     nonce,
		"gas_limit": int64(2_000_000),
		"gas_price": int64(1),
		"contract_code": map[string]any{
			"command":     "deploy",
			"contract_id": "sanrc721",
			"pena_code":   sanrc721Source(t),
		},
	}).Payload
	nonce++

	commitProposal(t, node, identity, []any{deploy})
	commitProposal(t, node, identity, []any{contractTx("init", []any{"SAN NFT", "SANRC721", "owner"})})
	commitProposal(t, node, identity, []any{contractTx("mint", []any{"owner", "alice", int64(1)})})

	// Direct preview before the transfer: alice owns token 1.
	ownerBefore, err := node.QueryContract("sanrc721", "ownerOf", []any{int64(1)})
	if err != nil || ownerBefore != "alice" {
		t.Fatalf("preview ownerOf(1) = %v, %v; want alice", ownerBefore, err)
	}

	transferBlock := commitProposal(t, node, identity, []any{
		contractTx("transferFrom", []any{"alice", "alice", "bob", int64(1)}),
	})
	receipt := node.GetReceipt(transferBlock.Index, 0)
	if receipt == nil {
		t.Fatalf("missing transfer receipt")
	}
	if status, _ := receipt["status"].(string); status != "success" {
		t.Fatalf("transfer receipt status = %v, want success", receipt["status"])
	}
	if got := int64Value(receipt["return_value"]); got != 1 {
		t.Fatalf("transfer receipt return_value = %v, want 1", receipt["return_value"])
	}
	logs, _ := receipt["logs"].([]any)
	if len(logs) == 0 || !strings.Contains(strings.TrimSpace(logEntryValue(logs[len(logs)-1])), "TRANSFER_OK: alice -> bob") {
		t.Fatalf("transfer receipt logs = %v, want TRANSFER_OK event", receipt["logs"])
	}

	// On-chain state matches the receipt result and updated exactly once.
	ownerAfter, err := node.QueryContract("sanrc721", "ownerOf", []any{int64(1)})
	if err != nil || ownerAfter != "bob" {
		t.Fatalf("on-chain ownerOf(1) = %v, %v; want bob", ownerAfter, err)
	}
	aliceBalance, err := node.QueryContract("sanrc721", "balanceOf", []any{"alice"})
	if err != nil || int64Value(aliceBalance) != 0 {
		t.Fatalf("on-chain balanceOf(alice) = %v, %v; want 0", aliceBalance, err)
	}
	bobBalance, err := node.QueryContract("sanrc721", "balanceOf", []any{"bob"})
	if err != nil || int64Value(bobBalance) != 1 {
		t.Fatalf("on-chain balanceOf(bob) = %v, %v; want 1", bobBalance, err)
	}
	approved, err := node.QueryContract("sanrc721", "getApproved", []any{int64(1)})
	if err != nil || approved != "" {
		t.Fatalf("on-chain getApproved(1) = %v, %v; want empty", approved, err)
	}

	// Failed transfer leaves no unintended state change and reports 0 via a
	// successful receipt with the contract failure event.
	failedBlock := commitProposal(t, node, identity, []any{
		contractTx("transferFrom", []any{"carol", "bob", "carol", int64(1)}),
	})
	failedReceipt := node.GetReceipt(failedBlock.Index, 0)
	if got := int64Value(failedReceipt["return_value"]); got != 0 {
		t.Fatalf("unauthorized receipt return_value = %v, want 0", failedReceipt["return_value"])
	}
	failedLogs, _ := failedReceipt["logs"].([]any)
	if len(failedLogs) == 0 || !strings.Contains(logEntryValue(failedLogs[len(failedLogs)-1]), "NOT_AUTHORIZED") {
		t.Fatalf("unauthorized receipt logs = %v, want NOT_AUTHORIZED", failedReceipt["logs"])
	}
	ownerFinal, _ := node.QueryContract("sanrc721", "ownerOf", []any{int64(1)})
	if ownerFinal != "bob" {
		t.Fatalf("owner changed after unauthorized transfer: %v", ownerFinal)
	}
}

func logEntryValue(raw any) string {
	entry, ok := raw.(map[string]any)
	if !ok {
		return ""
	}
	value, _ := entry["value"].(string)
	return value
}
