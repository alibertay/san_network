package parity_test

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alibertay/san_network/internal/canonical"
	"github.com/alibertay/san_network/internal/sanvm"
)

func TestContractIDBoundaryGoPythonParity(t *testing.T) {
	python := ""
	for _, candidate := range []string{"python", "python3"} {
		if path, err := exec.LookPath(candidate); err == nil {
			python = path
			break
		}
	}
	if python == "" {
		t.Skip("no Python 3 interpreter on PATH")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cases := []string{
		"",
		"0",
		"000000",
		"123",
		"token",
		"sanrc721",
		"000sanrc721",
		strings.Repeat("9", 77),
		strings.Repeat("9", 78),
		"115792089237316195423570985008687907853269984665640564039457584007913129639935",
		"000115792089237316195423570985008687907853269984665640564039457584007913129639935",
		"115792089237316195423570985008687907853269984665640564039457584007913129639936",
		"115792089237316195423570985008687907853269984665640564039457584007913129639937",
		strings.Repeat("é", 38),
		strings.Repeat("é", 39),
	}
	request, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	script := `
import json, sys
sys.path.insert(0, sys.argv[1])
from SANVM.ContractManager import ContractManager
from utils import canonical
cases = json.loads(sys.stdin.buffer.read().decode("utf-8"))
out = {}
for value in cases:
    valid = ContractManager.is_256bit_or_smaller_str(value)
    out[value] = {"valid": valid, "canonical": canonical.dumps({value: 1}) if valid else None}
sys.stdout.write(json.dumps(out, ensure_ascii=True))
`
	command := exec.Command(python, "-c", script, root)
	command.Dir = root
	command.Stdin = bytes.NewReader(request)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("python contract-id parity driver failed: %v\n%s", err, output)
	}
	var pythonResults map[string]struct {
		Valid     bool    `json:"valid"`
		Canonical *string `json:"canonical"`
	}
	if err := json.Unmarshal(output, &pythonResults); err != nil {
		t.Fatalf("decode python results: %v\n%s", err, output)
	}
	for _, value := range cases {
		t.Run(strings.ReplaceAll(value, "/", "_"), func(t *testing.T) {
			goValid := sanvm.Is256BitOrSmallerStr(value)
			result, present := pythonResults[value]
			if !present {
				t.Fatalf("python driver did not return a result for %q", value)
			}
			if goValid != result.Valid {
				t.Fatalf("accept/reject parity mismatch for %q: Go=%v Python=%v", value, goValid, result.Valid)
			}
			if !goValid {
				if result.Canonical != nil {
					t.Fatalf("python produced canonical bytes for rejected id %q", value)
				}
				return
			}
			encoded, err := canonical.Marshal(map[string]any{value: int64(1)})
			if err != nil {
				t.Fatalf("Go canonical marshal for %q: %v", value, err)
			}
			if result.Canonical == nil || *result.Canonical != string(encoded) {
				got := "<nil>"
				if result.Canonical != nil {
					got = *result.Canonical
				}
				t.Fatalf("canonical bytes mismatch for %q:\nGo:     %s\nPython: %s", value, encoded, got)
			}
		})
	}
}
