"""Synthetic DNS checks use no Colima VM, real provider or network."""

import contextlib
import io
import json
from pathlib import Path
import subprocess
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import sandbox_dns_check as check
import sandbox_dns_probe as probe


SERVICE = "vpn-service.example"
A = "192.0.2.1"
B = "192.0.2.2"


def managed():
    return {"name": "connector", "status": "Running",
            "config": {"user.pairtask.role": "pairing-connector", "user.pairtask.managed": "infra/incus"}}


class SyntheticDNS:
    def __init__(self):
        self.instances = [managed()]
        self.servers = A
        self.upstream = A
        self.queries = []
        self.failures = {}
        self.log = []

    def __call__(self, command, **options):
        self.log.append(command)
        if "list" in command:
            return subprocess.CompletedProcess(command, 0, json.dumps(self.instances))
        if "cat" in command:
            server = self.servers if command[-1] == "/etc/resolv.conf" else self.upstream
            return subprocess.CompletedProcess(command, 0, f"# {SERVICE}\nnameserver {server}\n")
        site = {sys.executable: "Mac", "colima": "VM", "incus": "connector"}[command[0]]
        query = (site, options["input"].rstrip())
        self.queries.append(query)
        result = self.failures.get(query, 0)
        if isinstance(result, Exception):
            raise result
        return subprocess.CompletedProcess(command, result, f"192.0.2.45 STREAM {SERVICE}\n", SERVICE)


class DiagnosticTests(unittest.TestCase):
    def setUp(self):
        self.dns = SyntheticDNS()

    def diagnose(self, expected=(), service=SERVICE, ok=True):
        report = io.StringIO()
        with patch.object(probe.subprocess, "run", self.dns), \
                patch.object(sys, "stdin", io.StringIO(service + "\n")), \
                contextlib.redirect_stdout(report), contextlib.redirect_stderr(report):
            if ok:
                check.diagnose("lab", list(expected), bool(service))
            else:
                with self.assertRaises(ValueError) as caught:
                    check.diagnose("lab", list(expected), bool(service))
                self.assertNotIn(service, str(caught.exception))
        for private in (SERVICE, "192.0.2.", "vpn-service"):
            self.assertNotIn(private, report.getvalue())
            self.assertNotIn(private, repr(self.dns.log))
        return report.getvalue()

    def test_default_and_service_use_system_resolvers_only(self):
        report = self.diagnose()
        self.assertIn("default DNS forwarding", report)
        self.assertIn("Service lookup in connector: resolved", report)
        self.assertIn("pause state", report)
        self.assertEqual(self.dns.queries, [(hop, name) for name in (check.PUBLIC, SERVICE)
                                            for hop in ("Mac", "VM", "connector")])
        self.assertEqual(self.dns.log[-1], ["incus", "--project", "lab", "exec", "colima-pairtask:connector",
                                             "-T", "--user", "65534", "--group", "65534", "--", *probe.GUEST_LOOKUP])

    def test_service_can_fail_with_a_working_public_lookup(self):
        self.dns.failures[("connector", SERVICE)] = 123
        report = self.diagnose(ok=False)
        self.assertIn("Public lookup in connector: resolved", report)
        self.assertIn("Service lookup in connector: lookup failed", report)
        self.assertIn("Service lookup in VM: resolved", report)

    def test_mac_vpn_failure_keeps_the_service_name_on_the_mac(self):
        self.dns.failures[("Mac", SERVICE)] = 2
        report = self.diagnose(ok=False)
        self.assertIn("VPN first", report)
        self.assertNotIn(("VM", SERVICE), self.dns.queries)
        self.assertNotIn(("connector", SERVICE), self.dns.queries)

    def test_saved_change_without_guest_change_fails_until_effective_and_on_rollback(self):
        self.dns.servers = "127.0.0.53"
        for saved, effective, ok in [(A, A, True), (B, A, False), (B, B, True), (B, B, True),
                                     (A, B, False), (A, A, True)]:
            with self.subTest(saved=saved, effective=effective):
                self.dns.queries.clear()
                self.dns.upstream = effective
                report = self.diagnose([saved], ok=ok)
                self.assertEqual("differ" in report, not ok)
                self.assertEqual(("VM", SERVICE) in self.dns.queries, ok)
                self.assertEqual(("connector", SERVICE) in self.dns.queries, ok)

    def test_custom_resolver_has_to_work_for_public_and_private_names(self):
        for name in (check.PUBLIC, SERVICE):
            with self.subTest(name=name):
                self.dns.failures = {("VM", name): 123}
                report = self.diagnose([A], ok=False)
                self.assertIn("match the saved profile", report)
                self.assertIn("in VM: lookup failed", report)

    def test_unknown_resolver_cannot_validate_a_custom_profile(self):
        self.dns.servers = "not-an-address"
        self.assertIn("Could not verify", self.diagnose([A], ok=False))
        self.assertNotIn(("VM", SERVICE), self.dns.queries)

    def test_extra_upstream_cannot_receive_private_names(self):
        self.dns.servers = "127.0.0.53"
        self.dns.upstream = A + "\nnameserver " + B
        self.assertIn("differ", self.diagnose([A], ok=False))
        self.assertNotIn(("VM", SERVICE), self.dns.queries)
        self.assertNotIn(("connector", SERVICE), self.dns.queries)

    def test_timeouts_are_distinct_from_unavailable_transport(self):
        self.dns.failures[("connector", SERVICE)] = 124
        self.dns.failures[("VM", SERVICE)] = subprocess.TimeoutExpired(SERVICE, 9)
        report = self.diagnose(ok=False)
        self.assertIn("in connector: lookup timed out", report)
        self.assertIn("in VM: check unavailable", report)
        self.dns.failures[("Mac", SERVICE)] = subprocess.TimeoutExpired(SERVICE, 9)
        self.assertIn("on Mac: lookup timed out", self.diagnose(ok=False))

    def test_stopped_or_unrelated_connector_never_receives_the_probe(self):
        for instance in (dict(managed(), status="Stopped"), dict(managed(), config={}),
                         dict(managed(), config={"user.pairtask.role": "peer-connector-probe"}),
                         dict(managed(), config={"user.pairtask.role": "pairing-connector"})):
            with self.subTest(instance=instance):
                self.dns.instances = [instance]
                self.assertIn("unverified", self.diagnose(ok=False))
                self.assertFalse(any("exec" in command for command in self.dns.log))

    def test_no_connector_makes_the_limited_scope_explicit(self):
        self.dns.instances = []
        report = self.diagnose(service="")
        self.assertIn("Mac and VM only", report)
        self.assertEqual(self.dns.queries, [("Mac", check.PUBLIC), ("VM", check.PUBLIC)])

    def test_managed_probe_is_not_a_pairing_connector(self):
        row = managed()
        row["config"]["user.pairtask.role"] = "peer-connector-probe"
        self.dns.instances = [row]
        self.assertIn("Mac and VM only", self.diagnose())
        self.assertFalse(any("exec" in command for command in self.dns.log))
        self.assertIn(("VM", SERVICE), self.dns.queries)

    def test_literal_and_duplicate_service_do_not_start_more_lookups(self):
        for value in ("192.0.2.1", "2001:db8::1", check.PUBLIC.upper() + "."):
            with self.subTest(value=value):
                self.dns.queries.clear()
                self.diagnose(service=value)
                self.assertEqual(len(self.dns.queries), 3)

    def test_rejects_bad_names_before_any_call_without_printing_them(self):
        for value in ("--help", "x:99", "a" * 64, "x..y", "x@y", "https://service.example", "x y", "127.1"):
            with self.subTest(value=value):
                self.diagnose(service=value, ok=False)
        self.assertFalse(self.dns.log)

    def test_probe_needs_a_result_and_never_relays_arbitrary_output(self):
        with patch.object(probe, "run", return_value=subprocess.CompletedProcess([], 0, SERVICE)):
            self.assertEqual(probe.lookup(SERVICE), probe.UNAVAILABLE)
        with patch.object(probe, "run", side_effect=OSError(SERVICE)):
            self.assertEqual(probe.lookup(SERVICE, probe.VM), probe.UNAVAILABLE)
            self.assertEqual(probe.connector("lab").problem, probe.UNAVAILABLE)

    def test_bad_inventory_cannot_be_mistaken_for_a_missing_connector(self):
        for rows in ({}, [None], [{}], [{"name": []}], [managed(), managed()]):
            with self.subTest(rows=rows):
                self.dns.instances = rows
                self.assertIn("unverified", self.diagnose(ok=False))
        self.assertFalse(any("exec" in command for command in self.dns.log))

    def test_resolver_order_and_address_family_are_preserved(self):
        text = f"search {SERVICE}\nnameserver 2001:db8::53\n nameserver {A} # local\n"
        self.assertEqual(probe.nameservers(text), ["2001:db8::53", A])
        self.assertEqual(probe.nameservers(text + "nameserver\n"), [])
