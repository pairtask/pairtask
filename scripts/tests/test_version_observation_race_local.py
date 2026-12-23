import unittest
from unittest import mock
from urllib.error import HTTPError

from update_host_fixture import HostBoundary, NEW, OLD


class VersionObservationRace(unittest.TestCase):
    def test_error_from_a_replaced_image_is_not_shown_for_the_current_image(self):
        host = HostBoundary(self)
        original = host.http
        installed_asset = f"/assets/{host.asset_id(OLD)}"

        def fail_old_manifest(request, **kwargs):
            if request.full_url.endswith(installed_asset):
                host.deploy(NEW)
                for instance in host.instances.values():
                    instance["config"]["volatile.base_image"] = "f" * 64
                raise HTTPError(request.full_url, 503, "temporary", {}, None)
            return original(request, **kwargs)

        with mock.patch.object(host, "http", side_effect=fail_old_manifest):
            report = host.check()
        from sandbox_version import lines

        self.assertEqual(report["app"]["commit"], "b" * 40)
        self.assertEqual(report["app"]["state"], "unknown")
        self.assertNotIn("GitHub answered HTTP 503", "\n".join(lines(report)))
