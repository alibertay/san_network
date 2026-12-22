package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func healthTestServer(chainID, publicKey string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":     "ok",
			"chain_id":   chainID,
			"public_key": publicKey,
		})
	}))
}

func testHostPort(t *testing.T, server *httptest.Server) (string, int) {
	t.Helper()
	address := strings.TrimPrefix(server.URL, "http://")
	host, portText, found := strings.Cut(address, ":")
	if !found {
		t.Fatalf("unexpected test server URL %q", server.URL)
	}
	port := atoiOr(portText, 0)
	if port <= 0 {
		t.Fatalf("invalid test server port %q", portText)
	}
	return host, port
}

func TestNodeHealthyIdentityRejectsOtherNetworkOrNode(t *testing.T) {
	server := healthTestServer("san-devnet-1", "key-expected")
	defer server.Close()
	host, port := testHostPort(t, server)

	if ok, detail := nodeHealthyIdentity(host, port, time.Second, "", "san-devnet-1", "key-expected"); !ok {
		t.Fatalf("matching identity rejected: %s", detail)
	}
	if ok, detail := nodeHealthyIdentity(host, port, time.Second, "", "san-other", "key-expected"); ok ||
		!strings.Contains(detail, "chain_id") {
		t.Fatalf("wrong chain identity accepted or detail missing: ok=%v detail=%q", ok, detail)
	}
	if ok, detail := nodeHealthyIdentity(host, port, time.Second, "", "san-devnet-1", "key-other"); ok ||
		!strings.Contains(detail, "public_key") {
		t.Fatalf("wrong node key accepted or detail missing: ok=%v detail=%q", ok, detail)
	}
}

func TestWaitHealthyIdentityDoesNotAcceptAnotherNodesPort(t *testing.T) {
	server := healthTestServer("san-devnet-1", "unexpected-node")
	defer server.Close()
	host, port := testHostPort(t, server)
	err := waitHealthyIdentity(host, port, 0.3, "", "san-devnet-1",
		"expected-node", os.Getpid())
	if err == nil {
		t.Fatal("waitHealthyIdentity accepted another node's healthy API")
	}
	if !strings.Contains(err.Error(), "public_key") {
		t.Fatalf("mismatch reason missing from error: %v", err)
	}
}

func TestWaitHealthyIdentityFailsWhenProcessExits(t *testing.T) {
	server := healthTestServer("san-devnet-1", "expected-node")
	defer server.Close()
	host, port := testHostPort(t, server)
	err := waitHealthyIdentity(host, port, 2, "", "san-devnet-1",
		"expected-node", 1<<30)
	if err == nil || !strings.Contains(err.Error(), "exited") {
		t.Fatalf("dead process was not detected: %v", err)
	}
}
