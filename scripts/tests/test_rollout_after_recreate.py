"""After an apply that recreated containers, the operator is told a rollout
must follow (incident 2026-12-02: the broker stayed silently stopped)."""

import copy
import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from sandbox_operator_plan import created_instances
from sandbox_operator_workflow import require_saved_plan, rollout_needed, saved_created


def change(name, *actions, kind="incus_instance"):
    return {"type": kind, "name": name, "address": kind + "." + name, "change": {"actions": list(actions)}}


class RolloutAfterRecreate(unittest.TestCase):
    def test_created_and_replaced_containers_are_named(self):
        plan = {"resource_changes": [change("workspace", "delete", "create"), change("secured", "update"),
                                     change("connector", "create"), change("docker-data", "create", kind="incus_storage_volume")]}
        # The connector carries no sandbox tools, so recreating it needs no rollout.
        self.assertEqual(created_instances(plan), ["workspace"])
        self.assertEqual(created_instances({"resource_changes": [change("connector", "create")]}), [])

    def test_a_plan_that_recreates_nothing_needs_no_notice(self):
        self.assertEqual(created_instances({"resource_changes": [change("secured", "update")]}), [])
        self.assertEqual(created_instances({}), [])
        self.assertEqual(rollout_needed([]), "")

    def test_the_notice_names_the_containers_and_the_rollout(self):
        notice = rollout_needed(["workspace"])
        self.assertIn("workspace", notice)
        self.assertIn("rollout", notice)
        self.assertIn("broker", notice)


    def saved(self, **facts):
        """A saved plan and its identity, with facts plan recorded."""
        directory = Path(tempfile.mkdtemp())
        self.addCleanup(lambda: [f.unlink() for f in directory.iterdir()] and directory.rmdir())
        plan = directory / "operator.tfplan"
        plan.write_bytes(b"plan")
        identity = {"files": {"main.tf": "x"}, "image": "image", "server": "server", "options": {"replace": False, "destroy": False}}
        previous = dict(identity, plan_sha256=hashlib.sha256(b"plan").hexdigest(), **facts)
        (directory / "operator-plan.json").write_text(json.dumps(previous))
        return directory, identity

    def test_a_saved_plan_with_its_recreated_containers_still_applies(self):
        # Review of 453b671a: the recorded list is a plan fact, never an
        # input that apply recomputes, so a fresh plan/apply isn't refused.
        directory, identity = self.saved(deletion_only=False, created_instances=["workspace"])
        require_saved_plan(directory, copy.deepcopy(identity))
        self.assertEqual(saved_created(directory), ["workspace"])

    def test_a_plan_saved_by_an_older_version_still_applies_and_names_nothing(self):
        directory, identity = self.saved(deletion_only=False)
        require_saved_plan(directory, copy.deepcopy(identity))
        self.assertEqual(saved_created(directory), [])
        self.assertEqual(saved_created(directory / "missing"), [])


if __name__ == "__main__":
    unittest.main()
