import { createHash, randomUUID } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { unzipSync, zipSync } from "fflate";

const webDir = fileURLToPath(new URL("../", import.meta.url));
const sources = ["seedance", "haohaoxue", "youmind"];
const manifestPath = "inspirations/manifest.json";
const creditsPath = "inspirations/credits.txt";
const catalogPaths = sources.map((source) => `inspirations/${source}.json`);
const packageName = "inspiration-content-v1.zip";
const maxPackageBytes = 64 * 1024 * 1024;
const maxExpandedBytes = 128 * 1024 * 1024;
const versionPattern = /^\d{4}\.\d{2}\.\d{2}(\.\d+)?$/;
const repositoryPattern = /^[A-Za-z0-9_-]+\/(?!\.{1,2}$)[A-Za-z0-9_.-]+$/;
const utf8 = new TextDecoder();

function digest(bytes) {
    return createHash("sha256").update(bytes).digest("hex");
}

function catalogFiles(read) {
    const files = { [manifestPath]: read(manifestPath) };
    const manifest = JSON.parse(utf8.decode(files[manifestPath]));
    const ids = new Set();
    for (const [index, source] of sources.entries()) {
        const path = catalogPaths[index];
        files[path] = read(path);
        const pack = JSON.parse(utf8.decode(files[path]));
        if (
            pack.source !== source ||
            !Array.isArray(pack.entries) ||
            !pack.entries.length ||
            pack.entries.length !== pack.count ||
            manifest.sources?.[source]?.count !== pack.count ||
            !pack.revision ||
            manifest.sources[source].revision !== pack.revision
        ) {
            throw new Error(`目录与来源清单不符：${path}`);
        }
        const localImage = new RegExp(`^/inspiration-thumbs/${source}/[A-Za-z0-9_-]+\\.webp$`);
        for (const entry of pack.entries) {
            if (typeof entry.id !== "string" || !entry.id.startsWith(`${source}:`) || ids.has(entry.id) || entry.sourceId !== source || !entry.title?.trim() || typeof entry.prompt !== "string" || !/[㐀-䶿一-鿿]/.test(entry.prompt) || !entry.image) {
                throw new Error(`无效或重复的灵感条目：${path} / ${entry.id}`);
            }
            ids.add(entry.id);
            if (/^https?:\/\//.test(entry.image)) continue;
            if (!localImage.test(entry.image)) throw new Error(`灵感封面路径无效：${entry.image}`);
            const imagePath = entry.image.slice(1);
            if (!(imagePath in files)) {
                const bytes = read(imagePath);
                if (utf8.decode(bytes.subarray(0, 4)) !== "RIFF" || utf8.decode(bytes.subarray(8, 12)) !== "WEBP") throw new Error(`灵感封面不是 WebP：${imagePath}`);
                files[imagePath] = bytes;
            }
        }
    }
    return files;
}

function encode(files) {
    if (Object.values(files).reduce((size, bytes) => size + bytes.length, 0) > maxExpandedBytes) throw new Error("灵感内容 v1 解包上限为 128 MiB");
    const entries = Object.fromEntries(
        Object.keys(files)
            .sort()
            .map((path) => [path, [files[path], { level: path.endsWith(".webp") ? 0 : 6 }]]),
    );
    return Buffer.from(zipSync(entries, { mtime: new Date(1980, 0, 1, 0, 0, 0) }));
}

function inventory(files) {
    const manifest = JSON.parse(utf8.decode(files[manifestPath]));
    return {
        sources: Object.fromEntries(sources.map((source) => [source, manifest.sources[source].count])),
        thumbnails: Object.keys(files).filter((path) => path.startsWith("inspiration-thumbs/")).length,
    };
}

function writeAtomic(target, bytes) {
    mkdirSync(dirname(target), { recursive: true });
    const temporary = `${target}.${randomUUID()}.tmp`;
    try {
        writeFileSync(temporary, bytes);
        renameSync(temporary, target);
    } finally {
        rmSync(temporary, { force: true });
    }
}

function filesFromPackage(bytes, lock) {
    let expanded = 0;
    const entries = unzipSync(bytes, {
        filter({ originalSize }) {
            expanded += originalSize;
            if (expanded > maxExpandedBytes) throw new Error("灵感内容 v1 解包上限为 128 MiB");
            return true;
        },
    });
    const read = (path) => {
        if (!Object.hasOwn(entries, path)) throw new Error(`灵感内容包缺少 ${path}`);
        return entries[path];
    };
    const files = catalogFiles(read);
    files[creditsPath] = read(creditsPath);
    if (!files[creditsPath].length || Object.keys(files).length !== Object.keys(entries).length) throw new Error("灵感内容包文件清单与目录引用不符");
    const totals = inventory(files);
    for (const source of sources) {
        if (lock.sources?.[source] !== totals.sources[source]) throw new Error(`锁文件与内容包的 ${source} 条目数不符`);
    }
    if (totals.thumbnails !== lock.thumbnails) throw new Error("锁文件与内容包的缩略图数量不符");
    return files;
}

function unpack(files, target) {
    if (existsSync(target) && readdirSync(target).some((name) => !["inspirations", "inspiration-thumbs"].includes(name))) throw new Error(`请为 --out 使用独立内容目录：${target}`);
    mkdirSync(dirname(target), { recursive: true });
    const temporary = mkdtempSync(join(dirname(target), ".inspiration-content-"));
    const next = join(temporary, "next");
    const previous = join(temporary, "previous");
    try {
        for (const [path, content] of Object.entries(files)) {
            const destination = join(next, path);
            mkdirSync(dirname(destination), { recursive: true });
            writeFileSync(destination, content);
        }
        if (existsSync(target)) renameSync(target, previous);
        try {
            renameSync(next, target);
        } catch (error) {
            if (existsSync(previous)) renameSync(previous, target);
            throw error;
        }
    } finally {
        rmSync(temporary, { recursive: true, force: true });
    }
}

async function resolvedArchive(root, lock, cache, options) {
    if (options.archive) return readFileSync(options.archive);
    if (existsSync(cache)) return readFileSync(cache);
    const bootstrap = readFileSync(join(root, "bootstrap", packageName));
    if (bootstrap.length === lock.sizeBytes && digest(bootstrap) === lock.sha256) return bootstrap;
    if (options.offline) throw new Error(`缺少匹配 ${lock.version} 的离线灵感内容包，请使用 --archive 提供 ${lock.file}`);
    const url = `https://github.com/${lock.repository}/releases/download/inspirations-v1-${lock.version}/${packageName}`;
    const response = await fetch(url);
    if (!response.ok) throw new Error(`下载灵感内容包失败：HTTP ${response.status} ${url}`);
    const chunks = [];
    let size = 0;
    for await (const chunk of response.body) {
        size += chunk.length;
        if (size > lock.sizeBytes) throw new Error(`灵感内容包超过锁定大小 ${lock.sizeBytes}`);
        chunks.push(chunk);
    }
    return Buffer.concat(chunks, size);
}

async function readLockedPackage(root, options = {}) {
    const lock = JSON.parse(readFileSync(options.lock || join(root, "inspiration-content.lock.json"), "utf8"));
    if (
        lock.schemaVersion !== 1 ||
        lock.file !== packageName ||
        !/^[a-f0-9]{64}$/.test(lock.sha256) ||
        !Number.isSafeInteger(lock.sizeBytes) ||
        lock.sizeBytes <= 0 ||
        lock.sizeBytes > maxPackageBytes ||
        !repositoryPattern.test(lock.repository) ||
        !versionPattern.test(lock.version)
    )
        throw new Error("灵感内容锁格式无效，v1 ZIP 上限为 64 MiB");
    const cacheRoot = resolve(options.cache || join(root, "../.local/cache/inspiration-content"));
    const cache = join(cacheRoot, `${lock.sha256}.zip`);
    const bytes = await resolvedArchive(root, lock, cache, options);
    if (bytes.length !== lock.sizeBytes || digest(bytes) !== lock.sha256) throw new Error(`灵感内容包大小或 SHA-256 不符，应为 ${lock.sha256}`);
    const files = filesFromPackage(bytes, lock);
    if (!existsSync(cache) || options.archive) writeAtomic(cache, bytes);
    return { bytes, files, lock, cacheRoot };
}

export async function loadInspirationFiles(root) {
    return (await readLockedPackage(root)).files;
}

async function main([command, ...args]) {
    if (command === "--help" || command === "-h") {
        console.log(`bun scripts/inspiration-content.mjs prepare [--archive <输入.zip>] [--lock <清单>] [--cache <缓存目录>] [--offline] [--out <独立内容目录>] [--package <输出.zip>]
bun scripts/inspiration-content.mjs pack --input <内容目录> --out <输出.zip> [--write-lock <清单> --version <YYYY.MM.DD[.N]> --repository <owner/repo>]
v1 ZIP 大小上限为 64 MiB。发行包文件名为 ${packageName}。`);
        return;
    }
    if (command === "pack") {
        const { values } = parseArgs({ args, options: { input: { type: "string" }, out: { type: "string" }, "write-lock": { type: "string" }, version: { type: "string" }, repository: { type: "string" } } });
        if (!values.input || !values.out) throw new Error("用法：pack --input <内容目录> --out <输出.zip>");
        if (values["write-lock"] || values.version || values.repository) {
            if (!values["write-lock"] || !versionPattern.test(values.version) || !repositoryPattern.test(values.repository)) throw new Error("生成锁文件需要 --write-lock <文件> --version <YYYY.MM.DD[.N]> --repository <owner/repo>");
            if (basename(values.out) !== packageName) throw new Error(`发行包文件名必须为 ${packageName}`);
        }
        const files = catalogFiles((path) => readFileSync(join(resolve(values.input), path)));
        files[creditsPath] = readFileSync(join(webDir, "scripts/inspiration-credits.txt"));
        const bytes = encode(files);
        if (bytes.length > maxPackageBytes) throw new Error("灵感内容 v1 ZIP 上限为 64 MiB");
        const sha256 = digest(bytes);
        const checksum = `${sha256}  ${basename(values.out)}\n`;
        writeAtomic(resolve(values.out), bytes);
        writeAtomic(resolve(`${values.out}.sha256`), checksum);
        if (values["write-lock"]) {
            const lock = { schemaVersion: 1, version: values.version, repository: values.repository, file: packageName, sha256, sizeBytes: bytes.length, ...inventory(files) };
            writeAtomic(resolve(values["write-lock"]), `${JSON.stringify(lock, null, 4)}\n`);
        }
        console.log(checksum.trim());
        return;
    }
    if (command !== "prepare") throw new Error("使用 --help 查看灵感内容包的构建与安装命令");
    const { values } = parseArgs({ args, options: { archive: { type: "string" }, cache: { type: "string" }, lock: { type: "string" }, offline: { type: "boolean" }, out: { type: "string" }, package: { type: "string" } } });
    const { bytes, files, lock, cacheRoot } = await readLockedPackage(webDir, values);
    if (values.out || !values.package) unpack(files, resolve(values.out || join(cacheRoot, "public")));
    if (values.package) writeAtomic(resolve(values.package), bytes);
    console.log(`灵感内容 ${lock.version}，SHA-256 ${lock.sha256}`);
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
    main(process.argv.slice(2)).catch((error) => {
        console.error(error.message);
        process.exitCode = 1;
    });
}
