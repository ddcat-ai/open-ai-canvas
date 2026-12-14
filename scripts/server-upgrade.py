#!/usr/bin/env python3
"""Inspect, back up, or rehearse a custom server upgrade. Never switches a live site."""

import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import sys
import tarfile
import uuid
from urllib.parse import parse_qs, unquote, urlsplit


sys.dont_write_bytecode = True
SOURCE = Path(__file__).resolve().parent.parent
SPEC = importlib.util.spec_from_file_location("server_config_check", SOURCE / "scripts/server-config-check.py")
CONFIG_CHECK = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CONFIG_CHECK)
RELEASE_SPEC = importlib.util.spec_from_file_location("server_release_info", SOURCE / "scripts/server-release-info.py")
RELEASE_INFO = importlib.util.module_from_spec(RELEASE_SPEC)
RELEASE_SPEC.loader.exec_module(RELEASE_INFO)
source_identity = RELEASE_INFO.source_identity
COMPOSE_FILES = ("docker-compose.server.yml", "docker-compose.server.legacy.yml")
DATA_VOLUMES = {
    "backend-data": ("CANVAS_DATA_PATH", "CANVAS_BACKEND_VOLUME_NAME"),
    "postgres-data": ("CANVAS_POSTGRES_DATA_PATH", "CANVAS_POSTGRES_VOLUME_NAME"),
    "redis-data": ("CANVAS_REDIS_DATA_PATH", "CANVAS_REDIS_VOLUME_NAME"),
    "web-data": ("CANVAS_WEB_DATA_PATH", "CANVAS_WEB_VOLUME_NAME"),
}
UPSTREAM_REPLACEMENT_MODULES = {
    "inspiration-publication-and-review",
    "legacy-inspiration-linked-canvas-readonly-and-sync",
    "legacy-canvas-drawing-server-copies",
}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def legacy_feature_review(compatibility, policy):
    raw_review = compatibility.get("legacyFeatureReviewRequired")
    require(type(raw_review) is bool, "Legacy feature review activation must be a boolean")
    replacements = policy.get("upstreamReplacementModules", [])
    require(
        isinstance(replacements, list) and all(isinstance(item, str) for item in replacements)
        and set(replacements) <= UPSTREAM_REPLACEMENT_MODULES,
        "Only the approved inspiration and drawing modules may use upstream replacements",
    )
    counts = {
        "inspiration-publication-and-review": "legacyInspirationCount",
        "legacy-inspiration-linked-canvas-readonly-and-sync": "legacyLinkedCanvasCount",
        "legacy-canvas-drawing-server-copies": "legacyCanvasDrawingDocumentCount",
        "legacy-github-login-and-account-binding": "legacyGithubIdentityCount",
    }
    detected = []
    complete = True
    for module, field in counts.items():
        if field not in compatibility:
            complete = False
            continue
        value = compatibility[field]
        require(type(value) is int and value >= 0, "Legacy feature counts must be nonnegative integers")
        if value:
            detected.append(module)
    enabled = compatibility.get("legacyGithubEnabled")
    if enabled is None:
        complete = False
    else:
        require(type(enabled) is bool, "Legacy GitHub activation must be a boolean")
        if enabled and "legacy-github-login-and-account-binding" not in detected:
            detected.append("legacy-github-login-and-account-binding")
    required = [module for module in detected if module not in replacements]
    # Keep unknown or incomplete preflight warnings instead of treating them as consent.
    unclassified = not complete or raw_review != bool(detected)
    return {
        "upstreamReplacementModules": replacements,
        "detectedLegacyModules": detected,
        "modulesRequiringCompatibility": required,
        "unclassifiedLegacyReviewRequired": unclassified,
        "legacyFeatureReviewRequired": bool(required) or unclassified,
        "pendingPreservationModules": policy.get("unportedModules", []),
    }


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


def service_mapping(backend_service="backend", web_service="web"):
    require(backend_service in ("backend", "mt-backend"), "Unsupported legacy backend service")
    require(web_service in ("web", "mt-web"), "Unsupported legacy web service")
    return {
        "postgres": "postgres", "redis": "redis", "backend": backend_service,
        "web": web_service, "yingce-agent": "yingce-agent",
    }


def services_by_role(inventory):
    by_name = {row["service"]: row for row in inventory["containers"]}
    mapping = inventory.get("serviceMapping", service_mapping())
    return {role: by_name[name] for role, name in mapping.items() if name in by_name}


def checked_path(value, *, directory=False, existing=True):
    path = Path(value)
    require(path.is_absolute() and ".." not in path.parts, "Provide an absolute path without parent traversal")
    require(not any(part.is_symlink() for part in (path, *path.parents)), "Symbolic links in private paths are unsupported")
    if existing:
        require(path.is_dir() if directory else path.is_file(), "A required private file or directory is unavailable")
    else:
        require(not path.exists(), "The destination must not already exist")
        require(path.parent.is_dir(), "The destination parent directory must already exist")
    return path.resolve()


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
    file = checked_path(file, existing=False)
    with file.open("x", encoding="utf-8") as stream:
        os.chmod(file, 0o600)
        json.dump(value, stream, ensure_ascii=True, sort_keys=True, indent=2)
        stream.write("\n")


def pg_query(container, query):
    output = run(
        ["docker", "exec", "-i", container, "sh", "-ec",
         'export PGPASSWORD="$POSTGRES_PASSWORD"; exec psql -X -q -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At'],
        input_data=(
            "BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\n"
            "SET LOCAL TIME ZONE 'UTC';\n" + query + ";\nCOMMIT;\n"
        ).encode(),
    )
    return output.decode().strip()


def database_inventory(container, projection=None, new_mcp_templates=(), original_yingce_version=None):
    version = int(pg_query(container, "SHOW server_version_num"))
    ledger = json.loads(pg_query(container, """
SELECT COALESCE(json_agg(t ORDER BY version), '[]'::json)
FROM (SELECT version, name, checksum, applied_at FROM schema_migrations) t
"""))
    metrics = {}
    tables = json.loads(pg_query(container, """
SELECT COALESCE(json_agg(table_name ORDER BY table_name), '[]'::json)
FROM information_schema.tables
WHERE table_schema='public' AND table_type='BASE TABLE' AND table_name <> 'schema_migrations'
"""))
    if projection is not None:
        require(set(projection).issubset(tables), "An original business table is missing from the restored database")
        tables = sorted(projection)
    for table in tables:
        escaped_table = table.replace("'", "''")
        columns = (
            projection[table]["columns"] if projection is not None and table in projection
            else json.loads(pg_query(container, """
SELECT json_agg(column_name ORDER BY ordinal_position)
FROM information_schema.columns WHERE table_schema='public' AND table_name='""" + escaped_table + "'"))
        )
        # Hash only original columns inside PostgreSQL; no user or financial row leaves the database.
        quoted = ", ".join('"' + column.replace('"', '""') + '"' for column in columns)
        table_sql = '"' + table.replace('"', '""') + '"'
        # Keep the backup format and compare all historical extension records, including applied_at.
        # migrate-schema verify separately checks the identities and count of the appended records.
        if table == "yingce_schema_migrations" and original_yingce_version is not None:
            table_sql += " WHERE version <= " + str(int(original_yingce_version))
        if table == "mcp_server_templates" and new_mcp_templates:
            placeholders = ", ".join("'" + name.replace("'", "''") + "'" for name in new_mcp_templates)
            table_sql += " WHERE id NOT IN (" + placeholders + ")"
        metric = json.loads(pg_query(container, """
WITH rows AS (
  SELECT md5(to_jsonb(t)::text) AS h FROM (SELECT """ + quoted + " FROM " + table_sql + """) t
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


def inspect_project(project, backend_service="backend", web_service="web"):
    mapping = service_mapping(backend_service, web_service)
    ids = docker("ps", "-aq", "--filter", "label=com.docker.compose.project=" + project).decode().split()
    require(ids, "No containers were found for the explicit Compose project")
    template = (
        '{"id":{{json .Id}},"name":{{json .Name}},"image":{{json .Config.Image}},'
        '"imageId":{{json .Image}},"service":{{json (index .Config.Labels "com.docker.compose.service")}},'
        '"project":{{json (index .Config.Labels "com.docker.compose.project")}},'
        '"composeFiles":{{json (index .Config.Labels "com.docker.compose.project.config_files")}},'
        '"workingDirectory":{{json (index .Config.Labels "com.docker.compose.project.working_dir")}},'
        '"running":{{json .State.Running}},"user":{{json .Config.User}},'
        '"restartPolicy":{{json .HostConfig.RestartPolicy}},"mounts":{{json .Mounts}},'
        '"networks":{{json .NetworkSettings.Networks}}}'
    )
    containers = []
    for container_id in ids:
        row = json.loads(docker("inspect", "--format", template, container_id))
        require(row["project"] == project, "A container belongs to a different Compose project")
        row["networkMetadata"] = {
            name: {"id": value.get("NetworkID"), "aliases": value.get("Aliases", [])}
            for name, value in row["networks"].items()
        }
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
    for role in ("postgres", "redis", "backend", "web"):
        require(mapping[role] in by_service, "The existing deployment does not match the explicit PostgreSQL/Redis service mapping")
    require(by_service["postgres"]["running"], "PostgreSQL must be running for a read-only database inspection")
    verify_connection_identity(
        container_environment(by_service[mapping["backend"]]["id"]),
        container_environment(by_service["postgres"]["id"]),
    )
    require(
        set(by_service[mapping["backend"]]["networks"]) & set(by_service["postgres"]["networks"]),
        "Backend and PostgreSQL do not share a project network",
    )
    database = database_inventory(by_service["postgres"]["id"])
    return {
        "project": project, "containers": containers, "serviceMapping": mapping,
        "database": database, "connectionIdentityVerified": True, "liveServerChanged": False,
        "databaseQueriesReadOnly": True,
        "liveSnapshotMayChange": any(row["running"] for row in containers if row["service"] != "postgres"),
    }


def archive_volume(container, destination, output_name, target="/data"):
    require(target in ("/data", "/usr/share/nginx/html"), "Unsupported data archive target")
    mounts = [mount for mount in container["mounts"] if mount["Destination"] == target]
    require(len(mounts) == 1, "The legacy data mount is ambiguous")
    require(
        not any(mount["Destination"].startswith(target + "/") for mount in container["mounts"]),
        "Nested data mounts require a separate backup plan",
    )
    docker(
        "run", "--rm", "--pull=never", "--network", "none", "--user", "0:0",
        "--entrypoint", "sh", "--volumes-from", container["id"] + ":ro",
        "--mount", "type=bind,src=" + str(destination) + ",dst=/backup",
        container["imageId"], "-ec", "tar -C " + target + " -czf /backup/" + output_name + " .",
    )
    os.chmod(destination / output_name, 0o600)


def assert_application_stopped(inventory, *, refresh=False):
    for row in inventory["containers"]:
        if row["service"] == "postgres":
            continue
        running = (
            json.loads(docker("inspect", "--format", "{{json .State.Running}}", row["id"]))
            if refresh else row["running"]
        )
        require(
            running is False,
            "Stop all application, worker, Agent, web and Redis containers in the project during the approved maintenance window",
        )


def verify_original_config(config, inventory):
    services = services_by_role(inventory)
    mapping = inventory["serviceMapping"]
    require(config.get("name") == inventory["project"], "Original effective Compose project differs")
    configured_services = config.get("services", {})
    for row in inventory["containers"]:
        require(row["service"] in configured_services, "An existing project container is absent from its original Compose files")
        configured = configured_services[row["service"]]
        if configured.get("image"):
            require(configured["image"] == row["image"], "Original Compose image does not match the existing container")
        actual_env = container_environment(row["id"])
        for key, value in CONFIG_CHECK.compose_environment(configured).items():
            require(
                (key not in actual_env) if value is None else actual_env.get(key) == str(value),
                "Original Compose environment does not match the existing container",
            )
        for mount in configured.get("volumes", []):
            if mount.get("type") not in ("bind", "volume"):
                continue
            matches = [item for item in row["mounts"] if item["Destination"] == mount.get("target")]
            require(len(matches) == 1 and matches[0]["Type"] == mount["type"], "Original Compose mount differs from the existing container")
            source = mount.get("source")
            if mount["type"] == "volume":
                source = config.get("volumes", {}).get(source, {}).get("name", source)
                require(source == matches[0]["Name"], "Original named volume differs from the existing container")
            else:
                require(source == matches[0]["Source"], "Original bind mount differs from the existing container")
    backend_env = CONFIG_CHECK.compose_environment(configured_services[mapping["backend"]])
    postgres_env = CONFIG_CHECK.compose_environment(configured_services["postgres"])
    if "CANVAS_BACKEND_DATA_DIR" not in backend_env:
        actual = container_environment(services["backend"]["id"])
        image_entries = json.loads(docker(
            "image", "inspect", "--format", "{{json .Config.Env}}", services["backend"]["imageId"],
        ))
        image_environment = dict(entry.split("=", 1) for entry in image_entries if "=" in entry)
        require(
            actual.get("CANVAS_BACKEND_DATA_DIR") == "/data"
            and image_environment.get("CANVAS_BACKEND_DATA_DIR") == "/data",
            "An omitted backend data directory must match the existing image's verified /data default",
        )
        backend_env["CANVAS_BACKEND_DATA_DIR"] = "/data"
    verify_connection_identity(backend_env, postgres_env)
    for role, keys in (
        ("backend", ("CANVAS_DATABASE_DRIVER", "CANVAS_BACKEND_DATA_DIR", "DATABASE_URL")),
        ("postgres", ("POSTGRES_USER", "POSTGRES_DB", "POSTGRES_PASSWORD")),
    ):
        actual = container_environment(services[role]["id"])
        configured = backend_env if role == "backend" else postgres_env
        require(all(configured.get(key) == actual.get(key) for key in keys), "Original Compose database identity differs from its actual container")


def data_archive_permissions(path, encrypted):
    root_permissions = None
    keys = []
    with tarfile.open(path, "r:gz") as archive:
        for row in archive.getmembers():
            name = PurePosixPath(row.name)
            require(
                not name.is_absolute() and ".." not in name.parts and (row.isdir() or row.isfile()),
                "Data archive contains an unsafe path, link or special file",
            )
            if str(name) == ".":
                root_permissions = {"uid": row.uid, "gid": row.gid, "mode": row.mode & 0o777}
            if str(name) == ".settings-key":
                keys.append(row)
    if encrypted:
        require(len(keys) == 1 and keys[0].isfile() and keys[0].size == 32, "Original .settings-key is missing or invalid; reject upgrade")
    elif keys:
        require(len(keys) == 1 and keys[0].isfile() and keys[0].size == 32, "Existing .settings-key is invalid; reject upgrade")
    return {
        "dataRoot": root_permissions,
        "settingsKey": (
            {"uid": keys[0].uid, "gid": keys[0].gid, "mode": keys[0].mode & 0o777, "bytes": keys[0].size}
            if keys else None
        ),
    }


def volume_metadata(inventory):
    names = sorted({
        mount["Name"] for row in inventory["containers"] for mount in row["mounts"]
        if mount["Type"] == "volume" and mount.get("Name")
    })
    result = []
    for name in names:
        rows = json.loads(docker("volume", "inspect", name))
        require(len(rows) == 1 and rows[0].get("Name") == name, "An original named volume is unavailable")
        row = rows[0]
        result.append({
            key: row.get(key) for key in ("Name", "Driver", "Mountpoint", "Scope")
        })
    return result


def backup_project(args):
    inventory = inspect_project(args.project, args.backend_service, args.web_service)
    roles = services_by_role(inventory)
    require(inventory["database"]["postgresMajor"] in (16, 17), "Only same-major PostgreSQL 16 or 17 upgrades are supported")
    assert_application_stopped(inventory)
    require(bool(args.env_file) != bool(args.no_env_file), "Choose the actual legacy --env-file or explicitly use --no-env-file")
    env_file = checked_path(args.env_file) if args.env_file else None
    working_directory = checked_path(roles["backend"]["workingDirectory"], directory=True)
    files = roles["backend"]["composeFiles"] or ""
    configuration_files = files.split(",")
    require(configuration_files and all(configuration_files), "Original Compose paths are missing")
    paths = []
    config_command = [
        "docker", "compose", "--project-directory", str(working_directory),
        "--project-name", args.project, "--env-file", str(env_file) if env_file else "/dev/null",
    ]
    for name in configuration_files:
        path = checked_path(name)
        require(path.suffix in (".yaml", ".yml"), "Original Compose must be an existing YAML file")
        paths.append(path)
        config_command.extend(["-f", str(path)])
    original_config = json.loads(run(config_command + ["config", "--format", "json"]))
    verify_original_config(original_config, inventory)
    destination = checked_path(args.destination, existing=False)
    require("," not in str(destination), "Backup paths containing commas are unsupported by Docker mounts")
    forbidden = [SOURCE.resolve(), working_directory]
    forbidden.extend(
        Path(mount["Source"]).resolve()
        for row in inventory["containers"] for mount in row["mounts"] if mount.get("Source")
    )
    require(
        not any(destination == path or destination.is_relative_to(path) for path in forbidden),
        "Backups must be outside source directories and original data mounts",
    )
    destination.mkdir(mode=0o700, parents=False)
    inventory["volumeMetadata"] = volume_metadata(inventory)
    private_json(destination / "inventory.json", inventory)
    private_json(destination / "original-config.json", original_config)
    if env_file:
        shutil.copyfile(env_file, destination / "legacy.env")
        os.chmod(destination / "legacy.env", 0o600)
    for index, path in enumerate(paths):
        shutil.copyfile(path, destination / ("legacy-compose-" + str(index) + path.suffix))
        os.chmod(destination / ("legacy-compose-" + str(index) + path.suffix), 0o600)
    with (destination / "postgres.dump").open("xb") as stream:
        os.chmod(destination / "postgres.dump", 0o600)
        run(
            ["docker", "exec", roles["postgres"]["id"], "sh", "-ec",
             'export PGPASSWORD="$POSTGRES_PASSWORD"; exec pg_dump -Fc -U "$POSTGRES_USER" -d "$POSTGRES_DB"'],
            stdout_file=stream,
        )
    with (destination / "postgres-globals.sql").open("xb") as stream:
        os.chmod(destination / "postgres-globals.sql", 0o600)
        run(
            ["docker", "exec", roles["postgres"]["id"], "sh", "-ec",
             'export PGPASSWORD="$POSTGRES_PASSWORD"; exec pg_dumpall --globals-only -U "$POSTGRES_USER"'],
            stdout_file=stream,
        )
    archive_volume(roles["backend"], destination, "backend-data.tar.gz")
    archive_volume(roles["redis"], destination, "redis-data.tar.gz")
    permissions = data_archive_permissions(destination / "backend-data.tar.gz", inventory["database"]["encryptedCellCount"])
    private_json(destination / "data-permissions.json", permissions)
    web_data = any(mount["Destination"] == "/usr/share/nginx/html" for mount in roles["web"]["mounts"])
    if web_data:
        archive_volume(roles["web"], destination, "web-data.tar.gz", "/usr/share/nginx/html")
    image_ids = sorted({row["imageId"] for row in inventory["containers"]})
    with (destination / "images.tar").open("xb") as stream:
        os.chmod(destination / "images.tar", 0o600)
        run(["docker", "image", "save", *image_ids], stdout_file=stream)
    assert_application_stopped(inventory, refresh=True)
    sums = {}
    for file in destination.iterdir():
        if not file.is_file():
            continue
        digest = hashlib.sha256()
        with file.open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(chunk)
        sums[file.name] = digest.hexdigest()
    private_json(destination / "backup-complete.json", {
        "project": args.project, "files": sums, "postgresMajor": inventory["database"]["postgresMajor"],
        "legacyEnvironmentFile": bool(env_file), "imageIds": image_ids, "webDataArchived": web_data,
        "databaseOwnershipAndACLsPreserved": True, "postgresGlobalsArchived": True,
    })
    return {
        "backupComplete": True, "project": args.project, "destination": str(destination),
        "applicationStillStopped": True, "postgresMajor": inventory["database"]["postgresMajor"],
        "legacyEnvironmentFile": bool(env_file), "webDataArchived": web_data,
        "imageCount": len(image_ids), "productionSwitchAllowed": False,
        "databaseOwnershipAndACLsPreserved": True, "postgresGlobalsArchived": True,
    }


def selected_compose_file(value):
    path = Path(value)
    if not path.is_absolute():
        path = SOURCE / path
    require(path.name in COMPOSE_FILES and path.parent.resolve() == SOURCE.resolve(), "Choose a packaged custom server Compose file")
    return checked_path(path)


def verify_rehearsal_container(container_id, project, service, volume_name, target, previous):
    original_ids = {row["id"] for row in previous["containers"]}
    require(container_id and container_id not in original_ids, "Rehearsal container identity refers to the original project")
    template = (
        '{"id":{{json .Id}},"project":{{json (index .Config.Labels "com.docker.compose.project")}},'
        '"service":{{json (index .Config.Labels "com.docker.compose.service")}},"mounts":{{json .Mounts}}}'
    )
    row = json.loads(docker("inspect", "--format", template, container_id))
    require(
        row["id"] == container_id and row["project"] == project and row["service"] == service,
        "The runtime container does not belong to the isolated rehearsal project",
    )
    mounts = [mount for mount in row["mounts"] if mount["Destination"] == target]
    require(len(mounts) == 1 and mounts[0]["Type"] == "volume" and mounts[0]["Name"] == volume_name, "Runtime rehearsal volume differs from its isolated configuration")
    original_sources = {
        mount.get("Source") for container in previous["containers"] for mount in container["mounts"]
        if mount.get("Source")
    }
    require(mounts[0].get("Source") not in original_sources, "Runtime rehearsal data source refers to an original data mount")


def image_app_identity(image):
    configured = json.loads(docker("image", "inspect", "--format", "{{json .Config.User}}", image))
    require(configured in ("app", "app:app"), "Custom backend image must run as its app user")
    output = docker(
        "run", "--rm", "--pull=never", "--network", "none", "--read-only",
        "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
        "--entrypoint", "sh", image, "-ec", 'printf "%s %s\\n" "$(id -u)" "$(id -g)"',
    ).decode().strip().split()
    require(len(output) == 2 and all(value.isdigit() for value in output), "Cannot determine the custom backend app UID/GID")
    uid, gid = map(int, output)
    require(0 < uid < 2**32 and 0 < gid < 2**32, "Custom backend app UID/GID must be non-root")
    return uid, gid


def rehearse(args):
    backup = checked_path(args.backup, directory=True)
    complete_file = checked_path(backup / "backup-complete.json")
    inventory_file = checked_path(backup / "inventory.json")
    complete = json.loads(complete_file.read_text(encoding="utf-8"))
    previous = json.loads(inventory_file.read_text(encoding="utf-8"))
    require(previous["project"] == complete["project"], "Backup project metadata differs")
    original_major = previous["database"]["postgresMajor"]
    require(original_major in (16, 17), "Only same-major PostgreSQL 16 or 17 rehearsals are supported")
    require(
        {"inventory.json", "postgres.dump", "backend-data.tar.gz", "redis-data.tar.gz", "images.tar"}.issubset(complete["files"]),
        "Backup manifest lacks required database, application, Redis or image files",
    )
    for name, expected in complete["files"].items():
        require(Path(name).name == name and name not in ("", ".", ".."), "Backup file path is invalid")
        file = checked_path(backup / name)
        digest = hashlib.sha256()
        with file.open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(chunk)
        require(digest.hexdigest() == expected, "A backup file failed its integrity check")
    require(not (backup / "rehearsal.json").exists(), "This backup already has a rehearsal report; preserve it before rerunning")
    data_archive_permissions(backup / "backend-data.tar.gz", previous["database"]["encryptedCellCount"])
    env_file = checked_path(args.env_file)
    compose_file = selected_compose_file(getattr(args, "compose_file", COMPOSE_FILES[0]))
    identity = source_identity(SOURCE)
    project = "mirror-rehearsal-" + uuid.uuid4().hex[:12]
    environment = os.environ.copy()
    for key, (data_variable, name_variable) in DATA_VOLUMES.items():
        environment[data_variable] = key
        environment[name_variable] = project + "_" + key
    environment["CANVAS_HTTP_BIND"] = "127.0.0.1"
    command = [
        "docker", "compose", "--project-directory", str(SOURCE),
        "--project-name", project, "--env-file", str(env_file),
        "-f", str(compose_file),
    ]

    def compose(*arguments, input_data=None):
        return run(command + list(arguments), input_data=input_data, environment=environment)

    config = json.loads(compose("config", "--format", "json"))
    validated = CONFIG_CHECK.validate_config(config, project)
    require(validated["postgresMajor"] == original_major, "Target PostgreSQL major differs from the backup; use a separately reviewed conversion workflow")
    names = validated["serviceNames"]
    original_volume_names = {
        mount.get("Name") for row in previous["containers"] for mount in row["mounts"]
        if mount.get("Name")
    }
    existing_volumes = set(docker("volume", "ls", "--format", "{{.Name}}").decode().splitlines())
    for key in DATA_VOLUMES:
        volume = config.get("volumes", {}).get(key, {})
        require(not volume.get("external") and volume.get("name") == project + "_" + key, "Rehearsal volumes must be isolated from production")
        require(
            volume["name"] not in existing_volumes and volume["name"] not in original_volume_names,
            "A rehearsal data volume already exists or refers to production",
        )
    for role, key in (("backend", "backend-data"), ("migrate", "backend-data"), ("postgres", "postgres-data"), ("redis", "redis-data"), ("web", "web-data")):
        mounts = [item for item in config["services"][names[role]].get("volumes", []) if not item.get("read_only")]
        require(len(mounts) == 1 and mounts[0].get("type") == "volume" and mounts[0].get("source") == key, "Rehearsal services must use the four isolated declared volumes")
    for network in config.get("networks", {}).values():
        require(not network.get("external") and network.get("name", "").startswith(project + "_"), "Rehearsal networks must be isolated from production")
    require(not docker("ps", "-aq", "--filter", "label=com.docker.compose.project=" + project).strip(), "Rehearsal project already exists")
    expected = identity["version"]
    for role in ("backend", "web", "yingce-agent"):
        image = config["services"][names[role]]["image"]
        actual = docker("image", "inspect", "--format", '{{index .Config.Labels "org.opencontainers.image.version"}}', image).decode().strip()
        require(actual == expected, "Build the custom release images before rehearsing")
        revision = docker("image", "inspect", "--format", '{{index .Config.Labels "org.opencontainers.image.revision"}}', image).decode().strip()
        require(revision == identity["sourceCommit"], "A custom image differs from the reviewed custom source commit")
    uid, gid = image_app_identity(config["services"][names["backend"]]["image"])
    report = {
        "project": project, "originalProject": previous["project"], "liveServerChanged": False,
        "success": False, "databaseRehearsalPassed": False, "productionSwitchAllowed": False,
        "postgresMajor": original_major, "composeFile": compose_file.name,
        "releaseVersion": expected, "sourceCommit": identity["sourceCommit"],
        "serviceMapping": names, "appIdentity": {"uid": uid, "gid": gid},
        "workersStarted": False, "externalServicesCalled": False,
        "remainingChecks": [
            "Linux backend, web and Agent startup and readiness",
            "HTTPS proxy, existing account login, resources, SSE and task acceptance",
            "Subscriptions, balances, payments, invitation rewards, withdrawals, agreements and SMS acceptance",
            "Approved maintenance window, fresh consistent backup, original mounts and rollback review",
        ],
        "blockingChecks": [],
    }
    try:
        compose("up", "-d", "--no-build", "--wait", "--wait-timeout", "180", names["postgres"], names["redis"])
        pg = compose("ps", "-q", names["postgres"]).decode().strip()
        redis = compose("ps", "-q", names["redis"]).decode().strip()
        verify_rehearsal_container(pg, project, names["postgres"], project + "_postgres-data", "/var/lib/postgresql/data", previous)
        verify_rehearsal_container(redis, project, names["redis"], project + "_redis-data", "/data", previous)
        with (backup / "postgres.dump").open("rb") as stream:
            result = subprocess.run(
                command + ["exec", "-T", names["postgres"], "sh", "-ec",
                           'export PGPASSWORD="$POSTGRES_PASSWORD"; exec pg_restore --exit-on-error --no-owner --no-acl -U "$POSTGRES_USER" -d "$POSTGRES_DB"'],
                stdin=stream, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=environment, check=False,
            )
        require(result.returncode == 0, "Restoring the backup into the isolated rehearsal database failed")
        compose(
            "run", "--rm", "--no-deps", "--user", "0:0", "--entrypoint", "sh",
            "-v", str(backup) + ":/backup:ro", names["migrate"], "-ec",
            "tar -C /data -xzf /backup/backend-data.tar.gz",
        )
        # Both commands use only the verified fresh backend-data volume.
        compose(
            "run", "--rm", "--no-deps", "--user", "0:0", "--entrypoint", "sh", names["migrate"], "-ec",
            "chown -R " + str(uid) + ":" + str(gid) + " /data; chmod 750 /data; "
            "if test -e /data/.settings-key; then chmod 600 /data/.settings-key; fi",
        )
        compose(
            "run", "--rm", "--no-deps", "--entrypoint", "sh", names["migrate"], "-ec",
            "test -w /data; if test -e /data/.settings-key; then test -r /data/.settings-key; fi",
        )
        before = database_inventory(pg, previous["database"]["businessDigests"])
        require(before == previous["database"], "Restored database differs from the backup snapshot")
        report["before"] = json.loads(compose("run", "--rm", "--no-deps", names["migrate"], "status"))
        original_ledger = previous["database"]["ledger"]
        original_version = report["before"]["current"]
        original_yingce_version = report["before"].get("yingceCurrent")
        original_identities = {row["version"]: (row["name"], row["checksum"]) for row in original_ledger}
        require(
            (original_version, original_yingce_version) in {(119, 5), (128, 7), (135, 9)}
            and "yingce_schema_migrations" in before["businessDigests"]
            and before["businessDigests"]["yingce_schema_migrations"]["count"] == original_yingce_version
            and (original_version < 135 or original_identities.get(135) == ("database_backup_jobs", "sha256:database-backup-jobs-v126"))
            and (original_version < 128 or original_identities.get(128) == ("creative_mcp_market_templates", "sha256:creative-mcp-market-templates-v119"))
            and original_identities.get(72) == ("subscription_plans", "sha256:mirror-subscription-plans-v55")
            and original_identities.get(119) == ("cloud_agent_history_archives", "sha256:cloud-agent-history-archives-v110-20261123"),
            "This rehearsal accepts the released fused 119/5, 128/7 and 135/9 ledgers. Old-site ledger conversion and feature review require a separate rehearsal",
        )
        # Migration 128 may insert four templates. Compare every existing row,
        # including local overrides using the same IDs as the built-in templates.
        seed_ids = {"builtin-exa", "builtin-va-collections", "builtin-brollvia", "builtin-mapbox"}
        existing_ids = set(json.loads(pg_query(pg, "SELECT COALESCE(json_agg(id), '[]'::json) FROM mcp_server_templates")))
        new_templates = sorted(seed_ids - existing_ids) if original_version < 128 else []
        compose("run", "--rm", "--no-deps", names["migrate"], "up")
        report["after"] = json.loads(compose("run", "--rm", "--no-deps", names["migrate"], "verify"))
        require(CONFIG_CHECK.validate_schema_status(report["after"])["state"] == "ready",
                "Migrated ledgers do not match the custom release manifest")
        current_ids = set(json.loads(pg_query(pg, "SELECT COALESCE(json_agg(id), '[]'::json) FROM mcp_server_templates")))
        require(current_ids == existing_ids | set(new_templates), "Unexpected MCP template changes after migration")
        after = database_inventory(pg, previous["database"]["businessDigests"], new_templates, original_yingce_version)
        retained_ledger = [row for row in after["ledger"] if row["version"] <= original_version]
        require(retained_ledger == original_ledger, "Migration rewrote a published ledger record")
        require(after["postgresMajor"] == original_major, "Rehearsal database major unexpectedly changed")
        require(after["businessDigests"] == previous["database"]["businessDigests"], "An original business row or column changed; inspect the rehearsal privately")
        report["businessDataPreserved"] = True
        report["originalBusinessTableCount"] = len(previous["database"]["businessDigests"].keys() - {"yingce_schema_migrations"})
        report["newMCPTemplates"] = new_templates
        report["databaseRehearsalPassed"] = True
        report["success"] = True
        return report
    finally:
        # Keep the isolated volumes for inspection. Never use down -v or touch the live project.
        try:
            compose("stop", "--timeout", "20", names["postgres"], names["redis"])
            report["rehearsalStopped"] = True
        except RuntimeError:
            report["rehearsalStopped"] = False
            report["blockingChecks"].append("The isolated PostgreSQL and Redis containers need to be stopped")
        private_json(backup / "rehearsal.json", report)


def command_parser():
    parser = argparse.ArgumentParser(description=__doc__)
    subcommands = parser.add_subparsers(dest="command", required=True)
    inspect_parser = subcommands.add_parser("inspect", help="Read deployment metadata and database digests only")
    inspect_parser.add_argument("--project", required=True)
    inspect_parser.add_argument("--backend-service", choices=("backend", "mt-backend"), default="backend")
    inspect_parser.add_argument("--web-service", choices=("web", "mt-web"), default="web")
    inspect_parser.add_argument("--output")
    backup_parser = subcommands.add_parser("backup", help="Back up an already stopped application; never stops production itself")
    backup_parser.add_argument("--project", required=True)
    backup_parser.add_argument("--backend-service", choices=("backend", "mt-backend"), default="backend")
    backup_parser.add_argument("--web-service", choices=("web", "mt-web"), default="web")
    environment_group = backup_parser.add_mutually_exclusive_group(required=True)
    environment_group.add_argument("--env-file")
    environment_group.add_argument("--no-env-file", action="store_true")
    backup_parser.add_argument("--destination", required=True)
    rehearsal_parser = subcommands.add_parser("rehearse", help="Restore into an isolated project without starting application workers")
    rehearsal_parser.add_argument("--backup", required=True)
    rehearsal_parser.add_argument("--env-file", required=True)
    rehearsal_parser.add_argument("--compose-file", "--compose", default=COMPOSE_FILES[0])
    return parser


def main():
    args = command_parser().parse_args()
    try:
        require(sys.platform.startswith("linux"), "Run server inspection and backups on the Linux server")
        if hasattr(args, "project"):
            require(re.fullmatch(r"[a-z0-9][a-z0-9_-]*", args.project) is not None, "Provide the actual Compose project name explicitly")
        if args.command == "inspect":
            report = inspect_project(args.project, args.backend_service, args.web_service)
            if args.output:
                private_json(Path(args.output), report)
        elif args.command == "backup":
            report = backup_project(args)
        else:
            report = rehearse(args)
        print(json.dumps(report, ensure_ascii=True, sort_keys=True))
    except (RuntimeError, ValueError, KeyError, TypeError, OSError, tarfile.TarError, subprocess.SubprocessError):
        print("Server upgrade preparation failed. Check the project, private files, original mounts, backup integrity and rehearsal report locally. No live switch was performed.", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
