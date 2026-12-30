"""One failed answer doesn't end a download (#808); anything lasting does."""

import contextlib
from http.client import HTTPResponse
import io
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch
from urllib.error import HTTPError, URLError

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import sandbox_artifacts
import sandbox_base_image
import sandbox_https

URL = "https://example.invalid/tool"


def answer(code):
    return HTTPError(URL, code, "no", {}, None)


class BrokenOff(io.BytesIO):
    """A response whose connection is reset after its first bytes."""

    def read(self, size=-1):
        if self.tell():
            raise ConnectionResetError("reset")
        return super().read(4)


class DownloadRetryTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.target = Path(folder.name) / "tool"
        self.said = io.StringIO()

    def fetch(self, answers, fetch=sandbox_artifacts.fetch):
        """Download against answers in turn; the pauses it took."""
        with patch.object(sandbox_https, "urlopen", side_effect=answers) as self.asked, \
             patch.object(sandbox_https.time, "sleep") as slept, contextlib.redirect_stderr(self.said):
            try:
                fetch(URL, self.target)
            finally:
                self.pauses = [call.args[0] for call in slept.call_args_list]

    @staticmethod
    def response(data):
        # Exercise the actual fixed-length and chunked readers without a socket.
        source = Mock()
        source.makefile.return_value = io.BytesIO(b"HTTP/1.1 200 OK\r\n" + data)
        response = HTTPResponse(source)
        response.begin()
        return response

    def test_interrupted_response_restarts_from_the_beginning(self):
        for body in (b"Content-Length: 9\r\n\r\npart",
                     b"Transfer-Encoding: chunked\r\n\r\n4\r\npart\r\n5\r\nab"):
            for fetch in (sandbox_artifacts.fetch, sandbox_base_image.fetch):
                with self.subTest(body=body, fetch=fetch.__module__):
                    self.target.unlink(missing_ok=True)
                    self.fetch([self.response(body), self.response(b"Content-Length: 5\r\n\r\nwhole")], fetch)
                    self.assertEqual(self.pauses, [2])
                    self.assertEqual(self.target.read_bytes(), b"whole")
                    self.target.unlink()

    def test_incomplete_after_last_retry_leaves_no_partial_file(self):
        for body in (b"Content-Length: 9\r\n\r\npart",
                     b"Transfer-Encoding: chunked\r\n\r\n4\r\npart\r\n5\r\nab"):
            with self.subTest(body=body):
                self.target.unlink(missing_ok=True)
                with self.assertRaises(ConnectionError):
                    self.fetch([self.response(body) for _ in range(4)])
                self.assertEqual(self.pauses, [2, 10, 30])
                self.assertFalse(self.target.exists())

    def test_unknown_length_or_complete_response_needs_no_retry(self):
        for body, expected in ((b"\r\nwhole", b"whole"),
                               (b"Content-Length: 0\r\n\r\n", b""),
                               (b"Transfer-Encoding: chunked\r\n\r\n5\r\nwhole\r\n0\r\n\r\n", b"whole")):
            with self.subTest(body=body):
                self.fetch([self.response(body)])
                self.assertEqual(self.pauses, [])
                self.assertEqual(self.target.read_bytes(), expected)
                self.target.unlink()

    def test_a_passing_failure_is_tried_again(self):
        for problem in (answer(502), answer(503), ConnectionResetError("reset"),
                        URLError(ConnectionResetError("reset")), BrokenOff(b"half a file")):
            with self.subTest(problem=problem):
                self.fetch([problem, io.BytesIO(b"whole")])
                self.assertEqual(self.target.read_bytes(), b"whole")
                self.assertEqual(self.pauses, [2])
                self.target.unlink()
        self.assertIn(f"The download of {URL} failed (HTTP Error 502: no). Trying again in 2 s.", self.said.getvalue())

    def test_it_gives_up_with_the_last_failure(self):
        with self.assertRaises(HTTPError) as caught:
            self.fetch([answer(502), answer(502), answer(502), answer(504)])
        self.assertEqual(caught.exception.code, 504)
        self.assertEqual(self.pauses, [2, 10, 30])
        self.assertFalse(self.target.exists())

    def test_a_lasting_failure_is_raised_at_once(self):
        for problem in (answer(404), answer(403), answer(429), URLError("offline"), ValueError("no certificate")):
            with self.subTest(problem=problem), self.assertRaises(type(problem)):
                self.fetch([problem])
            self.assertEqual((self.asked.call_count, self.pauses), (1, []))

    def test_an_existing_file_stays_as_it_is(self):
        self.target.write_bytes(b"mine")
        with self.assertRaises(FileExistsError):
            self.fetch([io.BytesIO(b"whole")])
        self.assertEqual((self.target.read_bytes(), self.pauses), (b"mine", []))

    def test_base_images_are_downloaded_the_same_way(self):
        self.fetch([answer(502), io.BytesIO(b"whole")], sandbox_base_image.fetch)
        self.assertEqual((self.target.read_bytes(), self.pauses), (b"whole", [2]))
        self.target.unlink()
        with self.assertRaisesRegex(sandbox_base_image.Unavailable, "HTTP 404"):
            self.fetch([answer(404)], sandbox_base_image.fetch)


if __name__ == "__main__":
    unittest.main()
