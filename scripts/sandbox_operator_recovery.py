"""Recover native emergency state before deleting an interrupted operator."""

import json
from pathlib import Path
import re
import subprocess
import tempfile

from sandbox_operator_runtime import DELETE_SECONDS, Operator
from sandbox_operator_state import StateStore, deployment_lock
from sandbox_operator_workflow import PENDING, PLAN, IDENTITY


def retained_operator(args, server, pending):
    if pending["remote"] != args.remote or pending["server"] != server["certificate_fingerprint"]:
        raise ValueError("Retained operator belongs to another Incus server")
    if pending["deployment_project"] != args.project:
        raise ValueError("Retained operator belongs to another deployment")
    if not re.fullmatch(r"pairtask-operator-[0-9a-f]{16}", pending["project"]):
        raise ValueError("Invalid retained operator name")
    operator = Operator(args.remote, server, args.storage_pool, args.network)
    operator.project = pending["project"]
    operator.base = ["incus", "--project", operator.project]
    operator.created = True
    return operator


def recover(args, directory, server):
    with deployment_lock(directory):
        pending = json.loads((directory / PENDING).read_text())
        operator = retained_operator(args, server, pending)
        if pending.get("phase") == "launch":
            recover_launch(operator)
        else:
            recover_operation(operator, directory, pending["action"])
        for name in (PENDING, PLAN, IDENTITY):
            (directory / name).unlink(missing_ok=True)
        print(f"Recovered host state in {directory}; run plan again. If the interrupted apply had already "
              "recreated a container, finish with sandbox-provision.py rollout (pairtask upgrade) after the "
              "apply: a recreated container's sandbox tools, and so its broker, stay stopped until a rollout "
              "activates them.")


def recover_launch(operator):
    # The server may have finished deleting this project after the client timed out.
    projects = operator.incus(["incus", "project", "list", operator.remote, "--format=json"],
                              check=True, capture_output=True, text=True, timeout=DELETE_SECONDS)
    if any(item["name"] == operator.project for item in json.loads(projects.stdout)):
        operator.cleanup(timeout=DELETE_SECONDS)


def recover_operation(operator, directory, action):
    instances = operator.run("list", operator.remote, "--format=json", capture_output=True, text=True)
    for instance in json.loads(instances.stdout):
        if instance["status"] != "Stopped":
            operator.run("stop", operator.remote + instance["name"], "--force")
    if action == "apply":
        recover_state(operator, directory)
    operator.cleanup()


def recover_state(operator, directory):
    endpoint = operator.remote + f"/1.0/instances/operator/files?project={operator.project}&path=/operator/config"
    listing = json.loads(subprocess.check_output(["incus", "query", endpoint]))
    if "errored.tfstate" in listing:
        with tempfile.TemporaryDirectory(prefix="collab-state-recovery-") as temporary:
            state = Path(temporary) / "errored.tfstate"
            operator.run("file", "pull", operator.target + "/operator/config/errored.tfstate", str(state))
            StateStore(directory).save(state.read_bytes())
    if not (directory / "terraform.tfstate").exists():
        raise ValueError("No host or emergency state found; retain the operator and inspect Incus before retrying")
