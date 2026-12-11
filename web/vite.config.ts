import { dirname, resolve } from "node:path";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

import { startupChunks } from "./build/startup-chunks";
import { resilientPreload } from "./build/resilient-preload";
import { inspirationContent } from "./build/inspiration-content";
import { DEPLOY_MODULES as deployModules } from "./src/lib/deploy-modules.generated";

const webDir = dirname(fileURLToPath(import.meta.url));
const appVersion = process.env.CANVAS_BUILD_VERSION?.trim() || readFileSync(resolve(webDir, "../VERSION"), "utf8").trim();
const buildCommit = process.env.CANVAS_BUILD_COMMIT?.trim() || process.env.VITE_BUILD_COMMIT?.trim() || "unknown";
const buildTime = process.env.CANVAS_BUILD_TIME?.trim() || process.env.VITE_BUILD_TIME?.trim() || "unknown";
const appChangelog = readFileSync(resolve(webDir, "../CHANGELOG.md"), "utf8");
const apiProxyTarget = process.env.VITE_API_PROXY_TARGET?.trim() || "http://127.0.0.1:8080";

export default defineConfig({
    plugins: [react(), resilientPreload(), startupChunks(), inspirationContent(webDir)],
    worker: { format: "es" },
    define: {
        __APP_VERSION__: JSON.stringify(appVersion),
        __APP_CHANGELOG__: JSON.stringify(appChangelog),
        "import.meta.env.VITE_APP_VERSION": JSON.stringify(appVersion),
        "import.meta.env.VITE_BUILD_COMMIT": JSON.stringify(buildCommit),
        "import.meta.env.VITE_BUILD_TIME": JSON.stringify(buildTime),
        // 部署档位模块开关：注入字面量而不是运行时读取，被关域的 import() 才是死分支，
        // 摇树能连同 chunk 一起删掉（生成器见 backend/cmd/deploy-profile）。
        // 消费现状（八个 key 都有可接的消费点）：
        //   DRAMA / ECOMMERCE / WORKBENCH / TEAMS / TRAFFIC / ARK 在 import 站点与路由/菜单上 gate
        //   （router.tsx、workspace-route-modules.ts、admin-shell.tsx）；
        //   POSELIB（姿势库：管理台页 + 画布弹窗）与 INSPIRATION（灵感 feed 半：灵感上新行）同样有消费点，
        //   门控 import 集中在 lib/deploy-gated-modules.ts —— 面板与页面只负责渲染，不自带档位常量声明
        //   （见 web/test/deploy-profile-single-source.test.ts）。
        //   执行体（Agent 运行时）是**核心插件**（kind: core-plugin）：随部署常驻、不占档位模块位，
        //   没有专属前端产物，所以这里没有它的 define —— 少一个不是漏配，别为了凑数给它造一个。
        __M_DRAMA__: JSON.stringify(deployModules.drama),
        __M_ECOMMERCE__: JSON.stringify(deployModules.ecommerce),
        __M_TEAMS__: JSON.stringify(deployModules.teams),
        __M_WORKBENCH__: JSON.stringify(deployModules.workbench),
        __M_TRAFFIC__: JSON.stringify(deployModules.traffic),
        __M_ARK__: JSON.stringify(deployModules.ark),
        __M_POSELIB__: JSON.stringify(deployModules.poselib),
        __M_INSPIRATION__: JSON.stringify(deployModules.inspiration),
    },
    server: {
        proxy: {
            "/api": {
                target: apiProxyTarget,
                changeOrigin: true,
                xfwd: true,
                ws: true,
            },
            "/oauth/linuxdo/callback": {
                target: apiProxyTarget,
                changeOrigin: true,
                xfwd: true,
            },
        },
    },
    resolve: {
        alias: {
            "@": resolve(webDir, "src"),
        },
    },
    build: {
        // 产物清单按源码路径索引（dist/.vite/manifest.json）：部署档位判据按「源码路径身份」
        // 判定被关域入口是否进产物，不再用 chunk 文件名前缀（同名核心 chunk 会误判）。
        manifest: true,
        rolldownOptions: {
            output: {
                strictExecutionOrder: true,
                codeSplitting: {
                    // Keep route-level lazy imports isolated. Recursively merging dependencies
                    // pulls unrelated pages into the initial modulepreload graph.
                    includeDependenciesRecursively: false,
                    minSize: 40 * 1024,
                    groups: [
                        {
                            // Shared interop helpers must not be emitted into a route entry:
                            // AntD would import that entry back and execute its bootstrap early.
                            name: "vendor-babel-runtime",
                            minSize: 0,
                            test: /node_modules[\\/]@babel[\\/]runtime[\\/]/,
                            priority: 40,
                        },
                        {
                            name: "vendor-react",
                            test: /node_modules[\\/](?:react(?:-dom|-router|-router-dom)?|scheduler|zustand|use-sync-external-store|@tanstack[\\/](?:query-core|react-query))[\\/]/,
                            priority: 30,
                        },
                        {
                            name: "vendor-icons",
                            test: /node_modules[\\/](?:lucide-react|@ant-design[\\/]icons)[\\/]/,
                            priority: 20,
                            entriesAware: true,
                            entriesAwareMergeThreshold: 48 * 1024,
                        },
                        {
                            name: "vendor-antd",
                            test: /node_modules[\\/](?:antd|@ant-design|@rc-component|rc-[^\\/]+|dayjs)[\\/]/,
                            priority: 10,
                            entriesAware: true,
                            entriesAwareMergeThreshold: 80 * 1024,
                        },
                    ],
                },
            },
        },
    },
});
