import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


HELPER = Path(__file__).with_name("server-release-info.py")
SPEC = importlib.util.spec_from_file_location("server_release_info", HELPER)
release_info = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(release_info)


class ServerReleaseInfoTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="canvas-release-info-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()

    def write_json(self, name, value):
        (self.root / name).write_text(json.dumps(value, sort_keys=True) + "\n", encoding="utf-8")

    def release(self, upstream_commit="a" * 40):
        return {
            "distribution": "mirror-canvas-custom",
            "version": "1.6.8.3-custom.1",
            "upstreamTag": "v1.6.8.3",
            "upstreamCommit": upstream_commit,
            "deployment": {"officialHostUpdater": False},
        }

    def write_source(self, release):
        (self.root / "scripts").mkdir(exist_ok=True)
        (self.root / "backend").mkdir(exist_ok=True)
        (self.root / "VERSION").write_text(release["upstreamTag"] + "\n", encoding="utf-8")
        (self.root / "scripts/server-source.sh").write_text("#!/bin/sh\nexit 0\n", encoding="utf-8")
        (self.root / "backend/example.go").write_text("package example\n", encoding="utf-8")
        self.write_json("SOURCE_RELEASE.json", release)

    def archive_source(self):
        release = self.release()
        self.write_source(release)
        files = []
        for name in ("VERSION", "SOURCE_RELEASE.json", "scripts/server-source.sh", "backend/example.go"):
            content = (self.root / name).read_bytes()
            files.append({
                "path": name, "bytes": len(content),
                "sha256": hashlib.sha256(content).hexdigest(),
            })
        manifest = {
            "release": release, "sourceCommit": "b" * 40,
            "sourceWorktreeClean": True, "sourceFiles": len(files), "files": files,
        }
        self.write_json("SOURCE_FILES.json", manifest)
        return manifest

    def git(self, *arguments):
        return subprocess.run(
            ["git", "-C", str(self.root), "-c", "core.autocrlf=false",
             "-c", "user.name=Release Test", "-c", "user.email=release-test@example.invalid",
             *arguments],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, check=True,
        ).stdout.strip()

    def git_source(self):
        self.git("init", "--quiet", "--initial-branch=main")
        (self.root / "VERSION").write_text("v1.6.8.3\n", encoding="utf-8")
        self.git("add", "VERSION")
        self.git("commit", "--quiet", "-m", "Upstream fixture")
        upstream = self.git("rev-parse", "HEAD")
        self.git("tag", "v1.6.8.3")
        self.write_source(self.release(upstream))
        self.git("add", ".")
        self.git("commit", "--quiet", "-m", "Custom fixture")
        return upstream, self.git("rev-parse", "HEAD")

    def cli(self, mode="identity"):
        return subprocess.run(
            [sys.executable, str(HELPER), mode, "--source", str(self.root)],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, check=False,
        )

    def test_clean_git_reports_actual_custom_commit_and_cli_modes(self):
        upstream, custom = self.git_source()
        identity = release_info.source_identity(self.root)
        self.assertEqual(identity["sourceKind"], "git")
        self.assertEqual(identity["sourceCommit"], custom)
        self.assertEqual(identity["upstreamCommit"], upstream)
        self.assertNotEqual(custom, upstream)
        self.assertTrue(identity["sourceWorktreeClean"])
        output = self.cli()
        self.assertEqual(output.returncode, 0, output.stderr)
        self.assertEqual(json.loads(output.stdout), identity)
        for mode, expected in (("version", "1.6.8.3-custom.1"), ("commit", custom)):
            with self.subTest(mode=mode):
                output = self.cli(mode)
                self.assertEqual(output.returncode, 0, output.stderr)
                self.assertEqual(output.stdout.strip(), expected)
                self.assertEqual(output.stderr, "")

    def test_git_rejects_modified_tracked_source(self):
        self.git_source()
        (self.root / "backend/example.go").write_text("package edited\n", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "working-tree changes"):
            release_info.source_identity(self.root)

    def test_git_rejects_untracked_source(self):
        self.git_source()
        (self.root / "unreviewed.txt").write_text("unreviewed\n", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "working-tree changes"):
            release_info.source_identity(self.root)

    def test_git_rejects_committed_manifest_with_wrong_upstream_tag_identity(self):
        self.git_source()
        self.write_json("SOURCE_RELEASE.json", self.release("c" * 40))
        self.git("add", "SOURCE_RELEASE.json")
        self.git("commit", "--quiet", "-m", "Incorrect manifest fixture")
        with self.assertRaisesRegex(ValueError, "upstream tag differs"):
            release_info.source_identity(self.root)

    def test_verified_archive_reports_custom_source_identity(self):
        manifest = self.archive_source()
        identity = release_info.source_identity(self.root)
        self.assertEqual(identity["sourceKind"], "archive")
        self.assertEqual(identity["sourceCommit"], manifest["sourceCommit"])
        self.assertEqual(identity["upstreamCommit"], manifest["release"]["upstreamCommit"])
        self.assertTrue(identity["sourceWorktreeClean"])
        output = self.cli("commit")
        self.assertEqual(output.returncode, 0, output.stderr)
        self.assertEqual(output.stdout.strip(), manifest["sourceCommit"])

    def test_archive_rejects_source_edited_after_packaging(self):
        self.archive_source()
        (self.root / "backend/example.go").write_text("package modified\n", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "modified after review"):
            release_info.source_identity(self.root)

    def test_archive_rejects_new_backend_source_outside_inventory(self):
        self.archive_source()
        (self.root / "backend/new_unreviewed.go").write_text("package unreviewed\n", encoding="utf-8")
        with self.assertRaises(ValueError):
            release_info.source_identity(self.root)

    def test_archive_rejects_new_non_source_file_outside_inventory(self):
        self.archive_source()
        (self.root / "embedded.txt").write_text("unreviewed embedded content\n", encoding="utf-8")
        with self.assertRaises(ValueError):
            release_info.source_identity(self.root)

    def test_archive_accepts_excluded_local_runtime_files(self):
        manifest = self.archive_source()
        runtime = self.root / ".local/runtime"
        runtime.mkdir(parents=True)
        (runtime / "build.log").write_text("generated build output\n", encoding="utf-8")
        identity = release_info.source_identity(self.root)
        self.assertEqual(identity["sourceCommit"], manifest["sourceCommit"])
        self.assertEqual(identity["sourceKind"], "archive")

    def test_archive_accepts_excluded_node_modules(self):
        manifest = self.archive_source()
        dependency = self.root / "backend/agent-runtime/pi/node_modules/example"
        dependency.mkdir(parents=True)
        (dependency / "package.json").write_text('{"name":"example"}\n', encoding="utf-8")
        identity = release_info.source_identity(self.root)
        self.assertEqual(identity["sourceCommit"], manifest["sourceCommit"])
        self.assertEqual(identity["sourceKind"], "archive")

    def test_archive_rejects_different_inventory_release_version(self):
        manifest = self.archive_source()
        manifest["release"]["version"] = "1.6.8.2-custom.1"
        self.write_json("SOURCE_FILES.json", manifest)
        with self.assertRaisesRegex(ValueError, "release identity differs"):
            release_info.source_identity(self.root)

    def test_archive_rejects_version_file_that_disagrees_with_release(self):
        self.archive_source()
        (self.root / "VERSION").write_text("v1.6.8.2\n", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "must agree"):
            release_info.source_identity(self.root)

    def test_archive_rejects_parent_absolute_and_windows_source_paths(self):
        manifest = self.archive_source()
        for unsafe in ("../outside", "/outside", "C:/outside", r"..\outside", "nested/../outside"):
            with self.subTest(path=unsafe):
                manifest["files"][0]["path"] = unsafe
                self.write_json("SOURCE_FILES.json", manifest)
                with self.assertRaisesRegex(ValueError, "unsafe source path"):
                    release_info.source_identity(self.root)

    def test_archive_rejects_missing_actual_custom_commit(self):
        manifest = self.archive_source()
        del manifest["sourceCommit"]
        self.write_json("SOURCE_FILES.json", manifest)
        with self.assertRaisesRegex(ValueError, "actual custom source commit"):
            release_info.source_identity(self.root)
        for mode in ("version", "commit"):
            with self.subTest(mode=mode):
                output = self.cli(mode)
                self.assertEqual(output.returncode, 1)
                self.assertEqual(output.stdout, "")
                self.assertIn("actual custom source commit", output.stderr)

    def test_archive_rejects_package_recorded_from_dirty_source(self):
        manifest = self.archive_source()
        manifest["sourceWorktreeClean"] = False
        self.write_json("SOURCE_FILES.json", manifest)
        with self.assertRaisesRegex(ValueError, "clean committed tree"):
            release_info.source_identity(self.root)

    def test_archive_rejects_duplicate_inventory_paths(self):
        manifest = self.archive_source()
        manifest["files"].append(dict(manifest["files"][0]))
        manifest["sourceFiles"] = len(manifest["files"])
        self.write_json("SOURCE_FILES.json", manifest)
        with self.assertRaisesRegex(ValueError, "duplicate source path"):
            release_info.source_identity(self.root)

    def test_archive_rejects_missing_release_entrypoint(self):
        manifest = self.archive_source()
        manifest["files"] = [
            entry for entry in manifest["files"] if entry["path"] != "scripts/server-source.sh"
        ]
        manifest["sourceFiles"] = len(manifest["files"])
        self.write_json("SOURCE_FILES.json", manifest)
        with self.assertRaisesRegex(ValueError, "missing a release entrypoint"):
            release_info.source_identity(self.root)


if __name__ == "__main__":
    unittest.main()
