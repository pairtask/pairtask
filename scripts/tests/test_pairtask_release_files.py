"""Public sandbox assets change names. The verified image and bundle bytes do not."""

import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch
from urllib.error import HTTPError
import warnings
import zipfile

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
import sandbox_artifacts as artifacts
import sandbox_image_cache as cache
import sandbox_tools_install as tools
import sandbox_version_lookup as versions


NEW, OLD = "pairtask", "collab-ai"
MACHINES = {"aarch64": "arm64", "x86_64": "amd64"}


def encoded(data):
    return json.dumps(data).encode()


def release(prefix, machine="aarch64", image=b"tested image"):
    arch = MACHINES[machine]
    base = f"{prefix}-workspace-linux-{arch}"
    bundle = f"collab-ai-bundle-pi-linux-{arch}.tar.gz"
    return {
        base + ".json": encoded({"architecture": machine, "image_fingerprint": hashlib.sha256(image).hexdigest()}),
        base + ".tar.gz": image,
        f"{prefix}-bundles-linux-{arch}.json": encoded({"architecture": arch, "bundles": {"pi": {
            "file": bundle, "sha256": hashlib.sha256(b"pi").hexdigest()}}}),
        bundle: b"pi",
    }


class Source:
    """An asset repository. Record every name requested, including misses."""

    def __init__(self, files, missing=FileNotFoundError):
        self.files = files
        self.missing = missing
        self.calls = []

    def __call__(self, name, target):
        self.calls.append(name)
        if name not in self.files:
            raise self.missing(name)
        value = self.files[name]
        if isinstance(value, Exception):
            raise value
        target.write_bytes(value)


def http(status):
    return lambda name: HTTPError(name, status, "test", {}, None)


class PairtaskReleaseFiles(unittest.TestCase):
    def directory(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        return Path(temp.name)

    def test_writer_names_only_pairtask_images_for_each_platform(self):
        for machine, arch in MACHINES.items():
            root = self.directory()
            (root / "workspace.tar.gz").write_bytes(b"image")
            artifacts.release_assets(root, {"architecture": machine})
            stem = f"pairtask-workspace-linux-{arch}"
            self.assertEqual({p.name for p in (root / "release").iterdir()}, {stem + ".json", stem + ".tar.gz"})
            self.assertEqual(artifacts.bundles_name(machine), f"pairtask-bundles-linux-{arch}.json")

    def test_new_release_wins_over_the_previous_names(self):
        for machine, arch in MACHINES.items():
            files = release(OLD, machine, b"old image") | release(NEW, machine)
            source = Source(files)
            root = self.directory()
            artifacts.install_artifact(root, machine, source)
            artifacts.fetch_bundles(root, machine, source, artifacts.BundleSource("https://example.invalid/"))
            self.assertEqual(source.calls, [f"pairtask-workspace-linux-{arch}.json",
                                            f"pairtask-workspace-linux-{arch}.tar.gz",
                                            f"pairtask-bundles-linux-{arch}.json"])
            self.assertEqual((root / "workspace.tar.gz").read_bytes(), b"tested image")

    def test_only_confirmed_absence_retries_under_the_legacy_name(self):
        for missing in (FileNotFoundError, http(404)):
            source = Source(release(OLD), missing)
            root = self.directory()
            artifacts.install_artifact(root, "aarch64", source)
            artifacts.fetch_bundles(root, "aarch64", source, artifacts.BundleSource("https://example.invalid/"))
            self.assertEqual(source.calls, ["pairtask-workspace-linux-arm64.json", "collab-ai-workspace-linux-arm64.json",
                                            "collab-ai-workspace-linux-arm64.tar.gz", "pairtask-bundles-linux-arm64.json",
                                            "collab-ai-bundles-linux-arm64.json"])
            self.assertTrue((root / "pairtask-bundles-linux-arm64.json").is_file())
            self.assertFalse((root / "collab-ai-bundles-linux-arm64.json").exists())

    def test_http_and_read_failures_never_select_a_different_release(self):
        for kind in ("workspace", "bundles"):
            name = f"pairtask-{kind}-linux-arm64.json"
            for error in (http(403)(name), http(503)(name), TimeoutError(name), PermissionError(name)):
                with self.subTest(kind=kind, failure=str(error)):
                    root = self.directory()
                    source = Source(release(OLD) | {name: error})
                    read = artifacts.install_artifact if kind == "workspace" else artifacts.fetch_bundles
                    with self.assertRaises(type(error)):
                        read(root, "aarch64", source)
                    self.assertEqual(source.calls, [name])
                    self.assertFalse((root / "bundle-source.json").exists())

    def test_invalid_new_metadata_is_not_treated_as_missing(self):
        for kind, read in (("workspace", artifacts.install_artifact), ("bundles", artifacts.fetch_bundles)):
            name = f"pairtask-{kind}-linux-arm64.json"
            source = Source(release(OLD) | {name: b"{"})
            with self.assertRaises(ValueError):
                read(self.directory(), "aarch64", source)
            self.assertEqual(source.calls, [name])

    def test_the_manifest_selects_the_archive_even_if_the_bytes_would_match(self):
        for prefix, other in ((NEW, OLD), (OLD, NEW)):
            files = release(prefix)
            found = f"{prefix}-workspace-linux-arm64.tar.gz"
            alternative = f"{other}-workspace-linux-arm64.tar.gz"
            files[alternative] = files.pop(found)
            source = Source(files)
            with self.assertRaises(FileNotFoundError):
                cache.prepare_image("aarch64", source, cache=self.directory())
            self.assertIn(found, source.calls)
            self.assertNotIn(alternative, source.calls)

    def test_bad_image_never_changes_the_current_selection_or_tries_an_alias(self):
        root = self.directory()
        current, _ = cache.prepare_image("aarch64", Source(release(OLD, image=b"keep")), cache=root)
        before = current.resolve()
        files = release(NEW) | release(OLD)
        files["pairtask-workspace-linux-arm64.tar.gz"] = b"corrupt"
        source = Source(files)
        with self.assertRaisesRegex(ValueError, "checksum"):
            cache.prepare_image("aarch64", source, cache=root)
        self.assertEqual(current.resolve(), before)
        self.assertFalse(any(name.startswith(OLD) for name in source.calls))

    def test_legacy_and_new_zips_both_install_offline_and_keep_the_bundle_digest(self):
        for prefix in (OLD, NEW):
            for machine, arch in MACHINES.items():
                root = self.directory()
                archive = root / "assets.zip"
                files = release(prefix, machine)
                with zipfile.ZipFile(archive, "w") as out:
                    for name, data in files.items():
                        out.writestr(name, data)

                def obtain(name, target):
                    artifacts.from_zip(archive, name, target)

                image, _ = cache.prepare_image(machine, obtain, output=root / "unpacked")
                cache.record_bundles(image, machine, obtain)
                dest = image / f"pairtask-bundles-linux-{arch}.json"
                self.assertEqual(json.loads(dest.read_bytes()), json.loads(files[f"{prefix}-bundles-linux-{arch}.json"]))
                loaded = tools.load_bundles(image, machine)
                bundle = loaded["manifest"]["bundles"]["pi"]
                self.assertEqual(bundle["file"], f"collab-ai-bundle-pi-linux-{arch}.tar.gz")
                self.assertEqual(artifacts.sha256(image / bundle["file"]), bundle["sha256"])

    def test_duplicate_new_zip_entry_is_an_error_despite_a_valid_legacy_entry(self):
        root = self.directory()
        archive = root / "assets.zip"
        name = "pairtask-workspace-linux-arm64.json"
        with warnings.catch_warnings(), zipfile.ZipFile(archive, "w") as out:
            warnings.simplefilter("ignore", UserWarning)
            for key, body in (release(OLD) | release(NEW)).items():
                out.writestr(key, body)
            out.writestr(name, release(NEW)[name])
        with self.assertRaisesRegex(ValueError, "exactly one"):
            artifacts.install_artifact(root, "aarch64", lambda key, target: artifacts.from_zip(archive, key, target))

    def test_old_cache_is_readable_without_downloading_again(self):
        root = self.directory()
        old = "collab-ai-bundles-linux-arm64.json"
        (root / old).write_bytes(release(OLD)[old])
        (root / "bundle-source.json").write_bytes(encoded({"base": "https://example.invalid/"}))
        cache.record_bundles(root, "aarch64", lambda *_: self.fail("cached source was downloaded again"))
        self.assertEqual(tools.load_bundles(root, "aarch64")["manifest"], json.loads(release(OLD)[old]))

    def test_old_and_new_metadata_names_are_reserved(self):
        for prefix in (NEW, OLD):
            for kind, suffix in (("workspace", "json"), ("workspace", "tar.gz"), ("bundles", "json")):
                name = f"{prefix}-{kind}-linux-arm64.{suffix}"
                with self.subTest(name=name), self.assertRaises(ValueError):
                    artifacts.safe_file_name(name, "aarch64")

    def test_version_finds_either_generation_and_prefers_the_new_asset(self):
        old = {"name": "collab-ai-workspace-linux-arm64.json", "id": 41}
        new = {"name": "pairtask-workspace-linux-arm64.json", "id": 42}
        for assets, expected in (([old], 41), ([new], 42), ([old, new], 42)):
            lookup = versions.Lookup("pairtask/pairtask")
            with patch.object(lookup, "get", return_value={"verified": True}) as get:
                self.assertEqual(lookup.manifest({"assets": assets}, "arm64"), {"verified": True})
                self.assertEqual(get.call_args.args[0], f"/releases/assets/{expected}")
