#!/usr/bin/env python3
"""Inspect, back up, or rehearse a custom server upgrade. Never switches a live site."""

import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import uuid
from urllib.parse import parse_qs, unquote, urlsplit


SOURCE = Path(__file__).resolve().parent.parent
SPEC = importlib.util.spec_from_file_location("server_config_check", SOURCE / "scripts/server-config-check.py")
CONFIG_CHECK = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CONFIG_CHECK)
CRITICAL_TABLES = (
    "users", "user_identities", "system_settings", "credit_accounts", "credit_ledger_entries",
    "billing_orders", "payment_orders", "payment_notifications",
    "subscription_plans", "subscription_plan_specs", "user_subscriptions",
    "subscription_quota_grants", "subscription_quota_allocations",
    "invite_records", "reward_accounts", "invite_reward_records",
    "withdraw_requests", "withdraw_accounts", "transfer_records",
    "inspirations", "inspiration_resources", "inspiration_likes",
    "inspiration_imports", "inspiration_import_resources",
    "inspiration_drawings", "inspiration_publish_quota", "canvas_drawing_documents",
    "canvas_projects", "canvas_snapshots", "phone_verification_codes",
)


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def run(command, *, input_data=None, stdout_file=None, environment=None):
    result = subprocess.run(
        command, input=input_data,
        stdout=stdout_file if stdout_file is not None else subprocess.PIPE,
        stderr=subprocess.PIPE, env=environment, check=False,
    )
    require(result.returncode == 0, command[0] + " failed; inspect the server locally without sharing private configuration")
    return b"" if stdout_file is not None else result.stdout


def docker(*args):
    return run(["docker", *args])


def container_environment(container):
    entries = json.loads(docker("inspect", "--format", "{{json .Config.Env}}", container))
    return dict(entry.split("=", 1) for entry in entries if "=" in entry)


def verify_connection_identity(backend, postgres):
    require(backend.get("CANVAS_DATABASE_DRIVER") == "postgres", "Existing backend uses another database driver")
    require(backend.get("CANVAS_BACKEND_DATA_DIR") == "/data", "Existing backend data directory differs from its backup mount")
    parsed = urlsplit(backend.get("DATABASE_URL", ""))
    require(
        parsed.scheme in ("postgres", "postgresql") and parsed.hostname == "postgres"
        and (parsed.port or 5432) == 5432,
        "Existing backend connects to another database host; do not back up the unused local database",
    )
    require(
        unquote(parsed.username or "") == postgres.get("POSTGRES_USER")
        and unquote(parsed.password or "") == postgres.get("POSTGRES_PASSWORD")
        and unquote(parsed.path.lstrip("/")) == postgres.get("POSTGRES_DB"),
        "Existing backend and PostgreSQL credentials identify different databases",
    )
    require(
        set(parse_qs(parsed.query)).issubset({"sslmode", "connect_timeout", "application_name"}),
        "Nonstandard database connection options require a separate schema inspection",
    )


def private_json(file, value):
    with file.open("x", encoding="utf-8") as stream:
        os.chmod(file, 0o600)
        json.dump(value, stream, ensure_ascii=True, sort_keys=True, indent=2)
        stream.write("\n")


def pg_query(container, query):
    output = run(
        ["docker", "exec", "-i", container, "sh", "-ec",
         'export PGPASSWORD="$POSTGRES_PASSWORD"; exec psql -X -q -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At'],
        input_data=("SET TIME ZONE 'UTC';\n" + query + ";\n").encode(),
    )
    return output.decode().strip()


def database_inventory(container, projection=None):
    version = int(pg_query(container, "SHOW server_version_num"))
    ledger = json.loads(pg_query(container, """
SELECT COALESCE(json_agg(t ORDER BY version), '[]'::json)
FROM (SELECT version, name, checksum, applied_at FROM schema_migrations) t
"""))
    metrics = {}
    for table in CRITICAL_TABLES:
        exists = pg_query(container, "SELECT to_regclass('public." + table + "') IS NOT NULL")
        if exists != "t":
            continue
        columns = (
            projection[table]["columns"] if projection is not None and table in projection
            else json.loads(pg_query(container, """
SELECT json_agg(column_name ORDER BY ordinal_position)
FROM information_schema.columns WHERE table_schema='public' AND table_name='""" + table + "'"))
        )
        # Hash only original columns inside PostgreSQL; no user or financial row leaves the database.
        quoted = ", ".join('"' + column.replace('"', '""') + '"' for column in columns)
        metric = json.loads(pg_query(container, """
WITH rows AS (
  SELECT md5(to_jsonb(t)::text) AS h FROM (SELECT """ + quoted + ' FROM "' + table + """") t
)
SELECT json_build_object('count', COUNT(*), 'hash', md5(COALESCE(string_agg(h, '' ORDER BY h), '')))
FROM rows
"""))
        metrics[table] = {"columns": columns, **metric}
    fields = json.loads(pg_query(container, """
SELECT COALESCE(json_agg(json_build_object('table', table_name, 'column', column_name)), '[]'::json)
FROM information_schema.columns WHERE table_schema='public'
AND data_type IN ('text', 'character varying', 'character', 'json', 'jsonb')
"""))
    counts = []
    for field in fields:
        table = '"' + field["table"].replace('"', '""') + '"'
        column = '"' + field["column"].replace('"', '""') + '"'
        counts.append("SELECT COUNT(*) AS n FROM " + table + " WHERE " + column + "::text LIKE '%enc:v1:%'")
    encrypted = int(pg_query(container, "SELECT COALESCE(SUM(n), 0) FROM (" + " UNION ALL ".join(counts) + ") counts")) if counts else 0
    return {"postgresMajor": version // 10000, "ledger": ledger, "businessDigests": metrics, "encryptedCellCount": encrypted}


def inspect_project(project):
    ids = docker("ps", "-aq", "--filter", "label=com.docker.compose.project=" + project).decode().split()
    require(ids, "No containers were found for the explicit Compose project")
    template = (
        '{"id":{{json .Id}},"name":{{json .Name}},"image":{{json .Config.Image}},'
        '"imageId":{{json .Image}},"service":{{json (index .Config.Labels "com.docker.compose.service")}},'
        '"project":{{json (index .Config.Labels "com.docker.compose.project")}},'
        '"composeFiles":{{json (index .Config.Labels "com.docker.compose.project.config_files")}},'
        '"workingDirectory":{{json (index .Config.Labels "com.docker.compose.project.working_dir")}},'
        '"running":{{json .State.Running}},"mounts":{{json .Mounts}},'
        '"networks":{{json .NetworkSettings.Networks}}}'
    )
    containers = []
    for container_id in ids:
        row = json.loads(docker("inspect", "--format", template, container_id))
        require(row["project"] == project, "A container belongs to a different Compose project")
        row["networks"] = sorted(row["networks"])
        row["mounts"] = [
            {key: mount.get(key) for key in ("Type", "Name", "Source", "Destination", "RW")}
            for mount in row["mounts"]
        ]
        containers.append(row)
    by_service = {}
    for row in containers:
        require(row["service"] not in by_service, "Multiple containers for one service require manual inspection")
        by_service[row["service"]] = row
    for name in ("postgres", "redis", "backend", "web"):
        require(name in by_service, "The existing deployment does not match the PostgreSQL/Redis server contract")
    require(by_service["postgres"]["running"], "PostgreSQL must be running for a read-only database inspection")
    verify_connection_identity(
        container_environment(by_service["backend"]["id"]),
        container_environment(by_service["postgres"]["id"]),
    )
    database = database_inventory(by_service["postgres"]["id"])
    return {"project": project, "containers": containers, "database": database, "connectionIdentityVerified": True, "liveServerChanged": False}


def archive_volume(container, destination, output_name):
    mounts = [mount for mount in container["mounts"] if mount["Destination"] == "/data"]
    require(len(mounts) == 1, "The legacy data mount is ambiguous")
    docker(
        "run", "--rm", "--pull=never", "--network", "none", "--user", "0:0",
        "--entrypoint", "sh", "--volumes-from", container["id"] + ":ro",
        "--mount", "type=bind,src=" + str(destination) + ",dst=/backup",
        container["imageId"], "-ec", "tar -C /data -czf /backup/" + output_name + " .",
    )
    os.chmod(destination / output_name, 0o600)


def backup_project(args):
    inventory = inspect_project(args.project)
    services = {row["service"]: row for row in inventory["containers"]}
    require(inventory["database"]["postgresMajor"] == 17, "A PostgreSQL major-version conversion needs a separate plan")
    for name in ("backend", "web", "redis", "yingce-agent"):
        require(name not in services or not services[name]["running"], "Stop the application and Redis during the approved maintenance window before backing up")
    env_file = Path(args.env_file)
    require(env_file.is_file() and not env_file.is_symlink(), "Provide the actual private legacy env file")
    files = services["backend"]["composeFiles"] or ""
    configuration_files = files.split(",")
    require(configuration_files and all(configuration_files), "Original Compose paths are missing")
    config_command = [
        "docker", "compose", "--project-directory", services["backend"]["workingDirectory"],
        "--project-name", args.project, "--env-file", str(env_file.resolve()),
    ]
    for name in configuration_files:
        path = Path(name)
        require(path.is_file() and path.suffix in (".yaml", ".yml") and not path.is_symlink(), "The original Compose file is unavailable; preserve the actual server files first")
        config_command.extend(["-f", str(path)])
    original_config = json.loads(run(config_command + ["config", "--format", "json"]))
    backend_env = original_config["services"]["backend"].get("environment", {})
    postgres_env = original_config["services"]["postgres"].get("environment", {})
    verify_connection_identity(backend_env, postgres_env)
    live_backend_env = container_environment(services["backend"]["id"])
    live_postgres_env = container_environment(services["postgres"]["id"])
    for key in ("CANVAS_DATABASE_DRIVER", "CANVAS_BACKEND_DATA_DIR", "DATABASE_URL"):
        require(backend_env.get(key) == live_backend_env.get(key), "Private env does not match the running legacy backend")
    for key in ("POSTGRES_USER", "POSTGRES_DB", "POSTGRES_PASSWORD"):
        require(postgres_env.get(key) == live_postgres_env.get(key), "Private env does not match the existing PostgreSQL container")
    destination = Path(args.destination)
    require(destination.is_absolute() and not destination.exists(), "Backup destination must be a new absolute directory")
    require("," not in str(destination), "Backup paths containing commas are unsupported by Docker mounts")
    destination.mkdir(mode=0o700, parents=False)
    private_json(destination / "inventory.json", inventory)
    shutil.copyfile(env_file, destination / "legacy.env")
    os.chmod(destination / "legacy.env", 0o600)
    for index, name in enumerate(configuration_files):
        path = Path(name)
        require(path.is_file() and path.suffix in (".yaml", ".yml") and not path.is_symlink(), "The original Compose file is unavailable; preserve the actual server files first")
        shutil.copyfile(path, destination / ("legacy-compose-" + str(index) + path.suffix))
        os.chmod(destination / ("legacy-compose-" + str(index) + path.suffix), 0o600)
    with (destination / "postgres.dump").open("xb") as stream:
        os.chmod(destination / "postgres.dump", 0o600)
        run(
            ["docker", "exec", services["postgres"]["id"], "sh", "-ec",
             'export PGPASSWORD="$POSTGRES_PASSWORD"; exec pg_dump -Fc --no-owner --no-acl -U "$POSTGRES_USER" -d "$POSTGRES_DB"'],
            stdout_file=stream,
        )
    archive_volume(services["backend"], destination, "backend-data.tar.gz")
    archive_volume(services["redis"], destination, "redis-data.tar.gz")
    with tarfile.open(destination / "backend-data.tar.gz", "r:gz") as archive:
        keys = [row for row in archive.getmembers() if row.name.removeprefix("./") == ".settings-key"]
        if inventory["database"]["encryptedCellCount"]:
            require(len(keys) == 1 and keys[0].isfile() and keys[0].size == 32, "Original .settings-key is missing from the data backup; reject upgrade")
    with (destination / "images.tar").open("xb") as stream:
        os.chmod(destination / "images.tar", 0o600)
        run(["docker", "image", "save", services["backend"]["imageId"], services["web"]["imageId"]], stdout_file=stream)
    sums = {}
    for file in destination.iterdir():
        if not file.is_file():
            continue
        digest = hashlib.sha256()
        with file.open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(chunk)
        sums[file.name] = digest.hexdigest()
    private_json(destination / "backup-complete.json", {"project": args.project, "files": sums})
    return {"backupComplete": True, "project": args.project, "destination": str(destination), "applicationStillStopped": True}


def rehearse(args):
    backup = Path(args.backup).resolve()
    complete = json.loads((backup / "backup-complete.json").read_text(encoding="utf-8"))
    previous = json.loads((backup / "inventory.json").read_text(encoding="utf-8"))
    require(previous["project"] == complete["project"], "Backup project metadata differs")
    require(previous["database"]["postgresMajor"] == 17, "This rehearsal requires PostgreSQL 17")
    for name, expected in complete["files"].items():
        file = backup / name
        require(file.parent == backup and file.is_file() and not file.is_symlink(), "Backup file path is invalid")
        digest = hashlib.sha256()
        with file.open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(chunk)
        require(digest.hexdigest() == expected, "A backup file failed its integrity check")
    require(not (backup / "rehearsal.json").exists(), "This backup already has a rehearsal report; preserve it before rerunning")
    env_file = Path(args.env_file).resolve()
    require(env_file.is_file() and not env_file.is_symlink(), "Provide the reviewed private custom server env file")
    project = "mirror-rehearsal-" + uuid.uuid4().hex[:12]
    environment = os.environ.copy()
    environment.update({
        "CANVAS_DATA_PATH": "backend-data", "CANVAS_POSTGRES_DATA_PATH": "postgres-data",
        "CANVAS_REDIS_DATA_PATH": "redis-data", "CANVAS_WEB_DATA_PATH": "web-data",
        "CANVAS_HTTP_BIND": "127.0.0.1",
    })
    command = [
        "docker", "compose", "--project-directory", str(SOURCE),
        "--project-name", project, "--env-file", str(env_file),
        "-f", str(SOURCE / "docker-compose.server.yml"),
    ]

    def compose(*arguments, input_data=None):
        return run(command + list(arguments), input_data=input_data, environment=environment)

    config = json.loads(compose("config", "--format", "json"))
    CONFIG_CHECK.validate_config(config, project)
    for key in ("backend-data", "postgres-data", "redis-data", "web-data"):
        volume = config.get("volumes", {}).get(key, {})
        require(not volume.get("external") and volume.get("name") == project + "_" + key, "Rehearsal volumes must be isolated from production")
        require(
            volume["name"] not in docker("volume", "ls", "--format", "{{.Name}}").decode().splitlines(),
            "A rehearsal data volume already exists; refuse to reuse it",
        )
    require(not docker("ps", "-aq", "--filter", "label=com.docker.compose.project=" + project).strip(), "Rehearsal project already exists")
    expected = json.loads((SOURCE / "SOURCE_RELEASE.json").read_text(encoding="utf-8"))["version"]
    for name in ("backend", "web", "yingce-agent"):
        image = config["services"][name]["image"]
        actual = docker("image", "inspect", "--format", '{{index .Config.Labels "org.opencontainers.image.version"}}', image).decode().strip()
        require(actual == expected, "Build the custom release images before rehearsing")
    report = {"project": project, "originalProject": previous["project"], "liveServerChanged": False, "success": False}
    try:
        compose("up", "-d", "--no-build", "--wait", "--wait-timeout", "180", "postgres", "redis")
        pg = compose("ps", "-q", "postgres").decode().strip()
        # Only the fresh rehearsal database receives pg_restore; the live project's ID is never passed.
        require(pg and pg != next(row["id"] for row in previous["containers"] if row["service"] == "postgres"), "Rehearsal database identity is invalid")
        with (backup / "postgres.dump").open("rb") as stream:
            result = subprocess.run(
                command + ["exec", "-T", "postgres", "sh", "-ec",
                           'export PGPASSWORD="$POSTGRES_PASSWORD"; exec pg_restore --exit-on-error --no-owner --no-acl -U "$POSTGRES_USER" -d "$POSTGRES_DB"'],
                stdin=stream, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=environment, check=False,
            )
        require(result.returncode == 0, "Restoring the backup into the isolated rehearsal database failed")
        compose(
            "run", "--rm", "--no-deps", "--user", "0:0", "--entrypoint", "sh",
            "-v", str(backup) + ":/backup:ro", "migrate", "-ec",
            "tar -C /data -xzf /backup/backend-data.tar.gz",
        )
        before = database_inventory(pg, previous["database"]["businessDigests"])
        require(before == previous["database"], "Restored database differs from the backup snapshot")
        report["before"] = json.loads(compose("run", "--rm", "--no-deps", "migrate", "check"))
        compose("run", "--rm", "--no-deps", "migrate", "up")
        report["after"] = json.loads(compose("run", "--rm", "--no-deps", "migrate", "verify"))
        after = database_inventory(pg, previous["database"]["businessDigests"])
        original_ledger = previous["database"]["ledger"]
        retained_ledger = [row for row in after["ledger"] if row["version"] <= max(row["version"] for row in original_ledger)]
        require(retained_ledger == original_ledger, "Migration rewrote a published ledger record")
        require(after["businessDigests"] == previous["database"]["businessDigests"], "An original business row or column changed; inspect the rehearsal privately")
        report["businessDataPreserved"] = True
        report["smsConversion"] = json.loads(compose("run", "--rm", "--no-deps", "migrate", "migrate-sms-settings"))
        report["compatibility"] = json.loads(compose("run", "--rm", "--no-deps", "migrate", "check"))
        report["success"] = True
        return report
    finally:
        # Keep the isolated volumes for inspection. Never use down -v or touch the live project.
        try:
            compose("stop", "--timeout", "20", "postgres", "redis")
            report["rehearsalStopped"] = True
        except RuntimeError:
            report["rehearsalStopped"] = False
        private_json(backup / "rehearsal.json", report)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    subcommands = parser.add_subparsers(dest="command", required=True)
    inspect_parser = subcommands.add_parser("inspect", help="Read deployment metadata and database digests only")
    inspect_parser.add_argument("--project", required=True)
    inspect_parser.add_argument("--output")
    backup_parser = subcommands.add_parser("backup", help="Back up an already stopped application; never stops production itself")
    backup_parser.add_argument("--project", required=True)
    backup_parser.add_argument("--env-file", required=True)
    backup_parser.add_argument("--destination", required=True)
    rehearsal_parser = subcommands.add_parser("rehearse", help="Restore into an isolated project without starting application workers")
    rehearsal_parser.add_argument("--backup", required=True)
    rehearsal_parser.add_argument("--env-file", required=True)
    args = parser.parse_args()
    try:
        require(sys.platform.startswith("linux"), "Run server inspection and backups on the Linux server")
        if hasattr(args, "project"):
            require(re.fullmatch(r"[a-z0-9][a-z0-9_-]*", args.project) is not None, "Provide the actual Compose project name explicitly")
        if args.command == "inspect":
            report = inspect_project(args.project)
            if args.output:
                private_json(Path(args.output), report)
        elif args.command == "backup":
            report = backup_project(args)
        else:
            report = rehearse(args)
        print(json.dumps(report, ensure_ascii=True, sort_keys=True))
    except (RuntimeError, ValueError, KeyError, TypeError, OSError):
        print("Server upgrade preparation failed. Check the project, private files, original mounts, backup integrity and rehearsal report locally. No live switch was performed.", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
