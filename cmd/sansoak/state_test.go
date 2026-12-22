package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alibertay/san_network/internal/devnet"
)

func TestWaitStakeReadyRequiresNodeBalanceAndHeight(t *testing.T) {
	var polls int32
	funded := int64(500) * 100_000_000
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/health":
			height := int64(0)
			if atomic.AddInt32(&polls, 1) >= 2 {
				height = 2
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "height": height})
		case strings.HasPrefix(r.URL.Path, "/account/"):
			balance := int64(0)
			if atomic.LoadInt32(&polls) >= 2 {
				balance = funded
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"address": "0xabababababababababababababababababababab", "balance_units": balance})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	state := &soakState{
		runner:  &runner{seed: 1},
		harness: &devnet.Harness{Logf: func(string, ...any) {}},
	}
	node := &runnerNode{
		name:   "N1",
		wallet: "0xabababababababababababababababababababab",
		spec:   &devnet.NodeSpec{Name: "N1", URL: server.URL},
	}
	if err := state.waitStakeReady(node, node.wallet, 500, 2*time.Second); err != nil {
		t.Fatalf("waitStakeReady did not become ready: %v", err)
	}
	if atomic.LoadInt32(&polls) < 2 {
		t.Fatalf("waitStakeReady returned before the node reported balance and height (polls=%d)", polls)
	}
}

func TestWaitStakeReadyTimesOutForUnfundedWallet(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "height": 3})
		case strings.HasPrefix(r.URL.Path, "/account/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"address": "0xabababababababababababababababababababab", "balance_units": int64(0)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	state := &soakState{
		runner:  &runner{seed: 1},
		harness: &devnet.Harness{Logf: func(string, ...any) {}},
	}
	node := &runnerNode{
		name:   "N1",
		wallet: "0xabababababababababababababababababababab",
		spec:   &devnet.NodeSpec{Name: "N1", URL: server.URL},
	}
	err := state.waitStakeReady(node, node.wallet, 500, 200*time.Millisecond)
	if err == nil {
		t.Fatal("waitStakeReady accepted an unfunded wallet")
	}
	if !strings.Contains(err.Error(), "balance=0") || !strings.Contains(err.Error(), "height=3") {
		t.Fatalf("timeout error lacks observed state: %v", err)
	}
}
