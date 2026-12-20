"""An old latest tag must not hide an app update behind a host-only step."""

import json
import sys
import unittest
from unittest import mock

from update_host_fixture import HostBoundary, NEW, OLD, SCRIPTS, manifest

with mock.patch.object(sys, "path", [str(SCRIPTS), *sys.path]):
    import sandbox_version


class ManualUpdateRefreshAcceptance(unittest.TestCase):
    def setUp(self):
        self.host = HostBoundary(self)
        self.host.deploy(NEW)

    def prime(self, age=4 * 3600):
        report = self.host.check()
        path = self.host.root / "pairtask" / "version-cache.json"
        cache = json.loads(path.read_text())
        cache[self.host.repo]["latest"]["checked_at"] -= age
        path.write_text(json.dumps(cache))
        self.host.requests.clear()
        self.host.latest = "v101"
        self.host.manifests[self.host.latest] = manifest("d" * 40, "3" * 64)
        return report

    def assert_one_check(self):
        self.assertEqual(self.host.requests, ["https://api.github.com/repos/pairtask/pairtask/releases/latest"])

    def test_old_host_and_current_app_find_new_app_before_host_only_advice(self):
        self.host.host_tag, self.host.host_commit = OLD, "a" * 40
        self.assertIn("--no-provision", self.prime()["guidance"])
        report = self.host.check(refresh=False)
        self.assert_one_check()
        self.assertEqual(report["available"]["release"], "v101")
        self.assertEqual(report["available"]["state"], "fresh")
        self.assertEqual(report["update"]["action"], "update_host")
        self.assertNotIn("--no-provision", report["guidance"])
        self.assertEqual(self.host.check(refresh=False)["available"]["release"], "v101")
        self.assert_one_check()

    def test_current_app_and_host_recheck_before_saying_current(self):
        self.assertEqual(self.prime(age=300)["update"]["state"], "current")
        report = self.host.check(refresh=False)
        self.assert_one_check()
        self.assertEqual(report["update"]["state"], "update_available")

    def test_recent_answer_and_known_app_update_still_use_cache(self):
        self.prime(age=120)
        report = self.host.check(refresh=False)
        self.assertEqual(report["update"]["state"], "current")
        self.assertNotIn("--refresh", " ".join(sandbox_version.lines(report)))
        self.assertEqual(self.host.requests, [])
        self.host.deploy(OLD)
        self.host.latest = NEW
        self.prime()
        self.assertEqual(self.host.check(refresh=False)["guidance"], "pk upgrade")
        self.assertEqual(self.host.requests, [])

    def test_non_build_tags_in_cache_and_latest_never_suggest_a_step(self):
        self.prime()
        path = self.host.root / "pairtask" / "version-cache.json"
        cache = json.loads(path.read_text())
        cache[self.host.repo]["latest"]["tag"] = "bundles-" + "c" * 40
        path.write_text(json.dumps(cache))
        self.host.latest_fields = {"tag_name": "v1.2.3"}
        report = self.host.check(refresh=False)
        self.assert_one_check()
        self.assertEqual(report["update"], {"state": "check_failed", "action": "none"})
        self.assertEqual(report["guidance"], "")

    def test_failed_check_keeps_age_and_suggests_a_scoped_refresh(self):
        self.host.project = "team-two"
        self.prime()
        self.host.http_error = 503
        report = self.host.check(refresh=False)
        self.assert_one_check()
        self.assertEqual(report["available"]["state"], "stale")
        self.assertEqual(report["available"]["release"], NEW)
        self.assertGreaterEqual(report["available"]["age_seconds"], 4 * 3600)
        output = "\n".join(sandbox_version.lines(report))
        self.assertIn("HTTP 503", output)
        self.assertIn("pairtask version --refresh --project team-two", output)
        self.assertNotIn("update:    up to date", output)

    def test_explicit_and_expired_failures_are_not_retried(self):
        for refresh, age in [(True, 3600), (False, 7 * 3600)]:
            with self.subTest(refresh=refresh):
                self.host.http_error = None
                self.host.latest = NEW
                self.prime(age)
                self.host.http_error = 503
                report = self.host.check(refresh=refresh)
                self.assertEqual(report["available"]["state"], "stale")
                self.assert_one_check()
