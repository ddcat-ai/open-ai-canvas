#!/usr/bin/env python3
"""Validate effective custom Compose configuration without exposing secrets."""

import argparse
import json
from pathlib import Path
import re
import sys
from urllib.parse import unquote, urlsplit


class ConfigError(ValueError):
    pass


def require(condition, message):
    if not condition:
        raise ConfigError(message)


def compose_environment(service):
    # Compose config serializes literal dollars as $$ for a second parsing pass.
    return {
        key: value.replace("$$", "$") if isinstance(value, str) else value
        for key, value in service.get("environment", {}).items()
    }


def https_origin(value, name):
    require(isinstance(value, str) and "*" not in value, name + " must be an explicit HTTPS origin")
    parsed = urlsplit(value.strip())
    require(
        parsed.scheme == "https"
        and parsed.hostname
        and not parsed.username
        and not parsed.password
        and parsed.path in ("", "/")
        and not parsed.query
        and not parsed.fragment,
        name + " must be an explicit HTTPS origin without credentials or a path",
    )
    require(
        parsed.hostname not in ("localhost", "example.com", "example.org", "example.net")
        and not parsed.hostname.endswith((".example.com", ".example.org", ".example.net", ".invalid")),
        name + " still contains an example host",
    )
    try:
        port = parsed.port
    except ValueError:
        raise ConfigError(name + " contains an invalid port") from None
    require(port is None or 1 <= port <= 65535, name + " contains an invalid port")
    return value.strip().rstrip("/")


def validate_config(config, project):
    require(config.get("name") == project, "Compose project differs from the explicitly supplied project")
    services = config.get("services", {})
    service_names = {name: name for name in ("postgres", "redis", "migrate", "yingce-agent", "backend", "web")}
    if "mt-backend" in services or "mt-web" in services:
        service_names.update(backend="mt-backend", web="mt-web")
    require(
        set(services) == set(service_names.values()),
        "Custom production Compose must contain exactly the six required services",
    )
    backend = services[service_names["backend"]]
    migrate = services["migrate"]
    agent = services["yingce-agent"]
    web = services[service_names["web"]]
    environment = compose_environment(backend)
    require(backend.get("image") == migrate.get("image"), "Backend and migrate images must match")
    images = {name: services[service_names[name]].get("image", "") for name in ("backend", "web", "yingce-agent")}
    require(len(set(images.values())) == 3, "Backend, web and Agent need distinct custom images")
    for name, image in images.items():
        require(image and ":" in image, name + " needs a fixed custom image tag")
        require(
            not image.endswith(":latest")
            and not image.startswith("ghcr.io/ddcat-ai/open-ai-canvas"),
            name + " must use a custom release image instead of an official updater image",
        )
    postgres_image = services["postgres"].get("image", "")
    postgres_match = re.fullmatch(
        r"postgres:(16|17)(?:\.\d+){0,2}(?:-alpine(?:\d+(?:\.\d+)?)?)?(?:@sha256:[a-f0-9]{64})?",
        postgres_image,
    )
    require(postgres_match is not None, "Use an explicit PostgreSQL 16 or 17 tag and keep the existing database major")
    require(
        re.fullmatch(r"redis:7(?:\.\d+){0,2}(?:-alpine(?:\d+(?:\.\d+)?)?)?(?:@sha256:[a-f0-9]{64})?",
                     services["redis"].get("image", "")) is not None,
        "Use an explicit Redis 7 tag",
    )
    for name, service in services.items():
        require(name == service_names["web"] or not service.get("ports"), name + " must not publish ports")
    ports = web.get("ports", [])
    require(len(ports) == 1, "Web must have exactly one loopback port mapping")
    require(
        ports[0].get("host_ip") == "127.0.0.1" and ports[0].get("target") == 3000,
        "Web must bind to 127.0.0.1 and be reached through the HTTPS reverse proxy",
    )
    public_url = https_origin(environment.get("CANVAS_PUBLIC_BASE_URL", ""), "CANVAS_PUBLIC_BASE_URL")
    cors = environment.get("CANVAS_CORS_ORIGINS", "")
    require(isinstance(cors, str), "CANVAS_CORS_ORIGINS must be an explicit origin list")
    origins = [https_origin(item, "CANVAS_CORS_ORIGINS") for item in cors.split(",")]
    require(public_url in origins, "CANVAS_CORS_ORIGINS must include the public site origin")
    require(environment.get("CANVAS_DATABASE_DRIVER") == "postgres", "Backend must use PostgreSQL")
    dsn = environment.get("DATABASE_URL", "")
    database_url = urlsplit(dsn)
    require(
        database_url.scheme in ("postgres", "postgresql")
        and database_url.hostname == "postgres"
        and database_url.port == 5432
        and database_url.username
        and database_url.password
        and database_url.path not in ("", "/"),
        "DATABASE_URL must address the PostgreSQL service in this project",
    )
    require(
        compose_environment(migrate).get("DATABASE_URL") == dsn,
        "Migrate and backend must use the same database connection",
    )
    postgres_environment = compose_environment(services["postgres"])
    require(
        unquote(database_url.username) == postgres_environment.get("POSTGRES_USER")
        and unquote(database_url.password) == postgres_environment.get("POSTGRES_PASSWORD")
        and unquote(database_url.path[1:]) == postgres_environment.get("POSTGRES_DB"),
        "DATABASE_URL identity must match the PostgreSQL service environment",
    )
    require(environment.get("CANVAS_AUTO_MIGRATE") == "false", "Backend automatic migrations must be disabled")
    require(environment.get("CANVAS_ALLOW_PRIVATE_UPSTREAMS") == "false", "Broad private upstream bypass must be disabled")
    require("*" not in environment.get("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", ""), "Private upstream allowlist must name exact hosts")
    require(
        not environment.get("CANVAS_UPDATER_TOKEN") and not environment.get("CANVAS_UPDATER_SOCKET"),
        "Official Host Updater must be disabled for this custom distribution",
    )
    require(environment.get("YINGCE_AGENT_URL") == "http://yingce-agent:8081", "Backend must use the independent Agent service")
    token = environment.get("YINGCE_AGENT_TOKEN", "")
    require(
        isinstance(token, str) and len(token) >= 32 and not any(char.isspace() for char in token),
        "YINGCE_AGENT_TOKEN must contain at least 32 non-whitespace characters",
    )
    require(token == compose_environment(agent).get("YINGCE_AGENT_TOKEN"), "Backend and Agent tokens must match")
    mount_sources = {}
    resolved_mount_sources = {}
    for name, target in (("backend", "/data"), ("migrate", "/data"), ("postgres", "/var/lib/postgresql/data"), ("redis", "/data"), ("web", "/usr/share/nginx/html")):
        mounts = services[service_names[name]].get("volumes", [])
        mount = [item for item in mounts if item.get("target") == target]
        require(len(mount) == 1 and mount[0].get("source"), name + " needs a persistent data mount")
        require(len(mounts) == (2 if name == "backend" else 1), name + " has missing or unexpected mounts")
        mount_sources[name] = mount[0]["source"]
        require(not mount[0].get("read_only"), name + " data mount must be writable")
        if mount[0].get("type") == "volume":
            declared = config.get("volumes", {}).get(mount[0]["source"], {})
            require(declared.get("name"), name + " volume must have an explicit resolved name")
            resolved_mount_sources[name] = declared["name"]
        else:
            require(mount[0].get("type") == "bind" and mount[0]["source"].startswith("/"),
                    name + " bind data path must be absolute on the Linux server")
            resolved_mount_sources[name] = mount[0]["source"]
    shared_web = [item for item in backend["volumes"] if item.get("target") == "/srv/web"]
    require(
        len(shared_web) == 1 and shared_web[0].get("read_only") is True
        and shared_web[0].get("type") == web["volumes"][0].get("type")
        and shared_web[0].get("source") == mount_sources["web"],
        "Backend must mount the same web assets read-only at /srv/web",
    )
    require(mount_sources["backend"] == mount_sources["migrate"], "Migrate and backend data mounts must match")
    require(
        len({resolved_mount_sources[name] for name in ("backend", "postgres", "redis", "web")}) == 4,
        "Backend, PostgreSQL, Redis and web must use distinct data sources",
    )
    require(migrate.get("healthcheck", {}).get("disable") is True, "The one-shot migration service must not inherit a backend healthcheck")
    dependencies = backend.get("depends_on", {})
    require(dependencies.get("migrate", {}).get("condition") == "service_completed_successfully",
            "Backend must wait for the explicit migration service")
    require(dependencies.get("yingce-agent", {}).get("condition") == "service_healthy",
            "Backend must wait for the independent Agent")
    require(web.get("depends_on", {}).get(service_names["backend"], {}).get("condition") == "service_healthy",
            "Web must wait for the mapped backend service")
    if service_names["backend"] != "backend":
        aliases = [
            alias for network in backend.get("networks", {}).values()
            for alias in (network or {}).get("aliases", [])
        ]
        require("backend" in aliases, "Legacy backend must retain the backend network alias for nginx and Agent")
    return {
        "valid": True, "project": project, "images": images, "publicUrl": public_url,
        "serviceNames": service_names, "postgresMajor": int(postgres_match.group(1)),
        "mountSources": mount_sources, "resolvedMountSources": resolved_mount_sources,
        "officialHostUpdater": False,
    }


def validate_schema_status(status):
    release_path = Path(__file__).resolve().parent.parent / "SOURCE_RELEASE.json"
    schema = json.loads(release_path.read_text(encoding="utf-8"))["schemaLineage"]
    current = status.get("current")
    expected = status.get("expected")
    yingce_current = status.get("yingceCurrent")
    yingce_expected = status.get("yingceExpected")
    ready = status.get("ready")
    require(type(current) is int and current >= 0 and type(yingce_current) is int and yingce_current >= 0,
            "Database status has invalid current ledger versions")
    require(expected == schema["version"] and yingce_expected == schema["yingceVersion"] and type(ready) is bool,
            "Migration binary ledger versions differ from the custom release")
    require(status.get("lineage", "") in ("", schema["lineage"]), "Unknown database migration lineage")
    result = {"current": current, "expected": expected, "yingceCurrent": yingce_current, "yingceExpected": yingce_expected}
    if current == 0 and yingce_current == 0 and ready is False:
        return {"state": "empty", **result}
    require(ready is True and current == expected and yingce_current == yingce_expected,
            "Existing database requires the separate backup and upgrade rehearsal workflow")
    return {"state": "ready", "lineage": schema["lineage"], **result}


def new_install_volumes(config, project):
    result = validate_config(config, project)
    names = []
    for role, key in (("backend", "backend-data"), ("postgres", "postgres-data"),
                      ("redis", "redis-data"), ("web", "web-data")):
        mounts = [item for item in config["services"][result["serviceNames"][role]]["volumes"] if not item.get("read_only")]
        volume = config.get("volumes", {}).get(key, {})
        expected = project + "_" + key
        require(
            mounts[0].get("type") == "volume" and mounts[0].get("source") == key
            and volume.get("name") == expected and not volume.get("external"),
            "New-install commands require project-owned default volumes; existing mounts use the upgrade workflow",
        )
        names.append((expected, key))
    return names


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("config", "images", "build-services", "new-volume-names", "schema", "url"))
    parser.add_argument("--project")
    parser.add_argument("--url")
    args = parser.parse_args()
    try:
        if args.mode == "url":
            print(https_origin(args.url or "", "Public URL"))
            return
        report = json.load(sys.stdin)
        require(isinstance(report, dict), "Expected a JSON object")
        if args.mode in ("config", "images", "build-services", "new-volume-names"):
            require(args.project, "An explicit project name is required")
            result = validate_config(report, args.project)
        else:
            result = validate_schema_status(report)
        if args.mode == "images":
            for image in result["images"].values():
                print(image)
            return
        if args.mode == "build-services":
            for name in ("backend", "web", "yingce-agent"):
                print(result["serviceNames"][name])
            return
        if args.mode == "new-volume-names":
            for name, key in new_install_volumes(report, args.project):
                print(name + " " + key)
            return
        print(json.dumps(result, ensure_ascii=True, sort_keys=True))
    except ConfigError as error:
        print("Production validation failed: " + str(error), file=sys.stderr)
        sys.exit(1)
    except (ValueError, TypeError, KeyError, AttributeError):
        # Configuration and connection exceptions may contain passwords; never print the input.
        print("Production validation failed. Check HTTPS origins, custom images, Agent token, data mounts and database readiness.", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
