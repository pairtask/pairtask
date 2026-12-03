"""After an apply that recreated containers, the operator is told a rollout
must follow (incident 2026-12-02: the broker stayed silently stopped)."""

from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from sandbox_operator_plan import created_instances
from sandbox_operator_workflow import rollout_needed


def change(name, *actions, kind="incus_instance"):
    return {"type": kind, "name": name, "address": kind + "." + name, "change": {"actions": list(actions)}}


class RolloutAfterRecreate(unittest.TestCase):
    def test_created_and_replaced_containers_are_named(self):
        plan = {"resource_changes": [change("workspace", "delete", "create"), change("secured", "update"),
                                     change("connector", "create"), change("docker-data", "create", kind="incus_storage_volume")]}
        self.assertEqual(created_instances(plan), ["connector", "workspace"])

    def test_a_plan_that_recreates_nothing_needs_no_notice(self):
        self.assertEqual(created_instances({"resource_changes": [change("secured", "update")]}), [])
        self.assertEqual(created_instances({}), [])
        self.assertEqual(rollout_needed([]), "")

    def test_the_notice_names_the_containers_and_the_rollout(self):
        notice = rollout_needed(["workspace"])
        self.assertIn("workspace", notice)
        self.assertIn("rollout", notice)
        self.assertIn("broker", notice)


if __name__ == "__main__":
    unittest.main()
