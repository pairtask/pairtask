import contextlib
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch


sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
SPEC = importlib.util.spec_from_file_location(
    "sandbox_host", Path(__file__).resolve().parents[1] / "sandbox-host.py"
)
host = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(host)


class HostTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.home = Path(self.temp.name)
        self.profile = self.home / ".colima" / host.PROFILE
        for target, value in (("platform.system", "Darwin"), ("platform.machine", "arm64")):
            mock = patch.object(getattr(host, target.split(".")[0]), target.split(".")[1], return_value=value)
            mock.start()
            self.addCleanup(mock.stop)
        mock = patch.object(host.Path, "home", return_value=self.home)
        mock.start()
        self.addCleanup(mock.stop)
        mock = patch.dict(host.os.environ, {}, clear=True)
        mock.start()
        self.addCleanup(mock.stop)

    def run_action(self, action, *arguments):
        with patch.object(host.sys, "argv", ["sandbox-host.py", action, *arguments]), contextlib.redirect_stdout(io.StringIO()):
            host.main()

    def test_plan_does_not_create_profile_or_invoke_commands(self):
        with patch.object(host.subprocess, "run") as run:
            self.run_action("plan")
        run.assert_not_called()
        self.assertFalse(self.profile.exists())

    def test_apply_is_repeatable_and_uses_explicit_endpoint(self):
        remote = {host.REMOTE: {"Addrs": [f"unix://{self.profile}/incus.sock"], "Protocol": "incus"}}
        server = {"environment": {"server_version": "7.5"}}

        def answer(command, **_):
            reply = server if command[:2] == ["incus", "query"] else remote
            return subprocess.CompletedProcess(command, 0, json.dumps(reply))
        with patch.object(host.shutil, "which", return_value="/bin/tool"), \
                patch.object(host.Path, "is_socket", return_value=True), \
                patch.object(host.subprocess, "run", side_effect=answer) as run:
            self.run_action("apply")
            original = (self.profile / "colima.yaml").read_bytes()
            self.run_action("apply")
        self.assertEqual(original, (self.profile / "colima.yaml").read_bytes())
        config = json.loads(original)
        self.assertIsNone(config["mounts"])
        self.assertFalse(config["forwardAgent"])
        self.assertEqual(config["runtime"], "incus")
        for call in (call for call in run.call_args_list if call.args[0][0] == "colima"):
            command = call.args[0]
            self.assertEqual(command[:3], ["colima", "start", "pairtask"])
            self.assertIn("--save-config=false", command)
            self.assertIn("--activate=false", command)
            self.assertEqual(command[-2:], ["--mount", "none"])
        queries = [call.args[0] for call in run.call_args_list if call.args[0][:2] == ["incus", "query"]]
        self.assertEqual(queries, [["incus", "query", "colima-pairtask:/1.0"]] * 2)

    def test_foreign_remote_is_rejected_before_creating_profile(self):
        remote = {host.REMOTE: {"Addrs": ["https://another-server:8443"], "Protocol": "incus"}}
        with patch.object(host.shutil, "which", return_value="/bin/tool"), \
                patch.object(host.subprocess, "run", return_value=subprocess.CompletedProcess([], 0, json.dumps(remote))) as run, \
                self.assertRaisesRegex(ValueError, "does not point"):
            self.run_action("apply")
        self.assertFalse(self.profile.exists())
        self.assertEqual(run.call_count, 1)

    def test_foreign_profile_and_drift_are_not_overwritten(self):
        self.profile.mkdir(parents=True)
        settings = self.profile / "colima.yaml"
        settings.write_text("runtime: docker\n")
        with self.assertRaisesRegex(ValueError, "not managed"):
            self.run_action("apply")
        self.assertEqual(settings.read_text(), "runtime: docker\n")
        config = host.desired_config()
        (self.profile / "pairtask-owner.json").write_text(json.dumps({"schema": 1, "config": config}))
        settings.write_text(json.dumps({**config, "forwardAgent": True}))
        with self.assertRaisesRegex(ValueError, "drifted"):
            self.run_action("apply")
        self.assertTrue(json.loads(settings.read_text())["forwardAgent"])

    def test_symlink_profile_is_not_followed(self):
        self.profile.parent.mkdir()
        elsewhere = self.home / "elsewhere"
        elsewhere.mkdir()
        self.profile.symlink_to(elsewhere, target_is_directory=True)
        with self.assertRaisesRegex(ValueError, "symlinked"):
            self.run_action("apply")
        self.assertEqual(list(elsewhere.iterdir()), [])

    def test_missing_dependency_does_not_write_configuration(self):
        with patch.object(host.shutil, "which", return_value=None), self.assertRaisesRegex(ValueError, "Install"):
            self.run_action("apply")
        self.assertFalse(self.profile.exists())

    def test_start_failure_preserves_configuration_for_retry(self):
        with patch.object(host.shutil, "which", return_value="/bin/tool"), \
                patch.object(host.subprocess, "run", side_effect=[
                    subprocess.CompletedProcess([], 0, "{}"), subprocess.CalledProcessError(1, "colima")]), \
                self.assertRaises(subprocess.CalledProcessError):
            self.run_action("apply")
        host.check_profile(self.profile, host.desired_config())

    def test_dns_plan_keeps_the_managed_profile_unchanged(self):
        config = host.desired_config()
        host.apply_profile(self.profile, config)
        with patch.object(host.subprocess, "run") as run:
            self.run_action("dns-plan", "--dns", "192.168.5.2")
        run.assert_not_called()
        host.check_profile(self.profile, config)

    def test_dns_check_uses_only_the_managed_vm_and_never_changes_it(self):
        config = host.with_dns(host.desired_config(), ["192.0.2.53"])
        host.apply_profile(self.profile, config)
        original = {p.name: p.read_bytes() for p in self.profile.iterdir()}
        with patch.object(host, "require_dedicated_remote") as remote, \
                patch.object(host.subprocess, "run", side_effect=self.dns_reply) as run, \
                patch.object(host.sys, "stdin", io.StringIO("service.example\n")):
            self.run_action("dns-check", "--service-stdin")
        remote.assert_called_once_with()
        self.assertEqual(original, {p.name: p.read_bytes() for p in self.profile.iterdir()})
        probes = [c for c in run.call_args_list if c.kwargs.get("input") == "service.example\n"]
        self.assertEqual(len(probes), 3)
        for call in run.call_args_list:
            self.assertNotIn("service.example", str(call.args))
            self.assertGreater(call.kwargs["timeout"], 0)
            self.assertLessEqual(call.kwargs["timeout"], 15)

    @staticmethod
    def dns_reply(command, **_):
        if "list" in command:
            instances = [{"name": "connector", "status": "Running",
                          "config": {"user.pairtask.role": "pairing-connector",
                                     "user.pairtask.managed": "infra/incus"}}]
            return subprocess.CompletedProcess(command, 0, json.dumps(instances))
        if "/etc/resolv.conf" in command:
            return subprocess.CompletedProcess(command, 0, "nameserver 192.0.2.53\n")
        return subprocess.CompletedProcess(command, 0, "192.0.2.44 STREAM service.example\n")

    def test_dns_check_does_not_run_on_a_foreign_remote_or_profile(self):
        with patch.object(host.subprocess, "run") as run:
            with self.assertRaisesRegex(ValueError, "No managed"):
                self.run_action("dns-check")
            host.apply_profile(self.profile, host.desired_config())
            with patch.object(host, "require_dedicated_remote", side_effect=ValueError("foreign")), \
                    self.assertRaisesRegex(ValueError, "foreign"):
                self.run_action("dns-check")
        run.assert_not_called()

    def test_dns_check_and_mutation_flags_cannot_mix(self):
        for flags in (["dns-check", "--dns", "192.0.2.1"], ["dns-check", "--default-dns"],
                      ["dns-apply", "--dns", "192.0.2.1", "--service-stdin"], ["apply", "--service-stdin"]):
            with self.subTest(flags=flags), contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                self.run_action(*flags)
        self.assertFalse(self.profile.exists())

    def test_dns_apply_persists_the_resolvers_and_can_restore_the_default(self):
        config = host.desired_config()
        host.apply_profile(self.profile, config)
        with patch.object(host, "require_stopped") as stopped:
            self.run_action("dns-apply", "--dns", "192.168.5.2", "--dns", "2001:db8::53")
            stopped.assert_called_once()
        desired = {**config, "network": {**config["network"], "dns": ["192.168.5.2", "2001:db8::53"]}}
        self.assertEqual(host.profile_config(self.profile), desired)
        host.check_profile(self.profile, desired)
        with patch.object(host, "require_stopped") as stopped:
            self.run_action("dns-apply", "--dns", "192.168.5.2", "--dns", "2001:db8::53")
            stopped.assert_not_called()
        with patch.object(host, "require_stopped"):
            self.run_action("dns-apply", "--default-dns")
        self.assertEqual(host.profile_config(self.profile), config)

    def test_dns_selection_survives_a_mount_change(self):
        host.apply_profile(self.profile, host.desired_config())
        source = self.home / "source"
        source.mkdir()
        mounts = [{"project_name": "one", "host_path": str(source), "container_readonly": True}]
        with patch.object(host, "require_stopped"):
            self.run_action("dns-apply", "--dns", "192.168.5.2")
            host.configure_profile_mounts(mounts)
        actual = host.profile_config(self.profile)
        self.assertEqual(actual["network"]["dns"], ["192.168.5.2"])
        self.assertEqual(actual["mounts"], [{"location": str(source), "writable": False}])

    def test_dns_apply_refuses_a_running_vm(self):
        config = host.desired_config()
        host.apply_profile(self.profile, config)
        active = json.dumps({"name": host.PROFILE, "status": "Running"})
        with patch.object(host.subprocess, "run", return_value=subprocess.CompletedProcess([], 0, active)), \
                self.assertRaisesRegex(ValueError, "Stop the dedicated VM"):
            self.run_action("dns-apply", "--dns", "192.168.5.2")
        host.check_profile(self.profile, config)

    def test_dns_apply_only_recovers_the_requested_interrupted_profile_change(self):
        config = host.desired_config()
        host.apply_profile(self.profile, config)
        desired = {**config, "network": {**config["network"], "dns": ["192.168.5.2"]}}
        settings = self.profile / "colima.yaml"
        settings.write_text(json.dumps(desired))
        with patch.object(host, "require_stopped"):
            self.run_action("dns-apply", "--dns", "192.168.5.2")
        self.assertEqual(host.profile_config(self.profile), desired)
        settings.write_text(json.dumps({**desired, "forwardAgent": True}))
        with patch.object(host, "require_stopped") as stopped, self.assertRaisesRegex(ValueError, "drifted"):
            self.run_action("dns-apply", "--default-dns")
        stopped.assert_not_called()
        self.assertTrue(json.loads(settings.read_text())["forwardAgent"])

    def test_dns_arguments_require_an_explicit_resolver_choice(self):
        for action, flags in (("dns-plan", []), ("dns-apply", ["--dns", "hostname"]),
                              ("dns-plan", ["--dns", "192.168.5.2", "--default-dns"]),
                              ("apply", ["--dns", "192.168.5.2"])):
            with self.subTest(action=action, flags=flags), self.assertRaises(SystemExit):
                self.run_action(action, *flags)
        self.assertFalse(self.profile.exists())


if __name__ == "__main__":
    unittest.main()
