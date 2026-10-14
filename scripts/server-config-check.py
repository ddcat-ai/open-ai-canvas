#!/usr/bin/env python3
"""Validate effective custom Compose configuration without exposing secrets."""

import argparse
import json
import sys
from urllib.parse import urlsplit


class ConfigError(ValueError):
    pass


def require(condition, message):
    if not condition:
        raise ConfigError(message)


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
    require(
        set(services) == {"postgres", "redis", "migrate", "yingce-agent", "backend", "web"},
        "Custom production Compose must contain exactly the six required services",
    )
    backend = services["backend"]
    migrate = services["migrate"]
    agent = services["yingce-agent"]
    web = services["web"]
    environment = backend.get("environment", {})
    require(backend.get("image") == migrate.get("image"), "Backend and migrate images must match")
    images = {name: services[name].get("image", "") for name in ("backend", "web", "yingce-agent")}
    require(len(set(images.values())) == 3, "Backend, web and Agent need distinct custom images")
    for name, image in images.items():
        require(image and ":" in image, name + " needs a fixed custom image tag")
        require(
            not image.endswith(":latest")
            and not image.startswith("ghcr.io/ddcat-ai/open-ai-canvas"),
            name + " must use a custom release image instead of an official updater image",
        )
    require(services["postgres"].get("image") == "postgres:17-alpine", "This deployment requires PostgreSQL 17")
    require(services["redis"].get("image") == "redis:7.4-alpine", "This deployment requires Redis 7.4")
    for name, service in services.items():
        require(name == "web" or not service.get("ports"), name + " must not publish ports")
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
        migrate.get("environment", {}).get("DATABASE_URL") == dsn,
        "Migrate and backend must use the same database connection",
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
    require(token == agent.get("environment", {}).get("YINGCE_AGENT_TOKEN"), "Backend and Agent tokens must match")
    mount_sources = {}
    for name, target in (("backend", "/data"), ("migrate", "/data"), ("postgres", "/var/lib/postgresql/data"), ("redis", "/data"), ("web", "/usr/share/nginx/html")):
        mounts = services[name].get("volumes", [])
        mount = [item for item in mounts if item.get("target") == target]
        require(len(mount) == 1 and mount[0].get("source"), name + " needs a persistent data mount")
        require(len(mounts) == 1, name + " must not mount a Host Updater socket or an unrelated host path")
        mount_sources[name] = mount[0]["source"]
    require(mount_sources["backend"] == mount_sources["migrate"], "Migrate and backend data mounts must match")
    require(migrate.get("healthcheck", {}).get("disable") is True, "The one-shot migration service must not inherit a backend healthcheck")
    return {"valid": True, "project": project, "images": images, "publicUrl": public_url, "mountSources": mount_sources, "officialHostUpdater": False}


def validate_schema_status(status):
    current = status.get("current")
    expected = status.get("expected")
    ready = status.get("ready")
    require(type(current) is int and current >= 0, "Database status has an invalid current version")
    require(type(expected) is int and expected > 0 and type(ready) is bool, "Database status is incomplete")
    require(status.get("lineage", "") in ("", "mirror-v2.6.0"), "Unknown database migration lineage")
    if current == 0 and ready is False:
        return {"state": "empty", "current": current, "expected": expected}
    require(ready is True and current == expected, "Existing database requires the separate backup and upgrade rehearsal workflow")
    return {"state": "ready", "current": current, "expected": expected, "lineage": status.get("lineage", "official")}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("config", "images", "schema", "url"))
    parser.add_argument("--project")
    parser.add_argument("--url")
    args = parser.parse_args()
    try:
        if args.mode == "url":
            print(https_origin(args.url or "", "Public URL"))
            return
        report = json.load(sys.stdin)
        require(isinstance(report, dict), "Expected a JSON object")
        if args.mode in ("config", "images"):
            require(args.project, "An explicit project name is required")
            result = validate_config(report, args.project)
        else:
            result = validate_schema_status(report)
        if args.mode == "images":
            for image in result["images"].values():
                print(image)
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
