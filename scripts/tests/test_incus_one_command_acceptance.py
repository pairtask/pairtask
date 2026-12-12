"""Exercise the host command against an isolated, simulated Colima VM."""

import contextlib
import copy
import io
import unittest
from unittest.mock import patch

from incus_upgrade_fixtures import HOST, observation, pins_for, transaction_for, upgrade
from incus_upgrade_runner import RecordingRunner, installs, stops
import pairtask


def new_colima():
    vm = observation()
    vm.instances = []
    vm.volumes = 0
    vm.pools = [{
        "name": "default",
        "driver": "zfs",
        "source": "/var/lib/incus/disks/default.img",
        "resolved": "/var/lib/incus/disks/default.img",
    }]
    vm.units["incus.service"] = upgrade.Unit("active", "indirect")
    vm.incus_bytes = 40 << 30
    vm.database_bytes = 2 << 20
    vm.backup_free_bytes = 1 << 30
    return vm


class ColimaRunner(RecordingRunner):
    def __init__(self, vm):
        super().__init__(vm)
        self.server = vm.server_version

    def vm(self, argv, timeout):
        result = super().vm(argv, timeout)
        if installs(argv) and result.returncode == 0:
            self.server = "7.5"
        return result


def vm_commands(runner):
    return [argv for kind, argv, _ in runner.calls if kind == "vm"]


class OneCommandAcceptance(unittest.TestCase):
    def run_host(self, runner, vm, *flags, observations=None):
        pins = pins_for(vm)
        argv = ["sandbox-host.py", "incus-upgrade", *flags]
        self.output = io.StringIO()
        with contextlib.ExitStack() as stack:
            for fixture in (
                patch.object(HOST.sys, "argv", argv),
                patch.object(HOST.sys, "stdin", io.StringIO()),
                patch.object(HOST.platform, "system", return_value="Darwin"),
                patch.object(HOST, "require_dedicated_remote"),
                patch.object(HOST.subprocess, "run", side_effect=AssertionError("real command")),
                patch.object(upgrade, "Runner", return_value=runner),
                patch.object(upgrade, "observe", side_effect=observations, return_value=vm),
                patch.object(upgrade, "trusted_pins", return_value=(pins, transaction_for(pins))),
                contextlib.redirect_stdout(self.output),
            ):
                stack.enter_context(fixture)
            HOST.main()

    def assert_no_downtime(self, runner):
        self.assertFalse(any(stops(argv) or installs(argv) for argv in vm_commands(runner)))

    def test_public_command_needs_no_manifest_and_supported_server_is_a_noop(self):
        step, = pairtask.plan(["vm", "incus-upgrade"], system="Darwin")
        self.assertEqual(step, pairtask.Step("script", ["sandbox-host.py", "incus-upgrade"]))
        vm = new_colima()
        vm.server_version = "7.5"
        runner = ColimaRunner(vm)
        self.run_host(runner, vm)
        self.assertEqual(vm_commands(runner), [])
        self.assertIn("supported", self.output.getvalue())

    def test_empty_zfs_vm_upgrades_with_database_backup_and_indirect_unit(self):
        vm = new_colima()
        runner = ColimaRunner(vm)
        self.run_host(runner, vm, "--yes")

        calls = vm_commands(runner)
        self.assertEqual(calls[0], ["apt-get", "update"])
        archive, = [argv for argv in calls if argv[:2] == ["tar", "--numeric-owner"]]
        self.assertEqual(archive[archive.index("-C") + 2:], [
            "var/lib/incus/database", "etc/subuid", "etc/subgid",
        ])
        self.assertLess(calls.index(archive), next(i for i, argv in enumerate(calls) if installs(argv)))
        self.assertEqual(runner.units, vm.units)
        self.assertFalse(any(argv[:2] in (["systemctl", "enable"], ["systemctl", "disable"])
                             and argv[-1] == "incus.service" for argv in calls))
        self.assertEqual(runner.server, "7.5")

    def test_zfs_is_blocked_if_any_project_has_an_instance_or_custom_volume(self):
        for field, value in (
            ("instances", [{"project": "another", "name": "kept", "status": "Stopped"}]),
            ("volumes", 1),
        ):
            with self.subTest(field=field):
                vm = new_colima()
                setattr(vm, field, value)
                runner = ColimaRunner(vm)
                with self.assertRaisesRegex(upgrade.UpgradeError, r"storage pool default \(zfs\)"):
                    self.run_host(runner, vm, "--yes")
                self.assert_no_downtime(runner)

    def test_candidate_still_missing_trusted_origin_after_refresh_is_blocked(self):
        vm = new_colima()
        vm.packages["incus"].origin = None
        runner = ColimaRunner(vm)
        with self.assertRaisesRegex(upgrade.UpgradeError, r"incus .*not pkgs\.zabbly\.com/incus/stable"):
            self.run_host(runner, vm, "--yes")
        self.assertEqual(vm_commands(runner)[0], ["apt-get", "update"])
        self.assert_no_downtime(runner)

    def test_instance_appearing_after_plan_is_blocked_before_shutdown(self):
        vm = new_colima()
        changed = copy.deepcopy(vm)
        changed.instances = [{"project": "another", "name": "appeared", "status": "Stopped"}]
        runner = ColimaRunner(vm)
        with self.assertRaisesRegex(upgrade.UpgradeError, r"storage pool default \(zfs\)"):
            self.run_host(runner, vm, "--yes", observations=[vm, changed, changed])
        self.assert_no_downtime(runner)

    def test_noninteractive_without_yes_keeps_service_and_packages_running(self):
        vm = new_colima()
        runner = ColimaRunner(vm)
        with self.assertRaisesRegex(upgrade.UpgradeError, r"not upgraded|terminal"):
            self.run_host(runner, vm)
        self.assertIn("--yes", self.output.getvalue())
        self.assert_no_downtime(runner)
        self.assertEqual(runner.units, vm.units)


if __name__ == "__main__":
    unittest.main()
