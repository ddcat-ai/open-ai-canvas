#!/usr/bin/env python3
"""Archive a reviewed source staging directory with Linux file permissions."""

import argparse
import hashlib
import json
from pathlib import Path, PurePosixPath
import tarfile


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--staging", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path)
    args = parser.parse_args()
    staging = args.staging.resolve()
    manifest = json.loads((staging / "SOURCE_FILES.json").read_text(encoding="utf-8"))
    paths = []
    for entry in manifest["files"]:
        relative = PurePosixPath(entry["path"])
        if relative.is_absolute() or ".." in relative.parts or "\\" in str(relative):
            raise ValueError("Invalid staged source path")
        file = staging.joinpath(*relative.parts)
        if file.is_symlink() or not file.is_file():
            raise ValueError("Staged source must be a regular file")
        if file.stat().st_size != entry["bytes"] or hashlib.sha256(file.read_bytes()).hexdigest() != entry["sha256"]:
            raise ValueError("Staged source differs from its recorded digest")
        paths.append(relative)
    paths.append(PurePosixPath("SOURCE_FILES.json"))
    directories = {parent for relative in paths for parent in relative.parents if str(parent) != "."}

    def linux_metadata(info):
        info.uid = info.gid = 0
        info.uname = info.gname = ""
        info.mode = 0o755 if info.isdir() or info.name.endswith(".sh") else 0o644
        return info

    with tarfile.open(args.output, "x:gz", format=tarfile.PAX_FORMAT) as archive:
        for directory in sorted(directories, key=lambda item: (len(item.parts), str(item))):
            archive.add(staging.joinpath(*directory.parts), arcname=str(directory), recursive=False, filter=linux_metadata)
        for relative in sorted(paths, key=str):
            archive.add(staging.joinpath(*relative.parts), arcname=str(relative), recursive=False, filter=linux_metadata)
    print("Source archive created with shell mode 0755 and source mode 0644.")


if __name__ == "__main__":
    main()
