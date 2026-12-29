"""Keep verified images immutable behind a convenient current-image link."""

import json
import os
from pathlib import Path
import tempfile
import uuid

from sandbox_artifacts import BundleSource, fetch_bundles, fetch_image, fetch_manifest, image_variables, install_artifact, sha256


def prepare_image(architecture, obtain, output=None, cache=Path("dist/images")):
    if output is not None:
        output = output.resolve()
        output.mkdir(parents=True, exist_ok=False)
        return output, install_artifact(output, architecture, obtain)
    cache.mkdir(parents=True, exist_ok=True)
    current = cache / "current"
    if current.exists() and not current.is_symlink():
        raise ValueError(f"Refusing to replace {current}; it must be a managed image link")
    with tempfile.TemporaryDirectory(prefix=".download-", dir=cache) as temporary:
        staging = Path(temporary)
        manifest, name = fetch_manifest(staging, architecture, obtain)
        destination = (cache / manifest["image_fingerprint"]).absolute()
        if destination.exists():
            verify_cached(destination, manifest)
            print(f"Reusing cached image {destination.name}", flush=True)
        else:
            fetch_image(staging, name, manifest, obtain)
            image_variables(staging, manifest["image_fingerprint"], destination)
            staging.rename(destination)
    select_image(current, destination)
    return current.absolute(), manifest


def record_bundles(directory, architecture, obtain, origin=BundleSource()):
    """Record once per image directory where its optional tool bundles come from."""
    if not (Path(directory) / "bundle-source.json").exists():
        fetch_bundles(Path(directory), architecture, obtain, origin)


def verify_cached(destination, manifest):
    """A cached image is reused only when it is exactly what the release names."""
    if destination.is_symlink():
        raise ValueError(f"Refusing symlinked cached image: {destination}")
    if json.loads((destination / "manifest.json").read_text()) != manifest:
        raise ValueError(f"Cached image metadata differs: {destination}")
    if sha256(destination / "workspace.tar.gz") != manifest["image_fingerprint"]:
        raise ValueError(f"Cached image checksum mismatch: {destination}")


def select_image(current, destination):
    temporary = current.with_name(".current-" + uuid.uuid4().hex)
    try:
        temporary.symlink_to(destination.name, target_is_directory=True)
        os.replace(temporary, current)
    finally:
        temporary.unlink(missing_ok=True)
