"""HTTPS for host scripts on any Python.

A python.org build on macOS trusts no certificate authority until its
"Install Certificates.command" has been run, so every download fails with a
bare CERTIFICATE_VERIFY_FAILED. Host scripts open HTTPS through here: the
platform trust store when it has any authority, otherwise certifi's bundle,
otherwise an error that names the fix.
"""

from http.client import IncompleteRead
import shutil
import ssl
import sys
import time
import urllib.request
from urllib.error import HTTPError, URLError

NO_TRUST = "this Python trusts no certificate authority, so HTTPS downloads cannot be verified"
FIX = ("on macOS with a python.org build, run \"/Applications/Python 3.X/Install Certificates.command\"; "
       "otherwise use a Python with system certificates (macOS: /usr/bin/python3) or install certifi")


def certifi_bundle():
    try:
        import certifi
    except ImportError:
        return None
    return certifi.where()


def context(create=ssl.create_default_context, bundle=certifi_bundle):
    """A verifying TLS context, or ValueError when nothing can be trusted."""
    default = create()
    if default.cert_store_stats()["x509_ca"]:
        return default
    cafile = bundle()
    if cafile is None:
        raise ValueError(f"{NO_TRUST}; {FIX}")
    return create(cafile=cafile)


def urlopen(url, timeout, **kwargs):
    """urllib.request.urlopen with a verifying context; a certificate failure
    reports its cause and the fix instead of the bare SSL error."""
    try:
        return urllib.request.urlopen(url, timeout=timeout, context=context(), **kwargs)
    except URLError as error:
        if isinstance(error.reason, ssl.SSLCertVerificationError):
            raise ValueError(f"certificate verification failed for {url}: {error.reason.verify_message}. "
                             f"If this Python trusts no certificate authority, {FIX}") from error
        raise


DOWNLOAD_PAUSES = (2, 10, 30)  # seconds before each new attempt


def passing(error):
    """Whether asking again soon may help: the server is briefly unable to
    answer, or the connection broke off."""
    if isinstance(error, HTTPError):
        return error.code in (500, 502, 503, 504)
    return isinstance(getattr(error, "reason", error), ConnectionError)


def download(url, destination, pauses=DOWNLOAD_PAUSES):
    """Download url to a new file. A passing failure is tried again after each
    of pauses (#808); any other is raised at once."""
    for pause in pauses:
        try:
            return download_once(url, destination)
        except OSError as error:
            if not passing(error):
                raise
            print(f"The download of {url} failed ({error}). Trying again in {pause} s.", file=sys.stderr)
        time.sleep(pause)
    return download_once(url, destination)


def download_once(url, destination):
    """One attempt. An existing file is never touched, a partial one removed."""
    with urlopen(url, timeout=120) as response, destination.open("xb") as output:
        try:
            copy_response(response, output)
        except OSError:
            destination.unlink()
            raise


def copy_response(response, output):
    """Both chunked bodies and fixed-size reads can end prematurely (#811)."""
    try:
        shutil.copyfileobj(response, output, length=1024 * 1024)
    except IncompleteRead as error:
        raise ConnectionError("download ended mid-chunk") from error
    # HTTPResponse.read(size) can return EOF with part of Content-Length
    # still outstanding. Unknown-length responses have no such check.
    remaining = getattr(response, "length", None)
    if isinstance(remaining, int) and remaining > 0:
        raise ConnectionError(f"download ended with {remaining} bytes missing")
