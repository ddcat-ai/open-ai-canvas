#!/usr/bin/env node
/*
# reuse-check: none
出处说明（确实没有现成工具，故声明 none）：已检索仓库 scripts/ 下的 13 个 .mjs——
没有脚本校验「Dockerfile 的 COPY 源路径是否存在」；现有脚本只覆盖部署档位产物、判据脚本门禁、
插件包等，与镜像构建期的路径解析不同源，不构成可复用件。
（标记写在块注释里：门禁按行首 `# reuse-check:` 匹配，而 `#` 在 JS 里不是注释语法。）
*/
/**
 * 校验 Dockerfile 里 COPY 的**源路径**都真实存在。
 *
 * 为什么要有这道门禁（2026-12-10 实测）：
 * 旧 pi 执行进程退役时只改了代码与文档，**镜像里的 COPY 没跟着改** →
 * 多架构构建在发布流水线里才失败（`"/backend/agent-runtime/pi/package.json": not found`），
 * 而质量检查阶段不构建镜像 → 这类断构建要到发布才暴露，且一次发布只暴露一处。
 *
 * 口径：
 * - 解析 Dockerfile 的 COPY 指令，取**非 --from** 的源路径（--from 是 stage 名，不是仓库路径）；
 * - 路径相对**发布流水线的构建上下文**（仓库根，见 .github/workflows/publish-images.yml 的 `context: .`）；
 * - 通配符（`*`）与变量（`$`）跳过：无法静态判定；
 * - 目录源按目录判定存在即可。
 */
import { existsSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");

/**
 * 能力门：前置不齐就 SKIP 并以 0 退出——没有环境的机器上它不是失败
 * （口径同仓库其它判据脚本，见 scripts/verify-judge-script-gates.mjs 的判定规则）。
 */
function skip(reason) {
    console.log(`SKIP: ${reason}`);
    process.exit(0);
}

/** 仓库里的 Dockerfile（与发布流水线构建的镜像一一对应）。 */
const DOCKERFILES = ["backend/Dockerfile", "yingce-agent/Dockerfile", "web/Dockerfile"].filter((rel) => existsSync(join(ROOT, rel)));
if (DOCKERFILES.length === 0) skip("仓里没有 Dockerfile，这条判据不适用。");

/** 从一行 COPY 指令里取出源路径（跳过 --from 的 stage 与目标路径）。 */
function copySources(line) {
    // --from 是构建期 stage，源不在仓库里 → 整条跳过（否则会把目标路径误当源）。
    if (line.includes("--from=")) return [];
    const parts = line.slice("COPY".length).trim().split(/\s+/);
    const sources = [];
    for (const part of parts) {
        if (part.includes("*") || part.includes("$") || part.includes("`")) continue;
        sources.push(part);
    }
    // 最后一个是目标路径
    return sources.slice(0, -1);
}

const missing = [];
for (const rel of DOCKERFILES) {
    const lines = readFileSync(join(ROOT, rel), "utf8").split(/\r?\n/);
    let continued = false;
    for (const raw of lines) {
        const line = raw.trim();
        if (continued) {
            continued = line.endsWith("\\");
            if (line.startsWith("#")) continue;
            for (const source of copySources("COPY " + line.replace(/\\$/, "").trim())) {
                if (!existsSync(join(ROOT, source))) missing.push({ file: rel, source });
            }
            continue;
        }
        if (!/^COPY\s/.test(line) || line.startsWith("#")) continue;
        continued = line.endsWith("\\");
        const inline = line.replace(/\\$/, "").trim();
        for (const source of copySources(inline)) {
            if (!existsSync(join(ROOT, source))) missing.push({ file: rel, source });
        }
    }
}

if (missing.length > 0) {
    console.error("DOCKERFILE_COPY_PATHS_FAIL 下列 COPY 源路径不存在（镜像构建会失败）：");
    for (const item of missing) console.error(`  ${item.file}: ${item.source}`);
    process.exit(1);
}
console.log(`DOCKERFILE_COPY_PATHS_OK 校验 ${DOCKERFILES.length} 个 Dockerfile 的 COPY 源路径都存在`);
