package parity

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/alibertay/san_network/internal/canonical"
	"github.com/alibertay/san_network/internal/ledger"
	"github.com/alibertay/san_network/internal/sanvm"
)

type penaProgramCase struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

type penaContractCall struct {
	Function string `json:"function"`
	Args     []any  `json:"args"`
}

type penaContractCase struct {
	Name   string             `json:"name"`
	Source string             `json:"source"`
	Calls  []penaContractCall `json:"calls"`
}

type penaParityJob struct {
	Programs  []penaProgramCase  `json:"programs"`
	Contracts []penaContractCase `json:"contracts"`
}

func runGoPenaProgram(t *testing.T, source string) map[string]any {
	t.Helper()
	bytecode, err := sanvm.NewPenaParser().Parse(source)
	result := map[string]any{"bytecode": bytecode}
	if err != nil {
		t.Fatalf("compile PENA source: %v", err)
	}
	vm := sanvm.NewVM(sanvm.NewStorage())
	vm.Verbose = false
	runErr := vm.Run(bytecode, 0, nil)
	result["error"] = goErrorName(runErr)
	result["gas_used"] = vm.GasUsed
	result["steps"] = vm.Steps
	result["pc"] = vm.PC
	result["stack"] = vm.Stack
	result["logs"] = vm.Logs
	result["storage"] = vm.Storage.ToDict()
	return result
}

func runGoPenaContract(t *testing.T, source string, calls []penaContractCall) map[string]any {
	t.Helper()
	bytecode, err := sanvm.NewPenaParser().Parse(source)
	if err != nil {
		t.Fatalf("compile contract: %v", err)
	}
	manager := sanvm.NewContractManager(sanvm.NewStorage())
	if err := manager.DeployContract("c", bytecode, nil); err != nil {
		t.Fatalf("deploy contract: %v", err)
	}
	results := make([]any, 0, len(calls))
	for _, call := range calls {
		returnValue, callErr := manager.CallContractFunction("c", call.Function, call.Args, nil)
		snapshot := manager.Storage.ToDict()
		results = append(results, map[string]any{
			"function":     call.Function,
			"return_value": returnValue,
			"error":        goErrorName(callErr),
			"gas_used":     manager.LastGasUsed,
			"logs":         manager.LastLogs,
			"state_root":   ledger.StateRoot(ledger.StateInput{Storage: snapshot, BaseFee: 1}),
			"storage":      snapshot,
		})
	}
	return map[string]any{"calls": results}
}

func TestPenaHighLevelAndContractDifferentialParity(t *testing.T) {
	if testing.Short() {
		t.Skip("differential PENA/contract parity skipped in -short mode")
	}
	python, ok := findPython()
	if !ok {
		t.Skip("no Python 3 interpreter on PATH")
	}
	root, err := parityRepoRoot()
	if err != nil {
		t.Fatalf("locate repo root: %v", err)
	}
	readSource := func(relative string) string {
		data, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			t.Fatalf("read %s: %v", relative, err)
		}
		return string(data)
	}

	printSource := `function f() {
  print("ready")
  return 7
}
function g() {
  x = f()
  return x
}
`
	nestedSource := `function helper() {
  return 42
}
function inner(p) {
  local = p + 1
  print("inner")
  return local
}
function outer() {
  woof helper()
  value = inner(2)
  print("outer")
  return value + 10
}
function top() {
  result = outer()
  print(result)
  return result
}
`
	rollbackSource := `x = 1
function mutate() {
  x = 99
  return 1 / 0
}
function get() {
  return x
}
`
	programs := []penaProgramCase{
		{Name: "print_assignment", Source: printSource + "\nwoof g()\n"},
		{Name: "woof_print_nested", Source: nestedSource + "\nwoof top()\n"},
		{Name: "collections_and_loops", Source: `items := [1, 2, 3]
book := {}
function fill() {
  for i, 0 -> 4 {
    items[i] = i * 2
    book["k" + "x"] = i
  }
  return items[2]
}
woof fill()
print(book["kx"])
`},
		{Name: "nested_return_propagation", Source: `function add(a, b) {
  return a + b
}
function twice(v) {
  return add(v, v)
}
function chain(v) {
  a = twice(v)
  b = add(a, 1)
  return b
}
print(chain(5))
`},
	}
	contracts := []penaContractCase{
		{Name: "print_assignment", Source: printSource, Calls: []penaContractCall{
			{Function: "g"},
		}},
		{Name: "woof_print_nested", Source: nestedSource, Calls: []penaContractCall{
			{Function: "top"},
		}},
		{Name: "error_rollback", Source: rollbackSource, Calls: []penaContractCall{
			{Function: "mutate"},
			{Function: "get"},
		}},
		{Name: "sanrc20", Source: readSource("PENA/examples/SANRC20/SANRC20.pena"), Calls: []penaContractCall{
			{Function: "init", Args: []any{"SAN", "SAN20", int64(18), int64(10000), "owner"}},
			{Function: "transfer", Args: []any{"owner", "alice", int64(1500)}},
			{Function: "approve", Args: []any{"owner", "bob", int64(500)}},
			{Function: "transferFrom", Args: []any{"bob", "owner", "carol", int64(300)}},
			{Function: "mint", Args: []any{"owner", "carol", int64(250)}},
			{Function: "burn", Args: []any{"alice", int64(50)}},
		}},
		{Name: "sanrc721", Source: readSource("PENA/examples/SANRC721/SANRC721.pena"), Calls: []penaContractCall{
			{Function: "init", Args: []any{"SAN NFT", "SANRC721", "owner"}},
			{Function: "mint", Args: []any{"owner", "alice", int64(1)}},
			{Function: "mint", Args: []any{"owner", "alice", int64(2)}},
			{Function: "mint", Args: []any{"owner", "alice", int64(10)}},
			{Function: "transferFrom", Args: []any{"alice", "alice", "bob", int64(1)}},
			{Function: "transferFrom", Args: []any{"alice", "alice", "bob", int64(2)}},
			{Function: "transferFrom", Args: []any{"alice", "alice", "bob", int64(10)}},
			{Function: "approve", Args: []any{"bob", "carol", int64(1)}},
			{Function: "transferFrom", Args: []any{"carol", "bob", "dave", int64(1)}},
			{Function: "transferFrom", Args: []any{"carol", "bob", "dave", int64(3)}},
			{Function: "ownerOf", Args: []any{int64(999)}},
			{Function: "transferFrom", Args: []any{"dave", "dave", "", int64(1)}},
		}},
		{Name: "amm", Source: readSource("PENA/examples/AMM/AMM.pena"), Calls: []penaContractCall{
			{Function: "init", Args: []any{"SANRC20", "USDT", int64(30), "owner"}},
			{Function: "addLiquidity", Args: []any{"alice", int64(1000), int64(1000)}},
			{Function: "swap0For1", Args: []any{"trader", int64(100)}},
			{Function: "removeLiquidity", Args: []any{"alice", int64(500)}},
			{Function: "getReserves0"},
			{Function: "getReserves1"},
		}},
	}

	job := penaParityJob{Programs: programs, Contracts: contracts}
	jobBytes, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	temp, err := os.MkdirTemp("", "san-pena-parity-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(temp)
	jobPath := filepath.Join(temp, "job.json")
	if err := os.WriteFile(jobPath, jobBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(temp, "output.json")
	driver := filepath.Join(root, "tools", "pena_parity_driver.py")
	command := exec.Command(python, driver, root, jobPath, outputPath)
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("python PENA parity driver failed: %v\n%s", err, output)
	}
	rawPython, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	var pythonOutput struct {
		Programs  map[string]string `json:"programs"`
		Contracts map[string]string `json:"contracts"`
	}
	if err := json.Unmarshal(rawPython, &pythonOutput); err != nil {
		t.Fatalf("decode Python output: %v\n%s", err, rawPython)
	}

	for _, program := range programs {
		t.Run("program/"+program.Name, func(t *testing.T) {
			goResult, err := canonical.Marshal(runGoPenaProgram(t, program.Source))
			if err != nil {
				t.Fatalf("marshal Go result: %v", err)
			}
			pyResult := pythonOutput.Programs[program.Name]
			if string(goResult) != pyResult {
				t.Fatalf("program parity mismatch:\nGo:     %s\nPython: %s", goResult, pyResult)
			}
		})
	}
	for _, contract := range contracts {
		t.Run("contract/"+contract.Name, func(t *testing.T) {
			goResult, err := canonical.Marshal(runGoPenaContract(t, contract.Source, contract.Calls))
			if err != nil {
				t.Fatalf("marshal Go contract result: %v", err)
			}
			pyResult := pythonOutput.Contracts[contract.Name]
			if string(goResult) != pyResult {
				detail := fmt.Sprintf("Go:     %s\nPython: %s", goResult, pyResult)
				if len(detail) > 12000 {
					detail = detail[:12000] + " ...(truncated)"
				}
				t.Fatalf("contract parity mismatch for %s:\n%s", contract.Name, detail)
			}
		})
	}
	if t.Failed() {
		return
	}
	// Explicit acceptance assertion for error rollback: failed call must not
	// change the contract state root compared with a subsequent read-only call.
	goRollback := runGoPenaContract(t, rollbackSource, []penaContractCall{
		{Function: "mutate"}, {Function: "get"},
	})
	calls, _ := goRollback["calls"].([]any)
	first, _ := calls[0].(map[string]any)
	second, _ := calls[1].(map[string]any)
	if first["state_root"] != second["state_root"] {
		t.Fatalf("failed contract call changed state root: %v -> %v", first["state_root"], second["state_root"])
	}
	if first["error"] != "VMError" {
		t.Fatalf("failed call error = %v, want VMError", first["error"])
	}
}
