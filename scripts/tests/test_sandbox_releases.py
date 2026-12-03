from io import BytesIO
import json
from pathlib import Path
import sys
import unittest
import unittest.mock
from unittest.mock import patch
from urllib.error import HTTPError

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import sandbox_releases as releases


class ReleaseTests(unittest.TestCase):
    def response(self, tag="workspace-v1.2.3", **kwargs):
        return BytesIO(json.dumps(dict(tag_name=tag, draft=False, **kwargs)).encode())

    def test_latest_is_resolved_once_and_both_assets_use_the_same_tag(self):
        def prepare(arch, obtain, output):
            obtain("image.json", Path("manifest"))
            obtain("image.tar.gz", Path("archive"))
            return Path("/cache/current"), {"image_fingerprint": "a" * 64}
        with patch.object(releases, "urlopen", return_value=self.response()) as api, \
             patch.object(releases, "prepare_image", side_effect=prepare), patch.object(releases, "fetch") as fetch, \
             patch.object(releases, "record_bundles") as bundles:
            directory = releases.download_release("aarch64")
        self.assertEqual(api.call_count, 1)
        self.assertTrue(api.call_args.args[0].full_url.endswith("/releases/latest"))
        self.assertEqual(directory, Path("/cache") / ("a" * 64))
        self.assertEqual(bundles.call_args.args[0], directory)  # bundles are recorded for the frozen selection
        for call in fetch.call_args_list:
            self.assertIn("/releases/download/workspace-v1.2.3/", call.args[0])

    def test_explicit_tag_does_not_follow_latest(self):
        with patch.object(releases, "urlopen", return_value=self.response()) as api:
            self.assertEqual(releases.resolve_release("owner/repo", "workspace-v1.2.3"), "workspace-v1.2.3")
        self.assertTrue(api.call_args.args[0].full_url.endswith("/releases/tags/workspace-v1.2.3"))

    def test_release_lookup_authentication_and_token_precedence(self):
        cases = (
            ({}, None),
            ({"GITHUB_TOKEN": "test-github"}, "Bearer test-github"),
            ({"GH_TOKEN": "test-gh"}, "Bearer test-gh"),
            ({"GITHUB_TOKEN": "test-github", "GH_TOKEN": "test-gh"}, "Bearer test-github"),
            ({"GITHUB_TOKEN": "", "GH_TOKEN": "test-gh"}, "Bearer test-gh"),
        )
        for environment, expected in cases:
            with self.subTest(environment=environment), patch.dict(releases.os.environ, environment, clear=True), \
                 patch.object(releases, "urlopen", return_value=self.response()) as api:
                self.assertEqual(releases.resolve_release("owner/repo", "latest"), "workspace-v1.2.3")
                request = api.call_args.args[0]
                self.assertEqual(request.get_header("Authorization"), expected)
                self.assertEqual(request.full_url, "https://api.github.com/repos/owner/repo/releases/latest")

    def test_a_rate_limit_is_retried_once_with_the_gh_sign_in(self):
        # Incident 2026-12-02: a rollout hit the unauthenticated limit while
        # gh was signed in. gh is asked only then, and only without a token.
        limited = HTTPError("url", 403, "Rate limit", {"X-RateLimit-Remaining": "0"}, None)
        with patch.dict(releases.os.environ, {}, clear=True), \
             patch.object(releases, "gh_token", return_value="gho_" + "a" * 36) as gh, \
             patch.object(releases, "urlopen", side_effect=[limited, self.response()]) as api:
            self.assertEqual(releases.resolve_release("owner/repo", "latest"), "workspace-v1.2.3")
        self.assertIsNone(api.call_args_list[0].args[0].get_header("Authorization"))
        self.assertEqual(api.call_args_list[1].args[0].get_header("Authorization"), "Bearer gho_" + "a" * 36)
        gh.assert_called_once()

    def test_the_token_goes_only_to_the_api_request_never_a_redirect(self):
        with patch.dict(releases.os.environ, {"GH_TOKEN": "test-gh"}, clear=True), \
             patch.object(releases, "urlopen", return_value=self.response()) as api:
            releases.resolve_release("owner/repo", "latest")
        request = api.call_args.args[0]
        self.assertNotIn("Authorization", request.headers)
        self.assertEqual(request.unredirected_hdrs.get("Authorization"), "Bearer test-gh")

    def test_gh_is_asked_for_its_github_com_sign_in_only(self):
        answer = unittest.mock.Mock(returncode=0, stdout="gho_" + "b" * 36 + "\n")
        releases.gh_token.cache_clear()
        with patch.object(releases.shutil, "which", return_value="/usr/bin/gh"), \
             patch.object(releases.subprocess, "run", return_value=answer) as run:
            self.assertEqual(releases.gh_token(), "gho_" + "b" * 36)
        releases.gh_token.cache_clear()
        self.assertEqual(run.call_args.args[0], ["/usr/bin/gh", "auth", "token", "--hostname", "github.com"])

    def test_gh_is_never_asked_without_a_rate_limit_or_with_a_token(self):
        limited = HTTPError("url", 403, "Rate limit", {"X-RateLimit-Remaining": "0"}, None)
        cases = (({}, [self.response()]), ({"GH_TOKEN": "test-gh"}, [limited]))
        for environment, answers in cases:
            with self.subTest(environment=environment), patch.dict(releases.os.environ, environment, clear=True), \
                 patch.object(releases, "gh_token") as gh, patch.object(releases, "urlopen", side_effect=answers):
                try:
                    releases.resolve_release("owner/repo", "latest")
                except ValueError:
                    pass
                gh.assert_not_called()

    def test_no_usable_gh_sign_in_means_no_token(self):
        cases = ((None, None), ("/usr/bin/gh", unittest.mock.Mock(returncode=1, stdout="")),
                 ("/usr/bin/gh", unittest.mock.Mock(returncode=0, stdout="not a token\n")))
        for which, answer in cases:
            releases.gh_token.cache_clear()
            with self.subTest(which=which), patch.object(releases.shutil, "which", return_value=which), \
                 patch.object(releases.subprocess, "run", return_value=answer):
                self.assertEqual(releases.gh_token(), "")
        releases.gh_token.cache_clear()

    def test_rate_limit_errors_stop_before_asset_download(self):
        for code in (403, 429):
            error = HTTPError("url", code, "Rate limit", {"X-RateLimit-Remaining": "0"}, None)
            with self.subTest(code=code), patch.object(releases, "urlopen", side_effect=error), \
                 patch.object(releases, "gh_token", return_value=""), \
                 patch.object(releases, "prepare_image") as prepare:
                with self.assertRaisesRegex(ValueError, "GitHub API rate limit reached") as raised:
                    releases.download_release("aarch64")
                self.assertIn("gh auth login", str(raised.exception))
                self.assertNotIn("Cannot find published release", str(raised.exception))
                prepare.assert_not_called()

    def test_missing_release_fails_before_download(self):
        error = HTTPError("url", 404, "Not found", {}, None)
        with patch.object(releases, "urlopen", side_effect=error), patch.object(releases, "prepare_image") as prepare:
            with self.assertRaisesRegex(ValueError, "Cannot find published release") as raised:
                releases.download_release("aarch64")
            self.assertIn("HTTP 404", str(raised.exception))
            self.assertIn("successful main release build", str(raised.exception))
            self.assertNotIn("rate limit", str(raised.exception))
        prepare.assert_not_called()

    def test_wrong_tag_and_moving_tag_are_rejected(self):
        for tag in ("latest", "workspace-v9.9.9"):
            with self.subTest(tag=tag), patch.object(releases, "urlopen", return_value=self.response(tag)):
                with self.assertRaisesRegex(ValueError, "versioned"):
                    releases.resolve_release("owner/repo", "workspace-v1.2.3")
