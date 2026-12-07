#!/usr/bin/env python3
"""Build the same portable Pairtask skill as the native installer and MCP server."""

import argparse
from pathlib import Path
import zipfile


SKILL = Path(__file__).resolve().parent.parent / "docs/skills/pairtask"


def build(out):
    out.mkdir(parents=True, exist_ok=True)
    path = out / "pairtask-skill.zip"
    files = [SKILL / "SKILL.md", *sorted((SKILL / "references").glob("*.md"))]
    with zipfile.ZipFile(path, "w") as archive:
        for source in files:
            name = "pairtask/" + source.relative_to(SKILL).as_posix()
            entry = zipfile.ZipInfo(name)  # fixed 1980 timestamp
            entry.external_attr = 0o100644 << 16
            archive.writestr(entry, source.read_bytes(), compress_type=zipfile.ZIP_DEFLATED)
    return path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    print(build(args.out))


if __name__ == "__main__":
    main()
