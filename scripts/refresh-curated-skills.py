"""Rebuild the embedded skill packages from the commits pinned in curated/manifest.json."""

import argparse
import hashlib
import io
import json
import re
import stat
import subprocess
import sys
from collections import defaultdict
from pathlib import Path, PurePosixPath
from zipfile import ZipFile


CURATED = Path(__file__).resolve().parents[1] / "backend" / "builtin" / "curated"
LICENSE_BODIES = {
    "MIT": "fe2a9817987f862eaced948f0468c7f51d2fedfc48c5c505b246a49a3870e9a5",
}


def valid_subpath(value):
    return all(part not in ("", ".", "..") for part in value.split("/")) and "\\" not in value


def read_manifest():
    entries = json.loads((CURATED / "manifest.json").read_text(encoding="utf-8"))
    groups = defaultdict(list)
    keys = set()
    for entry in entries:
        key = entry["key"]
        if key in keys or not re.fullmatch(r"[a-z][a-z0-9-]{0,35}", key):
            raise ValueError(f"invalid or repeated skill key: {key}")
        if not re.fullmatch(r"[\w.-]+/[\w.-]+", entry["repo"], re.ASCII) or not re.fullmatch(r"[a-f0-9]{40}", entry["commit"]):
            raise ValueError(f"{key}: invalid GitHub repository or commit")
        if not valid_subpath(entry["subdir"]) or not entry["ref"] or entry["license"] not in LICENSE_BODIES:
            raise ValueError(f"{key}: invalid source directory, branch or license")
        if entry["category"] not in ("drama", "ecommerce") or not entry["name"].strip() or not 0 < len(entry["description"].strip()) <= 500:
            raise ValueError(f"{key}: invalid catalog metadata")
        keys.add(key)
        groups[entry["repo"], entry["commit"]].append(entry)
    if not groups:
        raise ValueError("empty curated manifest")
    return groups


def check_license(content, spdx, key):
    text = content.decode("utf-8-sig")
    header, separator, terms = text.partition("Permission is hereby granted")
    normalized = " ".join((separator + terms).split()).encode()
    if "copyright" not in header.lower() or hashlib.sha256(normalized).hexdigest() != LICENSE_BODIES[spdx]:
        raise ValueError(f"{key}: license terms differ from reviewed {spdx} text")


def package_files(archive, source_root, entry):
    prefix = source_root + entry["subdir"] + "/"
    files = {}
    for item in archive.infolist():
        if not item.filename.startswith(prefix) or item.is_dir():
            continue
        path = item.filename[len(prefix):]
        if not valid_subpath(path) or stat.S_ISLNK(item.external_attr >> 16) or path in files:
            raise ValueError(f"{entry['key']}: invalid archive entry {path!r}")
        files[path] = archive.read(item)
    instruction = files.get("SKILL.md", b"").decode("utf-8-sig").replace("\r\n", "\n")
    header = re.match(r"\A---\n(.*?)\n---(?:\n|$)", instruction, re.S)
    if not header or not all(re.search(rf"^{field}:[ \t]*\S", header[1], re.M) for field in ("name", "description")):
        raise ValueError(f"{entry['key']}: missing SKILL.md or required frontmatter")
    for member in archive.namelist():
        relative = member[len(source_root):]
        if not re.fullmatch(r"(?:LICENSE|NOTICE|COPYING|THIRD_PARTY_NOTICES)(?:\.(?:md|txt))?", relative, re.I):
            continue
        content = archive.read(member)
        if relative in files and files[relative] != content:
            raise ValueError(f"{entry['key']}: local {relative} differs from the repository notice; review the license scope")
        files[relative] = content
    check_license(files["LICENSE"], entry["license"], entry["key"])
    return files


def pinned_files():
    expected = {}
    for (repo, commit), entries in read_manifest().items():
        url = f"https://codeload.github.com/{repo}/zip/{commit}"
        data = subprocess.check_output(["curl", "--fail", "--silent", "--show-error", "--max-time", "90", url])
        with ZipFile(io.BytesIO(data)) as archive:
            if archive.comment.decode("ascii") != commit:
                raise ValueError(f"{repo}: archive commit differs from manifest")
            root = PurePosixPath(archive.infolist()[0].filename).parts[0] + "/"
            for entry in entries:
                for name, content in package_files(archive, root, entry).items():
                    expected[Path(entry["key"], name)] = content
    return expected


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="compare against upstream without writing")
    options = parser.parse_args()
    expected = pinned_files()
    output = CURATED / "packages"
    existing = {path.relative_to(output) for path in output.rglob("*") if path.is_file()}
    changed = sorted(path for path, data in expected.items() if path not in existing or (output / path).read_bytes() != data)
    removed = sorted(existing.difference(expected))
    if options.check and (changed or removed):
        sys.exit("curated packages differ: " + ", ".join(str(path) for path in changed + removed))
    for path in changed:
        target = output / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(expected[path])
    for path in removed:
        (output / path).unlink()
    empty_candidates = {parent for path in removed for parent in path.parents if parent != Path(".")}
    for parent in sorted(empty_candidates, key=lambda path: len(path.parts), reverse=True):
        if not any((output / parent).iterdir()):
            (output / parent).rmdir()
    count = len({path.parts[0] for path in expected})
    print(f"Verified {count} pinned skills ({len(expected)} files); {len(changed)} written, {len(removed)} removed.")


if __name__ == "__main__":
    main()
