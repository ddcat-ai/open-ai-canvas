import hashlib
import io
import json
from pathlib import Path
import subprocess
import zipfile


ROOT = Path(__file__).resolve().parent


def verified(archive, path, digest):
    content = archive.read(path)
    if hashlib.sha256(content).hexdigest() != digest:
        raise ValueError(f"SHA-256 mismatch: {path}")
    return content


def main():
    catalog = json.loads((ROOT / "catalog.json").read_text())
    files = {}
    for name, source in catalog["sources"].items():
        repo, commit = source["repo"], source["commit"]
        data = subprocess.check_output([
            "curl", "--fail", "--silent", "--show-error", "--max-time", "90",
            f"https://codeload.github.com/{repo}/zip/{commit}",
        ])
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            prefix = f"{repo.split('/')[1]}-{commit}/"
            files[ROOT / "licenses" / (repo.replace("/", "--") + ".txt")] = verified(
                archive, prefix + "LICENSE", source["licenseSha256"])
            for skill in catalog["skills"]:
                if skill["source"] == name:
                    files[ROOT / "packages" / skill["id"] / "SKILL.md"] = verified(
                        archive, prefix + skill["sourcePath"], skill["sourceSha256"])
    for path, content in files.items():
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(content)


if __name__ == "__main__":
    main()
