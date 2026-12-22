package sanvm

import (
	"testing"
)

func deployAndCall(t *testing.T, source, function string) (any, map[string]any, []map[string]any) {
	t.Helper()
	bytecode, err := NewPenaParser().Parse(source)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	manager := NewContractManager(NewStorage())
	if err := manager.DeployContract("c", bytecode, nil); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	result, err := manager.CallContractFunction("c", function, nil, nil)
	if err != nil {
		t.Fatalf("call %s: %v", function, err)
	}
	contract := manager.Storage.Contracts["c"]
	storage := StorageFromDict(asMap(contract["storage"]))
	return result, storage.Data, manager.LastLogs
}

func assertDataValue(t *testing.T, data map[string]any, key string, want any) {
	t.Helper()
	got, present := data[key]
	if !present {
		t.Fatalf("storage key %q missing; data=%v", key, data)
	}
	if toInt64Value(got) != toInt64Value(want) {
		t.Fatalf("storage[%q] = %v, want %v", key, got, want)
	}
}

func TestPrintDoesNotCorruptAssignmentDestination(t *testing.T) {
	source := `function f() {
  print("ready")
  return 7
}
function g() {
  x = f()
  return x
}
`
	result, data, logs := deployAndCall(t, source, "g")
	if toInt64Value(result) != 7 {
		t.Fatalf("g() = %v, want 7", result)
	}
	assertDataValue(t, data, "x", int64(7))
	if _, corrupted := data["ready"]; corrupted {
		t.Fatalf("print output leaked into a storage key: %v", data)
	}
	if len(logs) != 1 || logs[0]["value"] != "ready" {
		t.Fatalf("logs = %v, want one ready event", logs)
	}
}

func TestPrintConsecutiveCallsAndConsecutiveEvents(t *testing.T) {
	source := `function f() {
  print("one")
  print("two")
  return 11
}
function g() {
  print("three")
  x = f()
  print("four")
  return x
}
`
	result, data, logs := deployAndCall(t, source, "g")
	if toInt64Value(result) != 11 {
		t.Fatalf("g() = %v, want 11", result)
	}
	assertDataValue(t, data, "x", int64(11))
	for _, leaked := range []string{"one", "two", "three", "four"} {
		if _, corrupted := data[leaked]; corrupted {
			t.Fatalf("print output %q leaked into storage: %v", leaked, data)
		}
	}
	wantLogs := []string{"three", "one", "two", "four"}
	if len(logs) != len(wantLogs) {
		t.Fatalf("logs = %v, want %v", logs, wantLogs)
	}
	for i, want := range wantLogs {
		if logs[i]["value"] != want {
			t.Fatalf("log[%d] = %v, want %q", i, logs[i]["value"], want)
		}
	}
}

func TestPrintNestedCallsLocalAndGlobalState(t *testing.T) {
	source := `global_value = 10
function inner(p) {
  local = p + 1
  print("inner")
  return local
}
function outer() {
  value = inner(2)
  print("outer")
  return value + global_value
}
function top() {
  result = outer()
  other = 99
  return result
}
`
	result, data, _ := deployAndCall(t, source, "top")
	if toInt64Value(result) != 13 {
		t.Fatalf("top() = %v, want 13", result)
	}
	assertDataValue(t, data, "result", int64(13))
	assertDataValue(t, data, "other", int64(99))
	assertDataValue(t, data, "value", int64(3))
	assertDataValue(t, data, "local", int64(3))
	assertDataValue(t, data, "global_value", int64(10))
	if _, corrupted := data["inner"]; corrupted {
		t.Fatalf("inner print leaked into storage: %v", data)
	}
	if _, corrupted := data["outer"]; corrupted {
		t.Fatalf("outer print leaked into storage: %v", data)
	}
}

func TestPrintReturnValueAndStandaloneExpression(t *testing.T) {
	source := `function show() {
  print("shown")
  return 5
}
function caller() {
  before = 1
  y = show()
  after = before + y
  print(after)
  return after
}
`
	result, data, logs := deployAndCall(t, source, "caller")
	if toInt64Value(result) != 6 {
		t.Fatalf("caller() = %v, want 6", result)
	}
	assertDataValue(t, data, "before", int64(1))
	assertDataValue(t, data, "y", int64(5))
	assertDataValue(t, data, "after", int64(6))
	if len(logs) != 2 || logs[0]["value"] != "shown" || toInt64Value(logs[1]["value"]) != 6 {
		t.Fatalf("logs = %v, want shown then 6", logs)
	}
}

func TestWoofStatementDoesNotLeakReturnValue(t *testing.T) {
	source := `function helper() {
  return 42
}
function f() {
  woof helper()
  return 7
}
function g() {
  x = f()
  return x
}
`
	result, data, _ := deployAndCall(t, source, "g")
	if toInt64Value(result) != 7 {
		t.Fatalf("g() = %v, want 7", result)
	}
	assertDataValue(t, data, "x", int64(7))
	if _, corrupted := data["42"]; corrupted {
		t.Fatalf("woof return value leaked into storage key: %v", data)
	}
}

func TestPrintDirectVMStackHasNoResidualValue(t *testing.T) {
	bytecode, err := NewPenaParser().Parse(`print("top")`)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	vm := NewVM(NewStorage())
	vm.Verbose = false
	if err := vm.Execute(bytecode); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(vm.Stack) != 0 {
		t.Fatalf("top-level print left stack values: %v", vm.Stack)
	}
	if len(vm.Logs) != 1 || vm.Logs[0]["value"] != "top" {
		t.Fatalf("logs = %v", vm.Logs)
	}
}
