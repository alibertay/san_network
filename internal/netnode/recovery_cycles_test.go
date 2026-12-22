package netnode

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alibertay/san_network/internal/ledger"
	"github.com/alibertay/san_network/internal/ledger/store"
)

func TestRepeatedRestartPreservesFinalizedStateWithoutDuplicateApplication(t *testing.T) {
	kv := store.NewMemoryStore(":memory:")
	vs := newValidatorSetWithKV(t, 3, kv)
	node := vs.node
	receiver := "0x" + strings.Repeat("9c", 20)

	var lastBlock *ledger.Block
	var lastTx map[string]any
	expectedBalance := int64(0)
	for cycle := 0; cycle < 3; cycle++ {
		nonce := int64(1 + cycle)
		amount := fmt.Sprintf("%d", cycle+1)
		tx := transferPayload(t, node, vs.ids[0], nonce, receiver, amount)
		block := commitProposal(t, node, vs.ids[0], []any{tx})
		node.handleFinalityVote(finalityVoteFor(t, node, vs.ids[0], block.Index, block.CurrentBlockHash))
		node.handleFinalityVote(finalityVoteFor(t, node, vs.ids[1], block.Index, block.CurrentBlockHash))
		if node.FinalizedHeight() != block.Index {
			t.Fatalf("cycle %d did not finalize", cycle)
		}
		receipt, present, err := node.store.ReceiptsForBlock(block.Index)
		if err != nil || !present || len(receipt) != 1 {
			t.Fatalf("cycle %d receipts = %v, present=%v, %v", cycle, receipt, present, err)
		}
		reloaded, err := reloadNode(t, vs, kv)
		if err != nil {
			t.Fatalf("cycle %d reload: %v", cycle, err)
		}
		if got := reloaded.FinalizedHeight(); got != block.Index {
			t.Fatalf("cycle %d finalized height = %d, want %d", cycle, got, block.Index)
		}
		if got := reloaded.FinalizedHash(); got != block.CurrentBlockHash {
			t.Fatalf("cycle %d finalized hash = %s, want %s", cycle, got, block.CurrentBlockHash)
		}
		if got := reloaded.blockchain.Tip().CurrentBlockHash; got != block.CurrentBlockHash {
			t.Fatalf("cycle %d tip hash = %s, want %s", cycle, got, block.CurrentBlockHash)
		}
		expectedBalance += int64(cycle+1) * ledger.SANBase
		if got := reloaded.blockchain.SAN[receiver]; got != expectedBalance {
			t.Fatalf("cycle %d receiver balance = %d, want %d", cycle, got, expectedBalance)
		}
		lastBlock = block
		lastTx = tx
		node = reloaded
		if node.GetTransaction(ledger.TxID(tx)) == nil {
			t.Fatalf("cycle %d tx index lost transaction", cycle)
		}
	}

	balanceBefore := node.blockchain.SAN[receiver]
	if node.simulateBlock(rawProposal(node, vs.ids[0], []any{lastTx}, 0), false) != nil {
		t.Fatal("replaying an already-applied transaction was accepted")
	}
	if got := node.blockchain.SAN[receiver]; got != balanceBefore {
		t.Fatalf("rejected duplicate changed balance: %d -> %d", balanceBefore, got)
	}
	if lastBlock == nil || node.blockchain.Tip().Index != lastBlock.Index {
		t.Fatalf("unexpected final tip after restarts")
	}
}
