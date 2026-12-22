"""Run high-level PENA and contract scenarios for Go/Python differential tests."""

from __future__ import annotations

import json
import sys

sys.path.insert(0, sys.argv[1])

from blockchain.merkle import state_root as compute_state_root  # noqa: E402
from SANVM.ContractManager import ContractManager  # noqa: E402
from SANVM.pena_parser import PenaParser, compile_pena  # noqa: E402
from SANVM.Storage import Storage  # noqa: E402
from SANVM.VM import SANVirtualMachine  # noqa: E402
from utils import canonical  # noqa: E402


def run_program(source: str) -> dict:
    bytecode = compile_pena(source)
    vm = SANVirtualMachine(Storage(), verbose=False)
    failure = None
    try:
        vm.run(bytecode)
    except BaseException as exc:  # noqa: BLE001
        failure = type(exc).__name__
    return {
        "bytecode": bytecode,
        "error": failure or "",
        "gas_used": vm.gas_used,
        "steps": vm.steps,
        "pc": vm.pc,
        "stack": vm.stack,
        "logs": vm.logs,
        "storage": vm.storage.to_dict(),
    }


def run_contract_scenario(source: str, calls: list) -> dict:
    manager = ContractManager(Storage())
    bytecode = PenaParser().parse(source)
    manager.deploy_contract("c", bytecode)
    results = []
    for call in calls:
        function = call["function"]
        args = call.get("args") or []
        failure = None
        value = None
        try:
            value = manager.call_contract_function("c", function, args)
        except BaseException as exc:  # noqa: BLE001
            failure = type(exc).__name__
        snapshot = manager.storage.to_dict()
        root = compute_state_root({}, {}, {}, 0, snapshot, None, 1, 0)
        results.append(
            {
                "function": function,
                "return_value": value,
                "error": failure or "",
                "gas_used": manager.last_gas_used,
                "logs": manager.last_logs,
                "state_root": root,
                "storage": snapshot,
            }
        )
    return {"calls": results}


def main() -> int:
    job = json.loads(open(sys.argv[2], "r", encoding="utf-8").read())
    output = {"programs": {}, "contracts": {}}
    for case in job.get("programs", []):
        output["programs"][case["name"]] = canonical.dumps(
            run_program(case["source"])
        )
    for case in job.get("contracts", []):
        output["contracts"][case["name"]] = canonical.dumps(
            run_contract_scenario(case["source"], case["calls"])
        )
    with open(sys.argv[3], "w", encoding="utf-8") as sink:
        sink.write(canonical.dumps(output))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
