"""Exercise rollout startup through the real workflow with a recording Incus."""

import io
import json
from contextlib import redirect_stdout
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import sandbox_operator_recovery as recovery
import sandbox_operator_runtime as runtime
import sandbox_operator_workflow as workflow


class Incus:
    def __init__(self, fail):
        self.fail = fail
        self.calls = []
        self.hung = set()
        self.projects = []
        self.instances = {}

    def __call__(self, command, **options):
        self.calls.append((command, options.get("timeout")))
        args = command[3:] if command[1] == "--project" else command[1:]
        if args[0] == self.fail or self.hung.intersection((args[0], " ".join(args[:2]))):
            raise subprocess.TimeoutExpired(command, options.get("timeout"))
        output = self.response(command[2], args)
        if options.get("stdout") not in (None, subprocess.PIPE):
            options["stdout"].write(output.encode())
        return subprocess.CompletedProcess(command, 0, output if options.get("text") else output.encode())

    def response(self, project, args):
        if args[:2] == ["project", "list"]:
            return json.dumps(self.projects)
        if args[0] == "init":
            self.instances[project] = [{"name": args[2].split(":")[1], "status": "Stopped"}]
        if args[0] == "list":
            return json.dumps(self.instances.get(project, []))
        if args[0] == "info":
            return "Name: operator\nStatus: STOPPED\n"
        if args[0] == "console":
            return "earliest " + "x" * 64000 + "\n\x1b[31mfinal boot line\n"
        return "[]"

    def step(self, word):
        return [(cmd, limit) for cmd, limit in self.calls if word in cmd]

    def scratch(self):
        return any("lab:scratch-" in " ".join(cmd) for cmd, _ in self.step("init"))


class OperatorLaunchTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.state = self.root / "terraform.tfstate"
        self.state.write_bytes(b"original state")
        self.pending = self.root / workflow.PENDING
        self.args = SimpleNamespace(remote="lab", project="deployment", network="lan", storage_pool="pool",
                                    action="apply")
        self.server = {"certificate_fingerprint": "test", "architectures": ["aarch64"]}
        self.incus = Incus("start")
        self.store = None

    def fail_launch(self):
        op = runtime.Operator("lab", self.server, "pool", "lan").using(self.incus, self.store)
        factory = Mock()
        factory.using.return_value = op
        output = io.StringIO()
        with patch.object(workflow, "prepare"), patch.object(workflow, "store_from_env"), \
                patch.object(workflow, "Operator", return_value=factory), \
                patch.object(runtime, "ensure_base", return_value=SimpleNamespace(ref="lab:base")), \
                redirect_stdout(output), self.assertRaises(ValueError) as caught:
            workflow.run_locked_operation(self.args, self.root, self.server)
        report = output.getvalue() + str(caught.exception)
        self.assertIn(self.incus.fail, report)
        self.assertIn("lab:", report)
        self.assertRegex(report.lower(), r"timed out|timeout|did not finish")
        self.assertEqual(self.state.read_bytes(), b"original state")
        for cmd, _ in self.incus.calls:
            self.assertNotIn("storage", cmd)
            self.assertNotIn("lab:deployment", cmd)
            self.assertNotIn("exec", cmd)
        return op, report

    def test_create_timeout_names_init_and_collects_state_and_bounded_log_before_cleanup(self):
        self.incus.fail = "init"
        op, report = self.fail_launch()
        self.assertFalse(self.incus.step("start"))
        self.assertIn("STOPPED", report)
        self.assertIn("final boot line", report)
        self.assertNotIn("earliest", report)
        self.assertNotIn("\x1b", report)
        self.assertLess(len(report), 4096)
        for step in ("info", "console"):
            (cmd, limit), = self.incus.step(step)
            self.assertEqual(cmd[:3], op.base)
            self.assertIn(op.target, cmd)
            self.assertTrue(0 < limit <= 15)
            self.assertLess(self.incus.calls.index((cmd, limit)), self.incus.calls.index(self.incus.step("delete")[0]))
        self.assertIn("--show-log", self.incus.step("console")[0][0])
        self.assert_cleaned(op)

    def assert_cleaned(self, op):
        self.assertFalse(self.pending.exists())
        deletes = [cmd for cmd, _ in self.incus.step("delete")]
        if self.incus.fail == "start" and not self.incus.scratch():
            self.assertIn(op.base + ["delete", op.target, "--force"], deletes)
        self.assertIn(["incus", "project", "delete", "lab:" + op.project], deletes)
        for _, limit in self.incus.step("init") + self.incus.step("start"):
            self.assertTrue(60 <= limit <= 600)
        for _, limit in self.incus.step("list") + self.incus.step("delete"):
            self.assertTrue(0 < limit <= 120)

    def test_unresponsive_diagnostics_do_not_lose_start_failure_or_skip_cleanup(self):
        self.incus.hung.update(("info", "console"))
        self.store = Mock()
        self.store.find.return_value = "b" * 64
        op, report = self.fail_launch()
        self.assertIn("start", report)
        self.assertEqual(len(self.incus.step("init")), 1)
        self.assertTrue(self.incus.step("console"))
        self.assert_cleaned(op)

    def test_cleanup_timeout_retains_recoverable_record_before_any_apply(self):
        self.incus.hung.add("list")
        op, report = self.fail_launch()
        self.assertIn("recover", report)
        self.assertEqual(json.loads(self.pending.read_text())["project"], op.project)
        self.incus.hung.clear()
        self.incus.projects = [{"name": "deployment"}, {"name": op.project}]
        with patch.object(recovery, "Operator", return_value=op), patch.object(recovery, "recover_state") as state:
            recovery.recover(self.args, self.root, self.server)
        state.assert_not_called()
        self.assert_cleaned(op)
        self.assertEqual(self.state.read_bytes(), b"original state")

    def test_recover_when_the_server_completed_project_deletion_after_the_client_timed_out(self):
        self.incus.hung.add("project delete")
        op, _ = self.fail_launch()
        self.incus.calls.clear()
        self.incus.hung.clear()
        self.incus.projects = [{"name": "deployment"}]
        with patch.object(recovery, "Operator", return_value=op), patch.object(recovery, "recover_state") as state:
            recovery.recover(self.args, self.root, self.server)
        state.assert_not_called()
        self.assertFalse(self.incus.step("delete"))
        self.assertFalse(self.pending.exists())
        self.assertEqual(self.state.read_bytes(), b"original state")

    def test_existing_interrupted_apply_still_requires_emergency_state_recovery(self):
        op = runtime.Operator("lab", self.server, "pool", "lan").using(self.incus)
        workflow.write_json(self.pending, {"project": op.project, "remote": "lab", "action": "apply",
                                           "server": "test", "deployment_project": "deployment"})
        with patch.object(recovery, "Operator", return_value=op), patch.object(
                recovery, "recover_state", side_effect=ValueError("recovery blocked")) as state:
            with self.assertRaisesRegex(ValueError, "recovery blocked"):
                recovery.recover(self.args, self.root, self.server)
        state.assert_called_once_with(op, self.root)
        self.assertTrue(self.pending.exists())
        self.assertFalse(self.incus.step("delete"))
        self.assertEqual(self.state.read_bytes(), b"original state")

    def test_scratch_start_timeout_cannot_trigger_another_bootstrap_or_drop_a_cached_image(self):
        self.store = Mock(project="pairtask-operator-prepared-run")
        self.store.find.return_value = None
        op, report = self.fail_launch()
        self.assertIn("scratch-", report)
        self.assertEqual(len(self.incus.step("init")), 1)
        self.store.discard.assert_not_called()
        self.assertTrue(any("lab:scratch-" in " ".join(cmd) for cmd, _ in self.incus.step("delete")))
        self.assert_cleaned(op)
