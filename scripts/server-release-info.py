#!/usr/bin/env python3
"""Resolve the reviewed custom source identity before building or using images."""

import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys


def require(condition, message):
    if not condition:
        raise ValueError(message)


def git(source, *arguments):
    return subprocess.run(
        ["git", "-C", str(source), *arguments], check=True,
        stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    ).stdout.decode("utf-8").strip()


def source_identity(source):
    source = source.resolve()
    release = json.loads((source / "SOURCE_RELEASE.json").read_text(encoding="utf-8"))
    require((source / "VERSION").read_text(encoding="utf-8").strip() == release["upstreamTag"],
            "VERSION and the custom release manifest must agree")
    require(re.fullmatch(r"[a-f0-9]{40}", release["upstreamCommit"]) is not None,
            "The upstream commit is invalid")
    manifest_path = source / "SOURCE_FILES.json"
    if manifest_path.is_file():
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        require(manifest.get("release") == release, "Packaged release identity differs from the source")
        require(manifest.get("sourceWorktreeClean") is True, "The package must originate from a clean committed tree")
        commit = manifest.get("sourceCommit", "")
        require(re.fullmatch(r"[a-f0-9]{40}", commit) is not None, "The package needs its actual custom source commit")
        entries = manifest.get("files", [])
        require(entries and manifest.get("sourceFiles") == len(entries), "The package file inventory is incomplete")
        names = set()
        for entry in entries:
            relative = PurePosixPath(entry["path"])
            require(not relative.is_absolute() and ".." not in relative.parts
                    and "\\" not in str(relative) and ":" not in str(relative),
                    "The package contains an unsafe source path")
            require(str(relative) not in names, "The package contains a duplicate source path")
            names.add(str(relative))
            file = source.joinpath(*relative.parts)
            require(not file.is_symlink() and file.resolve().is_relative_to(source) and file.is_file(),
                    "A packaged source file is missing or unsafe")
            digest = hashlib.sha256()
            with file.open("rb") as stream:
                for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                    digest.update(chunk)
            require(file.stat().st_size == entry["bytes"] and digest.hexdigest() == entry["sha256"],
                    "Packaged source was modified after review; create a new reviewed release")
        require({"SOURCE_RELEASE.json", "VERSION", "scripts/server-source.sh"} <= names,
                "The package is missing a release entrypoint")
        # Extra embedded resources or source files would change Docker COPY's build.
        ignored_directories = {".local", ".git", "node_modules", "__pycache__"}
        for directory_path, children, files in os.walk(source):
            directory = Path(directory_path)
            children[:] = [name for name in children if name not in ignored_directories]
            require(not any((directory / name).is_symlink() for name in children),
                    "The package contains an unreviewed source directory link")
            for name in files:
                file = directory / name
                relative = file.relative_to(source).as_posix()
                if relative == "SOURCE_FILES.json" or (
                    directory == source and (name == ".env" or name.startswith(".env."))
                    and relative not in names
                ):
                    continue
                require(relative in names and not file.is_symlink(),
                        "Unlisted files change the packaged source; create a new reviewed release")
        kind = "archive"
    else:
        require(Path(git(source, "rev-parse", "--show-toplevel")).resolve() == source,
                "Build from the custom repository root or a verified source package")
        require(not git(source, "status", "--porcelain=v1", "--untracked-files=all"),
                "Commit or separately review working-tree changes before building a release")
        commit = git(source, "rev-parse", "HEAD")
        require(re.fullmatch(r"[a-f0-9]{40}", commit) is not None, "The custom source commit is invalid")
        require(git(source, "rev-parse", release["upstreamTag"] + "^{commit}") == release["upstreamCommit"],
                "The upstream tag differs from the reviewed manifest")
        git(source, "merge-base", "--is-ancestor", release["upstreamCommit"], commit)
        kind = "git"
    return {
        "version": release["version"], "sourceCommit": commit,
        "sourceWorktreeClean": True, "sourceKind": kind,
        "upstreamTag": release["upstreamTag"], "upstreamCommit": release["upstreamCommit"],
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("identity", "version", "commit"), default="identity", nargs="?")
    parser.add_argument("--source", type=Path, default=Path(__file__).resolve().parent.parent)
    args = parser.parse_args()
    try:
        identity = source_identity(args.source)
        if args.mode == "version":
            print(identity["version"])
        elif args.mode == "commit":
            print(identity["sourceCommit"])
        else:
            print(json.dumps(identity, sort_keys=True))
    except ValueError as error:
        print("Custom release validation failed: " + str(error), file=sys.stderr)
        sys.exit(1)
    except (OSError, KeyError, TypeError, AttributeError, subprocess.SubprocessError):
        print("Custom release validation failed. Check the committed source or verified package.", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
