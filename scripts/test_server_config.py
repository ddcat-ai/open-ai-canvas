#!/usr/bin/env python3
"""Exercise production configuration gates using real Compose and fake secrets."""

from __future__ import annotations

import argparse
import copy
import datetime as dt
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from urllib.parse import quote

ROOT = Path(__file__).resolve().parents[1]
CHECKER = ROOT / "scripts/server-config-check.py"
COMPOSE_COMMAND = None
CHECKS = []
SYNTHETIC_PASSWORD = "synthetic-config-test-password-2026"
SYNTHETIC_TOKEN = "synthetic-config-test-token-0123456789abcdefghij"
BASE_ENV = {
    "POSTGRES_DB": "canvas_synthetic_validation",
    "POSTGRES_USER": "canvas_synthetic_validation",
    "POSTGRES_PASSWORD": SYNTHETIC_PASSWORD,
    "DATABASE_URL": (
        "postgres://canvas_synthetic_validation:" + SYNTHETIC_PASSWORD +
        "@postgres:5432/canvas_synthetic_validation?sslmode=disable"
    ),
    "YINGCE_AGENT_TOKEN": SYNTHETIC_TOKEN,
    "CANVAS_CORS_ORIGINS": "https://canvas-validation.example",
    "CANVAS_PUBLIC_BASE_URL": "https://canvas-validation.example",
    "CANVAS_HTTP_BIND": "127.0.0.1",
    "CANVAS_HTTP_PORT": "13003",
    "CANVAS_BUILD_VERSION": "synthetic-validation",
    "CANVAS_BUILD_COMMIT": "synthetic-test-commit",
    "CANVAS_BUILD_TIME": "2026-10-14T00:00:00Z",
}
OLD_VOLUMES = {
    "CANVAS_POSTGRES_VOLUME_NAME": "agent-zysl_agent-postgres-data",
    "CANVAS_REDIS_VOLUME_NAME": "agent-zysl_agent-redis-data",
    "CANVAS_BACKEND_VOLUME_NAME": "agent-zysl_mt-backend-data",
    "CANVAS_WEB_VOLUME_NAME": "agent-zysl_web-data",
}


def subprocess_environment():
    # A developer's environment must never select accounts or production data.
    return {
        key: value
        for key, value in os.environ.items()
        if not re.match(
            r"^(CANVAS_|YINGCE_|POSTGRES_|COMPOSE_|VITE_|DATABASE_URL$|REDIS_URL$|GOPROXY$)",
            key,
        )
    }


def discover_compose(explicit=None):
    if explicit:
        return [str(Path(explicit).resolve())]
    standalone = shutil.which("docker-compose")
    if standalone:
        return [standalone]
    docker = shutil.which("docker")
    if docker:
        return [docker, "compose"]
    return None


def compile_config(variables=None, legacy=False, project="canvas-synthetic-validation", extra_options=()):
    env = dict(BASE_ENV)
    env.update(variables or {})
    temp_root = ROOT / ".local/server-config-tests"
    temp_root.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="config-", dir=temp_root) as directory:
        env_file = Path(directory) / "synthetic.env"
        # Single quoted dotenv values cannot expand inherited shell variables.
        env_file.write_text(
            "".join(key + "='" + value + "'\n" for key, value in env.items()),
            encoding="utf-8",
        )
        compose_file = ROOT / (
            "docker-compose.server.legacy.yml" if legacy else "docker-compose.server.yml"
        )
        result = subprocess.run(
            COMPOSE_COMMAND + [
                "--project-name", project,
                "--env-file", str(env_file),
                "-f", str(compose_file),
                "config", "--format", "json",
            ] + list(extra_options),
            capture_output=True, text=True, cwd=ROOT,
            env=subprocess_environment(), timeout=30,
        )
        return result, json.loads(result.stdout) if result.returncode == 0 else None


def invoke_checker(config, project, mode="config"):
    return subprocess.run(
        [sys.executable, "-B", str(CHECKER), mode, "--project", project],
        input=json.dumps(config), capture_output=True, text=True,
        cwd=ROOT, env=subprocess_environment(), timeout=15,
    )


class ProductionConfigTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if not COMPOSE_COMMAND:
            raise unittest.SkipTest("Install Docker Compose to run the real configuration tests")
        version = subprocess.run(
            COMPOSE_COMMAND + ["version", "--short"],
            capture_output=True, text=True, env=subprocess_environment(), timeout=10,
        )
        if version.returncode:
            raise unittest.SkipTest("The configured Compose CLI is unavailable")
        cls.compose_version = version.stdout.strip()
        cls.project = "canvas-synthetic-validation"
        compiled, cls.canonical = compile_config()
        if compiled.returncode:
            raise RuntimeError("Canonical Compose compilation failed; input suppressed")
        compiled, cls.legacy = compile_config(
            dict(OLD_VOLUMES, CANVAS_POSTGRES_IMAGE="postgres:16.15-alpine", CANVAS_HTTP_PORT="3002"),
            legacy=True, project="agent-zysl",
        )
        if compiled.returncode:
            raise RuntimeError("Legacy Compose compilation failed; input suppressed")

    def check_config(self, config, project, expected, case):
        result = invoke_checker(config, project)
        output = result.stdout + result.stderr
        CHECKS.append({
            "case": case,
            "composeCompiled": True,
            "accepted": result.returncode == 0,
            "expectedAccepted": expected,
            "passed": (result.returncode == 0) == expected,
            "credentialsReturned": any(
                secret in output for secret in (SYNTHETIC_PASSWORD, SYNTHETIC_TOKEN)
            ),
        })
        self.assertEqual(result.returncode == 0, expected, "Unexpected gate result for " + case)
        for secret in (SYNTHETIC_PASSWORD, SYNTHETIC_TOKEN):
            self.assertNotIn(secret, output, "Validation output leaked a synthetic credential")
        if expected:
            parsed = json.loads(result.stdout)
            self.assertTrue(parsed["valid"])
            return parsed
        self.assertEqual(result.stdout, "")
        self.assertIn("Production validation failed", result.stderr)
        return None

    def check_variables(self, variables, expected, case, legacy=False, project=None):
        project = project or self.project
        result, config = compile_config(variables, legacy, project)
        self.assertEqual(result.returncode, 0, "Compose compilation failed for " + case)
        return self.check_config(config, project, expected, case)

    def test_canonical_pg17_uses_separate_persistent_data(self):
        result = self.check_config(self.canonical, self.project, True, "canonical-pg17")
        self.assertEqual(result["postgresMajor"], 17)
        names = result["resolvedMountSources"]
        self.assertEqual(names["backend"], names["migrate"])
        self.assertEqual(len({names[key] for key in ("backend", "postgres", "redis", "web")}), 4)
        self.assertTrue(all(name.startswith(self.project + "_") for name in names.values()))

    def test_legacy_pg16_maps_existing_project_and_volumes(self):
        result = self.check_config(self.legacy, "agent-zysl", True, "legacy-pg16-original-volumes")
        self.assertEqual(result["postgresMajor"], 16)
        self.assertEqual(result["serviceNames"]["backend"], "mt-backend")
        self.assertEqual(result["serviceNames"]["web"], "mt-web")
        self.assertEqual(set(self.legacy["services"]), {
            "postgres", "redis", "migrate", "yingce-agent", "mt-backend", "mt-web",
        })
        sources = result["resolvedMountSources"]
        self.assertEqual(sources, {
            "backend": OLD_VOLUMES["CANVAS_BACKEND_VOLUME_NAME"],
            "migrate": OLD_VOLUMES["CANVAS_BACKEND_VOLUME_NAME"],
            "postgres": OLD_VOLUMES["CANVAS_POSTGRES_VOLUME_NAME"],
            "redis": OLD_VOLUMES["CANVAS_REDIS_VOLUME_NAME"],
            "web": OLD_VOLUMES["CANVAS_WEB_VOLUME_NAME"],
        })
        self.assertEqual(self.legacy["services"]["mt-web"]["ports"][0]["published"], "3002")

    def test_pg16_and_pg17_each_compile_for_both_service_layouts(self):
        for legacy in (False, True):
            for image, major in (("postgres:16-alpine", 16), ("postgres:17.7-alpine", 17)):
                with self.subTest(legacy=legacy, image=image):
                    report = self.check_variables(
                        {"CANVAS_POSTGRES_IMAGE": image}, True,
                        ("legacy" if legacy else "canonical") + "-major-" + str(major),
                        legacy=legacy,
                    )
                    self.assertEqual(report["postgresMajor"], major)

    def test_different_projects_cannot_share_default_data_names(self):
        first = self.check_variables({}, True, "isolation-project-a", project="synthetic-project-a")
        second = self.check_variables({}, True, "isolation-project-b", project="synthetic-project-b")
        self.assertTrue(
            set(first["resolvedMountSources"].values()).isdisjoint(
                second["resolvedMountSources"].values()
            )
        )

    def test_legacy_layout_without_overrides_keeps_project_scoped_volumes(self):
        result = self.check_variables({}, True, "legacy-default-isolation", legacy=True)
        self.assertTrue(all(
            name.startswith(self.project + "_") for name in result["resolvedMountSources"].values()
        ))

    def test_new_install_cannot_select_existing_or_external_data(self):
        bind = copy.deepcopy(self.canonical)
        bind["services"]["backend"]["volumes"][0].update(type="bind", source="/srv/existing-canvas")
        bind["services"]["migrate"]["volumes"][0].update(type="bind", source="/srv/existing-canvas")
        external = copy.deepcopy(self.canonical)
        external["volumes"]["postgres-data"]["external"] = True
        renamed = copy.deepcopy(self.canonical)
        renamed["volumes"]["postgres-data"]["name"] = "other-production-postgres-data"
        for label, config, project, expected in (
            ("new-install-defaults", self.canonical, self.project, True),
            ("new-install-old-volumes", self.legacy, "agent-zysl", False),
            ("new-install-bind", bind, self.project, False),
            ("new-install-external", external, self.project, False),
            ("new-install-renamed-volume", renamed, self.project, False),
        ):
            with self.subTest(case=label):
                result = invoke_checker(config, project, "new-volume-names")
                output = result.stdout + result.stderr
                CHECKS.append({
                    "case": label, "composeCompiled": True,
                    "accepted": result.returncode == 0, "expectedAccepted": expected,
                    "passed": (result.returncode == 0) == expected,
                    "credentialsReturned": SYNTHETIC_PASSWORD in output or SYNTHETIC_TOKEN in output,
                })
                self.assertEqual(result.returncode == 0, expected, label)
                self.assertNotIn(SYNTHETIC_PASSWORD, output)
                self.assertNotIn(SYNTHETIC_TOKEN, output)
                if expected:
                    self.assertEqual(set(result.stdout.splitlines()), {
                        project + "_" + key + " " + key
                        for key in ("backend-data", "postgres-data", "redis-data", "web-data")
                    })
                else:
                    self.assertEqual(result.stdout, "")

    def test_database_user_password_and_database_mismatch_are_rejected(self):
        for variable in ("POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB"):
            with self.subTest(variable=variable):
                self.check_variables(
                    {variable: "different-synthetic-identity"},
                    False, "database-identity-mismatch-" + variable,
                )

    def test_database_url_encoded_identity_can_match_postgres(self):
        for shape, password in (
            ("single-dollar", "synthetic-password-@-$-%"),
            ("double-dollar", "synthetic-password-@-$$-%"),
            ("braced-variable", "synthetic-password-${FOO}"),
            ("bare-variable", "synthetic-password-$alone"),
        ):
            with self.subTest(shape=shape):
                self.check_variables({
                    "POSTGRES_PASSWORD": password,
                    "DATABASE_URL": (
                        "postgres://canvas_synthetic_validation:" + quote(password, safe="") +
                        "@postgres:5432/canvas_synthetic_validation?sslmode=disable"
                    ),
                }, True, "encoded-database-identity-" + shape)

    def test_migrate_must_use_the_same_database_as_backend(self):
        config = copy.deepcopy(self.canonical)
        config["services"]["migrate"]["environment"]["DATABASE_URL"] = (
            "postgres://other:synthetic-only@postgres:5432/other"
        )
        self.check_config(config, self.project, False, "migrate-database-mismatch")

    def test_database_url_cannot_select_another_host_or_port(self):
        for suffix in (
            "@other-postgres:5432/canvas_synthetic_validation",
            "@postgres:5433/canvas_synthetic_validation",
        ):
            with self.subTest(suffix=suffix):
                self.check_variables({
                    "DATABASE_URL": "postgres://canvas_synthetic_validation:" + SYNTHETIC_PASSWORD + suffix,
                }, False, "database-service-address-" + suffix.split("/")[0])

    def test_https_cors_and_loopback_port_are_enforced(self):
        cases = [
            ("http-public-url", {"CANVAS_PUBLIC_BASE_URL": "http://canvas-validation.example"}),
            ("wildcard-cors", {"CANVAS_CORS_ORIGINS": "*"}),
            ("http-cors", {"CANVAS_CORS_ORIGINS": "http://canvas-validation.example"}),
            ("different-cors-site", {"CANVAS_CORS_ORIGINS": "https://other-validation.example"}),
            ("public-site-with-path", {"CANVAS_PUBLIC_BASE_URL": "https://canvas-validation.example/login"}),
            ("public-site-with-credentials", {"CANVAS_PUBLIC_BASE_URL": "https://synthetic-user@canvas-validation.example"}),
            ("public-web-binding", {"CANVAS_HTTP_BIND": "0.0.0.0"}),
        ]
        for case, variables in cases:
            with self.subTest(case=case):
                self.check_variables(variables, False, case)

    def test_agent_token_is_required_and_must_match(self):
        for case, value in (
            ("weak-agent-token", "short"),
            ("whitespace-agent-token", SYNTHETIC_TOKEN + " "),
            ("short-token-escaped-to-32", "$" * 16),
            ("31-character-token-with-dollar", "a" * 30 + "$"),
        ):
            with self.subTest(case=case):
                self.check_variables({"YINGCE_AGENT_TOKEN": value}, False, case)
        config = copy.deepcopy(self.canonical)
        config["services"]["yingce-agent"]["environment"]["YINGCE_AGENT_TOKEN"] = "other-synthetic-token-0123456789abcdefghij"
        self.check_config(config, self.project, False, "agent-token-mismatch")

    def test_missing_required_env_fails_compose_before_the_gate(self):
        for variable in ("DATABASE_URL", "POSTGRES_PASSWORD", "YINGCE_AGENT_TOKEN", "CANVAS_CORS_ORIGINS"):
            with self.subTest(variable=variable):
                result, _ = compile_config({variable: ""})
                CHECKS.append({
                    "case": "missing-required-" + variable,
                    "composeCompiled": result.returncode == 0,
                    "accepted": False,
                    "expectedAccepted": False,
                    "passed": result.returncode != 0,
                    "credentialsReturned": False,
                })
                self.assertNotEqual(result.returncode, 0)
                for secret in (SYNTHETIC_PASSWORD, SYNTHETIC_TOKEN):
                    self.assertNotIn(secret, result.stderr)

    def test_unsupported_or_unfixed_database_versions_are_rejected(self):
        for image in ("postgres:15-alpine", "postgres:18-alpine", "postgres:latest"):
            with self.subTest(image=image):
                self.check_variables({"CANVAS_POSTGRES_IMAGE": image}, False, "unsupported-" + image)
        self.check_variables({"CANVAS_REDIS_IMAGE": "redis:8-alpine"}, False, "unsupported-redis8")

    def test_old_data_volume_names_cannot_collide(self):
        variables = dict(OLD_VOLUMES)
        variables["CANVAS_BACKEND_VOLUME_NAME"] = variables["CANVAS_POSTGRES_VOLUME_NAME"]
        self.check_variables(variables, False, "postgres-and-backend-volume-collision", legacy=True)

    def test_migrate_cannot_use_another_data_volume(self):
        config = copy.deepcopy(self.legacy)
        config["services"]["migrate"]["volumes"][0]["source"] = "redis-data"
        self.check_config(config, "agent-zysl", False, "migrate-data-volume-mismatch")

    def test_database_and_backend_cannot_publish_ports(self):
        for service in ("postgres", "backend"):
            with self.subTest(service=service):
                config = copy.deepcopy(self.canonical)
                config["services"][service]["ports"] = [{
                    "host_ip": "0.0.0.0", "published": "15432", "target": 5432,
                }]
                self.check_config(config, self.project, False, "published-private-service-" + service)

    def test_legacy_requires_backend_dns_alias_and_dependency(self):
        config = copy.deepcopy(self.legacy)
        config["services"]["mt-backend"]["networks"]["default"]["aliases"] = ["mt-backend"]
        self.check_config(config, "agent-zysl", False, "legacy-missing-backend-alias")
        config = copy.deepcopy(self.legacy)
        config["services"]["mt-web"]["depends_on"] = {"backend": {"condition": "service_healthy"}}
        self.check_config(config, "agent-zysl", False, "legacy-wrong-web-dependency")

    def test_wrong_project_is_rejected_before_selecting_data(self):
        self.check_config(self.legacy, "other-synthetic-project", False, "wrong-explicit-project")

    def test_malformed_connection_failures_do_not_return_credentials(self):
        for url in (
            "postgres://user:" + SYNTHETIC_PASSWORD + "@postgres:not-a-port/database",
            "postgres://user:" + SYNTHETIC_PASSWORD + "@[invalid/database",
        ):
            with self.subTest(url_shape=url.split("://")[0]):
                config = copy.deepcopy(self.canonical)
                config["services"]["backend"]["environment"]["DATABASE_URL"] = url
                self.check_config(config, self.project, False, "malformed-database-url")

    def test_backend_web_assets_are_shared_read_only_and_no_extra_mount_is_allowed(self):
        for change in ({"source": "redis-data"}, {"target": "/other"}, {"read_only": False}):
            config = copy.deepcopy(self.canonical)
            mounts = config["services"]["backend"]["volumes"]
            next(item for item in mounts if item["target"] == "/srv/web").update(change)
            self.check_config(config, self.project, False, "wrong-web-share-" + next(iter(change)))
        config = copy.deepcopy(self.canonical)
        config["services"]["backend"]["volumes"].append({"type": "volume", "source": "web-data", "target": "/other", "read_only": True})
        self.check_config(config, self.project, False, "extra-mount")

    def test_schema_status_gate_requires_separate_old_database_upgrade(self):
        schema = json.loads((ROOT / "SOURCE_RELEASE.json").read_text(encoding="utf-8"))["schemaLineage"]
        fused = {"current": schema["version"], "expected": schema["version"], "yingceCurrent": schema["yingceVersion"], "yingceExpected": schema["yingceVersion"], "ready": True}
        cases = [
            ("empty-database", {**fused, "current": 0, "yingceCurrent": 0, "ready": False}, True),
            ("ready-fused-database", fused, True),
            ("previous-extension-needs-upgrade", {**fused, "yingceCurrent": 9, "ready": False}, False),
            ("wrong-second-ledger", {**fused, "yingceCurrent": 4}, False),
            ("wrong-migration-image", {**fused, "yingceExpected": 4}, False),
            ("old-fork-needs-upgrade", {**fused, "current": 40, "ready": False, "lineage": "mirror-v2.6.0"}, False),
            ("unknown-lineage", {**fused, "lineage": "unknown-fork"}, False),
        ]
        for case, status, expected in cases:
            with self.subTest(case=case):
                result = invoke_checker(status, self.project, mode="schema")
                CHECKS.append({
                    "case": case, "composeCompiled": None,
                    "accepted": result.returncode == 0, "expectedAccepted": expected,
                    "passed": (result.returncode == 0) == expected,
                    "credentialsReturned": False,
                })
                self.assertEqual(result.returncode == 0, expected, "Unexpected schema gate result for " + case)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--compose-bin", help="Path to the standalone Docker Compose executable")
    parser.add_argument("--report", type=Path, help="Save sanitized test metadata as JSON")
    args, unittest_arguments = parser.parse_known_args()
    global COMPOSE_COMMAND
    COMPOSE_COMMAND = discover_compose(args.compose_bin)
    run = unittest.main(
        argv=[sys.argv[0], *unittest_arguments], exit=False,
    )
    passed = run.result.wasSuccessful() and not any(not case["passed"] for case in CHECKS)
    report = {
        "passed": passed,
        "completedAt": dt.datetime.now(dt.timezone.utc).isoformat(),
        "composeAvailable": COMPOSE_COMMAND is not None,
        "composeVersion": getattr(ProductionConfigTests, "compose_version", None),
        "usesSyntheticConfigurationOnly": True,
        "credentialsPrinted": False,
        "dockerDaemonAvailable": False,
        "dockerDaemonRequired": False,
        "linuxImageBuildValidated": False,
        "remoteActions": False,
        "testsRun": run.result.testsRun,
        "testsSkipped": len(run.result.skipped),
        "cases": CHECKS,
    }
    if args.report:
        args.report.parent.mkdir(parents=True, exist_ok=True)
        args.report.write_text(json.dumps(report, ensure_ascii=True, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({
        "passed": passed,
        "testsRun": run.result.testsRun,
        "cases": len(CHECKS),
        "report": str(args.report) if args.report else None,
        "dockerDaemonRequired": False,
    }, ensure_ascii=True))
    return 0 if passed else 1


if __name__ == "__main__":
    raise SystemExit(main())
