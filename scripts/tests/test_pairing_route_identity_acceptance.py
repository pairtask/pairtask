"""The installed pairing proof signs with disposable operator identities."""

import os
from pathlib import Path
import runpy
import subprocess
import tempfile
import unittest
from unittest.mock import Mock, patch


ROOT = Path(__file__).resolve().parents[2]
ROUTE = runpy.run_path(str(ROOT / "scripts/sandbox-pairing-route.py"))
HOST = ROUTE["HostBroker"]
IDENTITY = "PAIRTASK_IDENTITY_DIR"


class PairingRouteIdentityTests(unittest.TestCase):
    def test_host_init_and_send_share_a_private_fixture_directory(self):
        with tempfile.TemporaryDirectory() as directory, patch.object(HOST, "start"):
            work = Path(directory)
            host = HOST({"pairtask": "pairtask"}, work, "192.0.2.1")
            try:
                with patch.dict(os.environ, {IDENTITY: "/caller/identity"}), patch("subprocess.run") as run:
                    run.return_value = subprocess.CompletedProcess([], 0, "", "")
                    ROUTE["make_operator_key"](host.operator_cli)
                    host.operator_cli("contact", "send", "peer", "hello", "--json")
                    self.assertEqual(os.environ[IDENTITY], "/caller/identity")
                    dirs = [call.kwargs.get("env", {}).get(IDENTITY) for call in run.call_args_list]
                self.assertEqual(len(dirs), 2)
                self.assertTrue(dirs[0], "host operator would use the caller's key directory")
                self.assertEqual(dirs[0], dirs[1])
                self.assertIn(work.resolve(), Path(dirs[0]).resolve().parents)
            finally:
                host.stop()

    def test_both_keys_must_exist_before_live_delivery(self):
        secured, host = Mock(), Mock()
        status = subprocess.CompletedProcess([], 0, '{"pairing_result":{"self_identity":"key"}}', "")
        secured.operator.return_value = host.pair.return_value = status
        secured.operator_cli.return_value = status
        host.operator_cli.return_value = subprocess.CompletedProcess([], 1, "", "init refused")
        with patch.object(ROUTE["pairing_live_checks"], "prove_live") as live:
            with self.assertRaisesRegex(ValueError, "init refused"):
                ROUTE["prove_live"](secured, host)
            live.assert_not_called()
        for side in (secured, host):
            side.operator_cli.assert_called_once_with("identity", "init", "--no-recovery", "--json")
