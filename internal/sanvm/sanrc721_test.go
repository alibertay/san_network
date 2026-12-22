package sanvm

import (
	"os"
	"path/filepath"
	"testing"
)

func loadSANRC721(t *testing.T) string {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "..", "PENA", "examples", "SANRC721", "SANRC721.pena"))
	if err != nil {
		t.Fatalf("read SANRC721 source: %v", err)
	}
	return string(source)
}

func deploySANRC721(t *testing.T, owner, alice string) (*ContractManager, func(string, ...any) any) {
	t.Helper()
	manager := NewContractManager(NewStorage())
	bytecode, err := NewPenaParser().Parse(loadSANRC721(t))
	if err != nil {
		t.Fatalf("compile SANRC721: %v", err)
	}
	if err := manager.DeployContract("sanrc721", bytecode, nil); err != nil {
		t.Fatalf("deploy SANRC721: %v", err)
	}
	call := func(function string, args ...any) any {
		result, err := manager.CallContractFunction("sanrc721", function, args, nil)
		if err != nil {
			t.Fatalf("call %s(%v): %v", function, args, err)
		}
		return result
	}
	if got := call("init", "SAN NFT", "SANRC721", owner); got != nil {
		t.Fatalf("init returned %v, want nil", got)
	}
	if got := call("mint", owner, alice, int64(1)); toInt64Value(got) != 1 {
		t.Fatalf("mint returned %v, want 1", got)
	}
	return manager, call
}

func eventText(manager *ContractManager) string {
	if len(manager.LastLogs) == 0 {
		return ""
	}
	text, _ := manager.LastLogs[len(manager.LastLogs)-1]["value"].(string)
	return text
}

func requireEvent(t *testing.T, manager *ContractManager, want string) {
	t.Helper()
	if got := eventText(manager); got != want {
		t.Fatalf("last event = %q, want %q (all=%v)", got, want, manager.LastLogs)
	}
}

func requireCallInt(t *testing.T, manager *ContractManager, want int64, function string, args ...any) {
	t.Helper()
	result, err := manager.CallContractFunction("sanrc721", function, args, nil)
	if err != nil {
		t.Fatalf("call %s: %v", function, err)
	}
	if toInt64Value(result) != want {
		t.Fatalf("%s%v = %v, want %d", function, args, result, want)
	}
}

func TestSANRC721TransferFromReturnsSuccessAndUpdatesStateOnce(t *testing.T) {
	manager, call := deploySANRC721(t, "owner", "alice")
	bob := "bob"
	result := call("transferFrom", "alice", "alice", bob, int64(1))
	if toInt64Value(result) != 1 {
		t.Fatalf("transferFrom result = %v, want 1", result)
	}
	requireEvent(t, manager, "TRANSFER_OK: alice -> bob")
	requireCallInt(t, manager, 0, "balanceOf", "alice")
	requireCallInt(t, manager, 1, "balanceOf", bob)
	if owner := call("ownerOf", int64(1)); owner != bob {
		t.Fatalf("ownerOf(1) = %v, want bob", owner)
	}
	if approved := call("getApproved", int64(1)); approved != "" {
		t.Fatalf("getApproved(1) = %v, want empty after transfer", approved)
	}
	// A second transfer from the new owner moves the balance exactly once.
	result = call("transferFrom", bob, bob, "carol", int64(1))
	if toInt64Value(result) != 1 {
		t.Fatalf("second transferFrom result = %v, want 1", result)
	}
	requireCallInt(t, manager, 0, "balanceOf", bob)
	requireCallInt(t, manager, 1, "balanceOf", "carol")
	if owner := call("ownerOf", int64(1)); owner != "carol" {
		t.Fatalf("ownerOf(1) after second transfer = %v, want carol", owner)
	}
}

func TestSANRC721TransferFromApprovedOperator(t *testing.T) {
	manager, call := deploySANRC721(t, "owner", "alice")
	if result := call("approve", "alice", "carol", int64(1)); toInt64Value(result) != 1 {
		t.Fatalf("approve result = %v, want 1", result)
	}
	requireEvent(t, manager, "APPROVE_OK: carol")
	if approved := call("getApproved", int64(1)); approved != "carol" {
		t.Fatalf("getApproved(1) = %v, want carol", approved)
	}
	if result := call("transferFrom", "carol", "alice", "bob", int64(1)); toInt64Value(result) != 1 {
		t.Fatalf("approved transferFrom result = %v, want 1", result)
	}
	requireEvent(t, manager, "TRANSFER_OK: alice -> bob")
	if approved := call("getApproved", int64(1)); approved != "" {
		t.Fatalf("token approval not cleared: %v", approved)
	}
	requireCallInt(t, manager, 1, "balanceOf", "bob")

	if result := call("mint", "owner", "alice", int64(2)); toInt64Value(result) != 1 {
		t.Fatalf("mint(2) result = %v, want 1", result)
	}
	if result := call("setApprovalForAll", "alice", "carol", int64(1)); toInt64Value(result) != 1 {
		t.Fatalf("setApprovalForAll result = %v, want 1", result)
	}
	requireCallInt(t, manager, 1, "isApprovedForAll", "alice", "carol")
	if result := call("transferFrom", "carol", "alice", "bob", int64(2)); toInt64Value(result) != 1 {
		t.Fatalf("operator transferFrom result = %v, want 1", result)
	}
	requireCallInt(t, manager, 1, "isApprovedForAll", "alice", "carol")
	requireCallInt(t, manager, 2, "balanceOf", "bob")
}

func TestSANRC721FailedTransfersReturnZeroAndLeaveState(t *testing.T) {
	manager, call := deploySANRC721(t, "owner", "alice")

	// Unauthorized spender.
	if result := call("transferFrom", "bob", "alice", "bob", int64(1)); toInt64Value(result) != 0 {
		t.Fatalf("unauthorized transferFrom result = %v, want 0", result)
	}
	requireEvent(t, manager, "TRANSFER_FROM_FAILED: NOT_AUTHORIZED")
	if owner := call("ownerOf", int64(1)); owner != "alice" {
		t.Fatalf("owner changed after unauthorized transfer: %v", owner)
	}
	requireCallInt(t, manager, 1, "balanceOf", "alice")
	requireCallInt(t, manager, 0, "balanceOf", "bob")

	// Nonexistent token.
	if result := call("transferFrom", "alice", "alice", "bob", int64(999)); toInt64Value(result) != 0 {
		t.Fatalf("nonexistent transferFrom result = %v, want 0", result)
	}
	requireEvent(t, manager, "TRANSFER_FROM_FAILED: NOT_AUTHORIZED")
	if owner := call("ownerOf", int64(999)); owner != "" {
		t.Fatalf("ownerOf(999) = %v, want empty", owner)
	}
	requireEvent(t, manager, "OWNER_OF_FAILED: NOT_MINTED")

	// Invalid recipient.
	if result := call("mint", "owner", "alice", int64(2)); toInt64Value(result) != 1 {
		t.Fatalf("mint(2) result = %v, want 1", result)
	}
	if result := call("transferFrom", "alice", "alice", "", int64(2)); toInt64Value(result) != 0 {
		t.Fatalf("invalid recipient transferFrom result = %v, want 0", result)
	}
	requireEvent(t, manager, "TRANSFER_FAILED: INVALID_RECIPIENT")
	if owner := call("ownerOf", int64(2)); owner != "alice" {
		t.Fatalf("owner changed after invalid recipient: %v", owner)
	}
	requireCallInt(t, manager, 2, "balanceOf", "alice")
	requireCallInt(t, manager, 0, "balanceOf", "")
}
