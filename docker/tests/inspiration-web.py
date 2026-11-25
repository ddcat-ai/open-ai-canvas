import hashlib
import io
import json
import subprocess
import sys
import time
import uuid
import zipfile


def docker(*args, data=None):
    return subprocess.run(["docker", *args], input=data, stdout=subprocess.PIPE, check=True).stdout


def wait_for_web(container):
    for _ in range(60):
        result = subprocess.run(
            ["docker", "exec", container, "curl", "-fsS", "http://127.0.0.1:3000/"],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        if result.returncode == 0:
            return
        time.sleep(0.5)
    raise RuntimeError(docker("logs", container).decode())


def run(image):
    volume = docker("volume", "create", f"canvas-inspiration-test-{uuid.uuid4().hex}").decode().strip()
    container = ""
    try:
        container = docker(
            "run", "--detach", "--pull=never", "--network=none", "--add-host=backend:127.0.0.1",
            "--volume", f"{volume}:/usr/share/nginx/html", image,
        ).decode().strip()
        wait_for_web(container)
        base = "http://127.0.0.1:3000"

        def http(path, *flags):
            return docker("exec", container, "curl", "-sS", *flags, base + path)

        def status(path, *flags):
            return http(path, *flags, "-o", "/dev/null", "-w", "%{http_code}").decode()

        def content_version():
            return docker("exec", container, "readlink", "/usr/share/nginx/html/.canvas-inspirations/current").decode().strip()

        docker("exec", container, "nginx", "-t")
        docker("exec", container, "sh", "-ec", "test ! -e /opt/canvas-release/inspirations; test ! -e /opt/canvas-release/inspiration-thumbs")
        index = http("/", "-f")
        assert http("/inspirations", "-f") == index and http("/inspirations/", "-f") == index
        manifest = json.loads(http("/inspirations/manifest.json", "-f"))
        for source in ("haohaoxue", "seedance", "youmind"):
            catalog = json.loads(http(f"/inspirations/{source}.json", "-f"))
            assert catalog["count"] == len(catalog["entries"]) == manifest["sources"][source]["count"]
            path = next(entry["image"] for entry in catalog["entries"] if entry["image"].startswith("/"))
            assert http(path, "-f")[8:12] == b"WEBP"
            assert b"content-type: image/webp" in http(path, "-I").lower()
        assert b"content-type: application/json" in http("/inspirations/manifest.json", "-I").lower()
        assert status("/inspirations/gallery-pool.json") == status("/inspiration-thumbs/seedance/missing.webp") == "404"
        assert status("/.canvas-inspirations/current/inspirations/manifest.json") == "404"

        baseline = content_version()
        baseline_zip = docker("exec", container, "cat", "/opt/canvas-inspiration-content/inspiration-content-v1.zip")
        assert baseline == "releases/" + hashlib.sha256(baseline_zip).hexdigest()
        credits = "/inspirations/credits.txt"
        headers = http(credits, "-I").decode().splitlines()
        modified = next(value for value in headers if value.lower().startswith("last-modified: ")).split(": ", 1)[1]
        previous_credits = http(credits, "-f")
        new_credits = b"v" * len(previous_credits)
        output = io.BytesIO()
        with zipfile.ZipFile(io.BytesIO(baseline_zip)) as source, zipfile.ZipFile(output, "w") as target:
            for member in source.infolist():
                target.writestr(member, new_credits if member.filename == credits[1:] else source.read(member))
        update = output.getvalue()
        digest = hashlib.sha256(update).hexdigest()
        docker("exec", "-i", container, "canvas-web-entrypoint", "install-inspirations", digest, data=update)
        assert content_version() == "releases/" + digest
        assert http(credits, "-f", "-H", f"If-Modified-Since: {modified}") == new_credits
        failed = subprocess.run(
            ["docker", "exec", "-i", container, "canvas-web-entrypoint", "install-inspirations", digest],
            input=b"incomplete", capture_output=True,
        )
        assert failed.returncode != 0 and content_version() == "releases/" + digest
        docker("restart", container)
        wait_for_web(container)
        assert http(credits, "-f") == new_credits
        docker("exec", container, "canvas-web-entrypoint", "rollback-inspirations")
        assert content_version() == baseline and http(credits, "-f") == previous_credits
        print("PASS offline first install, SPA and files, independent content update, conditional cache, restart and rollback")
    finally:
        if container:
            docker("rm", "--force", container)
        docker("volume", "rm", volume)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("Usage: python3 docker/tests/inspiration-web.py <locally-built-web-image>")
    run(sys.argv[1])
