#!/usr/bin/env python3
"""Upgrade safety checks with synthetic files and mocked Docker only."""

import contextlib
import copy
import importlib.util
import io
import itertools
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch


sys.dont_write_bytecode = True
SPEC = importlib.util.spec_from_file_location("server_upgrade", Path(__file__).with_name("server-upgrade.py"))
UPGRADE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(UPGRADE)
SECRET = "synthetic-private-value-must-not-appear-in-reports"
REHEARSAL_PROJECT = "mirror-rehearsal-111111111111"
SOURCE_COMMIT = "a" * 40
UPSTREAM_REPLACEMENTS = [
    "inspiration-publication-and-review",
    "legacy-inspiration-linked-canvas-readonly-and-sync",
    "legacy-canvas-drawing-server-copies",
]
GITHUB_MODULE = "legacy-github-login-and-account-binding"
PRESERVATION_MODULES = [
    GITHUB_MODULE,
    "operations-overview",
    "legacy-display-name-edit-and-daily-limit",
    "legacy-brand-default-and-theme-storage-key",
]


def legacy_preflight_fixture(**values):
    report = {
        "legacyInspirationCount": 0, "legacyLinkedCanvasCount": 0,
        "legacyCanvasDrawingDocumentCount": 0, "legacyGithubIdentityCount": 0,
        "legacyGithubEnabled": False, "legacyFeatureReviewRequired": False,
    }
    report.update(values)
    if "legacyFeatureReviewRequired" not in values:
        report["legacyFeatureReviewRequired"] = any([
            report["legacyInspirationCount"], report["legacyLinkedCanvasCount"],
            report["legacyCanvasDrawingDocumentCount"], report["legacyGithubIdentityCount"],
            report["legacyGithubEnabled"],
        ])
    return report


def replacement_policy_fixture():
    return {
        "upstreamReplacementModules": list(UPSTREAM_REPLACEMENTS),
        "unportedModules": list(PRESERVATION_MODULES),
    }


def environment_fixture():
    return {
        "backend": {
            "CANVAS_DATABASE_DRIVER": "postgres", "CANVAS_BACKEND_DATA_DIR": "/data",
            "DATABASE_URL": "postgresql://canvas:" + SECRET + "@postgres:5432/canvas?sslmode=disable",
        },
        "postgres": {
            "POSTGRES_USER": "canvas", "POSTGRES_DB": "canvas", "POSTGRES_PASSWORD": SECRET,
        },
        "redis": {}, "web": {}, "yingce-agent": {"YINGCE_AGENT_TOKEN": SECRET},
    }


def inventory_fixture(legacy=True, major=16, agent=False, web_data=False):
    mapping = UPGRADE.service_mapping("mt-backend" if legacy else "backend", "mt-web" if legacy else "web")
    containers = []
    roles = ["postgres", "redis", "backend", "web"] + (["yingce-agent"] if agent else [])
    for role in roles:
        service = mapping[role]
        target = {
            "postgres": "/var/lib/postgresql/data", "redis": "/data", "backend": "/data",
            "web": "/usr/share/nginx/html", "yingce-agent": None,
        }[role]
        mount = [] if target is None or (role == "web" and not web_data) else [{
            "Type": "volume", "Name": "agent-zysl_" + service + "-data",
            "Source": "/mock/original/" + service, "Destination": target, "RW": True,
        }]
        containers.append({
            "id": "id-" + service, "name": "/" + service,
            "image": "old-" + service + ":fixed", "imageId": "sha256:" + service,
            "service": service, "project": "agent-zysl", "composeFiles": "",
            "workingDirectory": "", "running": role == "postgres",
            "user": "app" if role == "backend" else "",
            "restartPolicy": {"Name": "unless-stopped", "MaximumRetryCount": 0},
            "mounts": mount, "networks": ["agent-zysl_default"],
            "networkMetadata": {"agent-zysl_default": {"id": "old-network", "aliases": [service]}},
        })
    return {
        "project": "agent-zysl", "serviceMapping": mapping, "containers": containers,
        "database": {
            "postgresMajor": major,
            "ledger": [
                {"version": version, "name": "old-" + str(version), "checksum": "old-hash-" + str(version),
                 "applied_at": "2026-10-01T00:00:00Z"}
                for version in range(1, 41)
            ],
            "businessDigests": {
                "users": {"columns": ["id", "password_hash"], "count": 5, "hash": "preserved-users"},
                "credit_ledger_entries": {"columns": ["id", "amount"], "count": 490, "hash": "preserved-credits"},
                "fork_only_business": {"columns": ["id", "value"], "count": 2, "hash": "preserved-fork"},
            },
            "encryptedCellCount": 1,
        },
        "connectionIdentityVerified": True, "liveServerChanged": False,
        "databaseQueriesReadOnly": True, "liveSnapshotMayChange": False,
    }


def original_config_fixture(inventory):
    environment = environment_fixture()
    roles = {name: role for role, name in inventory["serviceMapping"].items()}
    config = {"name": inventory["project"], "services": {}, "volumes": {}}
    for row in inventory["containers"]:
        role = roles.get(row["service"], row["service"])
        configured = {"image": row["image"], "environment": copy.deepcopy(environment.get(role, {}))}
        configured["volumes"] = []
        for mount in row["mounts"]:
            key = role + "-data"
            config["volumes"][key] = {"name": mount["Name"]}
            configured["volumes"].append({"type": "volume", "source": key, "target": mount["Destination"]})
        config["services"][row["service"]] = configured
    return config


def production_config_fixture(project, major=16, legacy=True):
    names = UPGRADE.service_mapping("mt-backend" if legacy else "backend", "mt-web" if legacy else "web")
    names["migrate"] = "migrate"
    environment = environment_fixture()
    backend_environment = {
        **environment["backend"],
        "CANVAS_AUTO_MIGRATE": "false", "CANVAS_ALLOW_PRIVATE_UPSTREAMS": "false",
        "CANVAS_PUBLIC_BASE_URL": "https://canvas.unit.test",
        "CANVAS_CORS_ORIGINS": "https://canvas.unit.test",
        "YINGCE_AGENT_URL": "http://yingce-agent:8081", "YINGCE_AGENT_TOKEN": SECRET,
    }
    config = {
        "name": project,
        "volumes": {key: {"name": project + "_" + key} for key in UPGRADE.DATA_VOLUMES},
        "networks": {"default": {"name": project + "_default"}},
        "services": {
            "postgres": {
                "image": "postgres:" + str(major) + "-alpine", "environment": environment["postgres"],
                "volumes": [{"type": "volume", "source": "postgres-data", "target": "/var/lib/postgresql/data"}],
            },
            "redis": {
                "image": "redis:7.4-alpine",
                "volumes": [{"type": "volume", "source": "redis-data", "target": "/data"}],
            },
            "migrate": {
                "image": "canvas-backend:custom-test", "environment": environment["backend"],
                "healthcheck": {"disable": True},
                "volumes": [{"type": "volume", "source": "backend-data", "target": "/data"}],
            },
            "yingce-agent": {"image": "canvas-agent:custom-test", "environment": environment["yingce-agent"]},
            names["backend"]: {
                "image": "canvas-backend:custom-test", "environment": backend_environment,
                "volumes": [{"type": "volume", "source": "backend-data", "target": "/data"}],
                "depends_on": {
                    "migrate": {"condition": "service_completed_successfully"},
                    "yingce-agent": {"condition": "service_healthy"},
                },
                "networks": {"default": {"aliases": ["backend"]}},
            },
            names["web"]: {
                "image": "canvas-web:custom-test",
                "volumes": [{"type": "volume", "source": "web-data", "target": "/usr/share/nginx/html"}],
                "ports": [{"host_ip": "127.0.0.1", "target": 3000, "published": "3002"}],
                "depends_on": {names["backend"]: {"condition": "service_healthy"}},
            },
        },
    }
    return config


def make_data_archive(path, *, key=True, unsafe=False):
    with tarfile.open(path, "w:gz") as archive:
        root = tarfile.TarInfo("./")
        root.type = tarfile.DIRTYPE
        root.uid, root.gid, root.mode = 100, 101, 0o750
        archive.addfile(root)
        if key:
            member = tarfile.TarInfo("./.settings-key")
            member.size, member.uid, member.gid, member.mode = 32, 100, 101, 0o600
            archive.addfile(member, io.BytesIO(b"k" * 32))
        if unsafe:
            member = tarfile.TarInfo("linked")
            member.type = tarfile.SYMTYPE
            member.linkname = "/original-data"
            archive.addfile(member)


class LegacyFeatureReviewTest(unittest.TestCase):
    def test_each_approved_module_and_combination_is_reported_without_feature_blockers(self):
        for inspiration, linked, drawing in itertools.product((0, 1), repeat=3):
            if not any((inspiration, linked, drawing)):
                continue
            with self.subTest(inspiration=inspiration, linked=linked, drawing=drawing):
                compatibility = legacy_preflight_fixture(
                    legacyInspirationCount=inspiration, legacyLinkedCanvasCount=linked,
                    legacyCanvasDrawingDocumentCount=drawing,
                )
                policy = replacement_policy_fixture()
                original_report = copy.deepcopy(compatibility)
                original_policy = copy.deepcopy(policy)
                review = UPGRADE.legacy_feature_review(compatibility, policy)
                expected = [
                    module for module, present in zip(UPSTREAM_REPLACEMENTS, (inspiration, linked, drawing))
                    if present
                ]
                self.assertTrue(compatibility["legacyFeatureReviewRequired"])
                self.assertEqual(review["detectedLegacyModules"], expected)
                self.assertEqual(review["modulesRequiringCompatibility"], [])
                self.assertFalse(review["unclassifiedLegacyReviewRequired"])
                self.assertFalse(review["legacyFeatureReviewRequired"])
                self.assertEqual(review["pendingPreservationModules"], PRESERVATION_MODULES)
                self.assertEqual(compatibility, original_report)
                self.assertEqual(policy, original_policy)

    def test_replacement_authorization_is_per_module(self):
        compatibility = legacy_preflight_fixture(
            legacyInspirationCount=1, legacyLinkedCanvasCount=1,
            legacyCanvasDrawingDocumentCount=1,
        )
        for accepted in UPSTREAM_REPLACEMENTS:
            with self.subTest(accepted=accepted):
                policy = {"upstreamReplacementModules": [accepted]}
                review = UPGRADE.legacy_feature_review(compatibility, policy)
                self.assertTrue(review["legacyFeatureReviewRequired"])
                self.assertEqual(
                    review["modulesRequiringCompatibility"],
                    [module for module in UPSTREAM_REPLACEMENTS if module != accepted],
                )
                self.assertFalse(review["unclassifiedLegacyReviewRequired"])

    def test_missing_or_empty_authorization_keeps_all_legacy_modules_protected(self):
        compatibility = legacy_preflight_fixture(
            legacyInspirationCount=1, legacyLinkedCanvasCount=1,
            legacyCanvasDrawingDocumentCount=1,
        )
        for policy in ({}, {"upstreamReplacementModules": []}):
            with self.subTest(policy=policy):
                review = UPGRADE.legacy_feature_review(compatibility, policy)
                self.assertTrue(review["legacyFeatureReviewRequired"])
                self.assertEqual(review["modulesRequiringCompatibility"], UPSTREAM_REPLACEMENTS)

    def test_github_identity_or_enabled_remains_protected_with_any_approved_data(self):
        for github in ({"legacyGithubIdentityCount": 1}, {"legacyGithubEnabled": True}):
            for inspiration, linked, drawing in itertools.product((0, 1), repeat=3):
                with self.subTest(github=github, inspiration=inspiration, linked=linked, drawing=drawing):
                    compatibility = legacy_preflight_fixture(
                        legacyInspirationCount=inspiration, legacyLinkedCanvasCount=linked,
                        legacyCanvasDrawingDocumentCount=drawing, **github,
                    )
                    review = UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())
                    self.assertTrue(review["legacyFeatureReviewRequired"])
                    self.assertEqual(review["modulesRequiringCompatibility"], [GITHUB_MODULE])
                    self.assertIn(GITHUB_MODULE, review["detectedLegacyModules"])
                    self.assertFalse(review["unclassifiedLegacyReviewRequired"])

    def test_unclassified_raw_warning_remains_blocking(self):
        compatibility = legacy_preflight_fixture(legacyFeatureReviewRequired=True)
        review = UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())
        self.assertEqual(review["detectedLegacyModules"], [])
        self.assertTrue(review["unclassifiedLegacyReviewRequired"])
        self.assertTrue(review["legacyFeatureReviewRequired"])

    def test_missing_count_or_github_activation_blocks_with_either_raw_flag(self):
        fields = (
            "legacyInspirationCount", "legacyLinkedCanvasCount", "legacyCanvasDrawingDocumentCount",
            "legacyGithubIdentityCount", "legacyGithubEnabled",
        )
        for field in fields:
            for raw in (False, True):
                with self.subTest(field=field, raw=raw):
                    compatibility = legacy_preflight_fixture(legacyFeatureReviewRequired=raw)
                    compatibility.pop(field)
                    review = UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())
                    self.assertTrue(review["unclassifiedLegacyReviewRequired"])
                    self.assertTrue(review["legacyFeatureReviewRequired"])
        compatibility = legacy_preflight_fixture(legacyInspirationCount=1)
        compatibility.pop("legacyGithubEnabled")
        review = UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())
        self.assertTrue(review["unclassifiedLegacyReviewRequired"])
        self.assertTrue(review["legacyFeatureReviewRequired"])

    def test_missing_or_malformed_raw_flag_is_rejected(self):
        compatibility = legacy_preflight_fixture()
        compatibility.pop("legacyFeatureReviewRequired")
        with self.assertRaises(RuntimeError):
            UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())
        for raw in (None, 0, 1, "false", "true", [], {}):
            with self.subTest(raw=raw):
                compatibility = legacy_preflight_fixture(legacyFeatureReviewRequired=raw)
                with self.assertRaises(RuntimeError):
                    UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())

    def test_raw_false_cannot_hide_detected_legacy_data(self):
        for field in ("legacyInspirationCount", "legacyGithubIdentityCount", "legacyGithubEnabled"):
            with self.subTest(field=field):
                compatibility = legacy_preflight_fixture(
                    legacyFeatureReviewRequired=False,
                    **{field: True if field == "legacyGithubEnabled" else 1},
                )
                review = UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())
                self.assertTrue(review["unclassifiedLegacyReviewRequired"])
                self.assertTrue(review["legacyFeatureReviewRequired"])
                if field != "legacyInspirationCount":
                    self.assertEqual(review["modulesRequiringCompatibility"], [GITHUB_MODULE])

    def test_invalid_counts_are_rejected_without_bool_or_string_coercion(self):
        for field in (
            "legacyInspirationCount", "legacyLinkedCanvasCount",
            "legacyCanvasDrawingDocumentCount", "legacyGithubIdentityCount",
        ):
            for value in (-1, True, False, 1.0, "1", None):
                with self.subTest(field=field, value=value):
                    compatibility = legacy_preflight_fixture(**{field: value})
                    with self.assertRaises(RuntimeError):
                        UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())

    def test_github_activation_accepts_only_explicit_booleans(self):
        for value in (0, 1, "true", [], {}):
            with self.subTest(value=value):
                compatibility = legacy_preflight_fixture(legacyGithubEnabled=value)
                with self.assertRaises(RuntimeError):
                    UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())
        compatibility = legacy_preflight_fixture(legacyGithubEnabled=None)
        review = UPGRADE.legacy_feature_review(compatibility, replacement_policy_fixture())
        self.assertTrue(review["unclassifiedLegacyReviewRequired"])
        self.assertTrue(review["legacyFeatureReviewRequired"])

    def test_github_other_preserved_modules_and_unknown_modules_cannot_be_waived(self):
        for module in PRESERVATION_MODULES + ["unknown-legacy-feature"]:
            with self.subTest(module=module):
                policy = {"upstreamReplacementModules": [*UPSTREAM_REPLACEMENTS, module]}
                with self.assertRaises(RuntimeError):
                    UPGRADE.legacy_feature_review(legacy_preflight_fixture(), policy)

    def test_malformed_replacement_lists_are_rejected(self):
        for replacements in (None, "inspiration-publication-and-review", {}, [None], [True]):
            with self.subTest(replacements=replacements):
                with self.assertRaises(RuntimeError):
                    UPGRADE.legacy_feature_review(
                        legacy_preflight_fixture(), {"upstreamReplacementModules": replacements},
                    )


class UpgradeTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="canvas-upgrade-test-")
        self.addCleanup(self.temporary.cleanup)
        self.base = Path(self.temporary.name).resolve()
        self.legacy = self.base / "legacy"
        self.legacy.mkdir()
        self.compose = self.legacy / "compose.yml"
        self.compose.write_text("services: {}\n", encoding="utf-8")
        self.private_env = self.base / "legacy.env"
        self.private_env.write_text("TEST_PRIVATE=" + SECRET + "\n", encoding="utf-8")
        self.backups = self.base / "backups"
        self.backups.mkdir()
        self.calls = []

    def prepared_inventory(self, **kwargs):
        inventory = inventory_fixture(**kwargs)
        for row in inventory["containers"]:
            row["composeFiles"] = str(self.compose)
            row["workingDirectory"] = str(self.legacy)
        return inventory

    def backup(self, *, no_env=True, inventory=None, mismatch=False, destination=None, escaped_dollars=False,
               omit_data_dir=False, image_data_dir="/data", omitted_identity_key=None):
        inventory = inventory or self.prepared_inventory()
        config = original_config_fixture(inventory)
        backend_environment = config["services"][inventory["serviceMapping"]["backend"]]["environment"]
        if omit_data_dir:
            backend_environment.pop("CANVAS_BACKEND_DATA_DIR")
        if omitted_identity_key:
            backend_environment.pop(omitted_identity_key)
        if escaped_dollars:
            for service in config["services"].values():
                service["environment"] = {
                    key: value.replace("$", "$$") for key, value in service["environment"].items()
                }
        if mismatch:
            config["services"][inventory["serviceMapping"]["backend"]]["environment"]["DATABASE_URL"] += "changed"
        environment = environment_fixture()
        by_id = {row["id"]: row for row in inventory["containers"]}
        roles = {value: key for key, value in inventory["serviceMapping"].items()}

        def fake_run(command, *, stdout_file=None, **kwargs):
            self.calls.append(command)
            self.assertEqual(command[0], "docker")
            if command[1] == "compose":
                self.assertEqual(command[command.index("--env-file") + 1], "/dev/null" if no_env else str(self.private_env))
                return json.dumps(config).encode()
            if command[1:3] == ["volume", "inspect"]:
                return json.dumps([{"Name": command[-1], "Driver": "local", "Mountpoint": "/mock/" + command[-1], "Scope": "local"}]).encode()
            if command[1:3] == ["image", "inspect"]:
                self.assertEqual(command[4], "{{json .Config.Env}}")
                return json.dumps(["CANVAS_BACKEND_DATA_DIR=" + image_data_dir]).encode()
            if command[1] == "inspect":
                row = by_id[command[-1]]
                if command[3] == "{{json .State.Running}}":
                    return json.dumps(row["running"]).encode()
                self.assertEqual(command[3], "{{json .Config.Env}}")
                value = environment[roles[row["service"]]]
                return json.dumps([key + "=" + entry for key, entry in value.items()]).encode()
            self.assertIsNotNone(stdout_file)
            if command[1:3] == ["image", "save"]:
                self.assertEqual(set(command[3:]), {row["imageId"] for row in inventory["containers"]})
            else:
                self.assertEqual(command[1:3], ["exec", "id-postgres"])
                if "pg_dumpall" in command[-1]:
                    self.assertIn("pg_dumpall --globals-only", command[-1])
                    self.assertIsNotNone(stdout_file)
                else:
                    self.assertIn("pg_dump -Fc", command[-1])
                    self.assertNotIn("--no-owner", command[-1])
                    self.assertNotIn("--no-acl", command[-1])
            stdout_file.write(b"synthetic-postgres-dump")
            return b""

        def fake_archive(container, directory, name, target="/data"):
            self.assertFalse(container["running"])
            self.assertIn(target, [mount["Destination"] for mount in container["mounts"]])
            make_data_archive(directory / name, key=name == "backend-data.tar.gz")

        args = SimpleNamespace(
            project=inventory["project"], backend_service=inventory["serviceMapping"]["backend"],
            web_service=inventory["serviceMapping"]["web"], env_file=None if no_env else str(self.private_env),
            no_env_file=no_env, destination=str(destination or self.backups / "snapshot"),
        )
        with patch.object(UPGRADE, "inspect_project", return_value=copy.deepcopy(inventory)), \
             patch.object(UPGRADE, "run", side_effect=fake_run), \
             patch.object(UPGRADE, "archive_volume", side_effect=fake_archive):
            report = UPGRADE.backup_project(args)
        return Path(args.destination), inventory, report

    def rehearsal(self, *, mode="success", major=16, legacy=True, compatibility=None):
        inventory = self.prepared_inventory(major=major, legacy=legacy)
        if compatibility is not None:
            inventory["database"]["businessDigests"].update({
                "inspirations": {
                    "columns": ["id", "review_status"], "count": compatibility.get("legacyInspirationCount", 0),
                    "hash": "preserved-legacy-inspirations",
                },
                "canvas_projects": {
                    "columns": ["id", "linked_inspiration_id", "canvas_read_only"],
                    "count": compatibility.get("legacyLinkedCanvasCount", 0), "hash": "preserved-linked-canvases",
                },
                "canvas_drawing_documents": {
                    "columns": ["id", "document"], "count": compatibility.get("legacyCanvasDrawingDocumentCount", 0),
                    "hash": "preserved-server-drawing-documents",
                },
            })
        backup, previous, _ = self.backup(inventory=inventory)
        self.calls.clear()
        private_env = self.base / "custom.env"
        private_env.write_text(
            "CANVAS_BACKEND_VOLUME_NAME=agent-zysl_mt-backend-data\nTEST_PRIVATE=" + SECRET + "\n",
            encoding="utf-8",
        )
        config = production_config_fixture(REHEARSAL_PROJECT, 17 if mode == "different-major" else major, legacy)
        if mode == "production-volume":
            config["volumes"]["backend-data"]["name"] = "agent-zysl_mt-backend-data"
        if mode == "external-network":
            config["networks"]["default"]["external"] = True
        if mode == "tampered-backup":
            (backup / "postgres.dump").write_bytes(b"modified")
        before = copy.deepcopy(previous["database"])
        after = copy.deepcopy(before)
        after["ledger"] += [
            {"version": version, "name": "new-" + str(version), "checksum": "new-hash",
             "applied_at": "2026-10-14T00:00:00Z"} for version in range(41, 63)
        ]
        if mode == "restore-changed":
            before["businessDigests"]["users"]["hash"] = "changed"
        if mode == "business-changed":
            after["businessDigests"]["fork_only_business"]["hash"] = "changed"
        if mode == "replacement-data-changed":
            after["businessDigests"]["canvas_drawing_documents"]["hash"] = "changed"
        if mode == "ledger-changed":
            after["ledger"][0]["checksum"] = "changed"
        restores = []
        expected_version = json.loads((UPGRADE.SOURCE / "SOURCE_RELEASE.json").read_text(encoding="utf-8"))["version"]
        compatibility = compatibility if compatibility is not None else legacy_preflight_fixture(
            legacyFeatureReviewRequired=mode == "legacy-features",
        )
        check_count = 0

        def fake_run(command, *, environment=None, **kwargs):
            nonlocal check_count
            self.calls.append(command)
            if command[1] == "compose":
                self.assertEqual(command[command.index("--project-name") + 1], REHEARSAL_PROJECT)
                for key, (data_variable, name_variable) in UPGRADE.DATA_VOLUMES.items():
                    self.assertEqual(environment[data_variable], key)
                    self.assertEqual(environment[name_variable], REHEARSAL_PROJECT + "_" + key)
                arguments = command[command.index("-f") + 2:]
                if arguments[0] == "config":
                    return json.dumps(config).encode()
                if arguments[0] == "ps":
                    role = arguments[-1]
                    if role == "postgres" and mode == "production-container":
                        return b"id-postgres"
                    return ("fresh-" + role).encode()
                if arguments[0] in ("up", "stop"):
                    self.assertEqual(arguments[-2:], ["postgres", "redis"])
                    return b""
                self.assertEqual(arguments[0], "run")
                if arguments[-1] == "check":
                    check_count += 1
                    return json.dumps({
                        "current": 40 if check_count == 1 else 62, "expected": 62,
                        "ready": check_count > 1, "lineage": "mirror-v2.6.0",
                        **copy.deepcopy(compatibility),
                    }).encode()
                if arguments[-1] == "verify":
                    return json.dumps({
                        "current": 62, "expected": 62, "ready": mode != "not-ready",
                        "lineage": "mirror-v2.6.0",
                    }).encode()
                if arguments[-1] == "migrate-sms-settings":
                    return b'{"migrated":true}'
                return b""
            if command[1:3] == ["volume", "ls"]:
                return (REHEARSAL_PROJECT + "_backend-data").encode() if mode == "existing-volume" else b""
            if command[1] == "ps":
                return b""
            if command[1:3] == ["image", "inspect"]:
                if command[4] == "{{json .Config.User}}":
                    return b'"app"'
                if "image.revision" in command[4]:
                    return b"wrong-commit" if mode == "wrong-image-commit" else SOURCE_COMMIT.encode()
                return expected_version.encode()
            if command[1] == "run":
                self.assertIn("--read-only", command)
                self.assertNotIn("--mount", command)
                return b"0 0" if mode == "root-app" else b"100 101"
            self.assertEqual(command[1], "inspect")
            role = command[-1].removeprefix("fresh-")
            key = role + "-data"
            name = REHEARSAL_PROJECT + "_" + key
            if mode == "runtime-production-volume" and role == "postgres":
                name = previous["containers"][0]["mounts"][0]["Name"]
            return json.dumps({
                "id": command[-1], "project": REHEARSAL_PROJECT, "service": role,
                "mounts": [{
                    "Type": "volume", "Name": name, "Source": "/mock/fresh/" + name,
                    "Destination": "/var/lib/postgresql/data" if role == "postgres" else "/data",
                }],
            }).encode()

        def fake_restore(command, **kwargs):
            restores.append(command)
            self.assertEqual(command[command.index("--project-name") + 1], REHEARSAL_PROJECT)
            self.assertNotIn("id-postgres", command)
            self.assertIn("pg_restore --exit-on-error --no-owner --no-acl", command[-1])
            self.assertNotIn("postgres-globals.sql", command)
            self.assertEqual(kwargs["stdin"].read(), b"synthetic-postgres-dump")
            return subprocess.CompletedProcess(command, 0, stdout=b"", stderr=b"")

        args = SimpleNamespace(
            backup=str(backup), env_file=str(private_env),
            compose_file="docker-compose.server.legacy.yml" if legacy else "docker-compose.server.yml",
        )
        with patch.object(UPGRADE, "run", side_effect=fake_run), \
             patch.object(UPGRADE.subprocess, "run", side_effect=fake_restore), \
             patch.object(UPGRADE, "source_identity", return_value={"version": expected_version, "sourceCommit": SOURCE_COMMIT}), \
             patch.object(UPGRADE.uuid, "uuid4", return_value=SimpleNamespace(hex="111111111111abcdef")), \
             patch.object(UPGRADE, "database_inventory", side_effect=[before, after]):
            if mode in ("success", "legacy-features"):
                report = UPGRADE.rehearse(args)
            else:
                with self.assertRaises((RuntimeError, ValueError)):
                    UPGRADE.rehearse(args)
                report_file = backup / "rehearsal.json"
                report = json.loads(report_file.read_text(encoding="utf-8")) if report_file.exists() else None
        return report, restores

    def test_backup_pg16_mt_no_env_preserves_all_images_and_web_data(self):
        backup, inventory, report = self.backup(inventory=self.prepared_inventory(agent=True, web_data=True))
        self.assertFalse((backup / "legacy.env").exists())
        self.assertTrue((backup / "original-config.json").is_file())
        self.assertTrue((backup / "web-data.tar.gz").is_file())
        self.assertEqual(report["imageCount"], 5)
        self.assertEqual(report["postgresMajor"], 16)
        complete = json.loads((backup / "backup-complete.json").read_text(encoding="utf-8"))
        self.assertEqual(set(complete["imageIds"]), {row["imageId"] for row in inventory["containers"]})
        self.assertIn("postgres-globals.sql", complete["files"])
        self.assertTrue((backup / "postgres-globals.sql").is_file())
        self.assertTrue(complete["databaseOwnershipAndACLsPreserved"])
        self.assertTrue(complete["postgresGlobalsArchived"])
        saved = json.loads((backup / "inventory.json").read_text(encoding="utf-8"))
        self.assertEqual(saved["serviceMapping"]["backend"], "mt-backend")
        self.assertEqual(len(saved["volumeMetadata"]), 4)
        permissions = json.loads((backup / "data-permissions.json").read_text(encoding="utf-8"))
        self.assertEqual(permissions["settingsKey"], {"uid": 100, "gid": 101, "mode": 0o600, "bytes": 32})
        self.assertNotIn(SECRET, json.dumps(report))
        self.assertNotIn(SECRET, json.dumps(saved))

    def test_backup_pg17_standard_with_actual_env_preserves_env(self):
        backup, _, report = self.backup(no_env=False, inventory=self.prepared_inventory(legacy=False, major=17))
        self.assertTrue((backup / "legacy.env").is_file())
        self.assertTrue(report["legacyEnvironmentFile"])
        self.assertEqual(report["imageCount"], 4)

    def test_backup_compose_dollar_escaping_does_not_alter_actual_credentials(self):
        environment = environment_fixture()
        environment["postgres"]["POSTGRES_PASSWORD"] = "synthetic$value"
        environment["backend"]["DATABASE_URL"] = "postgresql://canvas:synthetic%24value@postgres:5432/canvas?sslmode=disable"
        with patch(__name__ + ".environment_fixture", return_value=environment):
            _, _, report = self.backup(escaped_dollars=True)
        self.assertTrue(report["backupComplete"])

    def test_backup_accepts_only_verified_image_data_directory_default(self):
        _, _, report = self.backup(omit_data_dir=True)
        self.assertTrue(report["backupComplete"])

    def test_backup_rejects_unverified_image_data_directory_default(self):
        with self.assertRaises(RuntimeError):
            self.backup(omit_data_dir=True, image_data_dir="/other")
        self.assertFalse((self.backups / "snapshot").exists())

    def test_backup_never_infers_database_identity_from_image_defaults(self):
        for key in ("DATABASE_URL", "CANVAS_DATABASE_DRIVER"):
            with self.subTest(key=key):
                with self.assertRaises(RuntimeError):
                    self.backup(omit_data_dir=True, omitted_identity_key=key)
        self.assertFalse((self.backups / "snapshot").exists())

    def test_import_without_python_B_does_not_create_source_bytecode(self):
        directory = self.base / "source" / "scripts"
        directory.mkdir(parents=True)
        for name in ("server-upgrade.py", "server-config-check.py", "server-release-info.py"):
            shutil.copyfile(UPGRADE.SOURCE / "scripts" / name, directory / name)
        result = subprocess.run(
            [sys.executable, "-c",
             "import runpy,sys; runpy.run_path(sys.argv[1]); print(sys.dont_write_bytecode)",
             str(directory / "server-upgrade.py")],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False,
        )
        self.assertEqual(result.returncode, 0, "Plain Python import failed")
        self.assertEqual(result.stdout.decode().strip(), "True")
        self.assertFalse((directory / "__pycache__").exists())

    def test_backup_rejects_running_worker_before_creating_backup(self):
        inventory = self.prepared_inventory()
        worker = copy.deepcopy(inventory["containers"][2])
        worker.update(id="id-worker", service="worker", running=True)
        inventory["containers"].append(worker)
        with self.assertRaises(RuntimeError):
            self.backup(inventory=inventory)
        self.assertFalse((self.backups / "snapshot").exists())
        self.assertFalse(self.calls)

    def test_backup_rejects_environment_mismatch_before_creating_backup(self):
        with self.assertRaises(RuntimeError):
            self.backup(mismatch=True)
        self.assertFalse((self.backups / "snapshot").exists())

    def test_backup_rejects_destination_inside_source_project(self):
        with self.assertRaises(RuntimeError):
            self.backup(destination=self.legacy / "backup")
        self.assertFalse((self.legacy / "backup").exists())

    def test_private_path_rejects_symbolic_link_parent(self):
        linked = self.base / "linked" / "report.json"
        original = Path.is_symlink
        with patch.object(Path, "is_symlink", lambda path: path.name == "linked" or original(path)):
            with self.assertRaises(RuntimeError):
                UPGRADE.checked_path(linked, existing=False)

    def test_archive_rejects_links_before_privileged_extraction(self):
        archive = self.base / "unsafe.tar.gz"
        make_data_archive(archive, unsafe=True)
        with self.assertRaises(RuntimeError):
            UPGRADE.data_archive_permissions(archive, True)

    def test_pg16_mt_rehearsal_isolated_and_never_allows_production_switch(self):
        report, restores = self.rehearsal()
        self.assertTrue(report["success"])
        self.assertTrue(report["databaseRehearsalPassed"])
        self.assertTrue(report["businessDataPreserved"])
        self.assertTrue(report["rehearsalStopped"])
        self.assertFalse(report["productionSwitchAllowed"])
        self.assertFalse(report["workersStarted"])
        self.assertEqual(report["serviceMapping"]["backend"], "mt-backend")
        self.assertEqual(report["appIdentity"], {"uid": 100, "gid": 101})
        self.assertEqual(report["originalBusinessTableCount"], 3)
        self.assertEqual(len(restores), 1)
        self.assertTrue(any("chown -R 100:101 /data" in command[-1] for command in self.calls))
        self.assertFalse(any("down" in command or "--remove-orphans" in command for command in self.calls))
        self.assertNotIn(SECRET, json.dumps(report))

    def test_pg17_standard_rehearsal_remains_supported(self):
        report, _ = self.rehearsal(major=17, legacy=False)
        self.assertEqual(report["postgresMajor"], 17)
        self.assertEqual(report["serviceMapping"]["backend"], "backend")

    def test_legacy_feature_gate_survives_successful_database_rehearsal(self):
        report, _ = self.rehearsal(mode="legacy-features")
        self.assertTrue(report["databaseRehearsalPassed"])
        self.assertFalse(report["productionSwitchAllowed"])
        self.assertTrue(report["blockingChecks"])

    def test_approved_replacements_preserve_raw_report_data_and_remaining_module_checks(self):
        compatibility = legacy_preflight_fixture(
            legacyInspirationCount=2, legacyLinkedCanvasCount=3, legacyCanvasDrawingDocumentCount=4,
        )
        report, restores = self.rehearsal(compatibility=compatibility)
        self.assertTrue(report["databaseRehearsalPassed"])
        self.assertTrue(report["businessDataPreserved"])
        self.assertEqual(report["originalBusinessTableCount"], 6)
        self.assertTrue(report["compatibility"]["legacyFeatureReviewRequired"])
        self.assertEqual(
            report["compatibility"],
            {"current": 62, "expected": 62, "ready": True, "lineage": "mirror-v2.6.0", **compatibility},
        )
        self.assertFalse(report["featureReview"]["legacyFeatureReviewRequired"])
        self.assertEqual(report["featureReview"]["detectedLegacyModules"], UPSTREAM_REPLACEMENTS)
        self.assertEqual(report["featureReview"]["upstreamReplacementModules"], UPSTREAM_REPLACEMENTS)
        self.assertEqual(report["blockingChecks"], [])
        self.assertEqual(report["featureReview"]["pendingPreservationModules"], PRESERVATION_MODULES)
        for module in PRESERVATION_MODULES:
            self.assertTrue(any(module in check for check in report["remainingChecks"]))
        self.assertFalse(report["productionSwitchAllowed"])
        self.assertFalse(report["liveServerChanged"])
        self.assertFalse(report["workersStarted"])
        self.assertFalse(report["externalServicesCalled"])
        self.assertTrue(report["rehearsalStopped"])
        self.assertEqual(len(restores), 1)
        self.assertFalse(any("down" in command or "--remove-orphans" in command for command in self.calls))
        saved = json.loads((self.backups / "snapshot" / "rehearsal.json").read_text(encoding="utf-8"))
        self.assertEqual(saved, report)
        self.assertNotIn(SECRET, json.dumps(report))

    def test_github_remains_blocking_after_rehearsal_with_approved_replacement_data(self):
        compatibility = legacy_preflight_fixture(
            legacyInspirationCount=1, legacyLinkedCanvasCount=1, legacyCanvasDrawingDocumentCount=1,
            legacyGithubIdentityCount=1, legacyGithubEnabled=True,
        )
        report, restores = self.rehearsal(compatibility=compatibility)
        self.assertTrue(report["databaseRehearsalPassed"])
        self.assertTrue(report["businessDataPreserved"])
        self.assertEqual(report["featureReview"]["modulesRequiringCompatibility"], [GITHUB_MODULE])
        self.assertEqual(len(report["blockingChecks"]), 1)
        self.assertIn(GITHUB_MODULE, report["blockingChecks"][0])
        self.assertEqual(report["compatibility"]["legacyGithubIdentityCount"], 1)
        self.assertTrue(report["compatibility"]["legacyGithubEnabled"])
        self.assertFalse(report["productionSwitchAllowed"])
        self.assertFalse(report["liveServerChanged"])
        self.assertEqual(len(restores), 1)

    def test_incomplete_preflight_still_blocks_after_successful_data_rehearsal(self):
        compatibility = legacy_preflight_fixture()
        compatibility.pop("legacyGithubEnabled")
        report, _ = self.rehearsal(compatibility=compatibility)
        self.assertTrue(report["databaseRehearsalPassed"])
        self.assertTrue(report["featureReview"]["legacyFeatureReviewRequired"])
        self.assertTrue(report["featureReview"]["unclassifiedLegacyReviewRequired"])
        self.assertTrue(report["blockingChecks"])
        self.assertFalse(report["productionSwitchAllowed"])

    def test_replacement_authorization_never_allows_original_drawing_data_to_change(self):
        compatibility = legacy_preflight_fixture(legacyCanvasDrawingDocumentCount=1)
        report, _ = self.rehearsal(mode="replacement-data-changed", compatibility=compatibility)
        self.assertFalse(report["databaseRehearsalPassed"])
        self.assertFalse(report["productionSwitchAllowed"])
        self.assertFalse(report["liveServerChanged"])
        self.assertFalse(any(command[-1] == "migrate-sms-settings" for command in self.calls))

    def test_pg16_to_pg17_rejected_before_start_or_restore(self):
        report, restores = self.rehearsal(mode="different-major")
        self.assertIsNone(report)
        self.assertFalse(restores)
        self.assertFalse(any("up" in command for command in self.calls))

    def test_production_or_existing_volume_and_shared_network_rejected(self):
        for mode in ("production-volume", "existing-volume", "external-network"):
            with self.subTest(mode=mode):
                with tempfile.TemporaryDirectory() as directory:
                    previous_backups = self.backups
                    self.backups = Path(directory).resolve()
                    try:
                        report, restores = self.rehearsal(mode=mode)
                    finally:
                        self.backups = previous_backups
                self.assertIsNone(report)
                self.assertFalse(restores)
                self.assertFalse(any("up" in command for command in self.calls))

    def test_original_container_and_runtime_volume_rejected_before_restore(self):
        for mode in ("production-container", "runtime-production-volume"):
            with self.subTest(mode=mode):
                with tempfile.TemporaryDirectory() as directory:
                    previous_backups = self.backups
                    self.backups = Path(directory).resolve()
                    try:
                        report, restores = self.rehearsal(mode=mode)
                    finally:
                        self.backups = previous_backups
                self.assertFalse(restores)
                self.assertFalse(report["databaseRehearsalPassed"])
                self.assertFalse(report["productionSwitchAllowed"])

    def test_tampered_backup_rejected_before_any_docker_call(self):
        _, restores = self.rehearsal(mode="tampered-backup")
        self.assertFalse(restores)
        self.assertFalse(self.calls)

    def test_changed_business_or_ledger_blocks_sms_conversion(self):
        for mode in ("restore-changed", "business-changed", "ledger-changed", "not-ready"):
            with self.subTest(mode=mode):
                with tempfile.TemporaryDirectory() as directory:
                    previous_backups = self.backups
                    self.backups = Path(directory).resolve()
                    try:
                        report, _ = self.rehearsal(mode=mode)
                    finally:
                        self.backups = previous_backups
                self.assertFalse(report["databaseRehearsalPassed"])
                self.assertFalse(any(command[-1] == "migrate-sms-settings" for command in self.calls))

    def test_root_app_image_rejected_before_database_start(self):
        _, restores = self.rehearsal(mode="root-app")
        self.assertFalse(restores)
        self.assertFalse(any("up" in command for command in self.calls))

    def test_image_from_another_custom_commit_rejected_before_database_start(self):
        _, restores = self.rehearsal(mode="wrong-image-commit")
        self.assertFalse(restores)
        self.assertFalse(any("up" in command for command in self.calls))

    def test_parser_requires_explicit_legacy_environment_choice(self):
        parser = UPGRADE.command_parser()
        common = ["backup", "--project", "agent-zysl", "--destination", "/private/new"]
        parsed = parser.parse_args(common + ["--no-env-file", "--backend-service", "mt-backend", "--web-service", "mt-web"])
        self.assertTrue(parsed.no_env_file)
        self.assertEqual(parsed.backend_service, "mt-backend")
        with contextlib.redirect_stderr(io.StringIO()):
            with self.assertRaises(SystemExit):
                parser.parse_args(common)
            with self.assertRaises(SystemExit):
                parser.parse_args(common + ["--env-file", "/private/real.env", "--no-env-file"])

    def test_pg_queries_use_read_only_transactions_and_suppress_errors(self):
        captured = []

        def fake_run(command, *, input_data=None, **kwargs):
            captured.append(input_data.decode())
            return b"160015\n"

        with patch.object(UPGRADE, "run", side_effect=fake_run):
            self.assertEqual(UPGRADE.pg_query("id-postgres", "SHOW server_version_num"), "160015")
        self.assertIn("BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;", captured[0])
        self.assertIn("SET LOCAL TIME ZONE 'UTC';", captured[0])
        self.assertTrue(captured[0].endswith("COMMIT;\n"))
        failed = subprocess.CompletedProcess(["docker"], 1, stdout=SECRET.encode(), stderr=SECRET.encode())
        with patch.object(UPGRADE.subprocess, "run", return_value=failed):
            with self.assertRaises(RuntimeError) as error:
                UPGRADE.run(["docker", "inspect"])
        self.assertNotIn(SECRET, str(error.exception))

    def test_inspect_preserves_actual_labels_with_explicit_mt_mapping(self):
        expected = self.prepared_inventory()
        by_id = {row["id"]: row for row in expected["containers"]}
        roles = {name: role for role, name in expected["serviceMapping"].items()}
        environment = environment_fixture()
        calls = []

        def fake_run(command, **kwargs):
            calls.append(command)
            if command[1] == "ps":
                return " ".join(by_id).encode()
            self.assertEqual(command[1], "inspect")
            row = copy.deepcopy(by_id[command[-1]])
            if command[3] == "{{json .Config.Env}}":
                return json.dumps([key + "=" + value for key, value in environment[roles[row["service"]]].items()]).encode()
            row["networks"] = {"agent-zysl_default": {"NetworkID": "old-network", "Aliases": [row["service"]]}}
            return json.dumps(row).encode()

        with patch.object(UPGRADE, "run", side_effect=fake_run), \
             patch.object(UPGRADE, "database_inventory", return_value=expected["database"]):
            report = UPGRADE.inspect_project("agent-zysl", "mt-backend", "mt-web")
        self.assertEqual(report["serviceMapping"]["backend"], "mt-backend")
        self.assertEqual(report["containers"][2]["service"], "mt-backend")
        self.assertTrue(report["databaseQueriesReadOnly"])
        self.assertNotIn(SECRET, json.dumps(report))
        self.assertEqual({command[1] for command in calls}, {"ps", "inspect"})

    def test_inventory_includes_fork_only_tables_and_never_outputs_rows(self):
        queries = []
        columns = {"users": ["id"], "fork_only_business": ["id", "value"]}

        def fake_query(container, query):
            queries.append(query)
            if "SHOW server_version_num" in query:
                return "160015"
            if "FROM schema_migrations" in query:
                return "[]"
            if "information_schema.tables" in query:
                return json.dumps(list(columns))
            if "information_schema.columns" in query and "data_type IN" in query:
                return "[]"
            if "information_schema.columns" in query:
                return json.dumps(columns["fork_only_business" if "fork_only_business" in query else "users"])
            self.assertIn("md5(to_jsonb(t)::text)", query)
            self.assertIn("string_agg", query)
            return '{"count":2,"hash":"private-database-digest"}'

        with patch.object(UPGRADE, "pg_query", side_effect=fake_query):
            result = UPGRADE.database_inventory("id-postgres")
        self.assertEqual(set(result["businessDigests"]), {"users", "fork_only_business"})
        self.assertEqual(result["postgresMajor"], 16)
        self.assertEqual(result["businessDigests"]["fork_only_business"]["columns"], ["id", "value"])


if __name__ == "__main__":
    unittest.main()
