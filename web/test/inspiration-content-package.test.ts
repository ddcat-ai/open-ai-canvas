import { afterEach, expect, test } from "bun:test";
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { loadInspirationFiles } from "../scripts/inspiration-content.mjs";

const webRoot = resolve(import.meta.dir, "..");
const packageName = "inspiration-content-v1.zip";
const temporaryDirs: string[] = [];

function workspace() {
    const directory = mkdtempSync(join(tmpdir(), "yingce-content-test-"));
    temporaryDirs.push(directory);
    return directory;
}

afterEach(() => {
    for (const directory of temporaryDirs.splice(0)) rmSync(directory, { recursive: true, force: true });
});

function cli(...args: string[]) {
    const result = Bun.spawnSync([process.execPath, join(webRoot, "scripts/inspiration-content.mjs"), ...args]);
    if (result.exitCode !== 0) throw new Error(result.stderr.toString());
}

test("the source bootstrap installs offline and repacks byte-for-byte with a full release lock", () => {
    const directory = workspace();
    const material = join(directory, "public");
    const output = join(directory, packageName);
    const updatedLock = join(directory, "next.json");
    const bytes = readFileSync(join(webRoot, "bootstrap", packageName));
    const lock = {
        schemaVersion: 1,
        version: "2026.10.13",
        repository: "ddcat-ai/open-ai-canvas",
        file: packageName,
        sha256: createHash("sha256").update(bytes).digest("hex"),
        sizeBytes: bytes.length,
        sources: { seedance: 767, haohaoxue: 297, youmind: 255 },
        thumbnails: 355,
    };
    const initialLock = join(directory, "initial.json");
    writeFileSync(initialLock, JSON.stringify(lock));
    cli("prepare", "--lock", initialLock, "--offline", "--cache", join(directory, "cache"), "--out", material);
    cli("pack", "--input", material, "--out", output, "--write-lock", updatedLock, "--version", lock.version, "--repository", lock.repository);
    const published = JSON.parse(readFileSync(updatedLock, "utf8"));
    expect(lock).toMatchObject(published);
    expect(readFileSync(join(directory, "cache", `${lock.sha256}.zip`)).equals(readFileSync(output))).toBe(true);
    expect(readFileSync(`${output}.sha256`, "utf8")).toBe(`${lock.sha256}  ${packageName}\n`);
    expect(existsSync(join(material, "inspirations/gallery-pool.json"))).toBe(false);
});

test("a fork installs its pinned content release, and its cache supports a second offline install", async () => {
    const directory = workspace();
    const root = join(directory, "web");
    const catalog = join(directory, "material/inspirations");
    const output = join(directory, packageName);
    const lock = join(root, "inspiration-content.lock.json");
    mkdirSync(catalog, { recursive: true });
    mkdirSync(join(root, "bootstrap"), { recursive: true });
    copyFileSync(join(webRoot, "bootstrap", packageName), join(root, "bootstrap", packageName));
    const revisions = Object.fromEntries(["seedance", "haohaoxue", "youmind"].map((source) => [source, { revision: "fixture-1", count: 1 }]));
    writeFileSync(join(catalog, "manifest.json"), JSON.stringify({ sources: revisions }));
    for (const source of Object.keys(revisions)) {
        const entries = [{ id: `${source}:1`, sourceId: source, title: "开场", prompt: "镜头沿岸边向前。", image: "https://example.com/cover.webp" }];
        writeFileSync(join(catalog, `${source}.json`), JSON.stringify({ source, ...revisions[source], entries }));
    }
    cli("pack", "--input", join(directory, "material"), "--out", output, "--write-lock", lock, "--version", "2026.11.25.1", "--repository", "example-org/fork");
    const urls: string[] = [];
    const actualFetch = globalThis.fetch;
    try {
        globalThis.fetch = Object.assign(async (url: string | URL | Request) => {
            urls.push(String(url));
            return new Response(readFileSync(output));
        }, actualFetch);
        const files = await loadInspirationFiles(root);
        expect(Object.keys(files)).toHaveLength(5);
        expect(new TextDecoder().decode(files["inspirations/credits.txt"])).toContain("CC BY 4.0");
        expect(urls).toEqual(["https://github.com/example-org/fork/releases/download/inspirations-v1-2026.11.25.1/inspiration-content-v1.zip"]);
    } finally {
        globalThis.fetch = actualFetch;
    }
    const installed = join(directory, "installed.zip");
    cli("prepare", "--lock", lock, "--cache", join(directory, ".local/cache/inspiration-content"), "--offline", "--package", installed);
    expect(readFileSync(output).equals(readFileSync(installed))).toBe(true);

    const broken = readFileSync(output);
    broken[0] ^= 1;
    writeFileSync(output, broken);
    const checksumBefore = readFileSync(installed);
    expect(() => cli("prepare", "--lock", lock, "--cache", join(directory, "empty-cache"), "--offline", "--archive", output, "--package", installed)).toThrow("SHA-256");
    expect(readFileSync(installed).equals(checksumBefore)).toBe(true);
});
