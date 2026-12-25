"""Regression coverage for version guidance when the app cannot be identified."""

import unittest
from unittest import mock
from urllib.error import HTTPError

from update_host_fixture import HostBoundary, OLD


class UnknownAppGuidanceAcceptance(unittest.TestCase):
    def setUp(self):
        self.host = HostBoundary(self)

    def test_installed_manifest_failure_is_reported_with_the_unknown_app(self):
        original = self.host.http
        installed_asset = f"/assets/{self.host.asset_id(OLD)}"

        def fail_installed_manifest(request, **kwargs):
            if request.full_url.endswith(installed_asset):
                raise HTTPError(request.full_url, 503, "temporary", {}, None)
            return original(request, **kwargs)

        with mock.patch.object(self.host, "http", side_effect=fail_installed_manifest):
            report = self.host.check()
        from sandbox_version import lines

        self.assertEqual(report["app"]["state"], "unknown")
        self.assertEqual(report["available"]["state"], "fresh")
        self.assertIn("GitHub answered HTTP 503", "\n".join(lines(report)))

    def test_unknown_app_and_old_host_suggest_refresh_without_provisioning(self):
        self.host.host_tag = OLD
        self.host.host_commit = "a" * 40
        for instance in self.host.instances.values():
            instance["config"]["volatile.base_image"] = "f" * 64

        report = self.host.check()

        self.assertEqual(report["app"]["state"], "unknown")
        self.assertEqual(report["host"]["release"], OLD)
        self.assertIn("install.sh | sh -s -- --no-provision", report["guidance"])
        self.assertNotIn("pk upgrade", report["guidance"])
